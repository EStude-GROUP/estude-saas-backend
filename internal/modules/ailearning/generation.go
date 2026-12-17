package ailearning

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/aiqueue"
	"github.com/EStude-IUH/estude-backend/internal/platform/saas"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"io"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const questionBatchSize = 5
const questionBatchTimeout = 60 * time.Second
const questionSourceRetryLimit = 1
const questionSourceRetryMinTime = 15 * time.Second
const questionSourceRetryInstruction = "\nLần trước trích dẫn nguồn không hợp lệ. Tạo lại đúng lô này. Với mỗi câu, chọn chunkIndex có trong nguồn và sao chép một đoạn LIỀN MẠCH dài 12–120 ký tự từ đúng text đó vào source.excerpt. Không diễn đạt lại, không ghép các phần không liền nhau hoặc bỏ chữ ở giữa."

type questionSourceError struct{}

func (*questionSourceError) Error() string { return ai.ErrOutput.Error() }
func (*questionSourceError) Unwrap() error { return ai.ErrOutput }

func invalidQuestionSource(cause string, question, chunk int) error {
	// Enough to distinguish indexing/length/text failures without exposing the
	// source, generated content, or prompt in operational logs.
	slog.Warn("AI question validation failed", "reason", "source_excerpt", "cause", cause, "question", question, "chunk_index", chunk)
	return &questionSourceError{}
}

type candidate struct {
	Content          string                `json:"content"`
	Type             string                `json:"type"`
	Difficulty       string                `json:"difficulty"`
	Options          []questionbank.Option `json:"options"`
	CorrectOptionIDs []string              `json:"correctOptionIds"`
	Explanation      string                `json:"explanation"`
	Figure           *Figure               `json:"figure,omitempty"`
	Source           struct {
		ChunkIndex int    `json:"chunkIndex"`
		Excerpt    string `json:"excerpt"`
	} `json:"source"`
}

func objectSchema(properties map[string]any) map[string]any {
	required := []string{}
	for key := range properties {
		required = append(required, key)
	}
	sort.Strings(required)
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func stringSchema() map[string]any { return map[string]any{"type": "string"} }

// Keep the provider grammar small; enforce exact counts locally after generation.
func questionSchema(n int, essay bool) any { return questionSchemaWithBounds(n, true, essay) }
func questionSchemaFor(n int, t string) any {
	return questionSchemaForType(n, true, t)
}

// The provider grammar depends on the type so that a batch of "Đúng/Sai" sets or
// short answers cannot come back with the wrong number of options.
func questionProviderSchemaFor(t string) any { return questionSchemaForType(0, false, t) }
func questionProviderSchema() any            { return questionSchemaWithBounds(0, false, false) }

// An essay has no options and no objective key; its explanation carries the marking guide.
func questionSchemaWithBounds(n int, bounded, essay bool) any {
	if essay {
		return questionSchemaForType(n, bounded, "ESSAY")
	}
	return questionSchemaForType(n, bounded, "SINGLE_CHOICE")
}
func questionSchemaForType(n int, bounded bool, t string) any {
	essay := t == "ESSAY"
	list := func(item any, min, max int) any {
		out := map[string]any{"type": "array", "items": item}
		if bounded {
			out["minItems"], out["maxItems"] = min, max
		}
		return out
	}
	option := objectSchema(map[string]any{"id": stringSchema(), "label": stringSchema(), "text": stringSchema()})
	optionBounds, answerBounds := [2]int{2, 4}, [2]int{1, 1}
	switch t {
	case "ESSAY":
		optionBounds, answerBounds = [2]int{0, 0}, [2]int{0, 0}
	case "TRUE_FALSE_SET":
		optionBounds, answerBounds = [2]int{4, 4}, [2]int{0, 4}
	case "SHORT_ANSWER":
		optionBounds, answerBounds = [2]int{0, 0}, [2]int{1, 3}
	}
	_ = essay
	item := objectSchema(map[string]any{"content": stringSchema(), "type": stringSchema(), "difficulty": stringSchema(), "options": list(option, optionBounds[0], optionBounds[1]), "correctOptionIds": list(stringSchema(), answerBounds[0], answerBounds[1]), "explanation": stringSchema(), "figure": figureSchema(), "source": objectSchema(map[string]any{"chunkIndex": map[string]any{"type": "integer"}, "excerpt": stringSchema()})})
	if bounded {
		// Local validation tolerates a missing drawing; the provider grammar still asks for it.
		required := []string{}
		for _, key := range item["required"].([]string) {
			if key != "figure" {
				required = append(required, key)
			}
		}
		item["required"] = required
	}
	return objectSchema(map[string]any{"questions": list(item, n, n)})
}
func invalidQuestionOutput(reason string) error {
	slog.Warn("AI question validation failed", "reason", reason)
	return ai.ErrOutput
}
func decodeCandidates(raw []byte, n int, in GenerateInput, chunks []ai.Chunk) ([]candidate, error) {
	if ai.ValidateShape(raw, questionSchemaFor(n, in.QuestionType)) != nil {
		return nil, invalidQuestionOutput("schema")
	}
	var out struct {
		Questions []candidate `json:"questions"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(&struct{}{}) != io.EOF || len(out.Questions) != n {
		return nil, invalidQuestionOutput("count_or_json")
	}
	sources := map[int]ai.Chunk{}
	for _, c := range chunks {
		sources[c.Index] = c
	}
	seen := map[string]bool{}
	for i := range out.Questions {
		q := &out.Questions[i]
		q.Content = strings.TrimSpace(q.Content)
		key := ai.Digest([]byte(strings.ToLower(ai.Normalize(q.Content))))
		if seen[key] || len([]rune(q.Content)) < 8 || len([]rune(q.Content)) > 20000 || len(q.Explanation) > 20000 || q.Type != in.QuestionType || q.Difficulty != in.Difficulty || len(q.Options) > 4 {
			return nil, invalidQuestionOutput("duplicate_content_or_question_fields")
		}
		seen[key] = true
		if q.Type == "ESSAY" && (len(q.Options) != 0 || len(q.CorrectOptionIDs) != 0) {
			return nil, invalidQuestionOutput("essay_has_options")
		}
		if q.Type == "SHORT_ANSWER" {
			// "0,25" and "0.25" are one answer to the grader; keep the first spelling only.
			seenAnswer, distinct := map[string]bool{}, []string{}
			for _, v := range q.CorrectOptionIDs {
				key := questionbank.NormalizeShortAnswer(v)
				if n, err := strconv.ParseFloat(key, 64); err == nil {
					key = strconv.FormatFloat(n, 'g', -1, 64)
				}
				if !seenAnswer[key] {
					seenAnswer[key] = true
					distinct = append(distinct, strings.TrimSpace(v))
				}
			}
			q.CorrectOptionIDs = distinct
			for _, v := range q.CorrectOptionIDs {
				n := questionbank.NormalizeShortAnswer(v)
				if _, err := strconv.ParseFloat(n, 64); err != nil || len(n) > 8 {
					return nil, invalidQuestionOutput("short_answer_not_numeric")
				}
			}
		}
		bank := questionbank.Question{SubjectID: uuid.New(), Content: q.Content, Type: q.Type, Difficulty: q.Difficulty, Options: q.Options, CorrectOptionIDs: q.CorrectOptionIDs, DefaultPoints: 1, Explanation: q.Explanation}
		if questionbank.Validate(bank) != nil {
			return nil, invalidQuestionOutput("answer_options")
		}
		unique := map[string]bool{}
		for _, o := range q.Options {
			v := strings.ToLower(ai.Normalize(o.Text))
			if unique[v] {
				return nil, invalidQuestionOutput("duplicate_options")
			}
			unique[v] = true
		}
		q.Figure = cleanFigure(q.Figure)
		source, ok := sources[q.Source.ChunkIndex]
		excerpt := ai.Normalize(q.Source.Excerpt)
		if !ok {
			return nil, invalidQuestionSource("chunk_missing", i+1, q.Source.ChunkIndex)
		}
		if len([]rune(excerpt)) < 12 || len(excerpt) > 4000 {
			return nil, invalidQuestionSource("excerpt_length", i+1, q.Source.ChunkIndex)
		}
		if !strings.Contains(source.Text, excerpt) {
			return nil, invalidQuestionSource("excerpt_mismatch", i+1, q.Source.ChunkIndex)
		}
		q.Source.Excerpt = excerpt
		if in.IncludeExplanation && strings.TrimSpace(q.Explanation) == "" {
			return nil, invalidQuestionOutput("missing_explanation")
		}
		if !in.IncludeExplanation {
			q.Explanation = ""
		}
	}
	return out.Questions, nil
}

type sourceSnapshot struct {
	Material    content.Material
	Object      storage.AISource
	Subject     academic.Subject
	TopicName   string
	Instruction string
}

func sourceTx(tx *gorm.DB, p identity.Principal, in GenerateInput) (sourceSnapshot, error) {
	var out sourceSnapshot
	var e error
	out.Material, e = content.AIStudySourceTx(tx, p, in.MaterialID)
	if e != nil {
		return out, e
	}
	if in.SubjectID == nil || *in.SubjectID == uuid.Nil {
		return out, invalid("Chọn môn học trước khi tạo câu hỏi AI")
	}
	out.Subject, e = academic.QuestionSubjectTx(tx, p, *in.SubjectID, true)
	if e != nil {
		return out, e
	}
	topic, e := content.QuestionCatalogTx(tx, p, *in.SubjectID, in.TopicID, "")
	if e != nil {
		return out, e
	}
	if topic != nil {
		out.TopicName = topic.Name
	}
	out.Object, e = storage.AIContentSourceTx(tx, out.Material.ObjectID, p.User.ID)
	if e != nil {
		return out, e
	}
	settings, e := settingsTx(tx, p.User.ID.String())
	if e != nil {
		return out, e
	}
	if in.Quantity > settings["maxQuestionsPerGeneration"].(int) {
		return out, invalid("Số câu vượt cấu hình của trường")
	}
	for _, l := range settings["effectiveLevels"].([]Level) {
		if l.Code == in.Difficulty {
			out.Instruction = l.Description
		}
	}
	if out.Instruction == "" {
		return out, invalid("Mức độ khó chưa được bật")
	}
	return out, nil
}

// validGeneratedType lists what the generator can produce: two objective types and essays.
func validGeneratedType(t string) bool {
	return t == "SINGLE_CHOICE" || t == "TRUE_FALSE" || t == "TRUE_FALSE_SET" || t == "SHORT_ANSWER" || t == "ESSAY"
}
func validateGenerate(in GenerateInput) error {
	if in.MaterialID == uuid.Nil || in.Quantity < 1 || in.Quantity > 100 || !validGeneratedType(in.QuestionType) || len([]rune(in.SourceFocus)) > 200 || len([]rune(in.LearningObjective)) > 500 {
		return invalid("Thông tin sinh câu hỏi không hợp lệ")
	}
	if in.DefaultPoints != nil && (math.IsNaN(*in.DefaultPoints) || math.IsInf(*in.DefaultPoints, 0) || *in.DefaultPoints < 0 || *in.DefaultPoints > 1000000) {
		return invalid("Điểm mặc định không hợp lệ")
	}
	return nil
}
func vector(v []float32) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = strconv.FormatFloat(float64(x), 'g', -1, 32)
	}
	return "[" + strings.Join(parts, ",") + "]"
}
func (s *Service) Generate(ctx context.Context, t tenancy.Tenant, p identity.Principal, in GenerateInput, key string, replace uuid.UUID) ([]Question, error) {
	return s.generate(ctx, t, p, in, key, replace, nil)
}

// publish joins a background checkpoint and its next outbox event to the same
// transaction as the questions and quota settlement.
func (s *Service) generate(ctx context.Context, t tenancy.Tenant, p identity.Principal, in GenerateInput, key string, replace uuid.UUID, publish func(*gorm.DB, []Question) error) (out []Question, resultErr error) {
	if e := validateGenerate(in); e != nil {
		return nil, e
	}
	if len(key) > 120 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, invalid("Idempotency-Key không hợp lệ")
	}
	if key == "" {
		key = uuid.NewString()
	}
	// The HTTP server gives a request 135s; leave room for the turn we may wait for.
	started := time.Now()
	slot, e := s.Slot(ctx, t, p.User.ID, "QUESTIONS", aiqueue.Interactive, 3*time.Minute)
	if e != nil {
		return nil, e
	}
	defer slot.Release()
	ctx, cancel := context.WithTimeout(ctx, min(120*time.Second, 130*time.Second-time.Since(started)))
	defer cancel()
	var src sourceSnapshot
	var old Generated
	e = s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var e error
		src, e = sourceTx(tx, p, in)
		if e != nil {
			return e
		}
		if replace != uuid.Nil {
			if e = tx.Where("id=? AND teacher_id=?", replace, p.User.ID).Take(&old).Error; e != nil {
				return e
			}
			if old.Status != "PENDING" {
				return conflict("Chỉ tạo lại câu hỏi đang chờ duyệt")
			}
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if s.Provider == nil {
		return nil, ai.ErrDisabled
	}
	if s.Storage == nil || s.Storage.Backend == nil {
		return nil, identity.ErrStorageUnavailable
	}
	model := s.Provider.Model()
	embeddingModel := s.Provider.EmbeddingModel()
	inputJSON, _ := json.Marshal(struct {
		Input                                    GenerateInput
		SourceHash, Model, EmbeddingModel, Index string
		Replace                                  uuid.UUID
		Revision                                 int64
	}{in, src.Object.Hash, model, embeddingModel, ai.IndexVersion, replace, old.Revision})
	fingerprint := ai.Digest(inputJSON)
	// Completed replays do no external IO or new quota reservations.
	replay := false
	e = s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		var op Operation
		e := tx.Where("owner_id=? AND client_key=?", p.User.ID, key).Take(&op).Error
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		if e != nil {
			return e
		}
		if op.InputHash != fingerprint {
			return conflict("Khóa yêu cầu đã được dùng cho nội dung khác")
		}
		if op.Status != "COMPLETED" {
			return conflict("Yêu cầu đang xử lý hoặc đã kết thúc; dùng khóa mới để thử lại")
		}
		replay = true
		return json.Unmarshal(op.Result, &out)
	})
	if e != nil || replay {
		return out, e
	}
	data, e := s.Storage.ReadAISource(ctx, t, src.Object)
	if e != nil {
		return nil, e
	}
	chunks, e := ai.ExtractPDF(ctx, data)
	if e != nil {
		return nil, e
	}
	cached := false
	e = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		var count int64
		e := tx.Table("ai_document_chunks").Where("material_id=? AND owner_id=? AND source_hash=? AND model=? AND index_version=?", in.MaterialID, p.User.ID, src.Object.Hash, embeddingModel, ai.IndexVersion).Count(&count).Error
		cached = count == int64(len(chunks))
		return e
	})
	if e != nil {
		return nil, e
	}
	excluded := []string{}
	e = s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		return tx.Model(&Generated{}).Where("teacher_id=? AND material_id=?", p.User.ID, in.MaterialID).Order("created_at DESC").Limit(200).Pluck("payload->>'content'", &excluded).Error
	})
	if e != nil {
		return nil, e
	}
	// Reserve repeated prompt/output costs for every batch, including exclusions.
	// Actual usage is settled on success; all reservations are released on failure.
	batches := (in.Quantity + questionBatchSize - 1) / questionBatchSize
	avoidJSON, _ := json.Marshal(excluded)
	perBatch := int64(ai.MaxOutputTokens + 12000 + in.Quantity*600 + len(in.LearningObjective) + len(in.SourceFocus) + len(src.Instruction) + len(avoidJSON) + len(questionSourceRetryInstruction))
	chunkSizes := make([]int, 0, len(chunks))
	embeddingBound := int64(len(in.SourceFocus) + len(in.LearningObjective) + len(src.Material.OriginalName) + 100)
	for _, c := range chunks {
		encoded, _ := json.Marshal(c)
		chunkSizes = append(chunkSizes, len(encoded)+1)
		if !cached {
			embeddingBound += int64(len(c.Text))
		}
	}
	// Retrieval selects at most eight chunks; allow their full JSON byte lengths.
	sort.Sort(sort.Reverse(sort.IntSlice(chunkSizes)))
	for _, size := range chunkSizes[:min(8, len(chunkSizes))] {
		perBatch += int64(size)
	}
	budget := embeddingBound + int64(batches+questionSourceRetryLimit)*perBatch
	op := Operation{ID: uuid.New(), OwnerID: p.User.ID, Kind: "QUESTIONS", ClientKey: key, InputHash: fingerprint, Status: "RUNNING", LeaseToken: uuid.New(), LeaseUntil: time.Now().UTC().Add(3 * time.Minute), Model: model, EmbeddingModel: embeddingModel, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	e = s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		current, e := sourceTx(tx, p, in)
		if e != nil {
			return e
		}
		if current.Object.Hash != src.Object.Hash {
			return conflict("Tài liệu đã thay đổi")
		}
		entitled, e := saas.Entitled(tx, "ai")
		if e != nil {
			return e
		}
		if !entitled {
			return saas.ErrQuota
		}
		op.ReservationID, e = saas.Reserve(tx, "ai_tokens", budget, "ai:"+op.ID.String())
		if e != nil {
			return e
		}
		return tx.Create(&op).Error
	})
	if e != nil {
		return nil, e
	}
	completedBatches := 0
	defer func() {
		if resultErr != nil {
			if errors.Is(resultErr, context.DeadlineExceeded) {
				resultErr = &ai.Error{Code: "AI_TIMEOUT", Retryable: true}
			}
			code := "AI_OPERATION_FAILED"
			var ae *ai.Error
			if errors.As(resultErr, &ae) {
				code = ae.Code
			}
			slog.WarnContext(ctx, "AI question generation failed", "operation_id", op.ID, "tenant_id", t.ID, "quantity", in.Quantity, "completed_batches", completedBatches, "model", model, "error_code", code)
			cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer done()
			_ = s.failOperation(cleanup, t, op, resultErr)
		}
	}()
	var vectors [][]float32
	if !cached {
		texts := []string{}
		for _, c := range chunks {
			texts = append(texts, c.Text)
		}
		vectors, e = s.Provider.Embed(ctx, texts, false)
		if e != nil {
			return nil, e
		}
		if len(vectors) != len(chunks) {
			return nil, ai.ErrOutput
		}
		for _, v := range vectors {
			if !ai.ValidVector(v) {
				return nil, ai.ErrOutput
			}
		}
	}
	query := strings.TrimSpace(in.SourceFocus + " " + in.LearningObjective)
	if query == "" {
		query = src.Material.OriginalName
	}
	qv, e := s.Provider.Embed(ctx, []string{query}, true)
	if e != nil {
		return nil, e
	}
	if len(qv) != 1 || !ai.ValidVector(qv[0]) {
		return nil, ai.ErrOutput
	}
	retrieved := []ai.Chunk{}
	// Publishing cache and retrieving are one short tenant transaction. Index
	// rows are immutable for a source/model/version and never grant source access.
	e = s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		if _, e := sourceTx(tx, p, in); e != nil {
			return e
		}
		if !cached {
			for i, c := range chunks {
				if e = tx.Exec("INSERT INTO ai_document_chunks(id,material_id,owner_id,source_hash,model,dimensions,index_version,chunk_index,page,content,content_hash,embedding) VALUES(?,?,?,?,?,768,?,?,?,?,?,?::extensions.vector) ON CONFLICT DO NOTHING", uuid.New(), in.MaterialID, p.User.ID, src.Object.Hash, embeddingModel, ai.IndexVersion, c.Index, c.Page, c.Text, c.Hash, vector(vectors[i])).Error; e != nil {
					return e
				}
			}
		}
		var rows []struct {
			ChunkIndex, Page     int
			Content, ContentHash string
		}
		e := tx.Raw("SELECT chunk_index,page,content,content_hash FROM ai_document_chunks WHERE material_id=? AND owner_id=? AND source_hash=? AND model=? AND dimensions=768 AND index_version=? ORDER BY embedding OPERATOR(extensions.<=>) ?::extensions.vector,chunk_index LIMIT 8", in.MaterialID, p.User.ID, src.Object.Hash, embeddingModel, ai.IndexVersion, vector(qv[0])).Scan(&rows).Error
		for _, r := range rows {
			retrieved = append(retrieved, ai.Chunk{Index: r.ChunkIndex, Page: r.Page, Text: r.Content, Hash: r.ContentHash})
		}
		return e
	})
	if e != nil {
		return nil, e
	}
	if len(retrieved) == 0 {
		return nil, ai.ErrOutput
	}
	// Keep completed batches in memory while retrying only the invalid batch.
	// Publication remains atomic, and usage includes the discarded AI response.
	all, usage, completedBatches, spentBound, e := generateQuestionBatches(ctx, s.Provider, in, src.Instruction, retrieved, excluded, budget, embeddingBound)
	if e != nil {
		return nil, e
	}
	e = s.within(ctx, t, p, "ai_questions.create", "TEACHER", func(tx *gorm.DB, p identity.Principal) error {
		current, e := sourceTx(tx, p, in)
		if e != nil {
			return e
		}
		if current.Object.Hash != src.Object.Hash || current.Instruction != src.Instruction {
			return conflict("Tài liệu hoặc cấu hình đã thay đổi, vui lòng tạo lại")
		}
		if e = tx.Where("id=? AND status='RUNNING' AND lease_token=? AND lease_until>now()", op.ID, op.LeaseToken).Take(&Operation{}).Error; e != nil {
			return conflict("Tác vụ đã hết quyền xử lý")
		}
		if replace != uuid.Nil {
			var latest Generated
			if e = tx.Where("id=? AND teacher_id=? AND status='PENDING' AND revision=?", replace, p.User.ID, old.Revision).Take(&latest).Error; e != nil {
				return conflict("Câu hỏi đã thay đổi")
			}
		}
		var existing []string
		if e = tx.Model(&Generated{}).Where("teacher_id=? AND material_id=? AND id<>?", p.User.ID, in.MaterialID, replace).Pluck("payload->>'content'", &existing).Error; e != nil {
			return e
		}
		out = []Question{}
		for _, c := range all {
			for _, v := range existing {
				if strings.EqualFold(ai.Normalize(v), ai.Normalize(c.Content)) {
					return conflict("Câu hỏi trùng nội dung đã có")
				}
			}
			var srcChunk ai.Chunk
			for _, chunk := range retrieved {
				if chunk.Index == c.Source.ChunkIndex {
					srcChunk = chunk
					break
				}
			}
			points := 1.0
			if in.DefaultPoints != nil {
				points = *in.DefaultPoints
			}
			q := Question{Question: questionbank.Question{Record: questionbank.Record{ID: uuid.New(), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}, TeacherID: p.User.ID, SubjectID: src.Subject.ID, SubjectName: src.Subject.VietnameseName, TopicID: in.TopicID, TopicName: src.TopicName, Content: c.Content, Type: c.Type, Difficulty: c.Difficulty, Options: c.Options, CorrectOptionIDs: c.CorrectOptionIDs, DefaultPoints: points, Explanation: c.Explanation, Origin: "AI"}, Figure: c.Figure, PreferFigures: in.PreferFigures, MaterialID: in.MaterialID, Status: "PENDING", GeneratedByAI: true, Source: Source{DocumentName: src.Material.OriginalName, Page: srcChunk.Page, Excerpt: c.Source.Excerpt, LearningObjective: in.LearningObjective, Verification: "AI_REVIEWED", ChunkIndex: srcChunk.Index, SourceHash: src.Object.Hash}, SourceFocus: in.SourceFocus, Revision: 1}
			if replace != uuid.Nil {
				q.ID = old.ID
				q.CreatedAt = old.CreatedAt
				q.Revision = old.Revision + 1
			}
			if q.SubjectName == "" {
				q.SubjectName = src.Subject.Name
			}
			payload, _ := json.Marshal(q)
			row := Generated{ID: q.ID, TeacherID: p.User.ID, MaterialID: in.MaterialID, OperationID: op.ID, SubjectID: src.Subject.ID, TopicID: in.TopicID, Payload: payload, Status: "PENDING", Revision: q.Revision, CreatedAt: q.CreatedAt, UpdatedAt: q.UpdatedAt}
			if replace == uuid.Nil {
				e = tx.Create(&row).Error
			} else {
				e = tx.Model(&Generated{}).Where("id=?", replace).Updates(map[string]any{"payload": json.RawMessage(payload), "operation_id": op.ID, "revision": q.Revision, "updated_at": q.UpdatedAt}).Error
			}
			if e != nil {
				return e
			}
			out = append(out, q)
		}
		if s.BeforePublish != nil {
			if e = s.BeforePublish(tx); e != nil {
				return e
			}
		}
		charge := embeddingBound + int64(usage.Input+usage.Output)
		if usage.Input < 0 || usage.Output < 0 || charge > budget {
			return ai.ErrOutput
		}
		if usage.Input+usage.Output == 0 {
			charge = spentBound
		}
		if e = tx.Exec("SELECT platform.settle_ai_quota(?,?)", op.ReservationID, charge).Error; e != nil {
			return e
		}
		result, _ := json.Marshal(out)
		if e = tx.Model(&Operation{}).Where("id=? AND lease_token=? AND status='RUNNING'", op.ID, op.LeaseToken).Updates(map[string]any{"status": "COMPLETED", "result": json.RawMessage(result), "input_tokens": max(0, usage.Input), "output_tokens": max(0, usage.Output), "updated_at": time.Now().UTC()}).Error; e != nil {
			return e
		}
		if publish != nil {
			if e = publish(tx, out); e != nil {
				return e
			}
		}
		return audit(tx, p.User.ID, op.ID, "ai.questions.generated")
	})
	return out, e
}
func (s *Service) failOperation(ctx context.Context, t tenancy.Tenant, op Operation, cause error) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		var current Operation
		e := tx.Where("id=? AND status='RUNNING' AND lease_token=?", op.ID, op.LeaseToken).Take(&current).Error
		if e == gorm.ErrRecordNotFound {
			return nil
		}
		if e != nil {
			return e
		}
		if e = saas.Settle(tx, current.ReservationID, false); e != nil {
			return e
		}
		code := "AI_OPERATION_FAILED"
		var ae *ai.Error
		if errors.As(cause, &ae) {
			code = ae.Code
		}
		return tx.Model(&current).Updates(map[string]any{"status": "FAILED", "error_code": code, "updated_at": time.Now().UTC()}).Error
	})
}

// Recover is called by maintenance after crashes; fencing makes a delayed
// provider response unable to commit once its reservation has been released.
func (s *Service) Recover(ctx context.Context, t tenancy.Tenant) error {
	return s.Store.Within(ctx, t, func(tx *gorm.DB) error {
		if e := gate(tx); e != nil {
			return e
		}
		var ops []Operation
		if e := tx.Where("status='RUNNING' AND lease_until<=now()").Order("lease_until").Limit(50).Find(&ops).Error; e != nil {
			return e
		}
		for _, op := range ops {
			if e := saas.Settle(tx, op.ReservationID, false); e != nil {
				return e
			}
			if e := tx.Model(&op).Updates(map[string]any{"status": "FAILED", "error_code": "AI_LEASE_EXPIRED", "updated_at": time.Now().UTC()}).Error; e != nil {
				return e
			}
		}
		return nil
	})
}

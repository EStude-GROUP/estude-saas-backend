package ailearning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
)

func generateQuestionBatches(ctx context.Context, provider ai.Provider, in GenerateInput, instruction string, chunks []ai.Chunk, excluded []string, budget, spentBound int64) ([]candidate, ai.Usage, int, int64, error) {
	contextJSON, _ := json.Marshal(chunks)
	excluded = append([]string(nil), excluded...)
	all := []candidate{}
	usage := ai.Usage{}
	completed, retriesLeft := 0, questionSourceRetryLimit
	for len(all) < in.Quantity {
		n := min(questionBatchSize, in.Quantity-len(all))
		avoid, _ := json.Marshal(excluded)
		prompt := batchPrompt(n, in, instruction, contextJSON, avoid)
		for {
			if err := ctx.Err(); err != nil {
				return nil, usage, completed, spentBound, err
			}
			spentBound += int64(len(prompt) + ai.MaxOutputTokens)
			if spentBound > budget {
				return nil, usage, completed, spentBound, &ai.Error{Code: "AI_INPUT_TOO_LARGE"}
			}
			raw, u, err := ai.GenerateWithOptions(ctx, provider, prompt, questionProviderSchemaFor(in.QuestionType), ai.GenerationOptions{Timeout: questionBatchTimeout, MaxOutputTokens: ai.MaxOutputTokens})
			usage.Input += u.Input
			usage.Output += u.Output
			if err != nil {
				return nil, usage, completed, spentBound, err
			}
			items, err := decodeCandidates(raw, n, in, chunks)
			if err != nil {
				var sourceError *questionSourceError
				deadline, bounded := ctx.Deadline()
				if retriesLeft > 0 && errors.As(err, &sourceError) && ctx.Err() == nil && (!bounded || time.Until(deadline) >= questionSourceRetryMinTime) {
					retriesLeft--
					slog.InfoContext(ctx, "Retrying AI question batch after source validation", "completed_batches", completed, "quantity", n)
					prompt += questionSourceRetryInstruction
					continue
				}
				return nil, usage, completed, spentBound, err
			}
			for _, q := range items {
				key := strings.ToLower(ai.Normalize(q.Content))
				for _, prev := range excluded {
					if key == strings.ToLower(ai.Normalize(prev)) {
						return nil, usage, completed, spentBound, invalidQuestionOutput("excluded_question")
					}
				}
				excluded = append(excluded, q.Content)
			}
			all = append(all, items...)
			completed++
			break
		}
	}
	return all, usage, completed, spentBound, nil
}

const figureRule = " Không được giả định có hình ảnh sẵn trong tài liệu: không viết \"hình vẽ bên\" hay tham chiếu hình có sẵn. Luôn nêu đủ dữ kiện bằng chữ (phương trình, tọa độ, độ dài, số đo góc). Trường figure: nếu câu hỏi cần đồ thị, hình học phẳng, hình không gian hoặc sơ đồ vật lí để minh họa đề bài thì điền figure để hệ thống vẽ; ngược lại kind=\"NONE\" và mọi mảng rỗng, số bằng 0, caption rỗng. Không đưa đáp án vào hình. kind=\"GRAPH\": functions là 1–3 hàm y theo x viết bằng ký tự ASCII (ví dụ x^2-4*x+3, sin(x), sqrt(x), dùng * cho phép nhân, ^ cho lũy thừa), xMin/xMax/yMin/yMax là khung nhìn hợp lý; các mảng hình học rỗng. kind=\"GEOMETRY\": points (tên tối đa 3 ký tự, tọa độ x,y tính chính xác để hình đúng tỉ lệ, ví dụ chân đường cao phải nằm đúng trên cạnh đối diện), segments nối theo tên điểm, circles (center là tên điểm, radius), rightAngles chỉ khi thực sự vuông; functions rỗng. kind=\"SOLID\": hình không gian (hình chóp, lăng trụ, hộp, hệ trục Oxyz): points có x, y, z chính xác theo số liệu đề cho (z hướng lên, đáy nằm trên mặt z=0), segments nối các đỉnh/cạnh, hidden=true cho cạnh bị che khuất (nét đứt) và false cho cạnh nhìn thấy, rightAngles chỉ khi ba điểm thực sự vuông trong không gian; không dùng circles, functions rỗng. Với mọi kind khác SOLID thì z=0 và hidden=false. kind=\"DIAGRAM\": sơ đồ vật lí (con lắc lò xo, mặt phẳng nghiêng, lực, mạch cơ học) gồm shapes trong hệ đơn vị tự do (x sang phải, y lên trên, khoảng 0–12): type LINE/ARROW/SPRING/GROUND (từ (x,y) đến (x2,y2); ARROW là vectơ/lực có đầu mũi tại (x2,y2); GROUND là mặt phẳng cố định có nét gạch chéo bên dưới), BLOCK (hình chữ nhật tâm (x,y) rộng w cao h, label ghi bên trong, ví dụ \"m\"; r là góc quay tính bằng độ ngược chiều kim đồng hồ, dùng khi vật nằm trên mặt phẳng nghiêng góc α thì r = α và tâm vật phải cách mặt phẳng nghiêng h/2 theo phương pháp tuyến để đáy vật tiếp xúc mặt nghiêng), CIRCLE (tâm (x,y) bán kính r), TEXT (nhãn tại (x,y)); label ngắn như \"k\", \"F\", \"m\", \"O\"; dashed=true cho đường tham chiếu (vị trí cân bằng). Các trường không dùng đặt 0 hoặc rỗng; points, segments, circles, functions rỗng. Với đồ thị dao động điều hòa kind=\"GRAPH\", trong trường expr (và chỉ ở đó) dùng biến x thay cho thời gian t (ví dụ 5*cos(2*pi*x+pi/3)), còn nội dung câu hỏi, lời giải và nhãn vẫn viết t như bình thường và đặt xLabel, yLabel (ví dụ \"t (s)\", \"x (cm)\"); các kind khác để xLabel, yLabel rỗng."

// A preference rather than a quota: diagrams must fit the source and must not
// reveal the answer or make a question depend on an unsupported drawing.
func figureInstruction(prefer bool) string {
	if !prefer {
		return figureRule
	}
	return figureRule + " Ưu tiên hình minh họa: khi nội dung nguồn phù hợp với đồ thị, hình học hoặc sơ đồ vật lí, chủ động tạo câu hỏi có figure hợp lệ để học sinh quan sát. Với câu về hàm số cụ thể, khảo sát, cực trị hoặc diện tích, nên kèm đồ thị của hàm số đã cho; với hình học, nên kèm hình đúng dữ kiện. Hình chỉ mô tả dữ kiện đề bài, không đánh dấu kết quả cần tìm. Không ép tạo hình cho câu lý thuyết, công thức thuần túy hoặc chủ đề không phù hợp; khi đó dùng kind=\"NONE\". Không bịa thêm dữ kiện ngoài nguồn để vẽ hình."
}

// notationRule keeps formulas readable without a LaTeX/Markdown renderer.
const notationRule = " Viết công thức và ký hiệu toán, lý, hóa bằng ký tự Unicode thông thường (x², √, ½, π, ≤, ≠, ∫, H₂O, →); tuyệt đối không dùng LaTeX, Markdown hoặc dấu $."

// batchPrompt asks for objective questions (2-4 options, one key) or essays.
func batchPrompt(n int, in GenerateInput, instruction string, contextJSON, avoid []byte) string {
	if in.QuestionType == "ESSAY" {
		guide := "explanation để chuỗi rỗng"
		if in.IncludeExplanation {
			guide = "explanation là gợi ý đáp án: các ý chính cần có và thang chia điểm ngắn gọn (dùng để giáo viên chấm bài, không phải đáp án học sinh được xem)"
		}
		return fmt.Sprintf("Tạo đúng %d câu hỏi tự luận (type ESSAY), độ khó %s (%s). Mỗi câu là một đề bài mở yêu cầu học sinh trình bày, giải thích hoặc phân tích bằng lời, KHÔNG phải câu trả lời một từ hay lựa chọn. options và correctOptionIds luôn là mảng rỗng; %s."+notationRule+figureInstruction(in.PreferFigures)+" Mục tiêu: %s. Chỉ dùng nguồn JSON sau và trích nguyên văn một đoạn liền mạch dài 12–120 ký tự từ text vào source.excerpt cùng chunkIndex. Không ghép các đoạn rời nhau, không diễn đạt lại trích dẫn. Không tạo câu trùng danh sách loại trừ.\nNguồn: %s\nLoại trừ: %s", n, in.Difficulty, instruction, guide, in.LearningObjective, contextJSON, avoid)
	}
	if in.QuestionType == "TRUE_FALSE_SET" || in.QuestionType == "SHORT_ANSWER" {
		return thptPrompt(n, in, instruction, contextJSON, avoid)
	}
	return fmt.Sprintf("Tạo đúng %d câu hỏi %s, độ khó %s (%s), giải thích=%t. Mỗi câu có 2–4 lựa chọn, đúng 1 correctOptionIds khớp id lựa chọn; TRUE_FALSE có đúng 2 lựa chọn."+notationRule+figureInstruction(in.PreferFigures)+" Mục tiêu: %s. Chỉ dùng nguồn JSON sau và trích nguyên văn một đoạn liền mạch dài 12–120 ký tự từ text vào source.excerpt cùng chunkIndex. Không ghép các đoạn rời nhau, không diễn đạt lại trích dẫn. Không tạo câu trùng danh sách loại trừ.\nNguồn: %s\nLoại trừ: %s", n, in.QuestionType, in.Difficulty, instruction, in.IncludeExplanation, in.LearningObjective, contextJSON, avoid)
}

// thptPrompt asks for the two question forms introduced by the 2025 THPT exam format.
func thptPrompt(n int, in GenerateInput, instruction string, contextJSON, avoid []byte) string {
	explain := "explanation để chuỗi rỗng"
	if in.IncludeExplanation {
		explain = "explanation là lời giải/giải thích ngắn gọn từng ý"
	}
	var form string
	if in.QuestionType == "TRUE_FALSE_SET" {
		form = "Mỗi câu là một câu hỏi Đúng/Sai theo chuẩn đề thi tốt nghiệp THPT: content là đoạn dẫn (bối cảnh, dữ kiện hoặc đề bài chung) kết thúc bằng yêu cầu \"Xét tính đúng sai của các mệnh đề sau\"; options gồm ĐÚNG 4 mệnh đề độc lập với id \"a\",\"b\",\"c\",\"d\" và label \"a\"…\"d\" (text là nội dung mệnh đề, không kèm chữ a), b)); correctOptionIds là id các mệnh đề ĐÚNG (có thể 0–4 mệnh đề, đa dạng giữa các câu, không phải câu nào cũng đúng hết). Mệnh đề sai phải sai rõ ràng, có căn cứ trong nguồn; mệnh đề đi từ dễ đến khó; " + explain + "."
	} else {
		form = "Mỗi câu là một câu hỏi trả lời ngắn theo chuẩn đề thi tốt nghiệp THPT: học sinh tự tính/xác định và điền một SỐ (không có lựa chọn, options là mảng rỗng). correctOptionIds chứa đáp án số (thường chỉ 1 phần tử, ví dụ [\"0,25\"]); chỉ thêm phần tử thứ hai nếu đó là một giá trị khác được chấp nhận — không liệt kê lại cùng giá trị bằng dấu chấm/dấu phẩy khác nhau; đáp án tối đa 4 ký tự kể cả dấu âm và dấu phẩy. Đề phải nêu rõ yêu cầu làm tròn hoặc đơn vị nếu cần để đáp án duy nhất; " + explain + " (nêu lời giải ngắn dẫn tới đáp án)."
	}
	return fmt.Sprintf("Tạo đúng %d câu hỏi (type %s), độ khó %s (%s). %s"+notationRule+figureInstruction(in.PreferFigures)+" Mục tiêu: %s. Chỉ dùng nguồn JSON sau và trích nguyên văn một đoạn liền mạch dài 12–120 ký tự từ text vào source.excerpt cùng chunkIndex. Không ghép các đoạn rời nhau, không diễn đạt lại trích dẫn. Không tạo câu trùng danh sách loại trừ.\nNguồn: %s\nLoại trừ: %s", n, in.QuestionType, in.Difficulty, instruction, form, in.LearningObjective, contextJSON, avoid)
}

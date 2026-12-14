package studycoach

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
	"io"
	"regexp"
	"sort"
	"strings"
)

type Reference struct {
	PageNumber int     `json:"pageNumber"`
	ChunkIndex int     `json:"chunkIndex"`
	Section    *string `json:"section"`
	Excerpt    string  `json:"excerpt"`
}
type Topic struct {
	StableKey            string      `json:"stableKey"`
	ParentTopicStableKey *string     `json:"parentTopicStableKey"`
	Title                string      `json:"title"`
	Description          string      `json:"description"`
	Order                int         `json:"order"`
	SourceReferences     []Reference `json:"sourceReferences"`
}
type Concept struct {
	StableKey        string      `json:"stableKey"`
	TopicStableKey   string      `json:"topicStableKey"`
	Title            string      `json:"title"`
	Explanation      string      `json:"explanation"`
	Importance       string      `json:"importance"`
	SourceReferences []Reference `json:"sourceReferences"`
}
type Relation struct {
	FromConceptStableKey string      `json:"fromConceptStableKey"`
	ToConceptStableKey   string      `json:"toConceptStableKey"`
	Type                 string      `json:"type"`
	SourceReferences     []Reference `json:"sourceReferences"`
}
type Card struct {
	ConceptStableKey string      `json:"conceptStableKey"`
	Front            string      `json:"front"`
	Back             string      `json:"back"`
	Difficulty       string      `json:"difficulty"`
	SourceReferences []Reference `json:"sourceReferences"`
}
type Question struct {
	Type                 string      `json:"type"`
	Stem                 string      `json:"stem"`
	Options              []string    `json:"options"`
	CorrectOptionIndexes []int       `json:"correctOptionIndexes"`
	Explanation          string      `json:"explanation"`
	Difficulty           string      `json:"difficulty"`
	ConceptStableKeys    []string    `json:"conceptStableKeys"`
	MisconceptionTag     *string     `json:"misconceptionTag"`
	SourceReferences     []Reference `json:"sourceReferences"`
}
type Bundle struct {
	KnowledgeMap struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
	} `json:"knowledgeMap"`
	Topics     []Topic    `json:"topics"`
	Concepts   []Concept  `json:"concepts"`
	Relations  []Relation `json:"relations"`
	Flashcards []Card     `json:"flashcards"`
	Questions  []Question `json:"questions"`
}

func stableID(bundle uuid.UUID, kind, key string) uuid.UUID {
	return uuid.NewSHA1(bundle, []byte(kind+":"+key))
}
func obj(properties map[string]any) map[string]any {
	required := []string{}
	for key := range properties {
		required = append(required, key)
	}
	sort.Strings(required)
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func str() any                         { return map[string]any{"type": "string"} }
func enumeration(values ...string) any { return map[string]any{"type": "string", "enum": values} }
func nullableString() any              { return map[string]any{"type": []string{"string", "null"}} }
func array(item any, min, max int) any {
	return map[string]any{"type": "array", "items": item, "minItems": min, "maxItems": max}
}

// Keep provider decoding simple; all size limits remain enforced after generation.
func bundleSchema() any           { return bundleSchemaWithBounds(false) }
func bundleValidationSchema() any { return bundleSchemaWithBounds(true) }
func bundleSchemaWithBounds(bounded bool) any {
	list := func(item any, min, max int) any {
		if bounded {
			return array(item, min, max)
		}
		return map[string]any{"type": "array", "items": item}
	}
	ref := obj(map[string]any{"pageNumber": map[string]string{"type": "integer"}, "chunkIndex": map[string]string{"type": "integer"}, "section": nullableString(), "excerpt": str()})
	refs := list(ref, 1, maxSourceReferences)
	return obj(map[string]any{
		"knowledgeMap": obj(map[string]any{"title": str(), "summary": str()}),
		"topics":       list(obj(map[string]any{"stableKey": str(), "parentTopicStableKey": nullableString(), "title": str(), "description": str(), "order": map[string]string{"type": "integer"}, "sourceReferences": refs}), 1, maxTopics),
		"concepts":     list(obj(map[string]any{"stableKey": str(), "topicStableKey": str(), "title": str(), "explanation": str(), "importance": enumeration("CORE", "SUPPORTING"), "sourceReferences": refs}), 1, maxConcepts),
		"relations":    list(obj(map[string]any{"fromConceptStableKey": str(), "toConceptStableKey": str(), "type": enumeration("PREREQUISITE", "PART_OF", "RELATED_TO", "CAUSES", "CONTRASTS"), "sourceReferences": list(ref, 0, 1)}), 0, maxRelations),
		"flashcards":   list(obj(map[string]any{"conceptStableKey": str(), "front": str(), "back": str(), "difficulty": enumeration("EASY", "MEDIUM", "HARD"), "sourceReferences": refs}), 1, maxFlashcards),
		"questions":    list(obj(map[string]any{"type": enumeration("SINGLE_CHOICE", "MULTIPLE_CHOICE", "TRUE_FALSE", "FILL_BLANK"), "stem": str(), "options": list(str(), 1, 6), "correctOptionIndexes": list(map[string]string{"type": "integer"}, 1, 6), "explanation": str(), "difficulty": enumeration("EASY", "MEDIUM", "HARD"), "conceptStableKeys": list(str(), 1, 8), "misconceptionTag": nullableString(), "sourceReferences": refs}), 1, maxQuestions),
	})
}

var stableKey = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func text(s string, min, max int) bool {
	n := len([]rune(strings.TrimSpace(s)))
	return n >= min && n <= max
}
func difficulty(s string) bool { return s == "EASY" || s == "MEDIUM" || s == "HARD" }
func validateBundle(raw []byte, chunks []ai.Chunk) (Bundle, error) {
	var b Bundle
	if ai.ValidateShape(raw, bundleValidationSchema()) != nil {
		return b, &bundleValidationError{Stage: "shape"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > 512<<10 || dec.Decode(&b) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return b, &bundleValidationError{Stage: "json"}
	}
	if e := anchorBundleReferences(&b, chunks); e != nil {
		return b, e
	}
	if !text(b.KnowledgeMap.Title, 2, 300) || !text(b.KnowledgeMap.Summary, 8, 4000) || len(b.Topics) < 1 || len(b.Topics) > maxTopics || len(b.Concepts) < 1 || len(b.Concepts) > maxConcepts || len(b.Relations) > maxRelations || len(b.Flashcards) < 1 || len(b.Flashcards) > maxFlashcards || len(b.Questions) < 1 || len(b.Questions) > maxQuestions {
		return b, &bundleValidationError{Stage: "limits"}
	}
	source := map[int]ai.Chunk{}
	for _, c := range chunks {
		source[c.Index] = c
	}
	refs := func(rs []Reference, required bool) bool {
		if required && len(rs) == 0 || len(rs) > maxSourceReferences {
			return false
		}
		for _, r := range rs {
			c, ok := source[r.ChunkIndex]
			if !ok || c.Page != r.PageNumber || !text(r.Excerpt, 8, 1200) || !strings.Contains(c.Text, ai.Normalize(r.Excerpt)) || r.Section != nil && !text(*r.Section, 1, 300) {
				return false
			}
		}
		return true
	}
	topics := map[string]Topic{}
	for _, v := range b.Topics {
		if !text(v.StableKey, 2, 120) || !stableKey.MatchString(v.StableKey) || topics[v.StableKey].StableKey != "" || !text(v.Title, 2, 200) || !text(v.Description, 1, 2000) || v.Order < 0 || !refs(v.SourceReferences, true) {
			return b, &bundleValidationError{Stage: "topic"}
		}
		topics[v.StableKey] = v
	}
	for _, v := range b.Topics {
		seen := map[string]bool{v.StableKey: true}
		parent := v.ParentTopicStableKey
		for parent != nil {
			p, ok := topics[*parent]
			if !ok || seen[*parent] {
				return b, &bundleValidationError{Stage: "topic_hierarchy"}
			}
			seen[*parent] = true
			parent = p.ParentTopicStableKey
		}
	}
	concepts := map[string]bool{}
	for _, v := range b.Concepts {
		if !text(v.StableKey, 2, 120) || !stableKey.MatchString(v.StableKey) || concepts[v.StableKey] || topics[v.TopicStableKey].StableKey == "" || !text(v.Title, 2, 200) || !text(v.Explanation, 8, 4000) || (v.Importance != "CORE" && v.Importance != "SUPPORTING") || !refs(v.SourceReferences, true) {
			return b, &bundleValidationError{Stage: "concept"}
		}
		concepts[v.StableKey] = true
	}
	seen := map[string]bool{}
	for _, v := range b.Relations {
		key := v.FromConceptStableKey + ":" + v.ToConceptStableKey + ":" + v.Type
		if !concepts[v.FromConceptStableKey] || !concepts[v.ToConceptStableKey] || v.FromConceptStableKey == v.ToConceptStableKey || !map[string]bool{"PREREQUISITE": true, "PART_OF": true, "RELATED_TO": true, "CAUSES": true, "CONTRASTS": true}[v.Type] || seen[key] || !refs(v.SourceReferences, false) {
			return b, &bundleValidationError{Stage: "relation"}
		}
		seen[key] = true
	}
	for _, v := range b.Flashcards {
		key := "card:" + strings.ToLower(ai.Normalize(v.Front))
		if !concepts[v.ConceptStableKey] || !text(v.Front, 4, 500) || !text(v.Back, 2, 2000) || !difficulty(v.Difficulty) || !refs(v.SourceReferences, true) || seen[key] {
			return b, &bundleValidationError{Stage: "flashcard"}
		}
		seen[key] = true
	}
	for _, v := range b.Questions {
		key := "question:" + strings.ToLower(ai.Normalize(v.Stem))
		if !text(v.Stem, 8, 2000) || !text(v.Explanation, 4, 4000) || !difficulty(v.Difficulty) || !refs(v.SourceReferences, true) || seen[key] || len(v.ConceptStableKeys) < 1 || len(v.ConceptStableKeys) > 8 || v.MisconceptionTag != nil && !text(*v.MisconceptionTag, 1, 200) {
			return b, &bundleValidationError{Stage: "question"}
		}
		seen[key] = true
		cs := map[string]bool{}
		for _, c := range v.ConceptStableKeys {
			if !concepts[c] || cs[c] {
				return b, &bundleValidationError{Stage: "question_concept"}
			}
			cs[c] = true
		}
		if !map[string]bool{"SINGLE_CHOICE": true, "MULTIPLE_CHOICE": true, "TRUE_FALSE": true, "FILL_BLANK": true}[v.Type] || len(v.Options) < 1 || len(v.Options) > 6 || len(v.CorrectOptionIndexes) < 1 || len(v.CorrectOptionIndexes) > 6 {
			return b, &bundleValidationError{Stage: "question_type"}
		}
		opts := map[string]bool{}
		correct := map[int]bool{}
		for _, o := range v.Options {
			k := strings.ToLower(ai.Normalize(o))
			if !text(o, 1, 500) || opts[k] {
				return b, &bundleValidationError{Stage: "option"}
			}
			opts[k] = true
		}
		for _, i := range v.CorrectOptionIndexes {
			if i < 0 || i >= len(v.Options) || correct[i] {
				return b, &bundleValidationError{Stage: "answer_index"}
			}
			correct[i] = true
		}
		switch v.Type {
		case "SINGLE_CHOICE":
			if len(v.Options) < 2 || len(correct) != 1 {
				return b, &bundleValidationError{Stage: "single_choice"}
			}
		case "MULTIPLE_CHOICE":
			if len(v.Options) < 2 {
				return b, &bundleValidationError{Stage: "multiple_choice"}
			}
		case "TRUE_FALSE":
			if len(v.Options) != 2 || len(correct) != 1 || strings.ToLower(ai.Normalize(v.Options[0])) != "đúng" || strings.ToLower(ai.Normalize(v.Options[1])) != "sai" {
				return b, &bundleValidationError{Stage: "true_false"}
			}
		case "FILL_BLANK":
			if strings.Count(v.Stem, "___") != 1 || len(v.Options) > 4 || len(correct) != len(v.Options) {
				return b, &bundleValidationError{Stage: "fill_blank"}
			}
		}
	}
	return b, nil
}

// Match quotes to actual extracted text before resolving their location, as the
// legacy flow does. Correct a misplaced page/index only when the quote exists;
// unsupported quotes never become evidence.
func anchorBundleReferences(b *Bundle, chunks []ai.Chunk) error {
	issues := []referenceIssue{}
	normalize := func(rows *[]Reference, required bool) bool {
		out := []Reference{}
		seen := map[string]bool{}
		for _, row := range *rows {
			quote := ai.Normalize(row.Excerpt)
			if !text(quote, 8, 1200) {
				continue
			}
			best, score := -1, -1
			for i, chunk := range chunks {
				if !strings.Contains(ai.Normalize(chunk.Text), quote) {
					continue
				}
				rank := 0
				if chunk.Page == row.PageNumber {
					rank++
				}
				if chunk.Index == row.ChunkIndex {
					rank += 2
				}
				if rank > score {
					best, score = i, rank
				}
			}
			if best < 0 {
				continue
			}
			chunk := chunks[best]
			key := fmt.Sprintf("%d:%s", chunk.Index, quote)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Reference{PageNumber: chunk.Page, ChunkIndex: chunk.Index, Excerpt: quote})
		}
		if required && len(out) == 0 {
			return false
		}
		*rows = out
		return true
	}
	for i := range b.Topics {
		if !normalize(&b.Topics[i].SourceReferences, true) {
			issues = append(issues, referenceIssue{Field: "topics", Index: i})
		}
	}
	for i := range b.Concepts {
		if !normalize(&b.Concepts[i].SourceReferences, true) {
			issues = append(issues, referenceIssue{Field: "concepts", Index: i})
		}
	}
	for i := range b.Flashcards {
		if !normalize(&b.Flashcards[i].SourceReferences, true) {
			issues = append(issues, referenceIssue{Field: "flashcards", Index: i})
		}
	}
	for i := range b.Questions {
		if !normalize(&b.Questions[i].SourceReferences, true) {
			issues = append(issues, referenceIssue{Field: "questions", Index: i})
		}
	}
	for i := range b.Relations {
		normalize(&b.Relations[i].SourceReferences, false)
	}
	if len(issues) > 0 {
		return &sourceReferenceError{Issues: issues}
	}
	return nil
}

package studycoach

import (
	"bytes"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/google/uuid"
	"io"
	"regexp"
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
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}
func str() any            { return map[string]any{"type": "string"} }
func nullableString() any { return map[string]any{"type": []string{"string", "null"}} }
func array(item any, min, max int) any {
	return map[string]any{"type": "array", "items": item, "minItems": min, "maxItems": max}
}
func bundleSchema() any {
	ref := obj(map[string]any{"pageNumber": map[string]string{"type": "integer"}, "chunkIndex": map[string]string{"type": "integer"}, "section": nullableString(), "excerpt": str()})
	refs := array(ref, 1, 3)
	return obj(map[string]any{
		"knowledgeMap": obj(map[string]any{"title": str(), "summary": str()}),
		"topics":       array(obj(map[string]any{"stableKey": str(), "parentTopicStableKey": nullableString(), "title": str(), "description": str(), "order": map[string]string{"type": "integer"}, "sourceReferences": refs}), 1, 12),
		"concepts":     array(obj(map[string]any{"stableKey": str(), "topicStableKey": str(), "title": str(), "explanation": str(), "importance": str(), "sourceReferences": refs}), 1, 30),
		"relations":    array(obj(map[string]any{"fromConceptStableKey": str(), "toConceptStableKey": str(), "type": str(), "sourceReferences": array(ref, 0, 1)}), 0, 50),
		"flashcards":   array(obj(map[string]any{"conceptStableKey": str(), "front": str(), "back": str(), "difficulty": str(), "sourceReferences": refs}), 1, 40),
		"questions":    array(obj(map[string]any{"type": str(), "stem": str(), "options": array(str(), 1, 6), "correctOptionIndexes": array(map[string]string{"type": "integer"}, 1, 6), "explanation": str(), "difficulty": str(), "conceptStableKeys": array(str(), 1, 8), "misconceptionTag": nullableString(), "sourceReferences": refs}), 1, 30),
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
	if ai.ValidateShape(raw, bundleSchema()) != nil {
		return b, ai.ErrOutput
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) > 512<<10 || dec.Decode(&b) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return b, ai.ErrOutput
	}
	if !text(b.KnowledgeMap.Title, 2, 300) || !text(b.KnowledgeMap.Summary, 8, 4000) || len(b.Topics) < 1 || len(b.Topics) > 12 || len(b.Concepts) < 1 || len(b.Concepts) > 30 || len(b.Relations) > 50 || len(b.Flashcards) < 1 || len(b.Flashcards) > 40 || len(b.Questions) < 1 || len(b.Questions) > 30 {
		return b, ai.ErrOutput
	}
	source := map[int]ai.Chunk{}
	for _, c := range chunks {
		source[c.Index] = c
	}
	refs := func(rs []Reference, required bool) bool {
		if required && len(rs) == 0 || len(rs) > 3 {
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
			return b, ai.ErrOutput
		}
		topics[v.StableKey] = v
	}
	for _, v := range b.Topics {
		seen := map[string]bool{v.StableKey: true}
		parent := v.ParentTopicStableKey
		for parent != nil {
			p, ok := topics[*parent]
			if !ok || seen[*parent] {
				return b, ai.ErrOutput
			}
			seen[*parent] = true
			parent = p.ParentTopicStableKey
		}
	}
	concepts := map[string]bool{}
	for _, v := range b.Concepts {
		if !text(v.StableKey, 2, 120) || !stableKey.MatchString(v.StableKey) || concepts[v.StableKey] || topics[v.TopicStableKey].StableKey == "" || !text(v.Title, 2, 200) || !text(v.Explanation, 8, 4000) || (v.Importance != "CORE" && v.Importance != "SUPPORTING") || !refs(v.SourceReferences, true) {
			return b, ai.ErrOutput
		}
		concepts[v.StableKey] = true
	}
	seen := map[string]bool{}
	for _, v := range b.Relations {
		key := v.FromConceptStableKey + ":" + v.ToConceptStableKey + ":" + v.Type
		if !concepts[v.FromConceptStableKey] || !concepts[v.ToConceptStableKey] || v.FromConceptStableKey == v.ToConceptStableKey || !map[string]bool{"PREREQUISITE": true, "PART_OF": true, "RELATED_TO": true, "CAUSES": true, "CONTRASTS": true}[v.Type] || seen[key] || !refs(v.SourceReferences, false) {
			return b, ai.ErrOutput
		}
		seen[key] = true
	}
	for _, v := range b.Flashcards {
		key := "card:" + strings.ToLower(ai.Normalize(v.Front))
		if !concepts[v.ConceptStableKey] || !text(v.Front, 4, 500) || !text(v.Back, 2, 2000) || !difficulty(v.Difficulty) || !refs(v.SourceReferences, true) || seen[key] {
			return b, ai.ErrOutput
		}
		seen[key] = true
	}
	for _, v := range b.Questions {
		key := "question:" + strings.ToLower(ai.Normalize(v.Stem))
		if !text(v.Stem, 8, 2000) || !text(v.Explanation, 4, 4000) || !difficulty(v.Difficulty) || !refs(v.SourceReferences, true) || seen[key] || len(v.ConceptStableKeys) < 1 || len(v.ConceptStableKeys) > 8 || v.MisconceptionTag != nil && !text(*v.MisconceptionTag, 1, 200) {
			return b, ai.ErrOutput
		}
		seen[key] = true
		cs := map[string]bool{}
		for _, c := range v.ConceptStableKeys {
			if !concepts[c] || cs[c] {
				return b, ai.ErrOutput
			}
			cs[c] = true
		}
		if !map[string]bool{"SINGLE_CHOICE": true, "MULTIPLE_CHOICE": true, "TRUE_FALSE": true, "FILL_BLANK": true}[v.Type] || len(v.Options) < 1 || len(v.Options) > 6 || len(v.CorrectOptionIndexes) < 1 || len(v.CorrectOptionIndexes) > 6 {
			return b, ai.ErrOutput
		}
		opts := map[string]bool{}
		correct := map[int]bool{}
		for _, o := range v.Options {
			k := strings.ToLower(ai.Normalize(o))
			if !text(o, 1, 500) || opts[k] {
				return b, ai.ErrOutput
			}
			opts[k] = true
		}
		for _, i := range v.CorrectOptionIndexes {
			if i < 0 || i >= len(v.Options) || correct[i] {
				return b, ai.ErrOutput
			}
			correct[i] = true
		}
		switch v.Type {
		case "SINGLE_CHOICE":
			if len(v.Options) < 2 || len(correct) != 1 {
				return b, ai.ErrOutput
			}
		case "MULTIPLE_CHOICE":
			if len(v.Options) < 2 {
				return b, ai.ErrOutput
			}
		case "TRUE_FALSE":
			if len(v.Options) != 2 || len(correct) != 1 || strings.ToLower(ai.Normalize(v.Options[0])) != "đúng" || strings.ToLower(ai.Normalize(v.Options[1])) != "sai" {
				return b, ai.ErrOutput
			}
		case "FILL_BLANK":
			if strings.Count(v.Stem, "___") != 1 || len(v.Options) > 4 || len(correct) != len(v.Options) {
				return b, ai.ErrOutput
			}
		}
	}
	return b, nil
}

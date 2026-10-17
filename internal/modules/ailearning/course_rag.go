package ailearning

import (
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

type RAGDocument struct {
	ID, OwnerID uuid.UUID
	Name, Hash  string
	Chunks      []ai.Chunk
}
type RAGChunk struct {
	MaterialID   uuid.UUID `json:"materialId"`
	DocumentName string    `json:"documentName"`
	Index        int       `json:"chunkIndex"`
	Page         int       `json:"page"`
	Text         string    `json:"text"`
	SourceHash   string    `json:"sourceHash"`
}

// CourseRAG uses the same versioned tenant pgvector table as teacher generation.
// Sources come only from an owning-module port, never directly from HTTP input.
// Guard must recheck class/course visibility, owner and sealed source hashes.
func (s *Service) CourseRAG(t tenancy.Tenant, p identity.Principal, permission, role string, docs []RAGDocument, query string, guard func(*gorm.DB, identity.Principal) error, build func([]RAGChunk) string) *Preparation {
	budget := int64(len(query))
	for _, d := range docs {
		for _, c := range d.Chunks {
			budget += int64(len(c.Text))
		}
	}
	return &Preparation{Budget: budget, Run: func(ctx context.Context) (string, int64, error) {
		if len(docs) == 0 || len(docs) > 3 || len(query) > 12000 {
			return "", 0, invalid("Nguồn RAG vượt giới hạn")
		}
		charge := int64(0)
		for _, d := range docs {
			if len(d.Chunks) == 0 || len(d.Chunks) > ai.MaxChunks {
				return "", 0, ai.ErrOutput
			}
			var count int64
			e := s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
				if e := guard(tx, p); e != nil {
					return e
				}
				return tx.Table("ai_document_chunks").Where("material_id=? AND owner_id=? AND source_hash=? AND model=? AND dimensions=768 AND index_version=?", d.ID, d.OwnerID, d.Hash, s.Provider.EmbeddingModel(), ai.IndexVersion).Count(&count).Error
			})
			if e != nil {
				return "", charge, e
			}
			if count != int64(len(d.Chunks)) {
				texts := []string{}
				for _, c := range d.Chunks {
					texts = append(texts, c.Text)
					charge += int64(len(c.Text))
				}
				vectors, e := s.Provider.Embed(ctx, texts, false)
				if e != nil {
					return "", charge, e
				}
				if len(vectors) != len(texts) {
					return "", charge, ai.ErrOutput
				}
				for _, v := range vectors {
					if !ai.ValidVector(v) {
						return "", charge, ai.ErrOutput
					}
				}
				e = s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
					if e := guard(tx, p); e != nil {
						return e
					}
					for i, c := range d.Chunks {
						if e := tx.Exec("INSERT INTO ai_document_chunks(id,material_id,owner_id,source_hash,model,dimensions,index_version,chunk_index,page,content,content_hash,embedding) VALUES(?,?,?,?,?,768,?,?,?,?,?,?::extensions.vector) ON CONFLICT DO NOTHING", uuid.New(), d.ID, d.OwnerID, d.Hash, s.Provider.EmbeddingModel(), ai.IndexVersion, c.Index, c.Page, c.Text, c.Hash, vector(vectors[i])).Error; e != nil {
							return e
						}
					}
					return nil
				})
				if e != nil {
					return "", charge, e
				}
			}
		}
		qv, e := s.Provider.Embed(ctx, []string{query}, true)
		charge += int64(len(query))
		if e != nil {
			return "", charge, e
		}
		if len(qv) != 1 || !ai.ValidVector(qv[0]) {
			return "", charge, ai.ErrOutput
		}
		selected := []RAGChunk{}
		e = s.within(ctx, t, p, permission, role, func(tx *gorm.DB, p identity.Principal) error {
			if e := guard(tx, p); e != nil {
				return e
			}
			for _, d := range docs {
				rows := []struct {
					ChunkIndex, Page int
					Content          string
				}{}
				if e := tx.Raw("SELECT chunk_index,page,content FROM ai_document_chunks WHERE material_id=? AND owner_id=? AND source_hash=? AND model=? AND dimensions=768 AND index_version=? ORDER BY embedding OPERATOR(extensions.<=>) ?::extensions.vector,chunk_index LIMIT 8", d.ID, d.OwnerID, d.Hash, s.Provider.EmbeddingModel(), ai.IndexVersion, vector(qv[0])).Scan(&rows).Error; e != nil {
					return e
				}
				for _, r := range rows {
					selected = append(selected, RAGChunk{d.ID, d.Name, r.ChunkIndex, r.Page, r.Content, d.Hash})
				}
			}
			return nil
		})
		if e != nil {
			return "", charge, e
		}
		return build(selected), charge, nil
	}}
}
func GroundedReference(chunks []RAGChunk, material uuid.UUID, index int, excerpt string) bool {
	excerpt = ai.Normalize(excerpt)
	if len([]rune(excerpt)) < 12 {
		return false
	}
	for _, c := range chunks {
		if c.MaterialID == material && c.Index == index && strings.Contains(ai.Normalize(c.Text), excerpt) {
			return true
		}
	}
	return false
}
func RAGJSON(chunks []RAGChunk) string { b, _ := json.Marshal(chunks); return string(b) }

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/EStude-IUH/estude-backend/internal/modules/academic"
	"github.com/EStude-IUH/estude-backend/internal/modules/content"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/EStude-IUH/estude-backend/internal/transport/httpapi"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/http"
	"testing"
)

type g11BrowserProvider struct{}

func (p *g11BrowserProvider) Model() string          { return "g11-browser" }
func (p *g11BrowserProvider) EmbeddingModel() string { return "fixture-embedding-g10" }
func (p *g11BrowserProvider) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	return (&g10Provider{}).Embed(ctx, texts, query)
}
func (p *g11BrowserProvider) Generate(ctx context.Context, prompt string, schema any) (json.RawMessage, ai.Usage, error) {
	b, _ := json.Marshal(schema)
	if bytes.Contains(b, []byte(`"areas"`)) || bytes.Contains(b, []byte(`"activity"`)) || bytes.Contains(b, []byte(`"suggestions"`)) {
		return (&g11Provider{}).Generate(ctx, prompt, schema)
	}
	return (&g10BrowserProvider{}).Generate(ctx, prompt, schema)
}
func g11BrowserSource(t *testing.T, ctx context.Context, tenant tenancy.Tenant, app *httpapi.Server) {
	login, e := app.Identity.Login(ctx, tenant, "teacher", "browser.teacher", password, "g11-source", "127.0.0.1")
	must(t, e)
	p, e := app.Identity.Authenticate(ctx, tenant, login.AccessToken)
	must(t, e)
	var cl academic.Class
	var sub academic.Subject
	must(t, app.Tenants.Within(ctx, tenant, func(tx *gorm.DB) error {
		if e := tx.Where("code='BROWSER-10A1'").Take(&cl).Error; e != nil {
			return e
		}
		return tx.Where("code='BROWSER-MATH'").Take(&sub).Error
	}))
	pdf := g10PDF()
	upload, e := app.Content.Upload(ctx, tenant, p, "library", uuid.Nil, content.UploadInput{FileName: "synthetic-g11.pdf", ContentType: "application/pdf", FileSize: int64(len(pdf))})
	must(t, e)
	req, e := http.NewRequest("PUT", upload.UploadURL, bytes.NewReader(pdf))
	must(t, e)
	req.Header.Set("Content-Type", "application/pdf")
	resp, e := http.DefaultClient.Do(req)
	must(t, e)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	m, e := app.Content.Confirm(ctx, tenant, p, upload.Material.ID)
	must(t, e)
	top, e := app.Content.Mutate(ctx, tenant, p, "topic", "create", cl.ID, content.Input{SubjectID: sub.ID, Name: g03ptr("G11 Calculus source")})
	must(t, e)
	topic := top.(*content.Topic)
	v, e := app.Content.Mutate(ctx, tenant, p, "lesson", "create", topic.ID, content.Input{Title: g03ptr("G11 Source lesson")})
	must(t, e)
	lesson := v.(*content.Lesson)
	v, e = app.Content.Mutate(ctx, tenant, p, "resource", "create", lesson.ID, content.Input{Title: g03ptr("G11 Source PDF"), Type: "PDF", MaterialID: &m.ID})
	must(t, e)
	resource := v.(*content.Resource)
	_ = resource
}

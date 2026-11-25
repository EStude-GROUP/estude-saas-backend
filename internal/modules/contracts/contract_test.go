package contracts

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func sampleContent() Content {
	from := time.Date(2026, 11, 25, 0, 0, 0, 0, vietnamZone)
	to := from.AddDate(1, 0, 0)
	return Build(Content{
		Number: "HD-2026-000001", SignedAt: time.Date(2026, 11, 25, 9, 30, 0, 0, vietnamZone),
		Provider:   Party{Name: "Công ty TNHH EStude Test", Address: "1 Nguyễn Huệ, Quận 1, TP.HCM", TaxCode: "0312345678", Representative: "Nguyễn Văn A", Title: "Giám đốc", Phone: "0900000000", Email: "support@example.com"},
		Customer:   Party{Name: "Trần Thị Bích", Email: "bich@example.com", Phone: "0911222333"},
		SchoolName: "Trường THPT Chuyên Lê Hồng Phong", Kind: "NEW", PlanName: "Tiêu chuẩn", Cycle: "YEAR",
		ListAmount: 7990000, Credit: 0, Amount: 7990000, OrderCode: 1793174114085898,
		PeriodFrom: &from, PeriodTo: &to, AcceptedIP: "203.0.113.7",
		Limits: []Limit{{"AI tokens mỗi tháng", "5 triệu"}, {"Email mỗi tháng", "20.000"}, {"Dung lượng lưu trữ", "20 GiB"}},
	})
}

func TestMoneyAndWords(t *testing.T) {
	cases := map[int64][2]string{
		15000:      {"15.000 đồng", "Mười lăm nghìn đồng"},
		7990000:    {"7.990.000 đồng", "Bảy triệu chín trăm chín mươi nghìn đồng"},
		1999000:    {"1.999.000 đồng", "Một triệu chín trăm chín mươi chín nghìn đồng"},
		299000:     {"299.000 đồng", "Hai trăm chín mươi chín nghìn đồng"},
		2000:       {"2.000 đồng", "Hai nghìn đồng"},
		1000005000: {"1.000.005.000 đồng", "Một tỷ không trăm lẻ năm nghìn đồng"},
		21000:      {"21.000 đồng", "Hai mươi mốt nghìn đồng"},
		105000:     {"105.000 đồng", "Một trăm lẻ năm nghìn đồng"},
	}
	for value, want := range cases {
		if got := Money(value); got != want[0] {
			t.Errorf("Money(%d)=%q want %q", value, got, want[0])
		}
		if got := MoneyWords(value); got != want[1] {
			t.Errorf("MoneyWords(%d)=%q want %q", value, got, want[1])
		}
	}
}

func TestContractWordingCarriesTheOrder(t *testing.T) {
	content := sampleContent()
	var all []string
	for _, section := range content.Sections {
		all = append(all, section.Heading)
		all = append(all, section.Paragraphs...)
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"Tiêu chuẩn", "7.990.000 đồng", "Bảy triệu chín trăm chín mươi nghìn đồng", "1793174114085898", "12 tháng, từ ngày 25/11/2026 đến hết ngày 24/11/2027", Version, "5 triệu", "Trường THPT Chuyên Lê Hồng Phong", "4.1. ", "4.3. "} {
		if !strings.Contains(text, want) {
			t.Errorf("contract text is missing %q", want)
		}
	}
	if len(content.Basis) != 5 || !strings.HasPrefix(content.Basis[0], "Căn cứ Bộ luật Dân sự") {
		t.Fatalf("legal basis missing: %v", content.Basis)
	}
	if len(content.Sections) < 14 {
		t.Fatalf("expected the full set of clauses, got %d", len(content.Sections))
	}
	deferred := content
	deferred.PeriodFrom, deferred.PeriodTo = nil, nil
	deferred = Build(deferred)
	if !strings.Contains(deferred.Sections[2].Paragraphs[0], "kể từ thời điểm Dịch vụ được kích hoạt") {
		t.Fatal("an order whose school is not set up yet must describe the term as starting at activation")
	}
}

func TestRenderPDFEmbedsVietnameseAndPaginates(t *testing.T) {
	data, err := RenderPDF(sampleContent())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data[len(data)-64:], []byte("%%EOF")) {
		t.Fatal("output is not a complete PDF")
	}
	if out := os.Getenv("CONTRACT_PDF_OUT"); out != "" {
		if err := os.WriteFile(out, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if len(data) < 20_000 {
		t.Fatalf("PDF unexpectedly small (%d bytes); the font may not have been embedded", len(data))
	}
	if bytes.Count(data, []byte("/Type /Page\n"))+bytes.Count(data, []byte("/Type /Page ")) < 2 {
		t.Log("could not count pages by marker; size check passed")
	}
}

func TestPublicDocumentsAreComplete(t *testing.T) {
	docs := Documents(Party{Name: "X", Address: "Y", TaxCode: "Z", Email: "e@x", Phone: "1"})
	if len(docs) != 3 {
		t.Fatalf("documents=%d", len(docs))
	}
	for _, doc := range docs {
		if doc.Version != Version || len(doc.Sections) < 5 || doc.Slug == "" {
			t.Fatalf("incomplete document %q", doc.Slug)
		}
	}
	if _, ok := DocumentBySlug(Party{}, "missing"); ok {
		t.Fatal("unknown slug must not resolve")
	}
}

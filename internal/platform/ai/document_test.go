package ai

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func layoutFixture(pages ...string) string {
	return `<?xml version="1.0"?><!DOCTYPE html SYSTEM "https://example.invalid/external.dtd"><html xmlns="http://www.w3.org/1999/xhtml"><body><doc>` + strings.Join(pages, "") + `</doc></body></html>`
}

func TestLayoutPagesKeepWrappedTableCellsTogether(t *testing.T) {
	page := `<page><flow><block><line><word>1904</word></line></block></flow>
<flow><block><line><word>Phan</word><word>Boi</word><word>Chau</word><word>founded</word></line><line><word>Hoi</word><word>Duy</word><word>Tan</word></line></block></flow>
<flow><block><line><word>A</word><word>national</word></line><line><word>movement</word></line></block></flow>
<flow><block><line><word>1920</word></line></block><block><line><word>Joined</word><word>the</word></line><line><word>party</word></line></block><block><line><word>A</word><word>new</word><word>direction</word></line></block></flow></page>`
	pages, err := layoutPages(context.Background(), strings.NewReader(layoutFixture(page, `<page/>`, `<page><flow><block><line><word>Third</word><word>page</word><word>with</word><word>separate</word><word>evidence.</word></line></block></flow></page>`)), 3)
	if err != nil {
		t.Fatal(err)
	}
	want := "1904 Phan Boi Chau founded Hoi Duy Tan A national movement 1920 Joined the party A new direction"
	if Normalize(pages[0]) != want || pages[1] != "" {
		t.Fatalf("table cells were interleaved or blank page lost: %q", pages)
	}
	chunks, err := ChunkPages(pages)
	if err != nil || len(chunks) != 2 || chunks[1].Page != 3 || !strings.Contains(chunks[0].Text, "Joined the party") {
		t.Fatalf("page identities or cell evidence lost: %+v %v", chunks, err)
	}
}

func TestLayoutPagesBoundsAndMalformedOutput(t *testing.T) {
	for _, tc := range []struct{ name, xml, code string }{
		{"malformed", `<html><page>`, "PDF_UNREADABLE"},
		{"missing_page", layoutFixture(), "PDF_UNREADABLE"},
		{"block_outside_page", layoutFixture(`<block/>`), "PDF_UNREADABLE"},
		{"too_many_pages", layoutFixture(strings.Repeat(`<page/>`, MaxPages+1)), "PDF_PAGE_LIMIT"},
		{"too_much_text", layoutFixture(`<page><block><line><word>` + strings.Repeat("a", MaxTextBytes+1) + `</word></line></block></page>`), "PDF_TEXT_LIMIT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := layoutPages(context.Background(), strings.NewReader(tc.xml), 1)
			var pdfError *Error
			if !errors.As(err, &pdfError) || pdfError.Code != tc.code {
				t.Fatalf("got %v, want %s", err, tc.code)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := layoutPages(ctx, strings.NewReader(layoutFixture(`<page/>`)), 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestNormalizeRemovesPDFBreakHintsButPreservesJoiners(t *testing.T) {
	if got := Normalize("\ufeffNguyễn\u200b Ái Quo\u00adc\n  tế"); got != "Nguyễn Ái Quoc tế" {
		t.Fatal(got)
	}
	if got := Normalize("a\u200db\u200cc"); got != "a\u200db\u200cc" {
		t.Fatal("meaningful joining characters removed")
	}
}

// Exercise Poppler's real layout output rather than only a hand-written XML
// fixture. The independent columns deliberately wrap at the same visual rows.
func TestExtractPDFPreservesTableCellsAndProse(t *testing.T) {
	for _, binary := range []string{"prlimit", "pdfinfo", "pdftotext"} {
		if _, err := exec.LookPath(binary); err != nil {
			t.Skip("PDF runtime unavailable: " + binary)
		}
	}
	text := func(x, y int, value string) string {
		return fmt.Sprintf("BT /F1 12 Tf %d %d Td (%s) Tj ET\n", x, y, value)
	}
	stream := text(60, 740, "Historical source evidence.") +
		text(60, 690, "Time") + text(160, 690, "Event") + text(350, 690, "Meaning") +
		text(60, 650, "1904") + text(160, 650, "Phan Boi Chau founded") + text(160, 636, "Hoi Duy Tan") +
		text(350, 650, "A national movement") + text(350, 636, "with lasting significance") +
		text(60, 590, "1920") + text(160, 590, "Joined the party") + text(160, 576, "and changed direction") +
		text(350, 590, "A new political path") + text(350, 576, "for the movement")
	chunks, err := ExtractPDF(context.Background(), textFixturePDF(stream, text(60, 740, "Second page has independent source evidence.")))
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[1].Page != 2 {
		t.Fatalf("wrong page mapping: %+v", chunks)
	}
	for _, excerpt := range []string{"Historical source evidence.", "Phan Boi Chau founded Hoi Duy Tan", "A national movement with lasting significance", "Joined the party and changed direction", "A new political path for the movement"} {
		if !strings.Contains(chunks[0].Text, excerpt) {
			t.Fatalf("cell/prose excerpt %q lost in %q", excerpt, chunks[0].Text)
		}
	}
}

func textFixturePDF(streams ...string) []byte {
	kids := []string{}
	for i := range streams {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(streams)), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"}
	for i, stream := range streams {
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i), fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}
	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, object := range objects {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return []byte(pdf.String())
}

package ai

import (
	"context"
	"strings"
	"testing"
)

// Coordinates below are taken from pdftotext -bbox-layout on a real Word/LibreOffice
// export: normal words are 14.39 pt tall, scripts 11.5 pt and offset from the baseline.
func word(text string, xMin, xMax, yMin, yMax float64) layoutWord {
	return layoutWord{Text: text, XMin: xMin, XMax: xMax, YMin: yMin, YMax: yMax}
}

func TestLineTextRestoresSubscriptsSuperscriptsAndTouchingGlyphs(t *testing.T) {
	cases := map[string][]layoutWord{
		"nồng độ mol C_M = n/V;": {
			word("nồng", 414.3, 440.3, 153.7, 168.1), word("độ", 443.55, 456.55, 153.7, 168.1), word("mol", 459.8, 480.0, 153.7, 168.1),
			word("C", 483.25, 491.91, 153.7, 168.1), word("M", 492.2, 501.45, 157.18, 168.7),
			word("=", 504.7, 512.0, 153.7, 168.1), word("n/V;", 515.27, 538.36, 153.7, 168.1),
		},
		"aⁿ · aᵐ = aⁿ⁺ᵐ": {
			word("a", 100, 106.5, 100, 114.4), word("n", 106.6, 112, 96, 107.5), word("·", 115, 118, 100, 114.4),
			word("a", 121, 127.5, 100, 114.4), word("m", 127.6, 136, 96, 107.5), word("=", 139, 146, 100, 114.4),
			word("a", 149, 155.5, 100, 114.4), word("n+m", 155.6, 175, 96, 107.5),
		},
		"x₁ + x₂": {
			word("x", 56.8, 63.3, 200, 214.4), word("1", 63.4, 68, 203.5, 215), word("+", 72, 79, 200, 214.4),
			word("x", 82, 88.5, 200, 214.4), word("2", 88.6, 93, 203.5, 215),
		},
		"lim_(x→0) sin x": {
			word("lim", 214.9, 232.2, 198.4, 212.8), word("x→0", 232.4, 253.2, 201.8, 213.3), word("sin", 256.45, 271.6, 198.4, 212.8), word("x", 274.86, 281.36, 198.4, 212.8),
		},
		// A glyph from a fallback font is a separate word that touches the previous one.
		"SO₄²⁻ và Fe³⁺.": {
			word("SO₄²", 56.8, 81.82, 169.3, 183.7), word("⁻", 81.85, 86.96, 166.95, 184.66), word("và", 90.18, 102.44, 169.3, 183.7),
			word("Fe³", 105.69, 122.57, 169.3, 183.7), word("⁺", 122.62, 127.73, 166.95, 184.66), word(".", 127.68, 130.93, 169.3, 183.7),
		},
	}
	for want, words := range cases {
		if got := lineText(words); got != want {
			t.Errorf("lineText = %q, want %q", got, want)
		}
	}
}

func TestLineTextLeavesOrdinaryTextAlone(t *testing.T) {
	words := []layoutWord{word("Phương", 10, 50, 100, 114), word("trình", 53.2, 80, 100, 114), word("bậc", 83.3, 100, 100, 114), word("hai", 103.3, 120, 100, 114)}
	if got := lineText(words); got != "Phương trình bậc hai" {
		t.Fatal(got)
	}
	// Words without coordinates (height 0) still join with single spaces.
	if got := lineText([]layoutWord{{Text: "a"}, {Text: "b"}}); got != "a b" {
		t.Fatal(got)
	}
	if lineText(nil) != "" {
		t.Fatal("empty line")
	}
	// A small word that is not raised or lowered (a footnote line, small caps) is not a script.
	small := []layoutWord{word("Chú", 10, 30, 100, 114), word("thích", 33, 60, 102.5, 112.5)}
	if got := lineText(small); got != "Chú thích" {
		t.Fatal("small centred word treated as a script:", got)
	}
}

func TestLayoutPagesCarriesScriptsIntoChunks(t *testing.T) {
	xml := `<doc><page width="595" height="842"><flow><block><line>
<word xMin="10" yMin="100" xMax="16.5" yMax="114.4">a</word><word xMin="16.6" yMin="96" xMax="22" yMax="107.5">2</word>
<word xMin="26" yMin="100" xMax="40" yMax="114.4">cộng</word><word xMin="43" yMin="100" xMax="60" yMax="114.4">b</word><word xMin="60.1" yMin="96" xMax="66" yMax="107.5">2</word>
</line></block></flow></page></doc>`
	pages, err := layoutPages(context.Background(), strings.NewReader(xml), 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(pages[0]); got != "a² cộng b²" {
		t.Fatalf("page text %q", got)
	}
}

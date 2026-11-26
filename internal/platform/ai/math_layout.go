package ai

import (
	"sort"
	"strings"
)

// layoutWord is one word of pdftotext's -bbox-layout output with its coordinates.
type layoutWord struct {
	XMin float64 `xml:"xMin,attr"`
	XMax float64 `xml:"xMax,attr"`
	YMin float64 `xml:"yMin,attr"`
	YMax float64 `xml:"yMax,attr"`
	Text string  `xml:",chardata"`
}

func (w layoutWord) height() float64 { return w.YMax - w.YMin }
func (w layoutWord) centre() float64 { return (w.YMin + w.YMax) / 2 }

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	return sorted[len(sorted)/2]
}

var superscripts = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴', '5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'a': 'ᵃ', 'b': 'ᵇ', 'c': 'ᶜ', 'd': 'ᵈ', 'e': 'ᵉ', 'f': 'ᶠ', 'g': 'ᵍ', 'h': 'ʰ', 'i': 'ⁱ', 'j': 'ʲ', 'k': 'ᵏ', 'l': 'ˡ', 'm': 'ᵐ',
	'n': 'ⁿ', 'o': 'ᵒ', 'p': 'ᵖ', 'r': 'ʳ', 's': 'ˢ', 't': 'ᵗ', 'u': 'ᵘ', 'v': 'ᵛ', 'w': 'ʷ', 'x': 'ˣ', 'y': 'ʸ', 'z': 'ᶻ',
}

var subscripts = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄', '5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '−': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ', 'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ', 'n': 'ₙ', 'o': 'ₒ', 'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ',
	't': 'ₜ', 'u': 'ᵤ', 'v': 'ᵥ', 'x': 'ₓ',
}

// scripted renders a raised or lowered run. Runs made only of characters that have a
// Unicode super/subscript form become those characters (aⁿ⁺ᵐ, x₁); anything else
// falls back to ^… or _… (C_M, lim_(x→0)) so the meaning is never lost.
func scripted(text string, table map[rune]rune, marker string) string {
	var out strings.Builder
	for _, r := range text {
		mapped, ok := table[r]
		if !ok {
			if len([]rune(text)) > 1 {
				return marker + "(" + text + ")"
			}
			return marker + text
		}
		out.WriteRune(mapped)
	}
	return out.String()
}

// lineText joins the words of one line. PDF producers draw a superscript or subscript as
// a smaller word placed higher or lower and touching the previous word; extraction then
// loses that, turning "aⁿ·aᵐ" into "a n · a m". Using the word coordinates, such words are
// glued back and written with Unicode super/subscripts. Words that merely touch (a font
// change inside one word) are joined without a space.
func lineText(words []layoutWord) string {
	if len(words) == 0 {
		return ""
	}
	heights := make([]float64, 0, len(words))
	for _, w := range words {
		heights = append(heights, w.height())
	}
	normal := median(heights)
	if normal <= 0 {
		var plain strings.Builder
		for i, w := range words {
			if i > 0 {
				plain.WriteByte(' ')
			}
			plain.WriteString(w.Text)
		}
		return plain.String()
	}
	centres := []float64{}
	for _, w := range words {
		if w.height() >= 0.92*normal {
			centres = append(centres, w.centre())
		}
	}
	baseline := median(centres)

	var out strings.Builder
	for i, w := range words {
		text := strings.TrimSpace(w.Text)
		if text == "" {
			continue
		}
		small := w.height() < 0.88*normal && w.height() > 0.4*normal
		shift := w.centre() - baseline
		raised, lowered := small && shift < -0.08*normal, small && shift > 0.06*normal
		gap := 0.0
		if i > 0 {
			gap = w.XMin - words[i-1].XMax
		}
		attached := i > 0 && out.Len() > 0 && gap < 0.05*normal
		switch {
		case raised && i > 0 && gap < 0.2*normal:
			out.WriteString(scripted(text, superscripts, "^"))
		case lowered && i > 0 && gap < 0.2*normal:
			out.WriteString(scripted(text, subscripts, "_"))
		case attached:
			out.WriteString(text)
		default:
			if out.Len() > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(text)
		}
	}
	return out.String()
}

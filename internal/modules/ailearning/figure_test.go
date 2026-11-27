package ailearning

import (
	"encoding/json"
	"testing"

	"github.com/EStude-IUH/estude-backend/internal/modules/questionbank"
	"github.com/EStude-IUH/estude-backend/internal/platform/ai"
)

func TestExprParserAcceptsOnlyTheClosedGrammar(t *testing.T) {
	cases := map[string]float64{"x^2-4*x+3": 3, "2x+1": 1, "-x^2": 0, "sqrt(4)+abs(-1)": 3, "sin(0)+cos(0)": 1, "2^-1": 0.5, "(x+1)/2": 0.5}
	for src, want := range cases {
		f, err := parseExpr(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := f(0); got != want {
			t.Errorf("%s at 0 = %v, want %v", src, got, want)
		}
	}
	for _, bad := range []string{"", "x+", "foo(x)", "x;1", "import(x)", "x**2", "((((((((((((((((((((((((((x))))))))))))))))))))))))))", "window"} {
		if _, err := parseExpr(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestCleanFigureDropsWrongDrawings(t *testing.T) {
	good := &Figure{Kind: "GEOMETRY", Points: []FigurePoint{{"A", 0, 0, 0}, {"B", 4, 0, 0}, {"C", 0, 3, 0}}, Segments: []FigureSegment{{"A", "B", false}, {"B", "C", false}, {"A", "C", false}}, RightAngles: []FigureAngle{{"A", "B", "C"}}}
	if cleanFigure(good) == nil {
		t.Fatal("valid right triangle rejected")
	}
	bad := &Figure{Kind: "GEOMETRY", Points: []FigurePoint{{"A", 0, 0, 0}, {"B", 4, 0, 0}, {"C", 1, 3, 0}}, Segments: []FigureSegment{{"A", "B", false}}, RightAngles: []FigureAngle{{"A", "B", "C"}}}
	if cleanFigure(bad) != nil {
		t.Fatal("a right-angle mark on a non-right angle must be dropped")
	}
	if cleanFigure(&Figure{Kind: "GEOMETRY", Points: []FigurePoint{{"A", 0, 0, 0}, {"B", 1, 1, 0}}, Segments: []FigureSegment{{"A", "Z", false}}}) != nil {
		t.Fatal("segment to unknown point accepted")
	}
	graph := &Figure{Kind: "GRAPH", Functions: []FigureFunction{{Expr: "x^2-4*x+3"}}, XMin: -1, XMax: 5, YMin: -2, YMax: 8}
	if cleanFigure(graph) == nil {
		t.Fatal("valid graph rejected")
	}
	if cleanFigure(&Figure{Kind: "GRAPH", Functions: []FigureFunction{{Expr: "evil(x)"}}, XMin: -1, XMax: 1, YMin: -1, YMax: 1}) != nil {
		t.Fatal("unknown function accepted")
	}
	if cleanFigure(&Figure{Kind: "NONE"}) != nil || cleanFigure(nil) != nil {
		t.Fatal("NONE must produce no figure")
	}
}

func TestSolidFigureChecksThreeDimensionalRightAngles(t *testing.T) {
	// Pyramid S.ABCD, base square of side 2, SA perpendicular to the base.
	pts := []FigurePoint{{"A", 0, 0, 0}, {"B", 2, 0, 0}, {"C", 2, 2, 0}, {"D", 0, 2, 0}, {"S", 0, 0, 3}}
	segs := []FigureSegment{{"S", "A", false}, {"S", "B", false}, {"S", "C", false}, {"S", "D", false}, {"A", "B", false}, {"B", "C", false}, {"C", "D", false}, {"A", "D", true}}
	ok := &Figure{Kind: "SOLID", Points: pts, Segments: segs, RightAngles: []FigureAngle{{"A", "S", "B"}, {"A", "S", "D"}, {"A", "B", "D"}}}
	if cleanFigure(ok) == nil {
		t.Fatal("valid pyramid rejected")
	}
	bad := &Figure{Kind: "SOLID", Points: pts, Segments: segs, RightAngles: []FigureAngle{{"S", "B", "C"}}}
	if cleanFigure(bad) != nil {
		t.Fatal("angle BSC is not right; the mark must be dropped")
	}
	flat := &Figure{Kind: "GEOMETRY", Points: []FigurePoint{{"A", 0, 0, 5}, {"B", 1, 1, 7}}, Segments: []FigureSegment{{"A", "B", false}}}
	if out := cleanFigure(flat); out == nil || out.Points[0].Z != 0 {
		t.Fatal("plane figures must ignore z")
	}
}

func TestShortAnswerSpellingsOfTheSameNumberAreMerged(t *testing.T) {
	chunks := []ai.Chunk{{Index: 0, Page: 1, Text: "Thể tích khối chóp bằng một phần ba diện tích đáy nhân chiều cao."}}
	c := candidate{Content: "Tính thể tích khối chóp có đáy 3 và cao 1 (đơn vị thể tích).", Type: "SHORT_ANSWER", Difficulty: "EASY", Options: []questionbank.Option{}, CorrectOptionIDs: []string{"0,5", "0.5", " 0,50 "}, Explanation: "V = 1/3·3·1... "}
	c.Source.ChunkIndex = 0
	c.Source.Excerpt = "Thể tích khối chóp bằng một phần ba"
	raw, _ := json.Marshal(map[string]any{"questions": []candidate{c}})
	got, err := decodeCandidates(raw, 1, GenerateInput{QuestionType: "SHORT_ANSWER", Difficulty: "EASY", IncludeExplanation: true}, chunks)
	if err != nil {
		t.Fatalf("equivalent spellings must not fail the batch: %v", err)
	}
	if len(got[0].CorrectOptionIDs) != 1 || got[0].CorrectOptionIDs[0] != "0,5" {
		t.Fatalf("answers %v, want [0,5]", got[0].CorrectOptionIDs)
	}
}

func TestDiagramShapesAreValidatedAndOtherKindsDropThem(t *testing.T) {
	ok := &Figure{Kind: "DIAGRAM", Shapes: []FigureShape{
		{Type: "GROUND", X: 0, Y: 0, X2: 10, Y2: 0},
		{Type: "SPRING", X: 1, Y: 1, X2: 5, Y2: 1, Label: "k"},
		{Type: "BLOCK", X: 6, Y: 1, W: 2, H: 1.5, Label: "m"},
		{Type: "ARROW", X: 6, Y: 3, X2: 8, Y2: 3, Label: "F"},
	}}
	if cleanFigure(ok) == nil {
		t.Fatal("valid spring-block diagram rejected")
	}
	for name, shape := range map[string]FigureShape{
		"unknown type":      {Type: "ROCKET", X: 0, Y: 0, X2: 1, Y2: 1},
		"zero-length arrow": {Type: "ARROW", X: 1, Y: 1, X2: 1, Y2: 1},
		"flat block":        {Type: "BLOCK", X: 0, Y: 0, W: 0, H: 1},
		"empty text":        {Type: "TEXT", X: 0, Y: 0},
	} {
		if cleanFigure(&Figure{Kind: "DIAGRAM", Shapes: []FigureShape{shape}}) != nil {
			t.Errorf("%s accepted", name)
		}
	}
	g := &Figure{Kind: "GRAPH", Functions: []FigureFunction{{Expr: "5*cos(2*pi*x)"}}, XMin: 0, XMax: 2, YMin: -6, YMax: 6, XLabel: "t (s)", YLabel: "x (cm)", Shapes: []FigureShape{{Type: "LINE", X2: 1}}}
	out := cleanFigure(g)
	if out == nil || len(out.Shapes) != 0 || out.XLabel != "t (s)" {
		t.Fatalf("graph kept stray shapes or lost its labels: %+v", out)
	}
}

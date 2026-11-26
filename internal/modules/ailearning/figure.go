package ailearning

import (
	"math"
	"strings"
)

// Figure is a declarative drawing (function graph or plane geometry) that the
// client renders itself. The model only supplies data, so the picture is exact
// and no executable content ever comes from the provider.
type Figure struct {
	Kind        string           `json:"kind"` // NONE, GRAPH, GEOMETRY (plane), SOLID (3-D), DIAGRAM (physics scene)
	Functions   []FigureFunction `json:"functions"`
	XMin        float64          `json:"xMin"`
	XMax        float64          `json:"xMax"`
	YMin        float64          `json:"yMin"`
	YMax        float64          `json:"yMax"`
	Points      []FigurePoint    `json:"points"`
	Segments    []FigureSegment  `json:"segments"`
	Circles     []FigureCircle   `json:"circles"`
	RightAngles []FigureAngle    `json:"rightAngles"`
	Caption     string           `json:"caption"`
	XLabel      string           `json:"xLabel"`
	YLabel      string           `json:"yLabel"`
	Shapes      []FigureShape    `json:"shapes"`
}

// FigureShape is one drawing primitive of a DIAGRAM (spring, block, arrow, ...), in free units.
type FigureShape struct {
	Type   string  `json:"type"` // LINE, ARROW, SPRING, BLOCK, GROUND, CIRCLE, TEXT
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	X2     float64 `json:"x2"`
	Y2     float64 `json:"y2"`
	W      float64 `json:"w"`
	H      float64 `json:"h"`
	R      float64 `json:"r"`
	Label  string  `json:"label"`
	Dashed bool    `json:"dashed"`
}
type FigureFunction struct {
	Expr  string `json:"expr"`
	Label string `json:"label"`
}
type FigurePoint struct {
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Z    float64 `json:"z"` // only meaningful for SOLID (z points up); 0 otherwise
}
type FigureSegment struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Hidden bool   `json:"hidden"` // SOLID: edge behind a face, drawn dashed
}
type FigureCircle struct {
	Center string  `json:"center"`
	Radius float64 `json:"radius"`
}
type FigureAngle struct {
	At   string `json:"at"`
	From string `json:"from"`
	To   string `json:"to"`
}

func figureSchema() map[string]any {
	list := func(item any) any { return map[string]any{"type": "array", "items": item} }
	num := map[string]any{"type": "number"}
	return objectSchema(map[string]any{
		"kind":      stringSchema(),
		"functions": list(objectSchema(map[string]any{"expr": stringSchema(), "label": stringSchema()})),
		"xMin":      num, "xMax": num, "yMin": num, "yMax": num,
		"points":      list(objectSchema(map[string]any{"name": stringSchema(), "x": num, "y": num, "z": num})),
		"segments":    list(objectSchema(map[string]any{"from": stringSchema(), "to": stringSchema(), "hidden": map[string]any{"type": "boolean"}})),
		"circles":     list(objectSchema(map[string]any{"center": stringSchema(), "radius": num})),
		"rightAngles": list(objectSchema(map[string]any{"at": stringSchema(), "from": stringSchema(), "to": stringSchema()})),
		"caption":     stringSchema(),
		"xLabel":      stringSchema(),
		"yLabel":      stringSchema(),
		"shapes":      list(objectSchema(map[string]any{"type": stringSchema(), "x": num, "y": num, "x2": num, "y2": num, "w": num, "h": num, "r": num, "label": stringSchema(), "dashed": map[string]any{"type": "boolean"}})),
	})
}

func finiteIn(limit float64, values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > limit {
			return false
		}
	}
	return true
}

// cleanFigure returns the validated figure, or nil when the model's drawing is
// absent or unusable. A bad drawing never fails a question: the wording already
// carries the data needed to draw it by hand.
func cleanFigure(f *Figure) *Figure {
	if f == nil {
		return nil
	}
	f.Kind = strings.ToUpper(strings.TrimSpace(f.Kind))
	f.Caption = strings.TrimSpace(f.Caption)
	if len([]rune(f.Caption)) > 200 {
		return nil
	}
	f.XLabel, f.YLabel = strings.TrimSpace(f.XLabel), strings.TrimSpace(f.YLabel)
	if len([]rune(f.XLabel)) > 24 || len([]rune(f.YLabel)) > 24 {
		return nil
	}
	if f.Kind != "DIAGRAM" {
		f.Shapes = []FigureShape{}
	}
	switch f.Kind {
	case "DIAGRAM":
		if len(f.Shapes) < 1 || len(f.Shapes) > 30 {
			return nil
		}
		for i := range f.Shapes {
			sh := &f.Shapes[i]
			sh.Type = strings.ToUpper(strings.TrimSpace(sh.Type))
			sh.Label = strings.TrimSpace(sh.Label)
			// For a BLOCK, r is its rotation in degrees (blocks resting on a slope); elsewhere it is a radius.
			if !finiteIn(1e3, sh.X, sh.Y, sh.X2, sh.Y2, sh.W, sh.H, sh.R) || sh.W < 0 || sh.H < 0 || sh.Type != "BLOCK" && sh.R < 0 || sh.Type == "BLOCK" && math.Abs(sh.R) > 360 || len([]rune(sh.Label)) > 40 {
				return nil
			}
			moved := sh.X != sh.X2 || sh.Y != sh.Y2
			switch sh.Type {
			case "LINE", "ARROW", "SPRING", "GROUND":
				if !moved {
					return nil
				}
			case "BLOCK":
				if sh.W <= 0 || sh.H <= 0 {
					return nil
				}
			case "CIRCLE":
				if sh.R <= 0 {
					return nil
				}
			case "TEXT":
				if sh.Label == "" {
					return nil
				}
			default:
				return nil
			}
		}
		f.Functions, f.Points, f.Segments, f.Circles, f.RightAngles = []FigureFunction{}, []FigurePoint{}, []FigureSegment{}, []FigureCircle{}, []FigureAngle{}
		f.XMin, f.XMax, f.YMin, f.YMax = 0, 0, 0, 0
	case "GRAPH":
		if len(f.Functions) < 1 || len(f.Functions) > 3 || !finiteIn(1e4, f.XMin, f.XMax, f.YMin, f.YMax) || f.XMax <= f.XMin || f.YMax <= f.YMin || f.XMax-f.XMin > 400 || f.YMax-f.YMin > 4000 {
			return nil
		}
		for i := range f.Functions {
			fn := &f.Functions[i]
			fn.Expr = strings.TrimSpace(fn.Expr)
			fn.Label = strings.TrimSpace(fn.Label)
			if len(fn.Expr) == 0 || len(fn.Expr) > 120 || len([]rune(fn.Label)) > 60 {
				return nil
			}
			expr, err := parseExpr(fn.Expr)
			if err != nil {
				return nil
			}
			valid := 0
			for k := 0; k <= 40; k++ {
				v := expr(f.XMin + (f.XMax-f.XMin)*float64(k)/40)
				if !math.IsNaN(v) && !math.IsInf(v, 0) {
					valid++
				}
			}
			if valid < 8 {
				return nil
			}
		}
		f.Points, f.Segments, f.Circles, f.RightAngles = []FigurePoint{}, []FigureSegment{}, []FigureCircle{}, []FigureAngle{}
	case "GEOMETRY", "SOLID":
		solid := f.Kind == "SOLID"
		if len(f.Points) < 2 || len(f.Points) > 14 || len(f.Segments) > 30 || len(f.Circles) > 4 || len(f.RightAngles) > 6 || solid && len(f.Circles) > 0 {
			return nil
		}
		at := map[string]FigurePoint{}
		for i := range f.Points {
			p := &f.Points[i]
			p.Name = strings.TrimSpace(p.Name)
			if p.Name == "" || len([]rune(p.Name)) > 3 || !finiteIn(1e3, p.X, p.Y, p.Z) {
				return nil
			}
			if !solid {
				p.Z = 0
			}
			if _, dup := at[p.Name]; dup {
				return nil
			}
			at[p.Name] = *p
		}
		for _, s := range f.Segments {
			a, okA := at[s.From]
			b, okB := at[s.To]
			if !okA || !okB || (a.X == b.X && a.Y == b.Y && a.Z == b.Z) {
				return nil
			}
		}
		for _, c := range f.Circles {
			if _, ok := at[c.Center]; !ok || !finiteIn(1e3, c.Radius) || c.Radius <= 0 {
				return nil
			}
		}
		// A right-angle mark must really be a right angle, otherwise the drawing lies.
		for _, r := range f.RightAngles {
			v, okV := at[r.At]
			a, okA := at[r.From]
			b, okB := at[r.To]
			if !okV || !okA || !okB {
				return nil
			}
			ux, uy, uz, wx, wy, wz := a.X-v.X, a.Y-v.Y, a.Z-v.Z, b.X-v.X, b.Y-v.Y, b.Z-v.Z
			lu, lw := math.Sqrt(ux*ux+uy*uy+uz*uz), math.Sqrt(wx*wx+wy*wy+wz*wz)
			if lu == 0 || lw == 0 || math.Abs(ux*wx+uy*wy+uz*wz)/(lu*lw) > 0.03 {
				return nil
			}
		}
		f.Functions = []FigureFunction{}
		f.XMin, f.XMax, f.YMin, f.YMax = 0, 0, 0, 0
	default:
		return nil
	}
	return f
}

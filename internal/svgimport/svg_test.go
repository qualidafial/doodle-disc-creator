package svgimport

import (
	"math"
	"strings"
	"testing"
)

func parse(t *testing.T, body string) *Drawing {
	t.Helper()
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="0 0 100 100">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestUnitsTransformsAndYUp(t *testing.T) {
	d := parse(t, `<g transform="translate(10 20) scale(2)"><line x2="5" y2="3" stroke="black" stroke-width="0.5"/></g>`)
	if len(d.Elements) != 1 || d.Elements[0].Kind != Stroke {
		t.Fatalf("elements %+v", d.Elements)
	}
	e := d.Elements[0]
	near(t, "x0", e.Path[0].X, 10, 1e-9)
	near(t, "y0", e.Path[0].Y, -20, 1e-9)
	near(t, "x1", e.Path[1].X, 20, 1e-9)
	near(t, "y1", e.Path[1].Y, -26, 1e-9)
}

func TestStrokeWidthIgnored(t *testing.T) {
	// A filled outline is only its opening, however wide the stroke; a line in
	// the same path that encloses nothing is still drawn.
	d := parse(t, `<path fill="black" stroke="black" stroke-width="8" d="M0 0H10V10H0ZM20 0H30"/>`+
		`<line x2="5" stroke="black" stroke-width="0"/>`)
	if len(d.Elements) != 2 || d.Elements[0].Kind != Fill || d.Elements[1].Kind != Stroke {
		t.Fatalf("elements %+v", d.Elements)
	}
	near(t, "area", d.Elements[0].Region.Area(), 100, 1e-6)
	near(t, "line end", d.Elements[1].Path[1].X, 30, 1e-9)
}

func TestPathSyntax(t *testing.T) {
	// Packed numbers, packed arc flags, relative commands and implicit lineto.
	d := parse(t, `<path fill="none" stroke="red" d="m10 10 20 0a10 10 0 0120 0q5-5 10 0t10 0c1 1 2 2 3 0s4-.5.5.5h-3v2z"/>`)
	e := d.Elements[0]
	if !e.Closed {
		t.Error("path should be closed")
	}
	b := Line{Path: e.Path}.Path
	var top float64 = -math.MaxFloat64
	for _, p := range b {
		top = math.Max(top, p.Y)
	}
	near(t, "arc apex", top, 0, 0.05) // semicircle of radius 10 above y = -10
}

func TestShapesAndFill(t *testing.T) {
	d := parse(t, `<circle cx="50" cy="50" r="10"/><rect x="0" y="0" width="10" height="5" fill="none" stroke="black"/>`)
	if len(d.Elements) != 2 {
		t.Fatalf("elements = %d", len(d.Elements))
	}
	near(t, "circle area", d.Elements[0].Region.Area(), math.Pi*100, 1)
	if !d.Elements[1].Closed || d.Elements[1].Kind != Stroke {
		t.Errorf("rect = %+v", d.Elements[1])
	}
}

func TestStylesheetAndWhiteFill(t *testing.T) {
	d := parse(t, `<style>.a { stroke: black; fill: #fff } #b{display:none}</style>
		<circle class="a" r="5"/><circle id="b" r="5"/>`)
	if len(d.Elements) != 1 || d.Elements[0].Kind != Stroke {
		t.Fatalf("elements %+v", d.Elements)
	}
}

func TestUnsupportedIsReported(t *testing.T) {
	d := parse(t, `<text x="1" y="1">hi</text><use href="#x"/><defs><circle r="1"/></defs><circle r="5"/>`)
	if len(d.Elements) != 1 {
		t.Errorf("elements = %d", len(d.Elements))
	}
	all := strings.Join(d.Warnings, "\n")
	for _, want := range []string{"<text>", "<use>"} {
		if !strings.Contains(all, want) {
			t.Errorf("no warning for %s in %q", want, all)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, in := range []string{
		"", "<html/>", `<svg xmlns="http://www.w3.org/2000/svg"/>`,
		`<svg><path d="L 1 1"/></svg>`, `<svg><path d="M 1 x"/></svg>`, `<svg><g transform="spin(3)"/></svg>`,
	} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%q: want an error", in)
		}
	}
}

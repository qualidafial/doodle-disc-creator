package segment

import (
	"math"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

func TestAllowances(t *testing.T) {
	// A horizontal line, whose stroke width counts for nothing, and a 30 × 5 mm
	// bar.
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` +
		`<path d="M-20 -10H20" fill="none" stroke="black" stroke-width="1"/><rect x="-15" y="8" width="30" height="5"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := project.Defaults()
	p.PenAllowance, p.FillAllowance, p.PrintComp = 2, 0.5, 0.1
	proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
	pieces := Pieces(Place(d, proj.Transform, p), proj)
	if len(pieces) != 2 {
		t.Fatalf("%d pieces, want 2", len(pieces))
	}
	// Widths across the middle of each cutout: art, which a line has none of, +
	// allowance + 2 × compensation.
	for i, want := range []float64{2 + 0.2, 5 + 0.5 + 0.2} {
		if got := pieces[i].Cutout.Bounds().Size().Y; math.Abs(got-want) > 0.01 {
			t.Errorf("cutout %d is %.3f mm across, want %.3f", i, got, want)
		}
	}
}

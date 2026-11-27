package segment

import (
	"math"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// A stem cut off a T must extend into the crossbar without spreading along it.
func TestFillCutOverlapRunsStraight(t *testing.T) {
	// A crossbar 30 by 6 with a stem, 4 wide and 20 long, hanging below it.
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` +
		`<path d="M-15 -6H15V0H2V20H-2V0H-15Z"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := project.Defaults()
	p.Overlap = 0.5
	// The origin of the cuts is the middle of the junction.
	b := Place(d, project.Transform{Scale: 1}, p)[0].Region.Bounds()
	junction := geom.Pt{X: b.Center().X, Y: b.Max.Y - 6}
	for name, cut := range map[string][2]geom.Pt{
		"square": {{X: -3, Y: -0.05}, {X: 3, Y: -0.05}},
		// Slanted across the top of the stem.
		"oblique": {{X: -3, Y: -3}, {X: 3, Y: -1}},
	} {
		cut[0], cut[1] = cut[0].Add(junction), cut[1].Add(junction)
		proj := &project.Project{
			Params: p, Transform: project.Transform{Scale: 1},
			FillCuts: []project.FillCut{{Element: 0, A: cut[0], B: cut[1]}},
		}
		els := Place(d, proj.Transform, p)
		pieces := Pieces(els, proj)
		if len(pieces) != 2 {
			t.Fatalf("%s: pieces = %d", name, len(pieces))
		}
		var union []geom.Region
		for _, pc := range pieces {
			union = append(union, pc.Region)
			_, core := pc.Source(els)
			if core.Bounds().Size().X > 10 {
				continue // the crossbar
			}
			b := pc.Region.Bounds()
			if b.Size().X > 4.01 {
				t.Errorf("%s: the stem's overlap is %.2f wide, the stem 4", name, b.Size().X)
			}
			// It reaches past the cut, into the crossbar.
			slope := (cut[1].Y - cut[0].Y) / (cut[1].X - cut[0].X)
			deepest := 0.0
			for _, ring := range pc.Region {
				for _, q := range ring {
					// Distance beyond the cut line, upward.
					over := (q.Y - cut[0].Y - slope*(q.X-cut[0].X)) / math.Hypot(1, slope)
					deepest = math.Max(deepest, over)
				}
			}
			if math.Abs(deepest-p.Overlap) > 0.02 {
				t.Errorf("%s: overlap depth %.3f, want %v", name, deepest, p.Overlap)
			}
		}
		if miss := geom.Difference(els[0].Region, geom.Union(union...)).Area(); miss > 0.001 {
			t.Errorf("%s: %.4f mm² of the shape is in no piece", name, miss)
		}
	}
}

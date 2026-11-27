package layout

import (
	"math"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

func TestArrowsBesideRimNumbers(t *testing.T) {
	for _, marker := range []float64{90, 0, 215} {
		p := project.Defaults()
		p.DirectionArrows = true
		p.MarkerDeg = marker
		d := p.Derived()
		labels := []geom.Pt{geom.Pt{X: -20, Y: -5}.Rotate(marker - 90), geom.Pt{X: 15, Y: 10}.Rotate(marker - 90)}
		for _, n := range []int{3, 28} {
			plain := RimMarks(n, nil, withoutArrows(p))
			got := arrows(n, labels, p)
			if parts := len(got.Polygons()); parts != 2 {
				t.Fatalf("arrows = %d, want one per cutout number", parts)
			}
			if gap := geom.Distance(got, plain); gap < p.NumberGap-0.05 {
				t.Errorf("marker %v, number %d: arrow is %.2f mm from the rim number", marker, n, gap)
			}
			for _, ring := range got {
				for _, q := range ring {
					if r := q.Len(); r < d.BandInner-0.01 || r > d.DigitsOuter+0.01 {
						t.Fatalf("arrow leaves the number band at radius %.2f", r)
					}
				}
			}
			// The whole mark stays inside the area reserved for it.
			reserved := geom.Offset(geom.Union(rimBoxes(n, len(labels), p)), 0.05)
			if out := geom.Difference(RimMarks(n, labels, p), reserved).Area(); out > 0.01 {
				t.Errorf("%.3f mm² of marks outside the reserved area", out)
			}
		}
	}
}

func TestArrowPointsAtItsNumber(t *testing.T) {
	p := project.Defaults()
	p.DirectionArrows = true
	for _, label := range []geom.Pt{{X: -30, Y: 0}, {X: 30, Y: 5}, {X: 0, Y: -25}} {
		c := arrowCentres(7, 1, p)[0]
		u := label.Sub(c).Mul(1 / label.Dist(c))
		// The head makes the front of an arrow much wider than its tail.
		var lead, trail float64
		for _, ring := range arrows(7, []geom.Pt{label}, p) {
			for _, q := range ring {
				v := q.Sub(c)
				if v.Dot(u) > 0 {
					lead = math.Max(lead, math.Abs(u.Cross(v)))
				} else if v.Dot(u) < -p.ArrowLength/4 {
					trail = math.Max(trail, math.Abs(u.Cross(v)))
				}
			}
		}
		if lead < 2*trail {
			t.Errorf("toward %v: head width %.2f, tail width %.2f", label, lead, trail)
		}
	}
}

func TestNoArrowsByDefault(t *testing.T) {
	if got := arrows(7, []geom.Pt{{}}, project.Defaults()); got != nil {
		t.Errorf("got %v", got)
	}
}

func withoutArrows(p project.Params) project.Params {
	p.DirectionArrows = false
	return p
}

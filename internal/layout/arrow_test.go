package layout

import (
	"math"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

func TestArrowsUnderRimNumbers(t *testing.T) {
	for _, marker := range []float64{90, 0, 215} {
		p := project.Defaults()
		p.DirectionArrows = true
		p.MarkerDeg = marker
		d := p.Derived()
		labels := []geom.Pt{geom.Pt{X: -20, Y: -5}.Rotate(marker - 90), geom.Pt{X: 15, Y: 10}.Rotate(marker - 90)}
		for _, n := range []int{3, 28} {
			plain := RimMarks(n, nil, withoutArrows(p))
			got := arrows(labels, p)
			if parts := len(got.Polygons()); parts != 2 {
				t.Fatalf("arrows = %d, want one per cutout number", parts)
			}
			if gap := geom.Distance(got, plain); gap < p.NumberGap-0.05 {
				t.Errorf("marker %v, number %d: arrow is %.2f mm from the rim number", marker, n, gap)
			}
			for _, ring := range got {
				for _, q := range ring {
					if r := q.Len(); r < d.BandInner-0.01 || r > d.DigitsOuter-p.RimDigitHeight-p.NumberGap+0.01 {
						t.Fatalf("arrow leaves the room under the number at radius %.2f", r)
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

// One arrow adds nothing to the room a rim mark of two digits takes around the
// rim.
func TestArrowTakesNoRimRoom(t *testing.T) {
	p := project.Defaults()
	p.DirectionArrows = true
	with := rimBoxes(28, 1, p).Bounds().Size().X
	without := rimBoxes(28, 1, withoutArrows(p)).Bounds().Size().X
	if math.Abs(with-without) > 1e-9 {
		t.Errorf("%.2f mm wide with an arrow, %.2f without", with, without)
	}
}

func TestArrowPointsAtItsNumber(t *testing.T) {
	p := project.Defaults()
	p.DirectionArrows = true
	for _, label := range []geom.Pt{{X: -30, Y: 0}, {X: 30, Y: 5}, {X: 0, Y: -25}} {
		c := arrowCentres(1, p)[0]
		u := label.Sub(c).Mul(1 / label.Dist(c))
		// The head makes the front of an arrow much wider than its tail.
		var lead, trail float64
		for _, ring := range arrows([]geom.Pt{label}, p) {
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
	if got := arrows([]geom.Pt{{}}, project.Defaults()); got != nil {
		t.Errorf("got %v", got)
	}
}

func withoutArrows(p project.Params) project.Params {
	p.DirectionArrows = false
	return p
}

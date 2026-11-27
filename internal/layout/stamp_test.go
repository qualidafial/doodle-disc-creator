package layout

import (
	"math"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// The tick must reach the disc edge, so it can be lined up with the frame.
func TestTickAtDiscEdge(t *testing.T) {
	for _, diameter := range []float64{100, 150} {
		p := project.Defaults()
		p.DiscDiameter = diameter
		radius := diameter / 2
		for _, n := range []int{1, 28} {
			marks := RimMarks(n, nil, p)
			got := marks.MaxRadius()
			if got > radius || got < radius-0.05 {
				t.Errorf("diameter %v, number %d: marks reach radius %v", diameter, n, got)
			}
			// Flush: the full stroke width is present just inside the edge.
			for _, x := range []float64{-0.9, 0.9} {
				q := geom.Pt{X: x * p.Stroke() / 2, Y: radius - 0.05}
				if !marks.Contains(q) {
					t.Errorf("tick end is not flush at %v", q)
				}
			}
			if gap := p.Derived().DigitsOuter; math.Abs(radius-gap-p.RimReserve) > 1e-9 {
				t.Errorf("digits end at %v", gap)
			}
		}
	}
}

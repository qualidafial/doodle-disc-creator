package layout

import (
	"math/rand/v2"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// The raster test must never accept shapes closer than the gap, and should not
// reject shapes that are comfortably apart.
func TestRasterMatchesExactDistance(t *testing.T) {
	p := project.Defaults()
	g := newGrid(p)
	shapes := []geom.Region{
		geom.Stroke(geom.Path{{X: 10, Y: 5}, {X: 30, Y: 12}, {X: 20, Y: 25}}, false, 1),
		geom.Stroke(geom.Circle(geom.Pt{X: -15, Y: 4}, 9, 80)[:50], false, 1.2),
		{geom.Box(geom.Pt{X: -2, Y: 20}, geom.Pt{X: 3, Y: 25})},
		geom.Stroke(geom.Path{{X: -3, Y: -1}, {X: 4, Y: 2}}, false, 1), // covers the centre
		geom.Stroke(geom.Circle(geom.Pt{X: 3, Y: 0}, 30, 200), true, 1),
	}
	rng := rand.New(rand.NewPCG(1, 2))
	const gap = 1.5
	for range 600 {
		a, b := shapes[rng.IntN(len(shapes))], shapes[rng.IntN(len(shapes))]
		sa, sb := rng.IntN(g.bins), rng.IntN(g.bins)
		occ := g.newBitmap()
		g.add(occ, g.raster(a, gap), sa)
		hit := g.hits(occ, g.raster(b, 0), sb)
		d := geom.Distance(a.Rotate(float64(sa)*g.binDeg()), b.Rotate(float64(sb)*g.binDeg()))
		if !hit && d < gap-0.02 {
			t.Fatalf("accepted a gap of %.3f (shifts %d, %d)", d, sa, sb)
		}
		// Angular bins are coarse near the centre only in angle, so the slack
		// stays small everywhere.
		if hit && d > gap+1 {
			t.Fatalf("rejected a gap of %.3f (shifts %d, %d)", d, sa, sb)
		}
	}
}

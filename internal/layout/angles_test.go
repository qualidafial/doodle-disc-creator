package layout

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

func TestRuns(t *testing.T) {
	a := make(angles, 3)
	want := [][2]int{{0, 2}, {5, 1}, {60, 70}, {191, 1}}
	for _, r := range want {
		for i := range r[1] {
			a.set(r[0] + i)
		}
	}
	var got [][2]int
	for start, n := range a.runs() {
		got = append(got, [2]int{start, n})
	}
	if !slices.Equal(got, want) {
		t.Errorf("runs = %v, want %v", got, want)
	}
}

// The tabulated offsets must agree exactly with rotating one mask against the
// other.
func TestForbiddenMatchesHits(t *testing.T) {
	p := project.Defaults()
	for _, bins := range []int{64, 768} {
		p.AngleBins = bins
		g := newGrid(p)
		masks := []mask{
			g.raster(geom.Stroke(geom.Path{{X: 10, Y: 5}, {X: 30, Y: 12}, {X: 20, Y: 25}}, false, 1), 1.5),
			g.raster(geom.Stroke(geom.Circle(geom.Pt{X: -15, Y: 4}, 9, 80)[:50], false, 1.2), 0),
			g.raster(geom.Region{geom.Box(geom.Pt{X: -2, Y: 20}, geom.Pt{X: 3, Y: 25})}, 0),
			g.raster(geom.Stroke(geom.Path{{X: -3, Y: -1}, {X: 4, Y: 2}}, false, 1), 0), // full rows
			g.raster(geom.Stroke(geom.Circle(geom.Pt{X: 3}, 30, 200), true, 1), 0),
		}
		tmp := make(angles, 2*g.words)
		rng := rand.New(rand.NewPCG(3, 4))
		for i, a := range masks {
			for j, b := range masks {
				set := make(angles, g.words)
				g.addForbidden(set, a, b, tmp)
				sa := rng.IntN(g.bins)
				occ := g.newBitmap()
				g.add(occ, a, sa)
				for d := range g.bins {
					if hit := g.hits(occ, b, (sa+d)%g.bins); hit != set.has(d) {
						t.Fatalf("bins %d, masks %d and %d, offset %d: hits %v, table %v", bins, i, j, d, hit, set.has(d))
					}
				}
			}
		}
	}
}

func TestWithoutTurnsSet(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for _, words := range []int{1, 12} {
		n := words * 64
		a, b, dst := make(angles, words), make(angles, words), make(angles, words)
		for i := range words {
			a[i], b[i] = rng.Uint64(), rng.Uint64()
		}
		back := a.mirrored()
		for i := range n {
			if back.has(i) != a.has((n-i)%n) {
				t.Fatalf("%d words: mirrored bin %d", words, i)
			}
		}
		for s := range n {
			without(dst, a, b, s)
			sum := make(angles, words)
			orRot(sum, b, s)
			for i := range n {
				turned := b.has((i - s + n) % n)
				if dst.has(i) != (a.has(i) && !turned) || sum.has(i) != turned {
					t.Fatalf("%d words, shift %d, bin %d", words, s, i)
				}
			}
		}
	}
}

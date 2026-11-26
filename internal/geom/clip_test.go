package geom

import (
	"math"
	"testing"
)

func near(t *testing.T, name string, got, want, rel float64) {
	t.Helper()
	if math.Abs(got-want) > math.Abs(want)*rel+1e-9 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func TestStrokeOpenAndClosed(t *testing.T) {
	line := Stroke(Path{{0, 0}, {10, 0}}, false, 1)
	near(t, "line area", line.Area(), 20+math.Pi, 0.01)

	ring := Stroke(Circle(Pt{}, 10, 200), true, 1)
	if ring.HoleCount() != 1 {
		t.Fatalf("holes = %d, rings = %d, area = %v", ring.HoleCount(), len(ring), ring.Area())
	}
	near(t, "ring area", ring.Area(), math.Pi*(121-81), 0.01)

	// Clockwise input gives the same result.
	ring = Stroke(Circle(Pt{}, 10, 200).Reversed(), true, 1)
	if ring.HoleCount() != 1 {
		t.Fatalf("clockwise: holes = %d, rings = %d, area = %v", ring.HoleCount(), len(ring), ring.Area())
	}

	dot := Stroke(Path{{3, 3}}, false, 2)
	near(t, "dot area", dot.Area(), 4*math.Pi, 0.02)
}

func TestOffsetWithHole(t *testing.T) {
	donut := Normalize([]Path{Circle(Pt{}, 10, 200), Circle(Pt{}, 5, 100)}, EvenOdd)
	near(t, "donut", donut.Area(), math.Pi*75, 0.01)
	near(t, "grown", Offset(donut, 1).Area(), math.Pi*(121-16), 0.01)
	near(t, "shrunk", Offset(donut, -1).Area(), math.Pi*(81-36), 0.01)
}

func TestNestKeepsVertices(t *testing.T) {
	polys := Nest([]Path{Circle(Pt{}, 10, 20), Circle(Pt{}, 2, 8), Circle(Pt{}, 5, 12)})
	if len(polys) != 2 || len(polys[0].Holes)+len(polys[1].Holes) != 1 {
		t.Fatalf("got %+v", polys)
	}
}

func TestDistance(t *testing.T) {
	a := Region{Box(Pt{0, 0}, Pt{1, 1})}
	near(t, "gap", Distance(a, Region{Box(Pt{3, 0}, Pt{4, 1})}), 2, 1e-9)
	near(t, "overlap", Distance(a, Region{Box(Pt{0.5, 0.5}, Pt{4, 4})}), 0, 1e-9)
	near(t, "contained", Distance(a, Region{Box(Pt{-1, -1}, Pt{4, 4})}), 0, 1e-9)
}

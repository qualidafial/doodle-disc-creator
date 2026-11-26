// Package geom provides the planar geometry used by the generator. All lengths
// are millimetres in a y-up coordinate system.
package geom

import "math"

// Pt is a point or vector.
type Pt struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (p Pt) Add(q Pt) Pt             { return Pt{p.X + q.X, p.Y + q.Y} }
func (p Pt) Sub(q Pt) Pt             { return Pt{p.X - q.X, p.Y - q.Y} }
func (p Pt) Mul(k float64) Pt        { return Pt{p.X * k, p.Y * k} }
func (p Pt) Dot(q Pt) float64        { return p.X*q.X + p.Y*q.Y }
func (p Pt) Cross(q Pt) float64      { return p.X*q.Y - p.Y*q.X }
func (p Pt) Len() float64            { return math.Hypot(p.X, p.Y) }
func (p Pt) Dist(q Pt) float64       { return p.Sub(q).Len() }
func (p Pt) Lerp(q Pt, t float64) Pt { return Pt{p.X + (q.X-p.X)*t, p.Y + (q.Y-p.Y)*t} }

// Rotate rotates p counter-clockwise about the origin by deg degrees.
func (p Pt) Rotate(deg float64) Pt {
	s, c := math.Sincos(deg * math.Pi / 180)
	return Pt{p.X*c - p.Y*s, p.X*s + p.Y*c}
}

// Path is a polyline, or a ring when used in a Region.
type Path []Pt

// Region is a set of non-intersecting rings. Outer boundaries wind
// counter-clockwise and holes clockwise.
type Region []Path

// Polygon is one connected component of a Region.
type Polygon struct {
	Outer Path
	Holes []Path
}

// Region returns the polygon's rings.
func (p Polygon) Region() Region {
	return append(Region{p.Outer}, p.Holes...)
}

// Map returns a copy of p with f applied to every point.
func (p Path) Map(f func(Pt) Pt) Path {
	out := make(Path, len(p))
	for i, q := range p {
		out[i] = f(q)
	}
	return out
}

// Map returns a copy of r with f applied to every point. f must preserve
// orientation.
func (r Region) Map(f func(Pt) Pt) Region {
	out := make(Region, len(r))
	for i, p := range r {
		out[i] = p.Map(f)
	}
	return out
}

// Rotate returns r rotated about the origin by deg degrees.
func (r Region) Rotate(deg float64) Region {
	s, c := math.Sincos(deg * math.Pi / 180)
	return r.Map(func(p Pt) Pt { return Pt{p.X*c - p.Y*s, p.X*s + p.Y*c} })
}

// Translate returns r moved by d.
func (r Region) Translate(d Pt) Region {
	return r.Map(func(p Pt) Pt { return p.Add(d) })
}

// Length returns the length of the polyline.
func (p Path) Length() float64 {
	var l float64
	for i := 1; i < len(p); i++ {
		l += p[i-1].Dist(p[i])
	}
	return l
}

// SignedArea is positive for counter-clockwise rings.
func (p Path) SignedArea() float64 {
	var a float64
	for i, q := range p {
		a += q.Cross(p[(i+1)%len(p)])
	}
	return a / 2
}

// Reversed returns p in the opposite order.
func (p Path) Reversed() Path {
	out := make(Path, len(p))
	for i, q := range p {
		out[len(p)-1-i] = q
	}
	return out
}

// Contains reports whether q is inside the ring.
func (p Path) Contains(q Pt) bool {
	in := false
	for i, a := range p {
		b := p[(i+1)%len(p)]
		if (a.Y > q.Y) != (b.Y > q.Y) && q.X < a.X+(q.Y-a.Y)/(b.Y-a.Y)*(b.X-a.X) {
			in = !in
		}
	}
	return in
}

// Contains reports whether q is inside the region.
func (r Region) Contains(q Pt) bool {
	in := false
	for _, p := range r {
		if p.Contains(q) {
			in = !in
		}
	}
	return in
}

// Area returns the enclosed area, holes subtracted.
func (r Region) Area() float64 {
	var a float64
	for _, p := range r {
		a += p.SignedArea()
	}
	return a
}

// HoleCount returns the number of holes.
func (r Region) HoleCount() int {
	n := 0
	for _, p := range r {
		if p.SignedArea() < 0 {
			n++
		}
	}
	return n
}

// Rect is an axis-aligned bounding box.
type Rect struct{ Min, Max Pt }

// EmptyRect returns a box that Add can grow.
func EmptyRect() Rect {
	return Rect{Pt{math.Inf(1), math.Inf(1)}, Pt{math.Inf(-1), math.Inf(-1)}}
}

// Add grows the box to include p.
func (b Rect) Add(p Pt) Rect {
	return Rect{
		Pt{math.Min(b.Min.X, p.X), math.Min(b.Min.Y, p.Y)},
		Pt{math.Max(b.Max.X, p.X), math.Max(b.Max.Y, p.Y)},
	}
}

func (b Rect) Empty() bool { return b.Min.X > b.Max.X }
func (b Rect) Center() Pt  { return b.Min.Lerp(b.Max, 0.5) }
func (b Rect) Size() Pt    { return b.Max.Sub(b.Min) }

// Gap returns a lower bound on the distance between two boxes.
func (b Rect) Gap(o Rect) float64 {
	dx := math.Max(0, math.Max(b.Min.X-o.Max.X, o.Min.X-b.Max.X))
	dy := math.Max(0, math.Max(b.Min.Y-o.Max.Y, o.Min.Y-b.Max.Y))
	return math.Hypot(dx, dy)
}

// Bounds returns the bounding box of the region.
func (r Region) Bounds() Rect {
	b := EmptyRect()
	for _, p := range r {
		for _, q := range p {
			b = b.Add(q)
		}
	}
	return b
}

// MaxRadius returns the greatest distance of any vertex from the origin.
func (r Region) MaxRadius() float64 {
	var m float64
	for _, p := range r {
		for _, q := range p {
			m = math.Max(m, q.Len())
		}
	}
	return m
}

// SegmentDist returns the distance from p to segment ab.
func SegmentDist(p, a, b Pt) float64 {
	d := b.Sub(a)
	l2 := d.Dot(d)
	if l2 == 0 {
		return p.Dist(a)
	}
	t := math.Max(0, math.Min(1, p.Sub(a).Dot(d)/l2))
	return p.Dist(a.Add(d.Mul(t)))
}

func segmentsCross(a, b, c, d Pt) bool {
	d1 := b.Sub(a).Cross(c.Sub(a))
	d2 := b.Sub(a).Cross(d.Sub(a))
	d3 := d.Sub(c).Cross(a.Sub(c))
	d4 := d.Sub(c).Cross(b.Sub(c))
	return d1*d2 < 0 && d3*d4 < 0
}

// Distance returns the distance between two regions, zero if they overlap.
func Distance(a, b Region) float64 {
	if len(a) == 0 || len(b) == 0 {
		return math.Inf(1)
	}
	for _, p := range a {
		if len(p) > 0 && b.Contains(p[0]) {
			return 0
		}
	}
	for _, p := range b {
		if len(p) > 0 && a.Contains(p[0]) {
			return 0
		}
	}
	best := math.Inf(1)
	bb := b.Bounds()
	for _, p := range a {
		for i, a0 := range p {
			a1 := p[(i+1)%len(p)]
			ab := EmptyRect().Add(a0).Add(a1)
			if ab.Gap(bb) >= best {
				continue
			}
			for _, q := range b {
				for j, b0 := range q {
					b1 := q[(j+1)%len(q)]
					if ab.Gap(EmptyRect().Add(b0).Add(b1)) >= best {
						continue
					}
					if segmentsCross(a0, a1, b0, b1) {
						return 0
					}
					best = math.Min(best, math.Min(
						math.Min(SegmentDist(a0, b0, b1), SegmentDist(a1, b0, b1)),
						math.Min(SegmentDist(b0, a0, a1), SegmentDist(b1, a0, a1))))
				}
			}
		}
	}
	return best
}

// Circle returns a counter-clockwise ring approximating a circle.
func Circle(c Pt, r float64, n int) Path {
	out := make(Path, n)
	for i := range out {
		s, co := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		out[i] = Pt{c.X + r*co, c.Y + r*s}
	}
	return out
}

// Box returns a counter-clockwise rectangle.
func Box(min, max Pt) Path {
	return Path{min, {max.X, min.Y}, max, {min.X, max.Y}}
}

package geom

import (
	"math"

	clipper "github.com/ctessum/go.clipper"
)

const (
	scale        = 1e4   // clipper units per mm
	arcTolerance = 0.005 // mm
	// minStep is the shortest ring edge kept after a clipper operation.
	minStep = 0.002
)

// FillRule selects how self-overlapping input rings are interpreted.
type FillRule int

const (
	NonZero FillRule = iota
	EvenOdd
)

func (f FillRule) clipper() clipper.PolyFillType {
	if f == EvenOdd {
		return clipper.PftEvenOdd
	}
	return clipper.PftNonZero
}

func toPath(p Path) clipper.Path {
	out := make(clipper.Path, len(p))
	for i, q := range p {
		out[i] = &clipper.IntPoint{
			X: clipper.CInt(math.Round(q.X * scale)),
			Y: clipper.CInt(math.Round(q.Y * scale)),
		}
	}
	return out
}

func toPaths(r Region) clipper.Paths {
	out := make(clipper.Paths, 0, len(r))
	for _, p := range r {
		if len(p) >= 3 {
			out = append(out, toPath(p))
		}
	}
	return out
}

func fromPaths(ps clipper.Paths) Region {
	out := make(Region, 0, len(ps))
	for _, p := range ps {
		q := make(Path, len(p))
		for i, v := range p {
			q[i] = Pt{float64(v.X) / scale, float64(v.Y) / scale}
		}
		if q = CleanRing(q); q != nil {
			out = append(out, q)
		}
	}
	return out
}

// CleanRing drops near-duplicate and collinear vertices. It returns nil for a
// degenerate ring.
func CleanRing(p Path) Path {
	q := make(Path, 0, len(p))
	for _, v := range p {
		if len(q) == 0 || q[len(q)-1].Dist(v) > minStep {
			q = append(q, v)
		}
	}
	for len(q) > 1 && q[0].Dist(q[len(q)-1]) <= minStep {
		q = q[:len(q)-1]
	}
	for changed := true; changed && len(q) >= 3; {
		changed = false
		for i := 0; i < len(q) && len(q) >= 3; i++ {
			a, b, c := q[(i+len(q)-1)%len(q)], q[i], q[(i+1)%len(q)]
			if SegmentDist(b, a, c) < 2e-4 {
				q = append(q[:i], q[i+1:]...)
				changed = true
				i--
			}
		}
	}
	if len(q) < 3 || math.Abs(q.SignedArea()) < 1e-5 {
		return nil
	}
	return q
}

func boolean(op clipper.ClipType, subject, clip Region, sf, cf FillRule) Region {
	s, k := toPaths(subject), toPaths(clip)
	if len(s) == 0 && len(k) == 0 {
		return nil
	}
	c := clipper.NewClipper(clipper.IoStrictlySimple)
	c.AddPaths(s, clipper.PtSubject, true)
	c.AddPaths(k, clipper.PtClip, true)
	out, _ := c.Execute1(op, sf.clipper(), cf.clipper())
	return fromPaths(out)
}

// Normalize converts arbitrary rings into a Region under the given fill rule.
func Normalize(rings []Path, rule FillRule) Region {
	return boolean(clipper.CtUnion, rings, nil, rule, rule)
}

// Union merges regions.
func Union(regions ...Region) Region {
	var all Region
	for _, r := range regions {
		all = append(all, r...)
	}
	return boolean(clipper.CtUnion, all, nil, NonZero, NonZero)
}

// Difference returns a minus b.
func Difference(a, b Region) Region {
	if len(a) == 0 {
		return nil
	}
	return boolean(clipper.CtDifference, a, b, NonZero, NonZero)
}

// Intersect returns the overlap of a and b.
func Intersect(a, b Region) Region {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	return boolean(clipper.CtIntersection, a, b, NonZero, NonZero)
}

func newOffset() *clipper.ClipperOffset {
	co := clipper.NewClipperOffset()
	co.ArcTolerance = arcTolerance * scale
	co.MiterLimit = 2
	return co
}

// Offset grows (d > 0) or shrinks (d < 0) a region with round joins.
func Offset(r Region, d float64) Region {
	ps := toPaths(r)
	if len(ps) == 0 {
		return nil
	}
	if d == 0 {
		return Union(r)
	}
	co := newOffset()
	co.AddPaths(ps, clipper.JtRound, clipper.EtClosedPolygon)
	return fromPaths(co.Execute(d * scale))
}

// Stroke returns the area within radius of a polyline, with round caps and
// joins. A closed polyline includes the segment from last point to first.
func Stroke(p Path, closed bool, radius float64) Region {
	if len(p) == 0 || radius <= 0 {
		return nil
	}
	q := toPath(p)
	end := clipper.EtOpenRound
	if closed && len(p) > 2 {
		end = clipper.EtClosedLine
	}
	co := newOffset()
	co.AddPath(q, clipper.JtRound, end)
	return fromPaths(co.Execute(radius * scale))
}

// Polygons splits a region into connected components.
func (r Region) Polygons() []Polygon {
	return Nest(r)
}

// Nest groups non-intersecting rings into polygons by containment, without
// altering any vertex. Rings at even depth become outer boundaries (oriented
// counter-clockwise), rings at odd depth holes (clockwise).
func Nest(rings []Path) []Polygon {
	type info struct {
		ring   Path
		area   float64
		box    Rect
		parent int
		depth  int
	}
	in := make([]info, 0, len(rings))
	for _, p := range rings {
		if len(p) >= 3 {
			in = append(in, info{ring: p, area: math.Abs(p.SignedArea()), box: Region{p}.Bounds(), parent: -1})
		}
	}
	for i := range in {
		for j := range in {
			if i == j || in[j].area <= in[i].area {
				continue
			}
			bj, bi := in[j].box, in[i].box
			if bi.Min.X < bj.Min.X || bi.Min.Y < bj.Min.Y || bi.Max.X > bj.Max.X || bi.Max.Y > bj.Max.Y {
				continue
			}
			if !ringInside(in[i].ring, in[j].ring) {
				continue
			}
			in[i].depth++
			if p := in[i].parent; p < 0 || in[j].area < in[p].area {
				in[i].parent = j
			}
		}
	}
	index := make(map[int]int)
	var out []Polygon
	for i, v := range in {
		if v.depth%2 == 0 {
			ring := v.ring
			if ring.SignedArea() < 0 {
				ring = ring.Reversed()
			}
			index[i] = len(out)
			out = append(out, Polygon{Outer: ring})
		}
	}
	for _, v := range in {
		if v.depth%2 == 1 {
			ring := v.ring
			if ring.SignedArea() > 0 {
				ring = ring.Reversed()
			}
			if k, ok := index[v.parent]; ok {
				out[k].Holes = append(out[k].Holes, ring)
			}
		}
	}
	return out
}

// ringInside reports whether ring a lies within ring b. Rings may touch at
// isolated points, so a majority of sampled edge midpoints decides.
func ringInside(a, b Path) bool {
	in, n := 0, 0
	step := max(1, len(a)/7)
	for i := 0; i < len(a); i += step {
		if b.Contains(a[i].Lerp(a[(i+1)%len(a)], 0.5)) {
			in++
		}
		n++
	}
	return in*2 > n
}

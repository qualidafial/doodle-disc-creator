// Package segment splits a drawing into pieces, groups pieces into numbered
// segments and validates the resulting cutouts.
package segment

import (
	"math"
	"slices"
	"sort"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

const (
	// densifyStep is the longest edge kept on a stroke path, as a fraction of
	// the pen cutout width.
	densifyStep = 0.25
	// kerf is half the width of the slit that a cut makes in a filled shape.
	kerf = 0.005
)

// Element is an imported element placed in the paper frame.
type Element struct {
	svgimport.Element
	// cum holds the arc length at each vertex of Path; closed paths have one
	// extra entry for the return to the start.
	cum []float64
}

// Length of a stroke element.
func (e *Element) Length() float64 {
	if len(e.cum) == 0 {
		return 0
	}
	return e.cum[len(e.cum)-1]
}

// Place transforms imported elements into the paper frame and densifies stroke
// paths so that splitting can measure them.
func Place(d *svgimport.Drawing, t project.Transform, p project.Params) []Element {
	out := make([]Element, len(d.Elements))
	for i, src := range d.Elements {
		e := Element{Element: src}
		switch src.Kind {
		case svgimport.Fill:
			e.Region = src.Region.Map(t.Apply)
		case svgimport.Stroke:
			e.Width = src.Width * t.Scale
			step := math.Max(0.1, densifyStep*(e.Width+2*p.Derived().StrokeGrow))
			path := src.Path.Map(t.Apply)
			n := len(path)
			if src.Closed {
				n++
			}
			dense := geom.Path{path[0]}
			cum := []float64{0}
			for k := 1; k < n; k++ {
				a, b := path[k-1], path[k%len(path)]
				l := a.Dist(b)
				parts := max(1, int(math.Ceil(l/step)))
				for j := 1; j <= parts; j++ {
					q := a.Lerp(b, float64(j)/float64(parts))
					cum = append(cum, cum[len(cum)-1]+q.Dist(dense[len(dense)-1]))
					dense = append(dense, q)
				}
			}
			if src.Closed {
				dense = dense[:len(dense)-1]
			}
			e.Path, e.cum = dense, cum
		}
		out[i] = e
	}
	return out
}

// At returns the point at fraction t of the element's length. Closed paths
// wrap.
func (e *Element) At(t float64) geom.Pt {
	if e.Closed {
		t -= math.Floor(t)
	}
	l := math.Max(0, math.Min(1, t)) * e.Length()
	i := sort.SearchFloat64s(e.cum, l)
	if i == 0 {
		return e.Path[0]
	}
	if i >= len(e.cum) {
		i = len(e.cum) - 1
	}
	a, b := e.Path[i-1], e.Path[i%len(e.Path)]
	span := e.cum[i] - e.cum[i-1]
	if span == 0 {
		return b
	}
	return a.Lerp(b, (l-e.cum[i-1])/span)
}

// Sub returns the part of the path between fractions a and b (a < b). For
// closed paths b may exceed 1.
func (e *Element) Sub(a, b float64) geom.Path {
	l := e.Length()
	if l == 0 {
		return geom.Path{e.Path[0]}
	}
	out := geom.Path{e.At(a)}
	turns := 1
	if e.Closed {
		turns = 3
	}
	for k := range turns {
		shift := float64(k - turns/2)
		for i, c := range e.cum {
			if e.Closed && i == len(e.cum)-1 {
				break
			}
			if t := c/l + shift; t > a+1e-9 && t < b-1e-9 {
				out = append(out, e.Path[i%len(e.Path)])
			}
		}
	}
	return append(out, e.At(b))
}

// Piece is a connected part of one element.
type Piece struct {
	Element int
	Kind    svgimport.Kind
	// T0 and T1 bound a stroke piece before overlap; T1 may exceed 1 on a
	// closed element.
	T0, T1 float64
	Path   geom.Path // stroke centreline including overlap
	Closed bool
	Width  float64
	Region geom.Region // fill piece including overlap
	core   geom.Region // fill piece before overlap
	Anchor project.Anchor
	Cutout geom.Region // paper frame
	// Hidden pieces are left off the disc: they belong to no segment.
	Hidden bool
}

// Source returns the piece's part of the drawing as imported, without the
// overlap at cuts or the cutout allowance: the centreline of a stroke piece, or
// the area of a fill piece. els are the elements the piece was made from.
func (pc *Piece) Source(els []Element) (geom.Path, geom.Region) {
	if pc.Kind == svgimport.Fill {
		return nil, pc.core
	}
	e := &els[pc.Element]
	if pc.Closed {
		return e.Path, nil
	}
	return e.Sub(pc.T0, pc.T1), nil
}

// strokeBounds returns the piece boundaries produced by the cuts.
func strokeBounds(e *Element, cuts []float64) [][2]float64 {
	ts := make([]float64, 0, len(cuts))
	for _, t := range cuts {
		if e.Closed {
			t -= math.Floor(t)
		} else if t <= 1e-6 || t >= 1-1e-6 {
			continue
		}
		ts = append(ts, t)
	}
	slices.Sort(ts)
	ts = slices.CompactFunc(ts, func(a, b float64) bool { return math.Abs(b-a) < 1e-6 })
	if len(ts) == 0 {
		return [][2]float64{{0, 1}}
	}
	var out [][2]float64
	if !e.Closed {
		prev := 0.0
		for _, t := range ts {
			out = append(out, [2]float64{prev, t})
			prev = t
		}
		return append(out, [2]float64{prev, 1})
	}
	for i, t := range ts {
		next := ts[0] + 1
		if i+1 < len(ts) {
			next = ts[i+1]
		}
		out = append(out, [2]float64{t, next})
	}
	return out
}

func strokePiece(i int, e *Element, t0, t1 float64, cut bool, p project.Params) Piece {
	pc := Piece{Element: i, Kind: svgimport.Stroke, T0: t0, T1: t1, Width: e.Width}
	mid := (t0 + t1) / 2
	if mid >= 1 {
		mid--
	}
	pc.Anchor = project.Anchor{Element: i, T: mid}
	radius := e.Width/2 + p.Derived().StrokeGrow
	l := e.Length()
	switch {
	case !cut:
		pc.Path, pc.Closed = e.Path, e.Closed
	default:
		a, b := t0, t1
		if l > 0 {
			// A cut at a sharp corner needs no overlap: both round ends already
			// reach it, and extending past would leave a nub.
			w := walker{e: e, p: p, l: l}
			ov := func(t float64) float64 {
				if math.Abs(w.turn(math.Mod(t, 1)*l)) > nubTurnDeg {
					return 0
				}
				return p.Overlap / l
			}
			if e.Closed || t0 > 0 {
				a -= ov(t0)
			}
			if e.Closed || t1 < 1 {
				b += ov(t1)
			}
			if !e.Closed {
				a, b = math.Max(0, a), math.Min(1, b)
			}
		}
		if e.Closed && b-a >= 1 {
			pc.Path, pc.Closed = e.Path, true
		} else {
			pc.Path = e.Sub(a, b)
		}
	}
	pc.Cutout = geom.Stroke(pc.Path, pc.Closed, radius)
	return pc
}

func fillPieces(i int, e *Element, cuts [][2]geom.Pt, p project.Params) []Piece {
	grow := p.Derived().FillGrow
	var cores []geom.Polygon
	if len(cuts) == 0 {
		cores = e.Region.Polygons()
	} else {
		var strips []geom.Region
		for _, c := range cuts {
			strips = append(strips, geom.Stroke(geom.Path{c[0], c[1]}, false, kerf))
		}
		for _, poly := range geom.Difference(e.Region, geom.Union(strips...)).Polygons() {
			if poly.Region().Area() > 0.01 {
				cores = append(cores, poly)
			}
		}
	}
	out := make([]Piece, 0, len(cores))
	for _, c := range cores {
		core := c.Region()
		region := core
		if len(cuts) > 0 {
			region = overlapped(core, e.Region, cuts, p.Overlap)
		}
		at := InteriorPoint(core)
		out = append(out, Piece{
			Element: i, Kind: svgimport.Fill, Region: region, core: core,
			Anchor: project.Anchor{Element: i, P: &at}, // paper frame until Pieces converts it
			Cutout: geom.Offset(region, grow),
		})
	}
	return out
}

// overlapped extends a fill piece by depth across each cut that bounds it,
// staying within the whole shape. The extension runs straight out from the cut
// face: growing the piece in every direction would spread it along whatever it
// was cut from, as a head wider than the piece.
func overlapped(core, whole geom.Region, cuts [][2]geom.Pt, depth float64) geom.Region {
	// reach crosses the kerf and then goes depth into the other side. inset
	// makes the extension share area, not just an edge, with the piece.
	reach, inset := depth+2*kerf, kerf
	onCut := func(q geom.Pt) bool {
		return slices.ContainsFunc(cuts, func(c [2]geom.Pt) bool {
			return geom.SegmentDist(q, c[0], c[1]) < kerf+0.002
		})
	}
	var faces []geom.Region
	for _, ring := range core {
		for i, a := range ring {
			b := ring[(i+1)%len(ring)]
			d := b.Sub(a)
			if d.Len() == 0 || !onCut(a) || !onCut(b) || !onCut(a.Lerp(b, 0.5)) {
				continue
			}
			// Rings run with the material on their left, so this points out.
			out := geom.Pt{X: d.Y, Y: -d.X}.Mul(1 / d.Len())
			faces = append(faces, geom.Region{{
				a.Add(out.Mul(reach)), b.Add(out.Mul(reach)),
				b.Sub(out.Mul(inset)), a.Sub(out.Mul(inset)),
			}})
		}
	}
	grown := geom.Union(core, geom.Intersect(geom.Union(faces...), whole))
	// Another part of the shape within reach is not part of this piece.
	at := InteriorPoint(core)
	for _, poly := range grown.Polygons() {
		if r := poly.Region(); r.Contains(at) {
			return r
		}
	}
	return core
}

// InteriorPoint returns a point well inside the region.
func InteriorPoint(r geom.Region) geom.Pt {
	b := r.Bounds()
	best, width := b.Center(), -1.0
	for _, f := range []float64{0.5, 0.31, 0.69, 0.17, 0.83, 0.05, 0.95} {
		y := b.Min.Y + f*b.Size().Y
		var xs []float64
		for _, ring := range r {
			for i, a := range ring {
				c := ring[(i+1)%len(ring)]
				if (a.Y > y) != (c.Y > y) {
					xs = append(xs, a.X+(y-a.Y)/(c.Y-a.Y)*(c.X-a.X))
				}
			}
		}
		slices.Sort(xs)
		for i := 0; i+1 < len(xs); i += 2 {
			if w := xs[i+1] - xs[i]; w > width*1.2 {
				best, width = geom.Pt{X: (xs[i] + xs[i+1]) / 2, Y: y}, w
			}
		}
	}
	return best
}

// Pieces applies the project's cuts to the placed elements.
func Pieces(els []Element, proj *project.Project) []Piece {
	strokeCuts := map[int][]float64{}
	for _, c := range proj.StrokeCuts {
		strokeCuts[c.Element] = append(strokeCuts[c.Element], c.T)
	}
	fillCuts := map[int][][2]geom.Pt{}
	for _, c := range proj.FillCuts {
		fillCuts[c.Element] = append(fillCuts[c.Element],
			[2]geom.Pt{proj.Transform.Apply(c.A), proj.Transform.Apply(c.B)})
	}
	var out []Piece
	for i := range els {
		e := &els[i]
		if e.Kind == svgimport.Fill {
			for _, pc := range fillPieces(i, e, fillCuts[i], proj.Params) {
				src := proj.Transform.Invert(*pc.Anchor.P)
				pc.Anchor.P = &src
				out = append(out, pc)
			}
			continue
		}
		cuts := strokeCuts[i]
		bounds := strokeBounds(e, cuts)
		cut := len(bounds) > 1 || (e.Closed && len(cuts) > 0)
		for _, b := range bounds {
			out = append(out, strokePiece(i, e, b[0], b[1], cut, proj.Params))
		}
	}
	markHidden(out, proj)
	return out
}

// find returns the index of the piece an anchor refers to, or -1.
func find(pieces []Piece, a project.Anchor, t project.Transform) int {
	best, bestD := -1, math.Inf(1)
	for k, pc := range pieces {
		if pc.Element != a.Element {
			continue
		}
		if pc.Kind == svgimport.Stroke {
			if a.P != nil {
				continue
			}
			u := a.T
			if u < pc.T0-1e-9 {
				u++
			}
			if u >= pc.T0-1e-9 && u <= pc.T1+1e-9 {
				return k
			}
			continue
		}
		if a.P == nil {
			continue
		}
		q := t.Apply(*a.P)
		if pc.core.Contains(q) {
			return k
		}
		// The anchor may sit on a cut line: take the nearest piece.
		probe := geom.Region{geom.Circle(q, 0.02, 8)}
		if d := geom.Distance(probe, pc.core); d < bestD {
			best, bestD = k, d
		}
	}
	return best
}

// Group is a numbered segment resolved against the current pieces.
type Group struct {
	Pieces []int
	Cutout geom.Region
}

// Assign resolves the project's segments against the pieces. It returns the
// segments in canonical form (one anchor per piece, empty segments removed,
// unclaimed pieces appended as new segments) with the matching groups. Hidden
// pieces are in none.
func Assign(pieces []Piece, segs []project.Segment, t project.Transform) ([]project.Segment, []Group) {
	owner := make([]bool, len(pieces))
	for k := range pieces {
		owner[k] = pieces[k].Hidden
	}
	outS := []project.Segment{}
	var outG []Group
	add := func(s project.Segment, ks []int) {
		g := Group{Pieces: ks}
		var cuts []geom.Region
		s.Anchors = nil
		for _, k := range ks {
			s.Anchors = append(s.Anchors, pieces[k].Anchor)
			cuts = append(cuts, pieces[k].Cutout)
		}
		g.Cutout = geom.Union(cuts...)
		outS = append(outS, s)
		outG = append(outG, g)
	}
	for _, s := range segs {
		var ks []int
		for _, a := range s.Anchors {
			if k := find(pieces, a, t); k >= 0 && !owner[k] {
				owner[k] = true
				ks = append(ks, k)
			}
		}
		if len(ks) > 0 {
			add(s, ks)
		}
	}
	for k := range pieces {
		if !owner[k] {
			add(project.Segment{}, []int{k})
		}
	}
	return outS, outG
}

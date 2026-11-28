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
	cornerWindow = 1.0 // mm each side used to measure a corner
	nubTurnDeg   = 60  // cuts on sharper turns get no overlap
	maxDepth     = 12
	maxFillCuts  = 60
)

// Suggest replaces the project's cuts and segments with an automatic split.
// Hidden parts stay hidden.
func Suggest(els []Element, proj *project.Project) {
	fills := proj.FillCuts
	proj.StrokeCuts, proj.FillCuts, proj.Segments = nil, nil, nil
	for i := range els {
		if els[i].Kind == svgimport.Stroke {
			for _, t := range splitStroke(&els[i], proj.Params) {
				proj.StrokeCuts = append(proj.StrokeCuts, project.StrokeCut{Element: i, T: t})
			}
		} else {
			for _, c := range splitFill(i, &els[i], proj.Params) {
				proj.FillCuts = append(proj.FillCuts, project.FillCut{
					Element: i, A: proj.Transform.Invert(c[0]), B: proj.Transform.Invert(c[1]),
				})
			}
		}
	}
	keepHidden(els, proj, fills)
	pieces := slices.DeleteFunc(Pieces(els, proj), func(pc Piece) bool { return pc.Hidden })
	for _, g := range merge(pieces, proj.Params) {
		var s project.Segment
		for _, k := range g {
			s.Anchors = append(s.Anchors, pieces[k].Anchor)
		}
		proj.Segments = append(proj.Segments, s)
	}
}

// walker analyses a stroke by arc length. Positions are in millimetres and may
// run past the end of a closed path.
type walker struct {
	e *Element
	p project.Params
	l float64
}

// turn returns the signed change of heading at position s, in degrees,
// measured over a window on each side.
func (w walker) turn(s float64) float64 {
	a, b := s-cornerWindow, s+cornerWindow
	if !w.e.Closed {
		a, b = math.Max(0, a), math.Min(w.l, b)
	}
	p := w.e.At(s / w.l)
	u, v := p.Sub(w.e.At(a/w.l)), w.e.At(b/w.l).Sub(p)
	if u.Len() < 1e-6 || v.Len() < 1e-6 {
		return 0
	}
	return math.Atan2(u.Cross(v), u.Dot(v)) * 180 / math.Pi
}

// corners returns the positions of sharp corners.
func (w walker) corners() []float64 {
	type c struct{ s, a float64 }
	var found []c
	l := w.l
	for i, s := range w.e.cum {
		if w.e.Closed && i == len(w.e.cum)-1 {
			break
		}
		if !w.e.Closed && (s < w.p.MinPiece || s > l-w.p.MinPiece) {
			continue
		}
		if a := math.Abs(w.turn(s)); a > w.p.CornerDeg {
			found = append(found, c{s, a})
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].a > found[j].a })
	var out []float64
	for _, f := range found {
		near := func(s float64) bool {
			d := math.Abs(s - f.s)
			if w.e.Closed {
				d = math.Min(d, l-d)
			}
			return d < w.p.MinPiece
		}
		if !slices.ContainsFunc(out, near) {
			out = append(out, f.s)
		}
	}
	slices.Sort(out)
	return out
}

// bestCut picks a position in [lo, hi], preferring sharp turns near the middle.
func (w walker) bestCut(lo, hi float64) float64 {
	mid := (lo + hi) / 2
	half := math.Max((hi-lo)/2, 1e-9)
	best, score := mid, -math.MaxFloat64
	const n = 40
	for i := range n + 1 {
		s := lo + (hi-lo)*float64(i)/n
		off := (s - mid) / half
		if v := math.Abs(w.turn(s)) - 25*off*off; v > score+1e-9 {
			best, score = s, v
		}
	}
	return best
}

// along returns the range of arc length on path nearest to the region's points.
func along(path geom.Path, r geom.Region) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, ring := range r {
		for _, q := range ring {
			var walked, at float64
			best := math.Inf(1)
			for i := 1; i < len(path); i++ {
				a, b := path[i-1], path[i]
				if d := geom.SegmentDist(q, a, b); d < best {
					t := b.Sub(a)
					f := 0.0
					if l := t.Dot(t); l > 0 {
						f = math.Max(0, math.Min(1, q.Sub(a).Dot(t)/l))
					}
					best, at = d, walked+f*t.Len()
				}
				walked += a.Dist(b)
			}
			lo, hi = math.Min(lo, at), math.Max(hi, at)
		}
	}
	return lo, hi
}

// problem reports whether the stretch [a, b] needs splitting, and the range in
// which to cut it.
func (w walker) problem(a, b float64) (lo, hi float64, bad bool) {
	path := w.e.Sub(a/w.l, b/w.l)
	cutout := geom.Stroke(path, false, w.e.Width/2+w.p.Derived().StrokeGrow)
	// Doubling back leaves a tongue; cut in the stretch that wraps it.
	if tongues := Tongues(cutout, w.p); len(tongues) > 0 {
		lo, hi = along(path, tongues[0])
		return a + lo, a + hi, true
	}
	// Total turning.
	var heading, low, high float64
	var prev geom.Pt
	for i := 1; i < len(path); i++ {
		d := path[i].Sub(path[i-1])
		if d.Len() < 1e-6 {
			continue
		}
		if prev != (geom.Pt{}) {
			heading += math.Atan2(prev.Cross(d), prev.Dot(d)) * 180 / math.Pi
			low, high = math.Min(low, heading), math.Max(high, heading)
		}
		prev = d
	}
	if high-low > w.p.MaxTurnDeg {
		return a + (b-a)*0.3, b - (b-a)*0.3, true
	}
	// Self-intersection that the tests above missed.
	if cutout.HoleCount() > 0 {
		return a + (b-a)*0.3, b - (b-a)*0.3, true
	}
	return 0, 0, false
}

func (w walker) refine(a, b float64, depth int, cuts *[]float64) {
	if depth >= maxDepth || b-a < 2*w.p.MinPiece {
		return
	}
	lo, hi, bad := w.problem(a, b)
	if !bad {
		// Long pieces are hard to pack and give the picture away.
		if b-a <= w.p.MaxPieceLength {
			return
		}
		lo, hi = a+(b-a)*0.35, b-(b-a)*0.35
	}
	lo = math.Max(lo, a+w.p.MinPiece)
	hi = math.Min(hi, b-w.p.MinPiece)
	var c float64
	if lo >= hi {
		c = math.Max(a+w.p.MinPiece, math.Min(b-w.p.MinPiece, (lo+hi)/2))
	} else {
		c = w.bestCut(lo, hi)
	}
	*cuts = append(*cuts, c)
	w.refine(a, c, depth+1, cuts)
	w.refine(c, b, depth+1, cuts)
}

// splitStroke returns cut fractions for one stroke element.
func splitStroke(e *Element, p project.Params) []float64 {
	w := walker{e: e, p: p, l: e.Length()}
	if w.l == 0 {
		return nil
	}
	cuts := w.corners()
	if e.Closed {
		// A loop encloses an island unless the pen swallows its interior.
		if len(cuts) == 0 && geom.Stroke(e.Path, true, e.Width/2+p.Derived().StrokeGrow).HoleCount() == 0 {
			return nil
		}
		switch len(cuts) {
		case 0:
			// Start at the sharpest point.
			start, sharp := 0.0, -1.0
			for i, s := range e.cum[:len(e.cum)-1] {
				if a := math.Abs(w.turn(s)); a > sharp+1 || i == 0 {
					start, sharp = s, a
				}
			}
			cuts = []float64{start, w.bestCut(start+0.35*w.l, start+0.65*w.l)}
		case 1:
			cuts = append(cuts, w.bestCut(cuts[0]+0.35*w.l, cuts[0]+0.65*w.l))
		}
		for i := range cuts {
			cuts[i] = math.Mod(cuts[i], w.l)
		}
		slices.Sort(cuts)
	}
	all := slices.Clone(cuts)
	if e.Closed {
		for i, a := range cuts {
			b := cuts[0] + w.l
			if i+1 < len(cuts) {
				b = cuts[i+1]
			}
			w.refine(a, b, 0, &all)
		}
	} else {
		bounds := append(append([]float64{0}, cuts...), w.l)
		for i := 1; i < len(bounds); i++ {
			w.refine(bounds[i-1], bounds[i], 0, &all)
		}
	}
	for i, s := range all {
		all[i] = math.Mod(s, w.l) / w.l
	}
	slices.Sort(all)
	return all
}

// splitFill returns cut lines (paper frame) that leave no cutout with a hole.
func splitFill(i int, e *Element, p project.Params) [][2]geom.Pt {
	var cuts [][2]geom.Pt
	for range maxFillCuts {
		var hole geom.Path
		var box geom.Rect
		for _, pc := range fillPieces(i, e, cuts, p) {
			for _, ring := range pc.Cutout {
				if a := ring.SignedArea(); a < 0 && (hole == nil || a < hole.SignedArea()) {
					hole, box = ring, pc.Region.Bounds()
				}
			}
		}
		if hole == nil {
			break
		}
		at := InteriorPoint(geom.Region{hole.Reversed()})
		// Reach past the shape so that the line severs it completely.
		m := p.Overlap + 2*p.Derived().FillGrow + 1
		c := [2]geom.Pt{{X: box.Min.X - m, Y: at.Y}, {X: box.Max.X + m, Y: at.Y}}
		if box.Size().X < box.Size().Y {
			// Cut across the narrower direction.
			c = [2]geom.Pt{{X: box.Min.X - m, Y: at.Y}, {X: box.Max.X + m, Y: at.Y}}
		} else {
			c = [2]geom.Pt{{X: at.X, Y: box.Min.Y - m}, {X: at.X, Y: box.Max.Y + m}}
		}
		if slices.Contains(cuts, c) {
			break
		}
		cuts = append(cuts, c)
	}
	return cuts
}

// merge groups small pieces until the target segment count is reached or no
// merge keeps the segments valid. Only pieces whose cutouts connect are joined,
// and never two of one element, which were cut apart for a reason.
func merge(pieces []Piece, p project.Params) [][]int {
	type group struct {
		ks   []int
		cut  geom.Region
		area float64
		box  geom.Rect
	}
	var gs []*group
	for k, pc := range pieces {
		gs = append(gs, &group{[]int{k}, pc.Cutout, pc.Cutout.Area(), pc.Cutout.Bounds()})
	}
	sameElement := func(a, b *group) bool {
		return slices.ContainsFunc(a.ks, func(i int) bool {
			return slices.ContainsFunc(b.ks, func(j int) bool { return pieces[i].Element == pieces[j].Element })
		})
	}
	limit := 0.75 * p.Derived().ArtRadius
	stuck := map[*group]bool{}
	for len(gs) > p.TargetSegments {
		var small *group
		for _, g := range gs {
			if !stuck[g] && (small == nil || g.area < small.area) {
				small = g
			}
		}
		if small == nil {
			break
		}
		var partner *group
		var joined geom.Region
		best := math.Inf(1)
		for _, g := range gs {
			if g == small {
				continue
			}
			box := g.box.Add(small.box.Min).Add(small.box.Max)
			size := math.Max(box.Size().X, box.Size().Y)
			if size > limit || size >= best || sameElement(small, g) || geom.Distance(small.cut, g.cut) > 0 {
				continue
			}
			u := geom.Union(small.cut, g.cut)
			if len(u.Polygons()) > 1 || u.HoleCount() > 0 || len(Tongues(u, p)) > 0 {
				continue
			}
			partner, joined, best = g, u, size
		}
		if partner == nil {
			stuck[small] = true
			continue
		}
		partner.ks = append(partner.ks, small.ks...)
		partner.cut = joined
		partner.area += small.area
		partner.box = partner.box.Add(small.box.Min).Add(small.box.Max)
		delete(stuck, partner)
		gs = slices.DeleteFunc(gs, func(g *group) bool { return g == small })
	}
	out := make([][]int, len(gs))
	for i, g := range gs {
		slices.Sort(g.ks)
		out[i] = g.ks
	}
	slices.SortFunc(out, func(a, b []int) int { return a[0] - b[0] })
	return out
}

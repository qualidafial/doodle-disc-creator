package segment

import (
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// minTouch is how close, in millimetres, the end of a stroke must come to
// another to join it, however thin they are.
const minTouch = 0.1

// Cut adds cuts to the project's split and divides the numbers they sever:
// where the strokes of one number that were joined no longer are, each part
// beyond the first gets a number of its own. Parts still joined some other way,
// as round a loop, stay together, as do pieces that were never joined. The
// halves of a cut filled shape get a number each. A new number is listed after
// the one it came off, with its rotation. proj.Segments must be in
// canonical form, and els the elements placed for it.
func Cut(els []Element, proj *project.Project, strokes []project.StrokeCut, fills []project.FillCut) {
	before := Pieces(els, proj)
	was := joins(els, before, proj.StrokeCuts)
	proj.StrokeCuts = append(proj.StrokeCuts, strokes...)
	proj.FillCuts = append(proj.FillCuts, fills...)
	after := Pieces(els, proj)
	now := joins(els, after, proj.StrokeCuts)

	// from is the piece that each new piece was part of.
	from := make([]int, len(after))
	for k, pc := range after {
		from[k] = find(before, pc.Anchor, proj.Transform)
	}
	// claimed marks the filled pieces that some number's anchor still names.
	claimed := map[int]bool{}
	for _, s := range inOrder(proj.Segments, proj.Suppressed) {
		for _, a := range s.Anchors {
			if a.P != nil {
				claimed[find(after, a, proj.Transform)] = true
			}
		}
	}
	// divide gives a number's anchors after the cuts, and those of the numbers
	// that split off it.
	divide := func(anchors []project.Anchor) (kept []project.Anchor, off [][]project.Anchor) {
		own := map[int]bool{}
		for _, a := range anchors {
			if a.P != nil {
				kept = append(kept, a)
			}
			if k := find(before, a, proj.Transform); k >= 0 {
				own[k] = true
			}
		}
		var members []int
		for k := range after {
			if after[k].Kind == svgimport.Stroke && own[from[k]] {
				members = append(members, k)
			}
		}
		old := components(was, func(k int) bool { return own[k] })
		part := components(now, func(k int) bool { return after[k].Kind == svgimport.Stroke && own[from[k]] })
		var order []int                    // parts, by their first piece
		held := map[int][]project.Anchor{} // by part
		home := map[int]int{}              // the old component of each part
		for _, k := range members {
			c := part(k)
			if held[c] == nil {
				order = append(order, c)
				home[c] = old(from[k])
			}
			held[c] = append(held[c], after[k].Anchor)
		}
		stayed := map[int]bool{} // old components whose first part is placed
		for _, c := range order {
			if stayed[home[c]] {
				off = append(off, held[c])
				continue
			}
			stayed[home[c]] = true
			kept = append(kept, held[c]...)
		}
		// Of a cut filled shape, the half the anchor is in stays.
		for k, pc := range after {
			if pc.Kind == svgimport.Fill && own[from[k]] && !claimed[k] {
				claimed[k] = true
				off = append(off, []project.Anchor{pc.Anchor})
			}
		}
		return kept, off
	}

	var shown []project.Segment
	var gone []project.Suppressed
	for _, r := range inOrder(proj.Segments, proj.Suppressed) {
		kept, off := divide(r.Anchors)
		r.Anchors = kept
		parts := []project.Segment{r.Segment}
		for _, a := range off {
			// The new number starts where the one it came off is.
			s := project.Segment{Anchors: a, Labels: slices.Clone(r.Labels)}
			if r.Angle != nil {
				angle := *r.Angle
				s.Angle = &angle
			}
			parts = append(parts, s)
		}
		for _, s := range parts {
			if r.suppressed {
				gone = append(gone, project.Suppressed{Segment: s, At: len(shown) + len(gone)})
			} else {
				shown = append(shown, s)
			}
		}
	}
	proj.Segments, proj.Suppressed = shown, gone
}

// joins lists the pairs of stroke pieces that meet end to end, or where the end
// of one touches the side of another. Pieces never join at a cut: neither the
// two halves of a stroke, nor another stroke whose end meets it there.
func joins(els []Element, pieces []Piece, cuts []project.StrokeCut) [][2]int {
	cutAt := func(i int, t float64) bool {
		return slices.ContainsFunc(cuts, func(c project.StrokeCut) bool {
			if c.Element != i {
				return false
			}
			d := math.Abs(c.T - t)
			if els[i].Closed {
				d -= math.Floor(d)
				d = math.Min(d, 1-d)
			}
			return d < 1e-6
		})
	}
	var out [][2]int
	for i := range els {
		e := &els[i]
		if e.Kind != svgimport.Stroke || e.Closed {
			continue
		}
		for _, end := range []float64{0, 1} {
			if cutAt(i, end) {
				continue
			}
			k := find(pieces, project.Anchor{Element: i, T: end}, project.Transform{})
			q := e.At(end)
			for j := range els {
				o := &els[j]
				if o.Kind != svgimport.Stroke {
					continue
				}
				reach := math.Max(minTouch, (e.Width+o.Width)/2)
				var t, d float64
				if j == i {
					// A stroke meets itself only where its two ends do.
					if e.Length() <= 2*reach {
						continue
					}
					t, d = 1-end, q.Dist(e.At(1-end))
				} else {
					t, d = o.nearest(q)
				}
				if d > reach || cutAt(j, t) {
					continue
				}
				if m := find(pieces, project.Anchor{Element: j, T: t}, project.Transform{}); k >= 0 && m >= 0 {
					out = append(out, [2]int{k, m})
				}
			}
		}
	}
	return out
}

// nearest returns the fraction of the stroke's length at its point closest to
// q, and the distance there.
func (e *Element) nearest(q geom.Pt) (t, d float64) {
	d = q.Dist(e.Path[0])
	l := e.Length()
	for i := 1; i < len(e.cum); i++ {
		a, b := e.Path[i-1], e.Path[i%len(e.Path)]
		if near := geom.SegmentDist(q, a, b); near < d {
			v := b.Sub(a)
			f := 0.0
			if s := v.Dot(v); s > 0 {
				f = math.Max(0, math.Min(1, q.Sub(a).Dot(v)/s))
			}
			t, d = (e.cum[i-1]+f*(e.cum[i]-e.cum[i-1]))/l, near
		}
	}
	return t, d
}

// components returns a function naming the connected component of a piece,
// going by the joins between members.
func components(joins [][2]int, member func(int) bool) func(int) int {
	up := map[int]int{}
	root := func(k int) int {
		for {
			next, ok := up[k]
			if !ok {
				return k
			}
			k = next
		}
	}
	for _, j := range joins {
		if member(j[0]) && member(j[1]) {
			if a, b := root(j[0]), root(j[1]); a != b {
				up[a] = b
			}
		}
	}
	return root
}

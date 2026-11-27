package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// When numbers run in order around the disc, which segment gets which number is
// only known once the rotations are chosen. So the search reserves the room of
// the longest number for every segment; any numbering then fits, and shorter
// numbers move within their room toward their cutouts.

// compareItems orders items by their shape and lock, whatever they are
// numbered.
func compareItems(a, b Item) int {
	x, y := a.Cutout.Bounds(), b.Cutout.Bounds()
	angle := func(it Item) float64 {
		if it.Angle == nil {
			return -1
		}
		return *it.Angle
	}
	return cmp.Or(
		cmp.Compare(x.Min.X, y.Min.X), cmp.Compare(x.Min.Y, y.Min.Y),
		cmp.Compare(x.Max.X, y.Max.X), cmp.Compare(x.Max.Y, y.Max.Y),
		cmp.Compare(a.Cutout.Area(), b.Cutout.Area()),
		cmp.Compare(angle(a), angle(b)))
}

// number assigns numbers by rotation and moves each into place. The search must
// have reserved room for number longest beside every cutout.
func (r *Result) number(items []Item, longest int, p project.Params) {
	r.Order = make([]int, len(items))
	for i := range r.Order {
		r.Order[i] = i
	}
	// A larger disc rotation puts the rim number farther clockwise.
	slices.SortStableFunc(r.Order, func(a, b int) int {
		return cmp.Compare(r.Placements[a].Angle, r.Placements[b].Angle)
	})
	for k, i := range r.Order {
		for part, poly := range items[i].Cutout.Polygons() {
			at := &r.Placements[i].Labels[part]
			*at = fitNumber(k+1, longest, *at, poly.Region(), p)
		}
	}
}

// InOrder returns the items and their placements in number order: the first of
// each belongs to number 1.
func (r *Result) InOrder(items []Item) ([]Item, []Placement) {
	if r.Order == nil {
		return items, r.Placements
	}
	outI, outP := make([]Item, len(items)), make([]Placement, len(items))
	for k, i := range r.Order {
		outI[k], outP[k] = items[i], r.Placements[i]
	}
	return outI, outP
}

// fitNumber places number n inside the room reserved at at for the longer number
// longest, no farther from the cutout than that room is.
func fitNumber(n, longest int, at geom.Pt, cutout geom.Region, p project.Params) geom.Pt {
	s := numberStyle(p)
	have, _ := s.Size(n)
	room, _ := s.Size(longest)
	slack := (room - have) / 2
	if slack <= 0 {
		return at
	}
	// Digits are all as wide, so the number can slide along the room to cover
	// whichever point of it is nearest the cutout.
	near := closestPoint(CutoutNumberBox(longest, at, p), cutout)
	rot := textRotation(p)
	x := math.Max(-slack, math.Min(slack, near.Sub(at).Rotate(-rot).X))
	return at.Add(geom.Pt{X: x}.Rotate(rot))
}

// closestPoint returns the point on the outline of a nearest to b, which must
// not overlap it.
func closestPoint(a, b geom.Region) geom.Pt {
	var best geom.Pt
	least := math.Inf(1)
	try := func(onA, onB geom.Pt) {
		if d := onA.Dist(onB); d < least {
			best, least = onA, d
		}
	}
	// project returns the point of segment uv nearest q.
	project := func(q, u, v geom.Pt) geom.Pt {
		d := v.Sub(u)
		if l := d.Dot(d); l > 0 {
			return u.Lerp(v, math.Max(0, math.Min(1, q.Sub(u).Dot(d)/l)))
		}
		return u
	}
	for _, ra := range a {
		for i, u := range ra {
			v := ra[(i+1)%len(ra)]
			for _, rb := range b {
				for j, q := range rb {
					try(project(q, u, v), q)
					try(u, project(u, q, rb[(j+1)%len(rb)]))
				}
			}
		}
	}
	return best
}

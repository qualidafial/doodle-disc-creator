package layout

import (
	"fmt"
	"math"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// Cutouts and their numbers may reach past the inner art area into the band of
// the rim numbers. There they must keep the number gap from the rim mark of
// every segment: its number, underline, tick and arrows. Turning a segment
// turns its cutouts and its rim mark together, so against its own mark a cutout
// either always fits or never does, while another segment's mark excludes some
// rotations of one relative to the other.
//
// Inside the inner area a rim mark is always at least the number gap away, so
// nothing there needs testing, and drawings that stay inside lay out as if the
// band did not exist.

// inBand reports whether a shape reaches into the rim number band.
func inBand(r geom.Region, p project.Params) bool {
	return r.MaxRadius() > p.Derived().ArtRadius+0.01
}

// rimWidths lists one number of each width that segment i of n may receive.
func rimWidths(i, n int, p project.Params) []int {
	if !p.NumbersInOrder {
		return []int{i + 1}
	}
	var out []int
	for k := 1; k <= n; k *= 10 {
		out = append(out, k)
	}
	return out
}

// rimRoom is the area that the rim mark of segment i of n may cover, whichever
// of the numbers open to it it receives. A shorter number draws its arrows
// closer in, so the longest number's area alone would not do.
func rimRoom(i, n, parts int, p project.Params) geom.Region {
	var all []geom.Region
	for _, k := range rimWidths(i, n, p) {
		all = append(all, rimBoxes(k, parts, p))
	}
	return geom.Union(all...)
}

// meetsRim reports whether a shape comes closer than the number gap to a rim
// mark.
func meetsRim(shape, mark geom.Region, p project.Params) bool {
	return geom.Distance(shape, mark) < p.NumberGap-tol
}

// innermost is the least distance of a region's outline from the disc centre.
func innermost(r geom.Region) float64 {
	least := math.Inf(1)
	for _, ring := range r {
		for i, a := range ring {
			least = math.Min(least, geom.SegmentDist(geom.Pt{}, a, ring[(i+1)%len(ring)]))
		}
	}
	return least
}

// Messages about a segment and its own rim mark.
const (
	ownRimMessage  = "segment %d runs into its own rim number, tick or arrow, which turn with it, so it fits at no angle; add a cut there, or move or scale the drawing"
	ownRoomMessage = "segment %d runs into the room kept for its own rim number, which numbering around the disc makes as wide as the longest; add a cut there, move or scale the drawing, or turn that numbering off"
)

// alwaysOwnRim reports whether segment i of n runs into its own rim mark
// whichever number it receives, and where.
func alwaysOwnRim(cutout geom.Region, i, n int, p project.Params) (geom.Region, bool) {
	if !inBand(cutout, p) {
		return nil, false
	}
	parts := len(cutout.Polygons())
	var area geom.Region
	for _, k := range rimWidths(i, n, p) {
		mark := rimBoxes(k, parts, p)
		if !meetsRim(cutout, mark, p) {
			return nil, false
		}
		area = geom.Union(area, geom.Intersect(cutout, geom.Offset(mark, p.NumberGap)))
	}
	return area, true
}

// CheckRim reports the segments that cannot be placed at all because they run
// into their own rim mark. The areas at fault are in the paper frame.
func CheckRim(items []Item, p project.Params) []segment.Issue {
	var out []segment.Issue
	for i, it := range items {
		if area, never := alwaysOwnRim(it.Cutout, i, len(items), p); never {
			out = append(out, segment.Issue{Level: segment.Error, Code: "own-rim", Segment: i + 1,
				Message: fmt.Sprintf(ownRimMessage, i+1), Region: area})
		}
	}
	return out
}

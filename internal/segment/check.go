package segment

import (
	"fmt"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Level grades an issue. Errors block export.
type Level string

const (
	Error   Level = "error"
	Warning Level = "warning"
)

// Issue is a problem with a segment or the layout.
type Issue struct {
	Level   Level       `json:"level"`
	Code    string      `json:"code"`
	Segment int         `json:"segment"` // 1-based number; 0 for the whole disc
	Message string      `json:"message"`
	Region  geom.Region `json:"region,omitempty"` // paper frame
	// Other is the second segment of a conflict between two, or zero.
	Other int `json:"other,omitempty"`
	// Near lists the segments next to a problem of the whole disc.
	Near []int `json:"near,omitempty"`
	// Disc is the area at fault on the disc, for problems of a layout.
	Disc geom.Region `json:"disc,omitempty"` // disc frame
}

// thinWeb reports whether two separate cutouts of one segment come closer than
// the minimum web.
func thinWeb(cutout geom.Region, p project.Params) bool {
	parts := cutout.Polygons()
	for i := range parts {
		for j := range i {
			if geom.Distance(parts[i].Region(), parts[j].Region()) < p.MinWeb-0.01 {
				return true
			}
		}
	}
	return false
}

// Check validates each segment on its own.
func Check(groups []Group, p project.Params) []Issue {
	var out []Issue
	reach := p.Derived().CutRadius
	for i, g := range groups {
		n := i + 1
		var holes geom.Region
		for _, ring := range g.Cutout {
			if ring.SignedArea() < 0 {
				holes = append(holes, ring.Reversed())
			}
		}
		if len(holes) > 0 {
			out = append(out, Issue{Level: Error, Code: "island", Segment: n,
				Message: fmt.Sprintf("segment %d encloses material that would fall out; add a cut or separate its pieces", n), Region: holes})
		}
		for _, r := range Tongues(g.Cutout, p) {
			out = append(out, Issue{Level: Warning, Code: "fragile", Segment: n,
				Message: fmt.Sprintf("segment %d wraps a long narrow tongue that may break; add a cut at its tip", n), Region: r})
		}
		if thinWeb(g.Cutout, p) {
			out = append(out, Issue{Level: Warning, Code: "web", Segment: n,
				Message: fmt.Sprintf("segment %d has cutouts less than %g mm apart", n, p.MinWeb)})
		}
		if r := g.Cutout.MaxRadius(); r > reach+0.01 {
			out = append(out, Issue{Level: Error, Code: "outside", Segment: n,
				Message: fmt.Sprintf("segment %d reaches radius %.1f mm, beyond the %.1f mm that cutouts may reach; move or scale the drawing", n, r, reach),
				Region:  geom.Difference(g.Cutout, geom.Region{geom.Circle(geom.Pt{}, reach, 360)})})
		}
	}
	return out
}

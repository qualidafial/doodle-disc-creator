package layout

import (
	"errors"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// arc is a cutout along a circle about the disc centre.
func arc(radius, from, span float64) geom.Region {
	var path geom.Path
	for k := range 41 {
		path = append(path, geom.Pt{X: radius}.Rotate(from+span*float64(k)/40))
	}
	return geom.Stroke(path, false, 1)
}

// excluded is two segments such that no angle suits one pair of their arcs
// without breaking the other, although neither radius is overfull.
func excluded() []Item {
	return []Item{
		{Cutout: geom.Union(arc(15, 0, 170), arc(30, 350, 1))},
		{Cutout: geom.Union(arc(15, 0, 1), arc(30, 0, 170))},
	}
}

// An excluded pair is reported without searching.
func TestExcludedPair(t *testing.T) {
	var searched bool
	_, err := Solve(excluded(), project.Defaults(), 1, func(format string, _ ...any) {
		searched = searched || strings.Contains(format, "restarts solved")
	})
	var f *Failure
	if !errors.As(err, &f) || !strings.Contains(f.Message, "segments 1 and 2 cannot both fit") {
		t.Fatalf("got %v", err)
	}
	if f.Demand.Peak > 1 || searched {
		t.Errorf("peak demand %.2f, searched %v", f.Demand.Peak, searched)
	}
}

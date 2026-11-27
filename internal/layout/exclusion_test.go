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

// No angle suits one pair of arcs without breaking the other, although neither
// radius is overfull. That is reported without searching.
func TestExcludedPair(t *testing.T) {
	items := []Item{
		{Cutout: geom.Union(arc(15, 0, 170), arc(30, 350, 1))},
		{Cutout: geom.Union(arc(15, 0, 1), arc(30, 0, 170))},
	}
	var searched bool
	_, err := Solve(items, project.Defaults(), 1, func(format string, _ ...any) {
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

func TestLockedCollision(t *testing.T) {
	angle := 40.0
	items := []Item{
		{Cutout: arc(20, 0, 60), Angle: &angle},
		{Cutout: arc(20, 20, 60), Angle: &angle},
	}
	_, err := Solve(items, project.Defaults(), 1, nil)
	if err == nil || !strings.Contains(err.Error(), "locked segments 1 and 2 collide") {
		t.Fatalf("got %v", err)
	}
	items[1].Angle = nil
	if _, err := Solve(items, project.Defaults(), 1, nil); err != nil {
		t.Fatal(err)
	}
}

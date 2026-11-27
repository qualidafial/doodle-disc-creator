package pipeline

import (
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// A segment of a failed layout shows where it can go, and turning it to such an
// angle repairs the layout.
func TestClearanceRepairs(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Clearance(0); err == nil {
		t.Error("clearance without a layout")
	}
	lockTogether(s, 30)
	_, err = s.Layout()
	kept(t, s, err)
	if _, err := s.Clearance(3); err == nil {
		t.Error("clearance of a missing segment")
	}
	i := lockedNumbers(s)[0] - 1
	free, err := s.Clearance(i)
	if err != nil {
		t.Fatal(err)
	}
	// The middle clear angle; the other of the pair is at 30°.
	var open []float64
	for k, ok := range free {
		if ok {
			open = append(open, float64(k)*360/float64(len(free)))
		}
	}
	if len(open) == 0 || free[len(free)*30/360] {
		t.Fatalf("%d clear angles; at 30°: %v", len(open), free[len(free)*30/360])
	}
	a := open[len(open)/2]
	s.Project.Segments[i].Angle = &a
	s.derive()
	s.Adjust()
	if !s.Laid {
		t.Errorf("turned to %g: %+v", a, s.Issues)
	}
	if !slices.ContainsFunc(s.Project.Segments, func(sg project.Segment) bool { return sg.Locked && *sg.Angle == a }) {
		t.Errorf("the lock at %g is gone: %+v", a, s.Project.Segments)
	}
}

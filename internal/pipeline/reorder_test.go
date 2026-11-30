package pipeline

import (
	"reflect"
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Shapes that trade numbers in a layout keep them, with the rotations staying
// with the numbers, also where two numbers share one.
func TestShapesTradeNumbers(t *testing.T) {
	s, err := New(load(t, "face.svg"), project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	trade := func(from, to int) {
		t.Helper()
		var angles []float64
		var want [][]project.Anchor
		for _, sg := range s.Project.Segments {
			angles = append(angles, *sg.Angle)
			want = append(want, sg.Anchors)
		}
		moved := want[from]
		want = slices.Insert(slices.Delete(want, from, from+1), to, moved)
		// As the UI does: the segments move and the rotations stay put.
		sg := s.Project.Segments[from]
		s.Project.Segments = slices.Insert(slices.Delete(s.Project.Segments, from, from+1), to, sg)
		for i, a := range angles {
			s.Project.Segments[i].Angle = &a
		}
		s.derive()
		s.Adjust()
		for i, sg := range s.Project.Segments {
			if *sg.Angle != angles[i] || !reflect.DeepEqual(sg.Anchors, want[i]) {
				t.Errorf("moving %d to %d: number %d has rotation %v and anchors %v, want %v and %v",
					from+1, to+1, i+1, *sg.Angle, sg.Anchors, angles[i], want[i])
			}
		}
	}
	last := len(s.Project.Segments) - 1
	trade(0, last)
	trade(last, 1)
	shared := *s.Project.Segments[0].Angle
	s.Project.Segments[1].Angle = &shared
	s.Adjust()
	trade(0, 1)
	trade(1, 0)
}

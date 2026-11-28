package pipeline

import (
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

func TestSuppressKeepsLayout(t *testing.T) {
	// Three bars, far from needing the whole disc.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` +
		`<path fill="none" stroke="black" d="M-15 -20H15M-15 12H15M-15 28H15"/></svg>`
	s, err := New(svg, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	// One number to a bar.
	s.Project.StrokeCuts, s.Project.Segments = nil, nil
	s.derive()
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	angles := func() (out []float64) {
		for _, sg := range s.Project.Segments {
			out = append(out, *sg.Angle)
		}
		return out
	}
	laid := angles()
	if len(laid) != 3 {
		t.Fatalf("%d segments, want 3", len(laid))
	}
	// The parts of the second number.
	var parts []project.Hidden
	for _, k := range s.Groups[1].Pieces {
		parts = append(parts, s.Pieces[k].HiddenPart(s.Project.Transform))
	}

	s.Project.Hidden = parts
	s.derive()
	s.Adjust()
	if want := []float64{laid[0], laid[2]}; !s.Laid || !slices.Equal(angles(), want) {
		t.Fatalf("suppressed: laid %v, rotations %v, want %v: %v", s.Laid, angles(), want, errorsIn(s.Issues))
	}

	// Back it comes to where it was.
	s.Project.Hidden = nil
	s.derive()
	s.Adjust()
	if !s.Laid || !slices.Equal(angles(), laid) {
		t.Fatalf("restored: laid %v, rotations %v, want %v: %v", s.Laid, angles(), laid, errorsIn(s.Issues))
	}

	// Should its old rotation be taken, it finds another and turns nothing else.
	s.Project.Hidden = parts
	s.derive()
	s.Adjust()
	s.Project.Suppressed[0].Angle = s.Project.Segments[0].Angle
	s.Project.Hidden = nil
	s.derive()
	s.Adjust()
	now := angles()
	if !s.Laid || !slices.Contains(now, laid[0]) || !slices.Contains(now, laid[2]) || len(now) != 3 {
		t.Fatalf("old rotation taken: laid %v, rotations %v: %v", s.Laid, now, errorsIn(s.Issues))
	}
}

func errorsIn(issues []segment.Issue) (out []string) {
	for _, i := range issues {
		if i.Level == segment.Error {
			out = append(out, i.Message)
		}
	}
	return out
}

package pipeline

import (
	"errors"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// A number may hold pieces that do not touch while the split is edited, but it
// then blocks both a valid layout and export, until pieces that connect them
// join it.
func TestNumberInSeparateParts(t *testing.T) {
	// Two lines apart, and a third that crosses both.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" fill="none" stroke="black">` +
		`<path d="M30 40H70"/><path d="M30 60H70"/><path d="M50 35V65"/></svg>`
	p := project.Defaults()
	p.TargetSegments, p.MaxPieceLength = 3, 1000
	s, err := New(svg, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Groups) != 3 {
		t.Fatalf("segments = %d", len(s.Groups))
	}
	apart := func() bool {
		for _, i := range s.Issues {
			if i.Code == "apart" {
				return i.Level == segment.Error && i.Segment == 1 && len(i.Region) > 0
			}
		}
		return false
	}
	merge := func(from int) {
		segs := s.Project.Segments
		segs[0].Anchors = append(segs[0].Anchors, segs[from].Anchors...)
		s.Project.Segments = append(segs[:from], segs[from+1:]...)
		s.Project.ClearLayout()
		s.derive()
	}
	merge(1)
	if !apart() {
		t.Fatalf("no error for separate parts: %+v", s.Issues)
	}
	var failed *LayoutError
	if _, err := s.Layout(); !errors.As(err, &failed) || !strings.Contains(err.Error(), "separate parts") {
		t.Fatalf("layout: %v", err)
	}
	if _, err := s.Plate(); err == nil || !strings.Contains(err.Error(), "separate parts") {
		t.Fatalf("export: %v", err)
	}
	merge(1)
	if apart() {
		t.Fatalf("connected parts still reported: %+v", s.Issues)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plate(); err != nil {
		t.Fatal(err)
	}
}

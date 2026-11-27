package pipeline

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"doodledisc/internal/geom"
	"doodledisc/internal/mesh"
	"doodledisc/internal/project"
	"doodledisc/internal/segment"
)

// sideLines has strokes at the left and right of the drawing, which import
// centres on the disc.
const sideLines = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
<g fill="none" stroke="black"><path d="M20 40V60"/><path d="M23 40V60"/><path d="M80 40V60"/></g></svg>`

// resize scales the drawing about the disc centre and turns it.
func resize(s *State, k, turn float64) {
	t := &s.Project.Transform
	d := geom.Pt{X: t.DX, Y: t.DY}.Mul(k).Rotate(turn - t.RotateDeg)
	t.Scale, t.DX, t.DY, t.RotateDeg = t.Scale*k, d.X, d.Y, turn
	s.Project.ClearLayout()
	s.derive()
}

func reach(s *State) (r float64) {
	for _, g := range s.Groups {
		r = max(r, g.Cutout.MaxRadius())
	}
	return r
}

// Art sized into the rim band lays out and exports; import and auto-fit stay
// inside the inner area.
func TestRimBandArt(t *testing.T) {
	p := project.Defaults()
	p.DirectionArrows = true
	s, err := New(sideLines, p)
	if err != nil {
		t.Fatal(err)
	}
	l := p.Derived()
	if r := reach(s); r > l.ArtRadius {
		t.Fatalf("imported art reaches %.1f", r)
	}
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	if r := reach(s); r > l.ArtRadius {
		t.Fatalf("auto-fit art reaches %.1f", r)
	}

	s, _ = New(sideLines, p)
	resize(s, 1.1, 0)
	if r := reach(s); r <= l.BandInner || r > l.CutRadius {
		t.Fatalf("the enlarged art reaches %.1f", r)
	}
	if slices.ContainsFunc(s.Issues, func(i segment.Issue) bool { return i.Level == segment.Error }) {
		t.Fatalf("%+v", s.Issues)
	}
	if _, err := s.Layout(); err != nil || !s.Laid {
		t.Fatalf("%v %+v", err, s.Issues)
	}
	plate, err := s.Plate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mesh.Build(plate); err != nil {
		t.Fatal(err)
	}
	if again := reopen(t, s); !again.Laid {
		t.Errorf("reopened: %+v", again.Issues)
	}

	// Past the rim reserve it is refused.
	resize(s, 1.1, 0)
	if _, err := s.Layout(); err == nil || !strings.Contains(err.Error(), "that cutouts may reach") {
		t.Errorf("got %v", err)
	}
}

// Turned to the top, the same art runs into the rim marks at the marker, which
// turn with it.
func TestOwnRimMarkIsReported(t *testing.T) {
	s, err := New(sideLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	resize(s, 1.1, 90)
	var blamed []segment.Issue
	for _, i := range s.Issues {
		if i.Code == "own-rim" {
			blamed = append(blamed, i)
		}
	}
	if len(blamed) == 0 || blamed[0].Level != segment.Error || blamed[0].Region.Area() <= 0 ||
		!strings.Contains(blamed[0].Message, "add a cut") {
		t.Fatalf("issues: %+v", s.Issues)
	}
	_, err = s.Layout()
	var failed *LayoutError
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "fix this before laying out: segment") ||
		!strings.Contains(err.Error(), "its own rim number") {
		t.Fatalf("got %v", err)
	}
	// A layout is still shown, with the segment at fault marked.
	if !s.Placed || s.Laid || !slices.ContainsFunc(layoutErrors(s), func(i segment.Issue) bool { return i.Code == "layout-rim-cut" }) {
		t.Errorf("placed %v, laid %v: %+v", s.Placed, s.Laid, s.Issues)
	}
	if _, err := s.Plate(); err == nil {
		t.Error("exported")
	}
}

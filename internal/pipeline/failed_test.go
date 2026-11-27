package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"doodledisc/internal/geom"
	"doodledisc/internal/layout"
	"doodledisc/internal/project"
	"doodledisc/internal/segment"
)

// threeLines has two strokes so close that they collide at equal rotations, and
// a third well away from them. There is room to spare.
const threeLines = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
<g fill="none" stroke="black"><path d="M40 20H60"/><path d="M40 21H60"/><path d="M40 80H60"/></g></svg>`

// lockTogether locks the first two segments at the same rotation.
func lockTogether(s *State, angle float64) {
	for i := range 2 {
		a := angle
		s.Project.Segments[i].Angle, s.Project.Segments[i].Locked = &a, true
	}
	s.derive()
}

func lockedNumbers(s *State) (out []int) {
	for i, sg := range s.Project.Segments {
		if sg.Locked {
			out = append(out, i+1)
		}
	}
	return out
}

func layoutErrors(s *State) (out []segment.Issue) {
	for _, i := range s.Issues {
		if i.Level == segment.Error && strings.HasPrefix(i.Code, "layout-") {
			out = append(out, i)
		}
	}
	return out
}

func reopen(t *testing.T, s *State) *State {
	t.Helper()
	data, err := json.Marshal(s.Project)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := project.Decode(data, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	again, err := Open(proj)
	if err != nil {
		t.Fatal(err)
	}
	return again
}

// kept checks that a failed layout is complete, shown, and cannot be exported.
func kept(t *testing.T, s *State, err error) {
	t.Helper()
	var failed *LayoutError
	if !errors.As(err, &failed) {
		t.Fatalf("want a layout error, got %v", err)
	}
	if !s.Placed || s.Laid {
		t.Fatalf("placed %v, laid %v: %+v", s.Placed, s.Laid, s.Issues)
	}
	for i, sg := range s.Project.Segments {
		if sg.Angle == nil || len(sg.Labels) != len(s.Groups[i].Cutout.Polygons()) {
			t.Fatalf("segment %d is not placed", i+1)
		}
	}
	if _, err := s.Plate(); err == nil || !strings.Contains(err.Error(), "cannot export") {
		t.Errorf("export: %v", err)
	}
	// Saved and reopened, the same problems show.
	again := reopen(t, s)
	if !again.Placed || again.Laid || !reflect.DeepEqual(layoutErrors(again), layoutErrors(s)) {
		t.Errorf("reopened: placed %v, laid %v, %+v", again.Placed, again.Laid, again.Issues)
	}
}

func TestFailedLayoutIsKept(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Groups) != 3 {
		t.Fatalf("%d segments", len(s.Groups))
	}
	lockTogether(s, 30)
	anchors := [][]project.Anchor{s.Project.Segments[0].Anchors, s.Project.Segments[1].Anchors}
	_, err = s.Layout()
	kept(t, s, err)

	// The message names the segments by the numbers they now have.
	locked := lockedNumbers(s)
	for _, n := range locked {
		a := s.Project.Segments[n-1].Anchors
		if !slices.ContainsFunc(anchors, func(b []project.Anchor) bool { return reflect.DeepEqual(a, b) }) {
			t.Errorf("a lock moved to segment %d", n)
		}
	}
	var f *layout.Failure
	if !errors.As(err, &f) {
		t.Fatalf("got %v", err)
	}
	want := fmt.Sprintf("locked segments %d and %d collide", locked[0], locked[1])
	if !strings.Contains(err.Error(), want) || f.Segment != locked[1] {
		t.Errorf("%q, want %q", err, want)
	}
	// Only the locked pair is at fault.
	for _, i := range layoutErrors(s) {
		if !slices.Contains(locked, i.Segment) || !slices.Contains(locked, i.Other) {
			t.Errorf("unexpected issue: %s", i.Message)
		}
	}
	if !slices.IsSortedFunc(s.Project.Segments, func(a, b project.Segment) int { return int(1000 * (*a.Angle - *b.Angle)) }) {
		t.Error("numbers are out of order")
	}

	// The same seed gives the same failed layout.
	first := slices.Clone(s.Project.Segments)
	_, err = s.Layout()
	kept(t, s, err)
	if !reflect.DeepEqual(first, s.Project.Segments) {
		t.Errorf("same seed gave a different layout:\n%+v\n%+v", first, s.Project.Segments)
	}

	// Releasing one lock and laying out again recovers.
	s.Project.Segments[locked[0]-1].Locked = false
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plate(); err != nil {
		t.Fatal(err)
	}
}

// Typing another rotation repairs a failed layout by hand.
func TestAdjust(t *testing.T) {
	for _, inOrder := range []bool{true, false} {
		p := project.Defaults()
		p.NumbersInOrder = inOrder
		s, err := New(threeLines, p)
		if err != nil {
			t.Fatal(err)
		}
		lockTogether(s, 30)
		_, err = s.Layout()
		kept(t, s, err)

		// turn sets the rotation of one of the locked segments, found again by
		// its pieces since adjusting may renumber.
		anchors := s.Project.Segments[lockedNumbers(s)[0]-1].Anchors
		find := func() *project.Segment {
			i := slices.IndexFunc(s.Project.Segments, func(sg project.Segment) bool {
				return reflect.DeepEqual(sg.Anchors, anchors)
			})
			return &s.Project.Segments[i]
		}
		turn := func(angle float64) {
			find().Angle = &angle
			s.derive()
			s.Adjust()
			if got := *find().Angle; got != angle {
				t.Fatalf("rotation %g became %g", angle, got)
			}
			if inOrder && !slices.IsSortedFunc(s.Project.Segments, func(a, b project.Segment) int {
				return int(1000 * (*a.Angle - *b.Angle))
			}) {
				t.Errorf("numbers are out of order after turning to %g", angle)
			}
		}
		bad := *find().Angle
		repaired := false
		for angle := 7.0; angle < 360 && !repaired; angle += 40 {
			turn(angle)
			repaired = s.Laid
		}
		if !repaired {
			t.Fatalf("in order %v: no rotation repairs the layout: %+v", inOrder, s.Issues)
		}
		if _, err := s.Plate(); err != nil {
			t.Fatal(err)
		}
		turn(bad)
		if s.Laid || !s.Placed || len(layoutErrors(s)) == 0 {
			t.Errorf("in order %v: turning back shows no conflict: %+v", inOrder, s.Issues)
		}
	}
}

// Adjusting an incomplete project does nothing.
func TestAdjustWithoutLayout(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	lockTogether(s, 10)
	before := slices.Clone(s.Project.Segments)
	s.Adjust()
	if s.Placed || !reflect.DeepEqual(before, s.Project.Segments) {
		t.Errorf("placed %v: %+v", s.Placed, s.Project.Segments)
	}
}

// A search can succeed and still leave a disc that would fall apart.
func TestUnverifiedLayoutIsKept(t *testing.T) {
	p := project.Defaults()
	p.MaxTurnDeg, p.MaxPieceLength, p.MaxTongue = 720, 2000, 200
	// A ring with a gap that leaves less than the minimum web.
	var path strings.Builder
	for k := range 345 {
		q := geom.Pt{X: 30}.Rotate(8 + float64(k))
		verb := "L"
		if k == 0 {
			verb = "M"
		}
		fmt.Fprintf(&path, "%s%.3f %.3f", verb, 50+q.X, 50+q.Y)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path fill="none" stroke="black" d="` +
		path.String() + `"/></svg>`
	s, err := New(svg, p)
	if err != nil {
		t.Fatal(err)
	}
	// Size the ring, centred, so that the web across its 16° gap is 0.8 mm. The
	// slot is the stroke, 1 unit wide, grown on both sides.
	grow := s.Project.Params.Derived().StrokeGrow
	unit := s.Drawing.Elements[0].Width
	scale := (2*grow + 0.8) / (unit * (60*math.Sin(8*math.Pi/180) - 1))
	s.Project.Transform = project.Transform{Scale: scale, DX: -50 * unit * scale, DY: 50 * unit * scale}
	s.Project.StrokeCuts, s.Project.Segments = nil, nil
	s.derive()
	if len(s.Groups) != 1 {
		t.Fatalf("%d segments", len(s.Groups))
	}
	_, err = s.Layout()
	if err == nil || !strings.Contains(err.Error(), "layout failed verification: part of the disc is held by less than the minimum web, beside cutout 1") {
		t.Fatalf("got %v", err)
	}
	kept(t, s, err)
	if got := layoutErrors(s); len(got) != 1 || got[0].Code != "layout-weak" || got[0].Disc.Area() <= 0 {
		t.Errorf("issues: %+v", got)
	}
}

// A fault of the split rules a layout out, but one is shown all the same.
func TestBlockedLayoutIsShown(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
<g fill="none" stroke="black"><circle cx="30" cy="30" r="8"/><path d="M60 70H80"/></g></svg>`
	s, err := New(svg, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	// Uncut, the circle encloses an island.
	s.Project.StrokeCuts, s.Project.Segments = nil, nil
	s.derive()
	_, err = s.Layout()
	var failed *LayoutError
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "fix this before laying out: segment") {
		t.Fatalf("got %v", err)
	}
	if !s.Placed {
		t.Fatalf("not placed: %+v", s.Issues)
	}
	var island int
	for _, i := range s.Issues {
		if i.Code == "island" {
			island = i.Segment
		}
	}
	if want := fmt.Sprintf("segment %d encloses", island); !strings.Contains(err.Error(), want) {
		t.Errorf("%q does not name segment %d", err, island)
	}
	if _, err := s.Plate(); err == nil {
		t.Error("exported with an island")
	}
}

// Radii that are overfull leave a few segments in the way, not all of them.
func TestOverfullDrawing(t *testing.T) {
	s, err := New(load(t, "face.svg"), project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Layout()
	var f *layout.Failure
	if !errors.As(err, &f) || f.Demand.Peak <= 1 {
		t.Fatalf("want a demand failure, got %v", err)
	}
	kept(t, s, err)
	d := layout.Assess(layoutErrors(s))
	t.Logf("%d segments: %+v", len(s.Groups), d)
	if d.Segments > len(s.Groups)/4 {
		t.Errorf("%d of %d segments are in the way", d.Segments, len(s.Groups))
	}
}

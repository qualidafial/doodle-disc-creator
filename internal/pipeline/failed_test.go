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

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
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

// A layout repaired by hand survives another Lay out with its rotations locked,
// however tightly it fits.
func TestRepairSurvivesLayout(t *testing.T) {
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

		// Turn one of the pair off the other by as little as makes it valid, to
		// an angle off the raster grid.
		i := lockedNumbers(s)[0] - 1
		anchors := s.Project.Segments[i].Anchors
		find := func() *project.Segment {
			return &s.Project.Segments[slices.IndexFunc(s.Project.Segments, func(sg project.Segment) bool {
				return reflect.DeepEqual(sg.Anchors, anchors)
			})]
		}
		// Put the third stroke out of the way: it lies half a turn from the
		// pair, and this far round its rim number is clear of theirs.
		for j := range s.Project.Segments {
			if !s.Project.Segments[j].Locked {
				a := 130.0
				s.Project.Segments[j].Angle = &a
			}
		}
		s.derive()
		s.Adjust()
		angle := 30.013
		turn := func(a float64) bool {
			find().Angle = &a
			s.derive()
			s.Adjust()
			return s.Laid
		}
		// Coarse steps find the neighbourhood, fine ones the first valid angle.
		for _, step := range []float64{2, 0.05} {
			for !turn(angle) {
				if angle += step; angle > 90 {
					t.Fatalf("in order %v: never valid: %+v", inOrder, s.Issues)
				}
			}
			if step > 1 {
				angle -= step
			}
		}
		locks := func() (out []float64) {
			for _, sg := range s.Project.Segments {
				if sg.Locked {
					out = append(out, *sg.Angle)
				}
			}
			slices.Sort(out)
			return out
		}
		want := locks()

		// With only the pair locked, the third may move but the pair may not.
		for seed := range uint64(3) {
			s.Project.Seed = seed + 1
			res, err := s.Layout()
			if err != nil || !s.Laid {
				t.Fatalf("in order %v, turned to %g, seed %d: %v %+v", inOrder, angle, seed+1, err, s.Issues)
			}
			if got := locks(); !slices.Equal(got, want) {
				t.Fatalf("in order %v: locks %v became %v (kept %v)", inOrder, want, got, res.Kept)
			}
		}

		// With everything locked the layout stays just as it is.
		for i := range s.Project.Segments {
			s.Project.Segments[i].Locked = true
		}
		s.derive()
		before := slices.Clone(s.Project.Segments)
		res, err := s.Layout()
		if err != nil || !res.Kept || !reflect.DeepEqual(before, s.Project.Segments) {
			t.Fatalf("in order %v: all locked: %v, %+v", inOrder, err, res)
		}

		// Even without the stored numbers, the locked rotations lay out.
		for i := range s.Project.Segments {
			s.Project.Segments[i].Labels = nil
		}
		s.derive()
		if _, err := s.Layout(); err != nil || !s.Laid {
			t.Fatalf("in order %v: locked rotations alone: %v %+v", inOrder, err, s.Issues)
		}
		all := locks()
		for _, a := range want {
			if !slices.Contains(all, a) {
				t.Errorf("in order %v: lock %g is gone: %v", inOrder, a, all)
			}
		}
	}
}

// A search that fails leaves a valid layout with locks where it is.
func TestFailureKeepsLockedLayout(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	before := slices.Clone(s.Project.Segments)
	// Without locks the failed layout would replace it.
	if s.holdsLocks() {
		t.Fatal("holds locks without any")
	}
	s.Project.Segments[0].Locked = true
	before[0].Locked = true
	s.derive()
	res, err := s.compromise(s.items(true), 0, errors.New("nothing found"))
	if err != nil || !res.Kept || !reflect.DeepEqual(before, s.Project.Segments) || s.Project.Failure != nil {
		t.Errorf("%v, %+v, %+v", err, res, s.Project.Failure)
	}
}

// The reason for a failure is saved with the project, until what it concerned
// changes.
func TestFailureMessageIsSaved(t *testing.T) {
	failing := func() *State {
		s, err := New(threeLines, project.Defaults())
		if err != nil {
			t.Fatal(err)
		}
		lockTogether(s, 30)
		_, err = s.Layout()
		kept(t, s, err)
		if s.Project.Failure == nil || s.Project.Failure.Message != err.Error() {
			t.Fatalf("stored %+v, failed with %v", s.Project.Failure, err)
		}
		return s
	}
	s := failing()
	message := s.Project.Failure.Message
	if again := reopen(t, s); again.Project.Failure == nil || again.Project.Failure.Message != message {
		t.Errorf("after reopening: %+v", again.Project.Failure)
	}
	// A browser writes -0 back as 0.
	zero, negative := 0.0, math.Copysign(0, -1)
	s.Project.Transform.RotateDeg = negative
	key := s.Project.LayoutKey()
	s.Project.Transform.RotateDeg = zero
	if s.Project.LayoutKey() != key {
		t.Error("the key tells -0 from 0")
	}

	for name, change := range map[string]func(*State){
		"a typed angle": func(s *State) {
			a := *s.Project.Segments[0].Angle + 1
			s.Project.Segments[0].Angle = &a
		},
		"a lock": func(s *State) {
			s.Project.Segments[lockedNumbers(s)[0]-1].Locked = false
		},
		"a cleared layout": func(s *State) { s.Project.ClearLayout() },
		"a setting":        func(s *State) { s.Project.Params.MinWeb++ },
		"the drawing":      func(s *State) { s.Project.Transform.Scale *= 0.9 },
		"a suppressed piece": func(s *State) {
			s.Project.Hidden = append(s.Project.Hidden, s.Pieces[0].HiddenPart(s.Project.Transform))
			s.Project.ClearLayout()
		},
		"adjusting": func(s *State) { s.Adjust() },
		"laying out": func(s *State) {
			s.Project.Segments[lockedNumbers(s)[0]-1].Locked = false
			s.derive()
			if _, err := s.Layout(); err != nil {
				t.Fatal(err)
			}
		},
	} {
		s := failing()
		change(s)
		s.derive()
		if s.Project.Failure != nil {
			t.Errorf("%s did not clear the message", name)
		}
	}
}

// A changed setting applies to the layout as it stands: no rotation moves, and
// whatever no longer fits is reported.
func TestAdjustToNewSettings(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	angles := func() (out []float64) {
		for _, sg := range s.Project.Segments {
			out = append(out, *sg.Angle)
		}
		return out
	}
	before := angles()
	apply := func(change func(*project.Params)) {
		change(&s.Project.Params)
		s.derive()
		s.Adjust()
		if got := angles(); !slices.Equal(got, before) {
			t.Fatalf("rotations %v became %v", before, got)
		}
	}
	web := s.Project.Params.MinWeb
	apply(func(p *project.Params) { p.MinWeb = 20 })
	if s.Laid || !s.Placed || len(layoutErrors(s)) == 0 {
		t.Errorf("no conflict shown: %+v", s.Issues)
	}
	// Cutouts of another shape still carry the layout.
	apply(func(p *project.Params) { p.MinWeb, p.PenAllowance = web, p.PenAllowance+0.2 })
	if !s.Placed {
		t.Errorf("layout lost: %+v", s.Issues)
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
	if got := layoutErrors(s); len(got) != 1 || got[0].Code != "layout-weak" || got[0].Disc.Area() <= 0 ||
		!slices.Equal(got[0].Near, []int{1}) {
		t.Errorf("issues: %+v", got)
	}
}

// A fault of the split rules a layout out, but one is shown all the same. The
// fault is listed once, and marked on the disc as well as in the drawing.
func TestBlockedLayoutIsShown(t *testing.T) {
	for _, tc := range []struct {
		code, svg string
		spoil     func(*State)
	}{
		{"island", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
<g fill="none" stroke="black"><circle cx="30" cy="30" r="8"/><path d="M60 70H80"/></g></svg>`,
			// Uncut, the circle encloses an island.
			func(s *State) {
				s.Project.StrokeCuts, s.Project.Segments = nil, nil
				s.derive()
			}},
		{"outside", sideLines, func(s *State) { resize(s, 1.25, 0) }},
		{"own-rim", sideLines, func(s *State) { resize(s, 1.1, 90) }},
	} {
		t.Run(tc.code, func(t *testing.T) {
			s, err := New(tc.svg, project.Defaults())
			if err != nil {
				t.Fatal(err)
			}
			tc.spoil(s)
			_, err = s.Layout()
			var failed *LayoutError
			if !errors.As(err, &failed) || !strings.HasPrefix(err.Error(), "no layout can be valid until this is fixed: segment") {
				t.Fatalf("got %v", err)
			}
			if !s.Placed || s.Laid {
				t.Fatalf("placed %v, laid %v: %+v", s.Placed, s.Laid, s.Issues)
			}
			for _, state := range []*State{s, reopen(t, s)} {
				faulty := map[int]bool{}
				named := false
				for _, i := range state.Issues {
					if i.Code != tc.code {
						continue
					}
					faulty[i.Segment] = true
					named = named || strings.HasSuffix(err.Error(), i.Message)
					if i.Level != segment.Error || i.Region.Area() <= 0 || i.Disc.Area() <= 0 {
						t.Errorf("not marked on both views: %+v", i)
					}
				}
				if len(faulty) == 0 || !named {
					t.Fatalf("%q is not among %+v", err, state.Issues)
				}
				// The layout does not report the same fault again.
				again := map[string]string{"island": "layout-weak", "outside": "layout-outside", "own-rim": "layout-rim-cut"}[tc.code]
				for _, i := range layoutErrors(state) {
					if i.Code == again && (i.Segment == 0 || faulty[i.Segment] && i.Other == 0) {
						t.Errorf("listed twice: %s", i.Message)
					}
				}
			}
			if _, err := s.Plate(); err == nil {
				t.Error("exported")
			}
		})
	}
}

// Only reports of a fault already listed are dropped.
func TestFaultsShowOnce(t *testing.T) {
	square := func(x float64) geom.Region {
		return geom.Region{geom.Box(geom.Pt{X: x}, geom.Pt{X: x + 4, Y: 4})}
	}
	s := &State{Issues: []segment.Issue{
		{Level: segment.Error, Code: "island", Segment: 1, Region: square(10)},
		{Level: segment.Error, Code: "own-rim", Segment: 2, Region: square(20)},
		{Level: segment.Warning, Code: "fragile", Segment: 3, Region: square(30)},
	}}
	problems := []segment.Issue{
		{Code: "weak", Disc: square(10)},
		{Code: "rim-cut", Segment: 2},
		{Code: "rim-cut", Segment: 2, Other: 1},
		{Code: "rim-cut", Segment: 1},
		{Code: "outside", Segment: 2},
		{Code: "web", Segment: 1, Other: 2},
	}
	pl := []layout.Placement{{}, {Angle: 90}, {}}
	kept := s.showFaultsOnDisc(pl, slices.Clone(problems))
	if !reflect.DeepEqual(kept, problems[2:]) {
		t.Errorf("kept %+v", kept)
	}
	// On the disc each fault is where its segment's rotation puts it.
	if got := s.Issues[1].Disc.Bounds().Center(); got.Dist(geom.Pt{X: 22, Y: 2}.Rotate(-90)) > 1e-9 {
		t.Errorf("own-rim marked at %v", got)
	}
	if s.Issues[2].Disc != nil {
		t.Error("a warning is marked on the disc")
	}
	// A disc that is weak elsewhere too still says so.
	weak := []segment.Issue{{Code: "weak", Disc: append(square(10), square(40)...)}}
	if got := s.showFaultsOnDisc(pl, weak); len(got) != 1 {
		t.Error("lost a weak part that no island explains")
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

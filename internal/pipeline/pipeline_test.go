package pipeline

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

func load(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func large() project.Params {
	p := project.Defaults()
	p.DiscDiameter = 150
	p.Nozzle, p.MinWeb = 0.6, 2
	p.RimDigitHeight, p.CutoutDigitHeight = 5, 4.5
	p.LayerHeight, p.Thickness, p.ReliefHeight = 0.3, 1.5, 0.6
	p.MarkerDeg = 0
	return p
}

// checkCoverage verifies that every part of the source drawing is inside some
// segment's cutout.
func checkCoverage(t *testing.T, s *State) {
	t.Helper()
	var all []geom.Region
	for _, g := range s.Groups {
		all = append(all, g.Cutout)
	}
	union := geom.Union(all...)
	for i, e := range s.Elements {
		if e.Kind == svgimport.Fill {
			if miss := geom.Difference(e.Region, union).Area(); miss > 0.05 {
				t.Errorf("element %d: %.3f mm² of fill not covered", i, miss)
			}
			continue
		}
		for k := range 200 {
			q := e.At(float64(k) / 200)
			if !union.Contains(q) {
				t.Errorf("element %d: point %v not covered", i, q)
				break
			}
		}
	}
}

func TestEndToEnd(t *testing.T) {
	for _, tc := range []struct {
		name   string
		file   string
		params project.Params
	}{
		{"face", "face.svg", project.Defaults()},
		{"shapes", "shapes.svg", project.Defaults()},
		{"face-arrows", "face.svg", arrowsOn()},
		{"face-large", "face.svg", large()},
		{"shapes-large", "shapes.svg", large()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := New(load(t, tc.file), tc.params)
			if err != nil {
				t.Fatal(err)
			}
			for _, i := range s.Issues {
				if i.Level == segment.Error {
					t.Errorf("suggested split has error: %s", i.Message)
				} else {
					t.Logf("warning: %s", i.Message)
				}
			}
			checkCoverage(t, s)
			peak, err := s.AutoFit()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d elements, %d pieces, %d segments, peak demand %.2f, scale %.3f",
				len(s.Elements), len(s.Pieces), len(s.Groups), peak, s.Project.Transform.Scale)
			checkCoverage(t, s)
			res, err := s.Layout()
			if err != nil {
				var f *layout.Failure
				if errors.As(err, &f) {
					t.Logf("demand peak %.2f at %.1f", f.Demand.Peak, f.Demand.At)
				}
				t.Fatal(err)
			}
			t.Logf("spread %.1f°, %d restarts solved", res.Spread, res.Solved)
			if !s.Laid {
				t.Fatalf("layout not verified: %+v", s.Issues)
			}

			first := slices.Clone(s.Project.Segments)
			if _, err := s.Layout(); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(first, s.Project.Segments) {
				t.Error("same seed gave a different layout")
			}

			plate, err := s.Plate()
			if err != nil {
				t.Fatal(err)
			}
			// Rotating each cutout back to the paper frame reproduces it.
			for i, g := range s.Groups {
				back := g.Cutout.Rotate(-*s.Project.Segments[i].Angle)
				if miss := geom.Difference(back, plate.Cutouts).Area(); miss > 0.05 {
					t.Errorf("segment %d: %.3f mm² missing from the disc", i+1, miss)
				}
			}
			tris, err := mesh.Build(plate)
			if err != nil {
				t.Fatal(err)
			}
			var vol float64
			for _, tr := range tris {
				a, b, c := tr[0], tr[1], tr[2]
				vol += a.X*(b.Y*c.Z-b.Z*c.Y) - a.Y*(b.X*c.Z-b.Z*c.X) + a.Z*(b.X*c.Y-b.Y*c.X)
			}
			vol /= 6
			want := plate.Body().Area()*plate.Thickness + plate.Raised.Area()*plate.Relief
			if math.Abs(vol-want) > want*0.001 {
				t.Errorf("mesh volume %.1f, want %.1f", vol, want)
			}
		})
	}
}

func TestCentredCircleReportsDemand(t *testing.T) {
	p := project.Defaults()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="-50 -50 100 100"><circle r="30" fill="none" stroke="black"/></svg>`
	s, err := New(svg, p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Layout()
	var f *layout.Failure
	if !errors.As(err, &f) || f.Demand.Peak <= 1 {
		t.Fatalf("want a demand failure, got %v", err)
	}
	// Moving it off centre makes it feasible.
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
}

func TestTooManySegments(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">`)
	for i := range 100 {
		b.WriteString(`<circle cx="` + string(rune('0'+i%10)) + `5" cy="` + string(rune('0'+i/10)) + `5" r="1"/>`)
	}
	b.WriteString(`</svg>`)
	p := project.Defaults()
	p.TargetSegments = 200
	s, err := New(b.String(), p)
	if err != nil {
		t.Fatal(err)
	}
	var f *layout.Failure
	if _, err = s.Layout(); !errors.As(err, &f) {
		t.Fatalf("want a layout failure, got %v", err)
	}
	t.Log(f.Message)
}

func TestLockedAngle(t *testing.T) {
	s, err := New(load(t, "face.svg"), project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	a := 90.0
	s.Project.Segments[0].Angle, s.Project.Segments[0].Locked = &a, true
	anchors := s.Project.Segments[0].Anchors
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	// The segment may have been renumbered; the lock goes with it.
	i := slices.IndexFunc(s.Project.Segments, func(sg project.Segment) bool { return sg.Locked })
	if i < 0 || !reflect.DeepEqual(s.Project.Segments[i].Anchors, anchors) {
		t.Fatalf("lock moved to segment %d", i+1)
	}
	if got := *s.Project.Segments[i].Angle; math.Abs(got-90) > 0.5 {
		t.Errorf("locked angle moved to %v", got)
	}
}

func TestAutoFitReleasesLocks(t *testing.T) {
	s, err := New(load(t, "face.svg"), project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	autofit := func() {
		if _, err := s.AutoFit(); err != nil {
			t.Fatal(err)
		}
	}
	autofit()
	a := 90.0
	s.Project.Segments[0].Angle, s.Project.Segments[0].Locked = &a, true
	// A drawing left where it was keeps its locks.
	autofit()
	if sg := s.Project.Segments[0]; !sg.Locked || sg.Angle == nil {
		t.Fatalf("lock lost without a move: %+v", sg)
	}
	s.Project.Transform.DX++
	autofit()
	if sg := s.Project.Segments[0]; sg.Locked || sg.Angle != nil {
		t.Errorf("lock kept through a move: %+v", sg)
	}
}

func TestCutAndMergeKeepAssignments(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path d="M10 10L90 10" fill="none" stroke="black"/></svg>`
	p := project.Defaults()
	p.MaxPieceLength = 1000
	s, err := New(svg, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Groups) != 1 {
		t.Fatalf("segments = %d", len(s.Groups))
	}
	s.Project.StrokeCuts = []project.StrokeCut{{Element: 0, T: 0.3}}
	s.derive()
	if len(s.Groups) != 2 {
		t.Fatalf("after cut: segments = %d", len(s.Groups))
	}
	checkCoverage(t, s)
	s.Project.StrokeCuts = nil
	s.derive()
	if len(s.Groups) != 1 {
		t.Fatalf("after removing the cut: segments = %d", len(s.Groups))
	}
}

func TestFillCut(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect x="10" y="10" width="40" height="20"/></svg>`
	s, err := New(svg, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	s.Project.FillCuts = []project.FillCut{{Element: 0, A: geom.Pt{X: 7, Y: 0}, B: geom.Pt{X: 7, Y: -20}}}
	// Source coordinates are in millimetres with y up.
	b := s.Drawing.Elements[0].Region.Bounds()
	x, m := b.Center().X, b.Size().Y
	s.Project.FillCuts = []project.FillCut{{Element: 0, A: geom.Pt{X: x, Y: b.Min.Y - m}, B: geom.Pt{X: x, Y: b.Max.Y + m}}}
	s.derive()
	if len(s.Pieces) != 2 {
		t.Fatalf("pieces = %d", len(s.Pieces))
	}
	checkCoverage(t, s)
}

func TestCoupon(t *testing.T) {
	for _, p := range []project.Params{project.Defaults(), large()} {
		plate, err := Coupon(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mesh.Build(plate); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParamValidation(t *testing.T) {
	if err := project.Defaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if err := large().Validate(); err != nil {
		t.Fatal(err)
	}
	l := project.Defaults().Derived()
	if math.Abs(l.BandInner-51.7) > 1e-9 || math.Abs(l.ArtRadius-50.7) > 1e-9 {
		t.Errorf("derived layout %+v", l)
	}
	p := project.Defaults()
	p.MaxArtRadius = 55
	var errs project.Errors
	if !errors.As(p.Validate(), &errs) || errs[0].Field != "maxArtRadius" {
		t.Errorf("got %v", p.Validate())
	}
}

func TestNumbersShrinkWhenCrowded(t *testing.T) {
	small := project.Defaults()
	small.DiscDiameter = 100
	s, err := New(load(t, "face.svg"), small)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	// Numbers this large cannot fit beside the cutouts.
	s.Project.Params.CutoutDigitHeight = 9
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	h := s.Project.DigitHeight
	if h <= 0 || h >= 9 || h < s.Project.Params.ShrinkDigitHeight {
		t.Fatalf("digit height %v", h)
	}
	if !s.Laid {
		t.Fatalf("not laid out: %+v", s.Issues)
	}
	plate, err := s.Plate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mesh.Build(plate); err != nil {
		t.Fatal(err)
	}

	// A floor at the configured size disables shrinking.
	s.Project.ClearLayout()
	s.Project.Params.ShrinkDigitHeight = 9
	if _, err := s.Layout(); err == nil {
		t.Fatal("want a failure with shrinking disabled")
	}
}

func TestShrinkHeights(t *testing.T) {
	got := project.Defaults().ShrinkHeights()
	if want := []float64{3.8, 3.6, 3.5}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// By default the numbers run in order around the disc. Laying out again with
// every rotation locked must then succeed and keep both.
func TestNumbersRunAroundTheDisc(t *testing.T) {
	for _, file := range []string{"face.svg", "shapes.svg"} {
		for seed := range uint64(3) {
			s, err := New(load(t, file), project.Defaults())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.AutoFit(); err != nil {
				t.Fatal(err)
			}
			s.Project.Seed = seed + 1
			layOut := func() (angles []float64) {
				if _, err := s.Layout(); err != nil {
					t.Fatalf("%s seed %d: %v", file, seed+1, err)
				}
				if !s.Laid {
					t.Fatalf("%s seed %d: %+v", file, seed+1, s.Issues)
				}
				for _, sg := range s.Project.Segments {
					angles = append(angles, *sg.Angle)
				}
				if !slices.IsSorted(angles) {
					t.Errorf("%s seed %d: numbers are out of order: %v", file, seed+1, angles)
				}
				return angles
			}
			first := layOut()
			for i := range s.Project.Segments {
				s.Project.Segments[i].Locked, s.Project.Segments[i].Labels = true, nil
			}
			s.derive()
			if held := layOut(); !slices.Equal(first, held) {
				t.Errorf("%s seed %d: locked rotations changed: %v, then %v", file, seed+1, first, held)
			}
		}
	}
}

// With ordering off, the segment list keeps the order the user gave it.
func TestNumbersKeepListOrder(t *testing.T) {
	p := project.Defaults()
	p.NumbersInOrder = false
	s, err := New(load(t, "face.svg"), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AutoFit(); err != nil {
		t.Fatal(err)
	}
	var before [][]project.Anchor
	for _, sg := range s.Project.Segments {
		before = append(before, sg.Anchors)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	for i, sg := range s.Project.Segments {
		if !reflect.DeepEqual(sg.Anchors, before[i]) {
			t.Fatalf("segment %d moved in the list", i+1)
		}
	}
}

func arrowsOn() project.Params {
	p := project.Defaults()
	p.DirectionArrows = true
	return p
}

func TestSuppressedParts(t *testing.T) {
	s, err := New(load(t, "face.svg"), project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	fit := func() float64 {
		if _, err := s.AutoFit(); err != nil {
			t.Fatal(err)
		}
		return s.Project.Transform.Scale
	}
	whole := fit()
	all := len(s.Groups)
	// Drop the outline, which is the first element and the widest.
	for _, pc := range s.Pieces {
		if pc.Element == 0 {
			s.Project.Hidden = append(s.Project.Hidden, pc.HiddenPart(s.Project.Transform))
		}
	}
	s.derive()
	if len(s.Groups) >= all || len(s.Groups) == 0 {
		t.Fatalf("%d segments, %d before", len(s.Groups), all)
	}
	if rest := fit(); rest <= whole*1.1 {
		t.Errorf("scale %.3f without the outline, %.3f with it: auto-fit still makes room for it", rest, whole)
	}
	if _, err := s.Layout(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Plate(); err != nil {
		t.Fatal(err)
	}

	// Saved and reopened, the parts stay suppressed.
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
	if len(again.Groups) != len(s.Groups) || !again.Laid {
		t.Errorf("reopened: %d segments, laid %v", len(again.Groups), again.Laid)
	}
	// The record of each hidden piece is the one in the project, so that it can
	// be found to restore the piece.
	for _, pc := range again.Pieces {
		if !pc.Hidden {
			continue
		}
		part := pc.HiddenPart(proj.Transform)
		if !slices.ContainsFunc(proj.Hidden, func(h project.Hidden) bool { return reflect.DeepEqual(h, part) }) {
			t.Fatalf("no record matches a hidden piece of element %d", pc.Element)
		}
	}

	// With everything suppressed there is nothing to do.
	for _, pc := range s.Pieces {
		s.Project.Hidden = append(s.Project.Hidden, pc.HiddenPart(s.Project.Transform))
	}
	s.derive()
	if len(s.Groups) != 0 || s.Laid {
		t.Fatalf("%d segments, laid %v", len(s.Groups), s.Laid)
	}
	if _, err := s.AutoFit(); err == nil {
		t.Error("auto-fit of nothing succeeded")
	}
	if _, err := s.Layout(); err == nil {
		t.Error("layout of nothing succeeded")
	}
}

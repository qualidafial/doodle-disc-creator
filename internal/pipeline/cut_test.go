package pipeline

import (
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// A cut keeps the layout, with each new number after the one it came off and at
// its rotation.
func TestCutKeepsLayout(t *testing.T) {
	// Two bars and a box.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` +
		`<path fill="none" stroke="black" d="M-15 -20H15M-15 28H15"/><rect x="-15" y="2" width="30" height="12"/></svg>`
	for _, inOrder := range []bool{true, false} {
		p := project.Defaults()
		p.NumbersInOrder = inOrder
		s, err := New(svg, p)
		if err != nil {
			t.Fatal(err)
		}
		// One number to a shape.
		s.Project.StrokeCuts, s.Project.FillCuts, s.Project.Segments = nil, nil, nil
		s.derive()
		if _, err := s.Layout(); err != nil {
			t.Fatal(err)
		}
		if len(s.Groups) != 3 {
			t.Fatalf("%d segments, want 3", len(s.Groups))
		}
		for _, kind := range []string{"stroke", "fill"} {
			at := slices.IndexFunc(s.Groups, func(g segment.Group) bool {
				return string(s.Pieces[g.Pieces[0]].Kind) == kind
			})
			var before []float64
			for _, sg := range s.Project.Segments {
				before = append(before, *sg.Angle)
			}
			element := s.Pieces[s.Groups[at].Pieces[0]].Element
			if kind == "stroke" {
				s.Cut([]project.StrokeCut{{Element: element, T: 0.5}}, nil)
			} else {
				b := s.Drawing.Elements[element].Region.Bounds()
				x, m := b.Center().X, b.Size().Y
				s.Cut(nil, []project.FillCut{{Element: element,
					A: geom.Pt{X: x, Y: b.Min.Y - m}, B: geom.Pt{X: x, Y: b.Max.Y + m}}})
			}
			want := slices.Insert(slices.Clone(before), at, before[at])
			var got []float64
			for _, sg := range s.Project.Segments {
				if sg.Angle == nil {
					t.Fatalf("in order %v, %s: a number lost its rotation", inOrder, kind)
				}
				got = append(got, *sg.Angle)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("in order %v, %s: rotations %v, want %v", inOrder, kind, got, want)
			}
			for _, i := range []int{at, at + 1} {
				if e := s.Pieces[s.Groups[i].Pieces[0]].Element; e != element {
					t.Errorf("in order %v, %s: number %d is of element %d, want %d", inOrder, kind, i+1, e, element)
				}
			}
			// The two rim marks lie on each other.
			if !s.Placed || s.Laid {
				t.Errorf("in order %v, %s: placed %v, laid %v", inOrder, kind, s.Placed, s.Laid)
			}
			// Removing the cut again, as the UI does, restores the layout.
			s.Project.StrokeCuts, s.Project.FillCuts = nil, nil
			s.derive()
			s.Adjust()
			got = nil
			for _, sg := range s.Project.Segments {
				if sg.Angle == nil {
					t.Fatalf("in order %v, %s removed: a number lost its rotation", inOrder, kind)
				}
				got = append(got, *sg.Angle)
			}
			if !slices.Equal(got, before) || !s.Laid {
				t.Fatalf("in order %v, %s removed: rotations %v, want %v; laid %v", inOrder, kind, got, before, s.Laid)
			}
		}
	}
}

// Without a layout a cut makes none.
func TestCutWithoutLayout(t *testing.T) {
	s, err := New(threeLines, project.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	s.Cut([]project.StrokeCut{{Element: s.Pieces[0].Element, T: 0.5}}, nil)
	for i, sg := range s.Project.Segments {
		if sg.Angle != nil || sg.Labels != nil {
			t.Errorf("number %d is placed: %+v", i+1, sg)
		}
	}
}

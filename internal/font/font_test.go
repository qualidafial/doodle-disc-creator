package font

import (
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Openings must survive the stroke width, or digits print as blobs.
func TestDigitOpenings(t *testing.T) {
	p := project.Defaults()
	s := StyleFor(p, p.CutoutDigitHeight)
	for digit, want := range []int{0: 1, 1: 0, 2: 0, 3: 0, 4: 0, 5: 0, 6: 1, 7: 0, 8: 2, 9: 1} {
		r := s.Render(digit)
		if got := r.HoleCount(); got != want {
			t.Errorf("%d has %d openings, want %d", digit, got, want)
		}
		if got := len(r.Polygons()); got != 2 {
			t.Errorf("%d has %d parts, want digit and underline", digit, got)
		}
		w, h := s.Size(digit)
		b := r.Bounds()
		if b.Size().X > w+0.02 || b.Size().Y > h+0.02 {
			t.Errorf("%d is %v, exceeds %v × %v", digit, b.Size(), w, h)
		}
	}
}

// Rim numbers are the digits alone.
func TestRimNumbersPlain(t *testing.T) {
	p := project.Defaults()
	s := RimStyle(p)
	r := s.Render(7)
	if got := len(r.Polygons()); got != 1 {
		t.Errorf("%d parts, want the digit alone", got)
	}
	if _, h := s.Size(7); h != p.RimDigitHeight || math.Abs(r.Bounds().Size().Y-h) > 0.02 {
		t.Errorf("height %v, drawn %v, want %v", h, r.Bounds().Size().Y, p.RimDigitHeight)
	}
}

// Set FONT_SPECIMEN to a path to write an SVG of the digits for inspection.
func TestSpecimen(t *testing.T) {
	path := os.Getenv("FONT_SPECIMEN")
	if path == "" {
		t.Skip("FONT_SPECIMEN not set")
	}
	p := project.Defaults()
	s := StyleFor(p, p.CutoutDigitHeight)
	var marks []geom.Region
	x := 0.0
	for _, n := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 28} {
		w, _ := s.Size(n)
		marks = append(marks, s.Render(n).Translate(geom.Pt{X: x + w/2}))
		x += w + 1.5
		t.Log(strconv.Itoa(n), w)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	err = mesh.WriteSVG(f, mesh.Plate{
		Outline: geom.Box(geom.Pt{X: -1.5, Y: -4}, geom.Pt{X: x, Y: 4}),
		Raised:  geom.Union(marks...),
	})
	if err != nil {
		t.Fatal(err)
	}
}

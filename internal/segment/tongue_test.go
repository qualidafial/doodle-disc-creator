package segment

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// drawing imports SVG content given in millimetres.
func drawing(t *testing.T, body string) []Element {
	t.Helper()
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` + body + `</svg>`))
	if err != nil {
		t.Fatal(err)
	}
	return Place(d, project.Transform{Scale: 1}, project.Defaults())
}

func line(d string) string {
	return `<path fill="none" stroke="black" stroke-width="0.5" d="` + d + `"/>`
}

// vee is two arms meeting at the given angle.
func vee(deg, arm float64) string {
	s, c := math.Sincos(deg / 2 * math.Pi / 180)
	return line(fmt.Sprintf("M%f %fL0 0L%f %f", -arm*s, -arm*c, arm*s, -arm*c))
}

// uShape has centrelines gap apart. With the default pen the material between
// the arms is about gap - 2.2 mm wide.
func uShape(gap, arm float64) string {
	return line(fmt.Sprintf("M0 0V%fA%f %f 0 0 0 %f %fV0", arm, gap/2, gap/2, gap, arm))
}

func count(issues []Issue, code string) int {
	n := 0
	for _, i := range issues {
		if i.Code == code {
			n++
		}
	}
	return n
}

func TestTongueDetection(t *testing.T) {
	star := strings.Builder{}
	for i := range 10 {
		r := 20.0
		if i%2 == 1 {
			r = 8
		}
		s, c := math.Sincos(float64(i) * math.Pi / 5)
		fmt.Fprintf(&star, "%f,%f ", r*s, -r*c)
	}
	for _, tc := range []struct {
		name, body string
		fragile    bool
	}{
		{"right angle", vee(90, 20), false},
		{"acute V", vee(45, 20), false},
		{"sharp V", vee(20, 25), false},
		// Below 21 mm the two slots of a 6° V merge; beyond that is the tongue.
		{"needle", vee(6, 45), true},
		{"long U", uShape(4, 20), true},
		{"U with a tight gap", uShape(3, 12), true},
		{"short U", uShape(4, 4), false},
		{"wide U", uShape(12, 20), false},
		{"straight", line("M-20 0H20"), false},
		{"open arc", line("M-15 0A15 15 0 0 1 15 0"), false},
		{"nearly closed circle", line("M0 -12A12 12 0 1 1 -4 -11.3"), true},
		{"filled shape with a slit", `<path d="M-20-10H20V10H1V-5H-1V10H-20Z"/>`, true},
		{"star half", line("M0-20L4.7-6.5L19-6.2L7.6 2.5L11.8 16.2"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			els := drawing(t, tc.body)
			p := project.Defaults()
			proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
			_, groups := Assign(Pieces(els, proj), nil, proj.Transform)
			if got := count(Check(groups, p), "fragile") > 0; got != tc.fragile {
				t.Errorf("fragile = %v, want %v", got, tc.fragile)
			}
		})
	}
	t.Run("star is not split at every point", func(t *testing.T) {
		els := drawing(t, `<polygon fill="none" stroke="black" stroke-width="0.5" points="`+star.String()+`"/>`)
		p := project.Defaults()
		p.MaxPieceLength = 1000
		if cuts := splitStroke(&els[0], p); len(cuts) != 2 {
			t.Errorf("cuts = %v, want the two needed to open the loop", cuts)
		}
	})
}

func TestAutoSplitKeepsPointsAndBreaksTongues(t *testing.T) {
	p := project.Defaults()
	p.MaxPieceLength = 1000
	for _, deg := range []float64{30, 45, 90} {
		els := drawing(t, vee(deg, 20))
		if cuts := splitStroke(&els[0], p); len(cuts) != 0 {
			t.Errorf("%v° V was cut at %v", deg, cuts)
		}
	}

	els := drawing(t, uShape(4, 20))
	proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
	Suggest(els, proj)
	if len(proj.StrokeCuts) == 0 {
		t.Fatal("long U was not cut")
	}
	// The first cut belongs at the bend.
	found := false
	for _, c := range proj.StrokeCuts {
		found = found || math.Abs(c.T-0.5) < 0.1
	}
	if !found {
		t.Errorf("no cut near the bend: %v", proj.StrokeCuts)
	}
	_, groups := Assign(Pieces(els, proj), proj.Segments, proj.Transform)
	if n := count(Check(groups, p), "fragile"); n != 0 {
		t.Errorf("%d tongues remain", n)
	}
}

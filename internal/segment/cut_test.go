package segment

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

func TestCutDividesNumbers(t *testing.T) {
	// Three strokes end to end, and a separate one.
	const chain = `<path d="M0 0H10"/><path d="M10 0H20"/><path d="M20 0H30"/><path d="M0 20H10"/>`
	// A square of four strokes.
	const loop = `<path d="M0 0H10"/><path d="M10 0V10"/><path d="M10 10H0"/><path d="M0 10V0"/>`
	cut := func(element int, at float64) project.StrokeCut { return project.StrokeCut{Element: element, T: at} }
	for _, test := range []struct {
		name  string
		paths string
		cuts  [][]project.StrokeCut // made one after another
		// want lists the numbers, each the elements of its pieces.
		want []string
	}{
		{"middle of a chain", chain, [][]project.StrokeCut{{cut(1, 0.5)}}, []string{"0 1 3", "1 2"}},
		{"close to a joint", chain, [][]project.StrokeCut{{cut(1, 0.02)}}, []string{"0 1 3", "1 2"}},
		{"on a joint", chain, [][]project.StrokeCut{{cut(0, 1)}}, []string{"0 3", "1 2"}},
		{"twice at once", chain, [][]project.StrokeCut{{cut(0, 0.5), cut(2, 0.5)}}, []string{"0 3", "0 1 2", "2"}},
		{"twice in turn", chain, [][]project.StrokeCut{{cut(0, 0.5)}, {cut(2, 0.5)}}, []string{"0 3", "0 1 2", "2"}},
		{"a loop once", loop, [][]project.StrokeCut{{cut(0, 0.5)}}, []string{"0 0 1 2 3"}},
		{"a loop twice", loop, [][]project.StrokeCut{{cut(0, 0.5)}, {cut(2, 0.5)}}, []string{"0 2 3", "0 1 2"}},
		{"an end on a side", `<path d="M0 0H20"/><path d="M5 0V10"/>`,
			[][]project.StrokeCut{{cut(0, 0.5)}}, []string{"0 1", "0"}},
		{"a path whose ends nearly meet", `<path d="M0 0H10V10H0V0.5"/>`,
			[][]project.StrokeCut{{cut(0, 0.5)}}, []string{"0 0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" stroke="black">` +
				test.paths + `</svg>`))
			if err != nil {
				t.Fatal(err)
			}
			proj := &project.Project{Params: project.Defaults(), Transform: project.Transform{Scale: 1}}
			els := Place(d, proj.Transform, proj.Params)
			all := project.Segment{}
			for _, pc := range Pieces(els, proj) {
				all.Anchors = append(all.Anchors, pc.Anchor)
			}
			proj.Segments = []project.Segment{all}
			for _, cuts := range test.cuts {
				Cut(els, proj, cuts, nil)
				proj.Segments, _ = Assign(Pieces(els, proj), proj.Segments, proj.Transform)
			}
			var got []string
			for _, s := range proj.Segments {
				var in []int
				for _, a := range s.Anchors {
					in = append(in, a.Element)
				}
				slices.Sort(in)
				got = append(got, strings.Trim(fmt.Sprint(in), "[]"))
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("numbers = %q, want %q", got, test.want)
			}
		})
	}
}

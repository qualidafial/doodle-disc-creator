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
		{"a path whose ends nearly meet", `<path d="M0 0H10V10H0V0.3"/>`,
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

// A new number takes its place, and rotation, after the one it came off, among
// shown and suppressed numbers alike.
func TestCutListsNewNumbersAfterTheirOwn(t *testing.T) {
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" stroke="black">` +
		`<path d="M0 0H10"/><path d="M0 10H10"/><path d="M0 20H10"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	angle := func(a float64) *float64 { return &a }
	number := func(element int, a float64) project.Segment {
		return project.Segment{Anchors: []project.Anchor{{Element: element, T: 0.25}}, Angle: angle(a)}
	}
	proj := &project.Project{
		Params: project.Defaults(), Transform: project.Transform{Scale: 1},
		Segments:   []project.Segment{number(0, 10), number(2, 30)},
		Suppressed: []project.Suppressed{{Segment: number(1, 20), At: 1}},
	}
	els := Place(d, proj.Transform, proj.Params)
	Cut(els, proj, []project.StrokeCut{{Element: 0, T: 0.5}, {Element: 1, T: 0.5}}, nil)

	describe := func(s project.Segment) string { return fmt.Sprint(s.Anchors[0].Element, *s.Angle) }
	var shown, gone []string
	for _, s := range proj.Segments {
		shown = append(shown, describe(s))
	}
	for _, s := range proj.Suppressed {
		gone = append(gone, fmt.Sprint(describe(s.Segment), " at ", s.At))
	}
	if want := []string{"0 10", "0 10", "2 30"}; !slices.Equal(shown, want) {
		t.Errorf("shown = %q, want %q", shown, want)
	}
	if want := []string{"1 20 at 2", "1 20 at 3"}; !slices.Equal(gone, want) {
		t.Errorf("suppressed = %q, want %q", gone, want)
	}
}

package layout

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// crowded has four long arcs on a radius with room for three, and five short
// ones elsewhere that all fit.
func crowded() []Item {
	var items []Item
	for i := range 4 {
		items = append(items, Item{Cutout: arc(18, float64(20*i), 100)})
	}
	for i := range 5 {
		items = append(items, Item{Cutout: arc(38, float64(70*i), 25+float64(i))})
	}
	return items
}

func check(items []Item, res *Result, p project.Params) []segment.Issue {
	numbered, placements := res.InOrder(items)
	return Verify(numbered, placements, p)
}

// complete verifies that every item has an angle and every cutout a number, and
// that numbers run around the disc.
func complete(t *testing.T, items []Item, res *Result, p project.Params) {
	t.Helper()
	if len(res.Placements) != len(items) {
		t.Fatalf("%d placements for %d items", len(res.Placements), len(items))
	}
	for i, pl := range res.Placements {
		if len(pl.Labels) != len(items[i].Cutout.Polygons()) {
			t.Fatalf("item %d: %d numbers", i, len(pl.Labels))
		}
	}
	_, ordered := res.InOrder(items)
	if p.NumbersInOrder && !slices.IsSortedFunc(ordered, func(a, b Placement) int {
		return int(1000 * (a.Angle - b.Angle))
	}) {
		t.Errorf("numbers are out of order: %+v", ordered)
	}
}

func TestCompromiseSparesWhatFits(t *testing.T) {
	for _, inOrder := range []bool{true, false} {
		p := project.Defaults()
		p.NumbersInOrder = inOrder
		items := crowded()
		var f *Failure
		if _, err := Solve(items, p, 1, nil); !errors.As(err, &f) {
			t.Fatalf("want a failure, got %v", err)
		}
		res, err := Compromise(items, p, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		complete(t, items, res, p)
		issues := check(items, res, p)
		d := Assess(issues)
		if d.Segments != 1 || d.Area <= 0 {
			t.Errorf("in order %v: damage %+v, want one segment in the way", inOrder, d)
		}
		// Only the arcs competing for the full radius are involved.
		long := map[int]bool{}
		for n, i := range res.Order {
			long[n+1] = i < 4
		}
		if !inOrder {
			long = map[int]bool{1: true, 2: true, 3: true, 4: true}
		}
		for _, i := range issues {
			if i.Level != segment.Error || !long[i.Segment] || i.Other != 0 && !long[i.Other] {
				t.Errorf("in order %v: unexpected issue: %s", inOrder, i.Message)
			}
		}

		again, err := Compromise(items, p, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res, again) {
			t.Error("same seed gave a different compromise")
		}
	}
}

// As for a layout, the current numbering has no effect on a compromise.
func TestCompromiseIgnoresNumbering(t *testing.T) {
	p := project.Defaults()
	items := crowded()
	first, err := Compromise(items, p, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	reversed := slices.Clone(items)
	slices.Reverse(reversed)
	second, err := Compromise(reversed, p, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Clone(second.Placements)
	slices.Reverse(got)
	if !reflect.DeepEqual(first.Placements, got) {
		t.Errorf("placements depend on the order of the items:\n%+v\n%+v", first.Placements, got)
	}
}

// Editing a rotation keeps the numbers that still work, reports what no longer
// does, and recovers when the edit is reverted.
func TestArrange(t *testing.T) {
	p := project.Defaults()
	p.NumbersInOrder = false
	items := []Item{{Cutout: arc(20, 0, 60)}, {Cutout: arc(20, 120, 60)}, {Cutout: arc(35, 200, 40)}}
	res, err := Solve(items, p, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	var angles []float64
	var labels [][]geom.Pt
	for _, pl := range res.Placements {
		angles, labels = append(angles, pl.Angle), append(labels, pl.Labels)
	}
	same := Arrange(items, angles, labels, p)
	if !reflect.DeepEqual(same.Placements, res.Placements) {
		t.Errorf("a valid layout moved:\n%+v\n%+v", res.Placements, same.Placements)
	}

	// Turn the second arc onto the first.
	edited := slices.Clone(angles)
	edited[1] = angles[0] + 120
	bad := Arrange(items, edited, labels, p)
	d := Assess(check(items, bad, p))
	if d.Segments != 1 || d.Area <= 0 {
		t.Errorf("damage after the edit: %+v", d)
	}
	if !reflect.DeepEqual(bad.Placements[2], res.Placements[2]) {
		t.Errorf("an unaffected number moved")
	}

	back := Arrange(items, angles, [][]geom.Pt{bad.Placements[0].Labels, bad.Placements[1].Labels, bad.Placements[2].Labels}, p)
	if issues := check(items, back, p); len(issues) > 0 {
		t.Errorf("still failing after reverting: %+v", issues)
	}
}

func TestFailureRenumber(t *testing.T) {
	_, err := Solve(excluded(), project.Defaults(), 1, nil)
	var f *Failure
	if !errors.As(err, &f) {
		t.Fatal(err)
	}
	g := f.Renumber(func(n int) int { return n + 5 })
	if !strings.HasPrefix(g.Message, "segments 6 and 7 cannot both fit") || g.Segment != f.Segment+5 {
		t.Errorf("got %+v", g)
	}
	if !strings.HasPrefix(f.Message, "segments 1 and 2 cannot both fit") {
		t.Errorf("the original changed: %s", f.Message)
	}
	// Renumbering that swaps the two keeps the lower first.
	h := f.Renumber(func(n int) int { return 3 - n })
	if h.Message != f.Message || h.Segment != 2 {
		t.Errorf("got %+v", h)
	}
}

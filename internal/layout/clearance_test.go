package layout

import (
	"math"
	"slices"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// clearAt reports whether free, as Clearance returns it, covers the angle.
func clearAt(free []bool, angle float64) bool {
	return free[int(math.Round(angle/360*float64(len(free))))%len(free)]
}

// Turning an item to an angle reported clear, and placing the numbers again,
// gives it no conflict; the rim mark of another item is never clear.
func TestClearance(t *testing.T) {
	p := project.Defaults()
	var items []Item
	for i := range 8 {
		radius := 14 + 5*float64(i)
		items = append(items, Item{Cutout: arc(radius, float64(i*97%360), 600/radius)})
	}
	// One reaches into the rim band, clear of its own mark at the top.
	items = append(items, Item{Cutout: arc(53, 0, 25)})
	res, err := Solve(items, p, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, pl := res.InOrder(items)
	rot := make([]float64, len(items))
	labels := make([][]geom.Pt, len(items))
	for i := range pl {
		rot[i], labels[i] = pl[i].Angle, pl[i].Labels
	}
	tried := 0
	for i := range items {
		free := Clearance(items, rot, i, p)
		if !clearAt(free, rot[i]) {
			t.Errorf("item %d: its own angle %g is not clear", i+1, rot[i])
		}
		for j := range items {
			if j != i && clearAt(free, rot[j]) {
				t.Errorf("item %d: the rim mark of item %d at %g is clear", i+1, j+1, rot[j])
			}
		}
		var open []int
		for k, ok := range free {
			if ok {
				open = append(open, k)
			}
		}
		for _, k := range []int{len(open) / 5, len(open) / 2, 4 * len(open) / 5} {
			turned := slices.Clone(rot)
			turned[i] = float64(open[k]) * 360 / float64(len(free))
			r := Arrange(items, turned, labels, p)
			numbered, placements := r.InOrder(items)
			n := slices.Index(r.Order, i) + 1
			tried++
			for _, issue := range Verify(numbered, placements, p) {
				if issue.Segment == n || issue.Other == n {
					t.Errorf("item %d turned to clear angle %g: %s", i+1, turned[i], issue.Message)
				}
			}
		}
	}
	if tried == 0 {
		t.Fatal("nothing tried")
	}

	// Two items in conflict with each other leave the rest their clear angles.
	together := slices.Clone(rot)
	together[1] = together[0]
	if free := Clearance(items, together, 4, p); !slices.Contains(free, true) {
		t.Error("a conflict elsewhere blocks every angle")
	}
	if free := Clearance(items, together, 1, p); clearAt(free, together[1]) || !slices.Contains(free, true) {
		t.Error("a conflicting item has no clear angle to go to, or is clear where it is")
	}
	// Past the cutout limit, no angle is clear.
	items[2].Cutout = arc(58, 0, 20)
	if free := Clearance(items, rot, 2, p); slices.Contains(free, true) {
		t.Error("clear angles beyond the cutout limit")
	}
}

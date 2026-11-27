package layout

import (
	"slices"
	"strconv"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Numbers assigned after the search must satisfy the same rules as any other,
// including the short ones moved within the room of a long one, and the result
// must not depend on the order the segments arrive in.
func TestNumbersInOrder(t *testing.T) {
	for _, marker := range []float64{90, 200} {
		for _, arrows := range []bool{false, true} {
			p := project.Defaults()
			p.MarkerDeg, p.DirectionArrows = marker, arrows
			var items []Item
			for i := range 14 {
				radius := 12 + 2.7*float64(i%13)
				items = append(items, Item{Cutout: arc(radius, float64(i*97%360), 600/radius)})
			}
			name := strconv.FormatFloat(marker, 'f', -1, 64) + " arrows " + strconv.FormatBool(arrows)
			res, err := Solve(items, p, 1, nil)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			numbered, placements := res.InOrder(items)
			if !slices.IsSortedFunc(placements, func(a, b Placement) int { return int(a.Angle*1000) - int(b.Angle*1000) }) {
				t.Errorf("%s: numbers do not run with rotation", name)
			}
			for _, problem := range Verify(numbered, placements, p) {
				t.Errorf("%s: %s", name, problem.Message)
			}
			reversed := slices.Clone(items)
			slices.Reverse(reversed)
			again, err := Solve(reversed, p, 1, nil)
			if err != nil {
				t.Fatalf("%s reversed: %v", name, err)
			}
			other, _ := again.InOrder(reversed)
			for k := range numbered {
				if geom.Distance(numbered[k].Cutout, other[k].Cutout) > 0 || numbered[k].Cutout.Area() != other[k].Cutout.Area() {
					t.Errorf("%s: number %d changed segment when the input was reordered", name, k+1)
				}
			}
		}
	}
}

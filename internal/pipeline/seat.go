package pipeline

import (
	"cmp"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

const (
	// seatTrials bounds the rotations measured for a number joining a layout.
	seatTrials = 8
	// seatSpread is the number tried when none looks free.
	seatSpread = 24
)

// seat gives a rotation to each unlocked number that has none in the layout the
// others are in, as when a suppressed one comes back, without turning any other.
// It takes the rotation the number last had if that does no harm, else a free
// one, else the least harmful tried. Without a layout to join it does nothing.
func (s *State) seat() {
	segments := s.Project.Segments
	var seated, joining []int
	for i, sg := range segments {
		switch {
		case sg.Angle != nil && len(sg.Labels) > 0:
			seated = append(seated, i)
		case !sg.Locked:
			joining = append(joining, i)
		}
	}
	if len(seated) == 0 {
		return
	}
	// A locked number goes where it is locked, so the rest make way for it.
	for i, sg := range segments {
		if sg.Locked && sg.Angle != nil && len(sg.Labels) == 0 {
			seated = append(seated, i)
		}
	}
	for _, i := range joining {
		slices.Sort(seated)
		a := s.rotationFor(i, seated, s.Project.Effective())
		segments[i].Angle = &a
		seated = append(seated, i)
	}
}

// rotationFor chooses the rotation of segment i among the seated ones.
func (s *State) rotationFor(i int, seated []int, p project.Params) float64 {
	all := s.items(false)
	at, _ := slices.BinarySearch(seated, i)
	with := slices.Insert(slices.Clone(seated), at, i)
	items := make([]layout.Item, len(with))
	angles := make([]float64, len(with))
	prefer := make([][]geom.Pt, len(with))
	for k, j := range with {
		sg := s.Project.Segments[j]
		items[k] = all[j]
		if sg.Angle != nil {
			angles[k] = *sg.Angle
		}
		if len(sg.Labels) == len(all[j].Cutout.Polygons()) {
			prefer[k] = sg.Labels
		}
	}
	damage := func(items []layout.Item, angles []float64, prefer [][]geom.Pt) layout.Damage {
		numbered, placements := layout.Arrange(items, angles, prefer, p).InOrder(items)
		return layout.Assess(layout.Verify(numbered, placements, p))
	}
	before := damage(slices.Delete(slices.Clone(items), at, at+1),
		slices.Delete(slices.Clone(angles), at, at+1), slices.Delete(slices.Clone(prefer), at, at+1))

	best, found := 0.0, false
	var least layout.Damage
	// try measures a rotation and reports whether it adds no problem.
	try := func(a float64) bool {
		angles[at] = a
		d := damage(items, angles, prefer)
		if !found || d.Compare(least) < 0 {
			best, least, found = a, d, true
		}
		return d.Problems <= before.Problems
	}
	if last := s.Project.Segments[i].Angle; last != nil && try(*last) {
		return best
	}
	free := freeRotations(layout.Clearance(items, angles, at, p))
	if len(free) == 0 {
		for k := range seatSpread {
			free = append(free, float64(k)*360/seatSpread)
		}
	}
	for _, a := range free {
		if try(a) {
			break
		}
	}
	return best
}

// freeRotations is the middle of each of the widest free runs, widest first.
func freeRotations(free []bool) []float64 {
	n := len(free)
	taken := slices.Index(free, false)
	if taken < 0 {
		return []float64{0}
	}
	type run struct{ from, length int }
	var runs []run
	length := 0
	// Starting after a taken rotation, and ending on it, no run wraps around.
	for k := 1; k <= n; k++ {
		if b := (taken + k) % n; free[b] {
			length++
		} else if length > 0 {
			runs = append(runs, run{(b - length + n) % n, length})
			length = 0
		}
	}
	slices.SortStableFunc(runs, func(a, b run) int { return cmp.Compare(b.length, a.length) })
	var out []float64
	for _, r := range runs[:min(len(runs), seatTrials)] {
		out = append(out, float64((r.from+r.length/2)%n)*360/float64(n))
	}
	return out
}

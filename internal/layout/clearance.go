package layout

import (
	"runtime"
	"slices"
	"sync"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Clearance reports where item i could be turned to while the others stay at
// the disc angles in rot: element k of the result is for the angle
// k·360/len(result). items are in number order.
//
// It guides an operator who is turning a segment. It judges on the search's
// raster, which errs on the side of caution, and looks neither at numbers
// against each other nor at whether the disc holds together, so Verify may
// disagree either way. Conflicts among the other items do not count.
func Clearance(items []Item, rot []float64, i int, p project.Params) []bool {
	held := slices.Clone(items)
	for j := range held {
		held[j].Angle = &rot[j]
	}
	held[i].Angle = nil
	s := newSolver(held, p, maxCandidates)
	g, moved := s.g, &s.items[i]
	free := make([]bool, g.bins)
	// A segment past the cutout limit, or in its own rim mark, conflicts at
	// every angle.
	cutout := items[i].Cutout
	if _, own := alwaysOwnRim(cutout, i, len(items), p); own || cutout.MaxRadius() > p.Derived().CutRadius+tol {
		return free
	}
	taken := make(angles, g.words) // shifts of the moved item that conflict
	var lock sync.Mutex
	take := func(set angles) {
		lock.Lock()
		defer lock.Unlock()
		for x, word := range set {
			taken[x] |= word
		}
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	run := func(f func()) {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			f()
		}()
	}
	// near is the offsets of shape b relative to item a at which number
	// candidate c, which is b, is too close to a's cutout or rim mark.
	near := func(a *itemData, c *labelMasks, tmp angles) angles {
		set := make(angles, g.words)
		g.addForbidden(set, a.cut, c.amb, tmp)
		if c.band {
			g.addForbidden(set, a.mark, c.gap, tmp)
		}
		return set
	}
	// addOpen adds to open the shifts not in closed.
	addOpen := func(open, closed angles) {
		for x, word := range closed {
			open[x] |= ^word
		}
	}

	for j := range s.items {
		if j == i {
			continue
		}
		run(func() {
			other, tmp := &s.items[j], make(angles, 2*g.words)
			// Cutouts and rim marks.
			set := s.collisions(other.web, moved.cut, moved.web, other.cut, tmp)
			for _, more := range []angles{
				s.collisions(other.rimG, moved.rim, moved.rimG, other.rim, tmp),
				s.intoMarks(j, i, tmp),
			} {
				for x, word := range more {
					set[x] |= word
				}
			}
			turned := make(angles, g.words)
			orRot(turned, set, other.shift)
			take(turned)

			// Each number of the other item that has a position now keeps one.
			o := g.newOccupancy()
			for k := range s.items {
				if k != i && k != j {
					g.add(o.cut, s.items[k].cut, s.items[k].shift)
					g.add(o.marks, s.items[k].mark, s.items[k].shift)
				}
			}
			for _, part := range other.parts {
				open, placed := make(angles, g.words), false
				for c := range part {
					if !s.labelFits(o, &part[c], other.shift) {
						continue
					}
					placed = true
					closed := make(angles, g.words)
					orRot(closed, near(moved, &part[c], tmp).mirrored(), other.shift)
					addOpen(open, closed)
				}
				if placed {
					take(open.inverse())
				}
			}
		})
	}
	// Each number of the moved item needs a position clear of all the others.
	for _, part := range moved.parts {
		open := make(angles, g.words)
		for c := range part {
			run(func() {
				tmp, closed := make(angles, 2*g.words), make(angles, g.words)
				for j := range s.items {
					if j != i {
						orRot(closed, near(&s.items[j], &part[c], tmp), s.items[j].shift)
					}
				}
				lock.Lock()
				defer lock.Unlock()
				addOpen(open, closed)
			})
		}
		wg.Wait()
		take(open.inverse())
	}
	wg.Wait()
	for k := range free {
		free[k] = !taken.has(g.shiftOf(float64(k) * g.binDeg()))
	}
	return free
}

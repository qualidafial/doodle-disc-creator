package layout

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// Placing numbers at rotations that are already chosen, which need not work.
// Unlike the search it measures exact distances, as Verify does, and it always
// returns a position for every number: the least faulty one.

// Weights of the faults of a number position.
const (
	faultAmbiguous = 1 // nearer another cutout than the margin allows
	faultCollision = 4 // on another cutout or number
	faultOwn       = 8 // badly placed beside its own cutout
	// settlePasses is how often each number is reconsidered against the others.
	settlePasses = 3
	// slack absorbs rounding when a stored position is checked again.
	slack = 1e-6
)

// Arrange places the numbers for items turned to the given disc angles, whether
// or not the cutouts then fit. prefer, if not nil, holds positions to keep
// where they are still free of faults; an entry may be nil. With numbers in
// order around the disc the result says which item gets which; items at equal
// angles are numbered in the order given.
//
// Verify tells whether the result is a valid layout.
func Arrange(items []Item, angles []float64, prefer [][]geom.Pt, p project.Params) *Result {
	sorted, at := searchOrder(items, p)
	a := make([]float64, len(items))
	var keep [][]geom.Pt
	if prefer != nil {
		keep = make([][]geom.Pt, len(items))
	}
	for k, i := range at {
		a[k] = angles[i]
		if prefer != nil {
			keep[k] = prefer[i]
		}
	}
	res := arrange(sorted, a, keep, at, 0, p)
	res.restore(at)
	return res
}

// spot is one possible position of a number.
type spot struct {
	at        geom.Pt
	box       geom.Region // disc frame
	bounds    geom.Rect
	fault     int     // against the cutouts
	clearance float64 // farther from every other cutout than from its own
	score     float64
	preferred bool
}

// arrange is Arrange for items in search order. rank, if not nil, orders the
// numbers of items at equal angles. If longest is not zero, the preferred
// positions were reserved for that number and move within the room.
func arrange(items []Item, angles []float64, prefer [][]geom.Pt, rank []int, longest int, p project.Params) *Result {
	n := len(items)
	res := &Result{Placements: make([]Placement, n)}
	numbers := make([]int, n)
	for i := range n {
		res.Placements[i].Angle = angles[i]
		numbers[i] = i + 1
	}
	if p.NumbersInOrder {
		res.Order = make([]int, n)
		for i := range res.Order {
			res.Order[i] = i
		}
		slices.SortStableFunc(res.Order, func(a, b int) int {
			if c := cmp.Compare(angles[a], angles[b]); c != 0 || rank == nil {
				return c
			}
			return cmp.Compare(rank[a], rank[b])
		})
		for k, i := range res.Order {
			numbers[i] = k + 1
		}
	}
	disc := make([]geom.Region, n)
	bounds := make([]geom.Rect, n)
	for i, it := range items {
		disc[i] = it.Cutout.Rotate(-angles[i])
		bounds[i] = disc[i].Bounds()
	}

	// One slot for each number.
	type slot struct {
		item, part int
		spots      []spot
		free       int
		chosen     int
	}
	var slots []*slot
	for i, it := range items {
		for k := range it.Cutout.Polygons() {
			slots = append(slots, &slot{item: i, part: k, chosen: -1})
		}
	}
	reach := p.Derived().CutRadius
	// The rim marks as numbered, in the disc frame, and how near the centre
	// they come. Nothing inside that need be measured against them.
	marks := make([]geom.Region, n)
	marksFrom := math.Inf(1)
	for i, it := range items {
		marks[i] = rimBoxes(numbers[i], len(it.Cutout.Polygons()), p).Rotate(-angles[i])
		marksFrom = math.Min(marksFrom, innermost(marks[i]))
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	for _, sl := range slots {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			i, num := sl.item, numbers[sl.item]
			whole := items[i].Cutout
			part := whole.Polygons()[sl.part]
			own := part.Region()
			measure := func(at geom.Pt, preferred bool) spot {
				box := CutoutNumberBox(num, at, p)
				turned := box.Rotate(-angles[i])
				s := spot{at: at, box: turned, bounds: turned.Bounds(), preferred: preferred}
				dist := geom.Distance(box, own)
				if dist < p.NumberGap-slack || dist > p.NumberMaxDist+slack ||
					geom.Distance(box, whole) < p.NumberGap-slack || box.MaxRadius() > reach+slack {
					s.fault += faultOwn
				}
				if box.MaxRadius()+p.NumberGap > marksFrom {
					for _, mark := range marks {
						if geom.Distance(turned, mark) < p.NumberGap-slack {
							s.fault += faultCollision
						}
					}
				}
				need := math.Max(p.NumberGap, dist+p.NumberMargin)
				// Cutouts farther than this make no difference.
				far := dist + 4*p.NumberMargin + p.NumberGap
				clear := far
				for j := range n {
					if j == i || s.bounds.Gap(bounds[j]) >= far {
						continue
					}
					d := geom.Distance(turned, disc[j])
					clear = math.Min(clear, d)
					switch {
					case d < p.NumberGap-slack:
						s.fault += faultCollision
					case d < need-slack:
						s.fault += faultAmbiguous
					}
				}
				s.clearance = clear - dist
				s.score = s.clearance - 0.5*dist
				return s
			}
			if prefer != nil && sl.part < len(prefer[i]) {
				at := prefer[i][sl.part]
				if longest > 0 {
					at = fitNumber(num, longest, at, own, p)
				}
				sl.spots = append(sl.spots, measure(at, true))
			}
			all := candidates(num, part, whole, p, false)
			if len(all) == 0 {
				all = candidates(num, part, whole, p, true)
			}
			for _, c := range all {
				sl.spots = append(sl.spots, measure(c.at, false))
			}
			if len(sl.spots) == 0 {
				// An outline too small to ring.
				sl.spots = append(sl.spots, measure(own.Bounds().Center(), false))
			}
			for _, s := range sl.spots {
				if s.fault == 0 {
					sl.free++
				}
			}
		}()
	}
	wg.Wait()

	// choose picks the best position of a number, given those of the others.
	choose := func(sl *slot) {
		best, least := -1, 0
		for c := range sl.spots {
			s := &sl.spots[c]
			fault := s.fault
			if best >= 0 && fault > least {
				continue
			}
			for _, other := range slots {
				if other == sl || other.chosen < 0 {
					continue
				}
				o := &other.spots[other.chosen]
				if s.bounds.Gap(o.bounds) < p.NumberGap && geom.Distance(s.box, o.box) < p.NumberGap-slack {
					fault += faultCollision
				}
			}
			better := best < 0 || fault < least
			if !better && fault == least {
				// A sound position that is already in use stays.
				b := &sl.spots[best]
				better = !(b.preferred && least == 0) && (s.preferred && fault == 0 || s.score > b.score)
			}
			if better {
				best, least = c, fault
			}
		}
		sl.chosen = best
	}
	byFreedom := slices.Clone(slots)
	slices.SortStableFunc(byFreedom, func(a, b *slot) int { return cmp.Compare(a.free, b.free) })
	for range settlePasses {
		for _, sl := range byFreedom {
			choose(sl)
		}
	}

	res.Clarity = math.Inf(1)
	for _, sl := range slots {
		s := sl.spots[sl.chosen]
		res.Placements[sl.item].Labels = append(res.Placements[sl.item].Labels, s.at)
		res.Clarity = math.Min(res.Clarity, s.clearance)
	}
	if len(slots) == 0 {
		res.Clarity = 0
	}
	res.Spread = spreadOf(res.Placements)
	return res
}

// spreadOf is the smallest rotation difference between two placements, or zero
// for fewer than two.
func spreadOf(pl []Placement) float64 {
	if len(pl) < 2 {
		return 0
	}
	least := 360.0
	for i := range pl {
		for j := range i {
			d := math.Mod(math.Abs(pl[i].Angle-pl[j].Angle), 360)
			least = math.Min(least, math.Min(d, 360-d))
		}
	}
	return least
}

// Damage grades a layout by its verification errors, to choose the least bad of
// several. Fields count in the order listed; less is better.
type Damage struct {
	// Segments is how many segments stand in the way: a set, chosen greedily,
	// such that every problem involves one of them. Changing those is the least
	// an operator has to do.
	Segments int
	// Rims counts the places where a rim mark is crowded: by another mark, a
	// cutout or a cutout number.
	Rims int
	// Area is the disc area, in mm², where cutouts come closer than the web.
	Area float64
	// Problems counts the errors.
	Problems int
}

// Compare is negative if d is less damage than e.
func (d Damage) Compare(e Damage) int {
	return cmp.Or(cmp.Compare(d.Segments, e.Segments), cmp.Compare(d.Rims, e.Rims),
		// Areas that differ by rounding count as equal.
		cmp.Compare(math.Round(d.Area*10), math.Round(e.Area*10)),
		cmp.Compare(d.Problems, e.Problems))
}

// Assess measures the errors that Verify reported.
func Assess(issues []segment.Issue) Damage {
	var d Damage
	blamed := map[int]bool{}
	var pairs [][2]int
	weak := false
	for _, i := range issues {
		d.Problems++
		switch i.Code {
		case "web":
			d.Area += i.Disc.Area()
		case "rim", "rim-cut", "rim-number":
			d.Rims++
		}
		switch {
		case i.Segment == 0:
			weak = true
		case i.Other == 0:
			blamed[i.Segment] = true
		default:
			pairs = append(pairs, [2]int{i.Segment, i.Other})
		}
	}
	for {
		// Blame the segment in the most conflicts that no blamed one explains.
		count := map[int]int{}
		for _, q := range pairs {
			if !blamed[q[0]] && !blamed[q[1]] {
				count[q[0]]++
				count[q[1]]++
			}
		}
		worst := 0
		for n, c := range count {
			if worst == 0 || c > count[worst] || c == count[worst] && n < worst {
				worst = n
			}
		}
		if worst == 0 {
			break
		}
		blamed[worst] = true
	}
	d.Segments = len(blamed)
	if weak {
		d.Segments++
	}
	return d
}

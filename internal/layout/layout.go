package layout

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"doodledisc/internal/geom"
	"doodledisc/internal/project"
)

// Item is one segment to place. Item i carries number i+1.
type Item struct {
	Cutout geom.Region // paper frame
	Angle  *float64    // fixed disc rotation, if locked
}

// Placement is the result for one item.
type Placement struct {
	Angle  float64   `json:"angle"`
	Labels []geom.Pt `json:"labels"`
}

// Result is a complete layout.
type Result struct {
	Placements []Placement `json:"placements"`
	// Spread is the smallest rotation difference between two segments.
	Spread float64 `json:"spread"`
	// Clarity is the least extra distance, in mm, from any number to another
	// segment's cutout compared with its own.
	Clarity float64 `json:"clarity"`
	// Solved counts the restarts that placed every segment.
	Solved int `json:"solved"`
}

// Demand is the fraction of each radius that the cutouts need, webs included.
// Above 1 no layout exists.
type Demand struct {
	Step float64   `json:"step"` // mm between rows
	Fill []float64 `json:"fill"`
	Peak float64   `json:"peak"`
	At   float64   `json:"at"` // radius of the peak
}

// Failure explains why no layout was found.
type Failure struct {
	Segment int    `json:"segment"` // 1-based; 0 if not specific
	Message string `json:"message"`
	Demand  Demand `json:"demand"`
}

func (f *Failure) Error() string { return f.Message }

// MeasureDemand computes the radial demand of a set of cutouts.
func MeasureDemand(cutouts []geom.Region, p project.Params) Demand {
	g := newGrid(p)
	total := make([]int, g.rows)
	for _, c := range cutouts {
		// Half the web on each side. The row padding is removed again, since
		// this is an estimate rather than a collision test.
		m := g.raster(c, p.MinWeb/2-g.dr/2)
		for k, r := range m.rows {
			total[r] += mask{data: m.data[k*g.words : (k+1)*g.words]}.count()
		}
	}
	d := Demand{Step: g.dr, Fill: make([]float64, g.rows)}
	for r, n := range total {
		d.Fill[r] = float64(n) / float64(g.bins)
		if d.Fill[r] > d.Peak {
			d.Peak, d.At = d.Fill[r], (float64(r)+0.5)*g.dr
		}
	}
	return d
}

type labelMasks struct {
	candidate
	raw, gap, amb mask
}

type itemData struct {
	source    geom.Region
	cut, web  mask
	rim, rimG mask
	parts     [][]labelMasks
	shift     int // locked shift, or -1
	weight    int
}

type occupancy struct {
	cut, web, labelGap, labelAmb, rim bitmap
}

func (g grid) newOccupancy() *occupancy {
	return &occupancy{g.newBitmap(), g.newBitmap(), g.newBitmap(), g.newBitmap(), g.newBitmap()}
}

func (o *occupancy) reset() {
	for _, b := range []bitmap{o.cut, o.web, o.labelGap, o.labelAmb, o.rim} {
		clear(b)
	}
}

type solver struct {
	g     grid
	p     project.Params
	items []itemData
}

func (s *solver) cutoutFits(o *occupancy, it *itemData, sh int) bool {
	return !s.g.hits(o.web, it.cut, sh) && !s.g.hits(o.labelAmb, it.cut, sh) && !s.g.hits(o.rim, it.rim, sh)
}

func (s *solver) labelFits(o *occupancy, c *labelMasks, sh int) bool {
	return !s.g.hits(o.labelGap, c.raw, sh) && !s.g.hits(o.cut, c.amb, sh)
}

func (s *solver) addCutout(o *occupancy, it *itemData, sh int) {
	s.g.add(o.cut, it.cut, sh)
	s.g.add(o.web, it.web, sh)
	s.g.add(o.rim, it.rimG, sh)
}

func (s *solver) addLabel(o *occupancy, c *labelMasks, sh int) {
	s.g.add(o.labelGap, c.gap, sh)
	s.g.add(o.labelAmb, c.amb, sh)
}

// labels picks one candidate per part at shift sh, or reports failure. Numbers
// of the same segment must also keep apart.
func (s *solver) labels(o *occupancy, it *itemData, sh int, rng *rand.Rand, own []geom.Region) ([]int, bool) {
	chosen := make([]int, len(it.parts))
	own = own[:0]
	for k, cands := range it.parts {
		found := false
		start := rng.IntN(len(cands))
		for j := range cands {
			c := (start + j) % len(cands)
			if !s.labelFits(o, &cands[c], sh) {
				continue
			}
			if slices.ContainsFunc(own, func(r geom.Region) bool {
				return geom.Distance(r, cands[c].box) < s.p.NumberGap
			}) {
				continue
			}
			chosen[k], found = c, true
			own = append(own, cands[c].box)
			break
		}
		if !found {
			return nil, false
		}
	}
	return chosen, true
}

type attempt struct {
	ok     bool
	shifts []int
	labels [][]int
	failed int // index of the item that could not be placed
	placed int
	score  float64
}

func (s *solver) binDist(a, b int) int {
	d := (a - b + s.g.bins) % s.g.bins
	return min(d, s.g.bins-d)
}

// Search limits. evictionsPerItem bounds the repair work of one restart.
const (
	evictionsPerItem = 4
	// lockedFirst outranks the size of any item in the placement order.
	lockedFirst = 1e12
	batch       = 32
	// enough successful restarts to choose from.
	enough = 24
	// shortlist is the number of restarts compared for number clarity.
	shortlist = 8
	// clarityWeight trades mm of number clearance against degrees of spread.
	clarityWeight = 6.0
	// progressInterval is how often a long search reports.
	progressInterval = 2 * time.Second
)

// pickShift chooses a feasible rotation for item i given the placed items, with
// the numbers that go with it.
func (s *solver) pickShift(i int, o *occupancy, used []int, tight bool, origin int, rng *rand.Rand, sc *scratch) (int, []int, bool) {
	it := &s.items[i]
	feasible, weights := sc.feasible[:0], sc.weights[:0]
	if it.shift >= 0 {
		if s.cutoutFits(o, it, it.shift) {
			feasible, weights = append(feasible, it.shift), append(weights, 1)
		}
	} else {
		for k := range s.g.bins {
			sh := (origin + k) % s.g.bins
			if !s.cutoutFits(o, it, sh) {
				continue
			}
			w := 1.0
			if len(used) > 0 {
				near := s.g.bins
				for _, u := range used {
					near = min(near, s.binDist(sh, u))
				}
				w = float64(near*near) + 1
			}
			feasible, weights = append(feasible, sh), append(weights, w)
		}
	}
	for len(feasible) > 0 {
		var pick int
		if !tight {
			var total float64
			for _, w := range weights {
				total += w
			}
			x := rng.Float64() * total
			for pick = 0; pick < len(weights)-1 && x >= weights[pick]; pick++ {
				x -= weights[pick]
			}
		}
		sh := feasible[pick]
		if chosen, ok := s.labels(o, it, sh, rng, sc.own); ok {
			return sh, chosen, true
		}
		feasible = slices.Delete(feasible, pick, pick+1)
		weights = slices.Delete(weights, pick, pick+1)
	}
	return 0, nil, false
}

func (s *solver) addItem(o *occupancy, a *attempt, i int) {
	it := &s.items[i]
	s.addCutout(o, it, a.shifts[i])
	for k, c := range a.labels[i] {
		s.addLabel(o, &it.parts[k][c], a.shifts[i])
	}
}

type scratch struct {
	feasible []int
	weights  []float64
	own      []geom.Region
}

// try runs one randomized placement. Items go in greedily; when one does not
// fit, a few placed items sharing its radii are lifted and placed again after
// it. Restarts alternate between spreading rotations apart, for concealment,
// and first-fit packing, for crowded discs.
func (s *solver) try(restart int, seed uint64, o *occupancy) attempt {
	rng := rand.New(rand.NewPCG(seed, uint64(restart)))
	n := len(s.items)
	queue := make([]int, n)
	key := make([]float64, n)
	for i := range queue {
		queue[i] = i
		key[i] = float64(s.items[i].weight)
		if restart > 1 {
			key[i] *= 0.4 + 1.2*rng.Float64()
		}
		if s.items[i].shift >= 0 {
			// Locked items go first, in an order that also varies by restart.
			key[i] += lockedFirst
		}
	}
	slices.SortStableFunc(queue, func(a, b int) int { return cmp.Compare(key[b], key[a]) })
	tight := restart%3 == 2
	origin := rng.IntN(s.g.bins)

	o.reset()
	a := attempt{shifts: make([]int, n), labels: make([][]int, n)}
	sc := &scratch{feasible: make([]int, 0, s.g.bins), weights: make([]float64, 0, s.g.bins)}
	var placed, used []int
	var reserved *occupancy
	for evictions := 0; len(queue) > 0; {
		i := queue[0]
		view := o
		if s.items[i].shift >= 0 {
			// Where the other locked cutouts will be is already known, so
			// numbers chosen now must leave room for them.
			if reserved == nil {
				reserved = s.g.newOccupancy()
			}
			reserved.reset()
			for _, j := range placed {
				s.addItem(reserved, &a, j)
			}
			for j := range s.items {
				if sh := s.items[j].shift; sh >= 0 && j != i && !slices.Contains(placed, j) {
					s.addCutout(reserved, &s.items[j], sh)
				}
			}
			view = reserved
		}
		sh, chosen, ok := s.pickShift(i, view, used, tight, origin, rng, sc)
		if ok {
			a.shifts[i], a.labels[i] = sh, chosen
			s.addItem(o, &a, i)
			placed, used = append(placed, i), append(used, sh)
			queue = queue[1:]
			a.placed = max(a.placed, len(placed))
			continue
		}
		// Lift items that compete for the same radii. A locked item returns to
		// its own rotation, but its numbers may then move.
		var rivals []int
		for k, j := range placed {
			if s.items[j].overlaps(&s.items[i]) {
				rivals = append(rivals, k)
			}
		}
		if len(rivals) == 0 || evictions >= evictionsPerItem*n {
			a.failed = i
			return a
		}
		evictions++
		rng.Shuffle(len(rivals), func(x, y int) { rivals[x], rivals[y] = rivals[y], rivals[x] })
		rivals = rivals[:min(len(rivals), 1+rng.IntN(3))]
		slices.Sort(rivals)
		var lifted []int
		for k := len(rivals) - 1; k >= 0; k-- {
			at := rivals[k]
			lifted = append(lifted, placed[at])
			placed = slices.Delete(placed, at, at+1)
			used = slices.Delete(used, at, at+1)
		}
		queue = slices.Insert(queue, 1, lifted...)
		o.reset()
		for _, j := range placed {
			s.addItem(o, &a, j)
		}
		origin = rng.IntN(s.g.bins)
	}
	a.ok = true
	if n > 1 {
		minGap, sum := s.g.bins, 0
		for i := range n {
			near := s.g.bins
			for j := range n {
				if i != j {
					near = min(near, s.binDist(a.shifts[i], a.shifts[j]))
				}
			}
			minGap = min(minGap, near)
			sum += near
		}
		a.score = (float64(minGap) + float64(sum)/float64(n)) * s.g.binDeg()
	}
	return a
}

// overlaps reports whether two items occupy any common radius.
func (it *itemData) overlaps(o *itemData) bool {
	a, b := it.web.rows, o.web.rows
	return len(a) > 0 && len(b) > 0 && a[0] <= b[len(b)-1] && b[0] <= a[len(a)-1]
}

// polish moves every number to its clearest valid position: far from other
// segments' cutouts relative to the distance to its own. It returns the
// worst clearance: how much farther any number is from a foreign cutout than
// from its own.
func (s *solver) polish(a *attempt) float64 {
	n := len(s.items)
	disc := make([]geom.Region, n) // cutouts in the disc frame
	for i := range disc {
		disc[i] = s.items[i].cutDisc(a.shifts[i], s.g)
	}
	o := s.g.newOccupancy()
	clearance := make([][]float64, n)
	for i := range clearance {
		clearance[i] = make([]float64, len(s.items[i].parts))
	}
	for range 2 {
		for i := range n {
			it := &s.items[i]
			for k := range it.parts {
				o.reset()
				var ownLabels []geom.Region
				for j := range n {
					other := &s.items[j]
					if j != i {
						s.addCutout(o, other, a.shifts[j])
					}
					for m, c := range a.labels[j] {
						switch {
						case j != i:
							s.addLabel(o, &other.parts[m][c], a.shifts[j])
						case m != k:
							ownLabels = append(ownLabels, other.parts[m][c].box)
						}
					}
				}
				sh := a.shifts[i]
				best, score := a.labels[i][k], math.Inf(-1)
				for c := range it.parts[k] {
					cand := &it.parts[k][c]
					if !s.labelFits(o, cand, sh) || slices.ContainsFunc(ownLabels, func(r geom.Region) bool {
						return geom.Distance(r, cand.box) < s.p.NumberGap
					}) {
						continue
					}
					box := cand.box.Rotate(float64(sh) * s.g.binDeg())
					limit := cand.dist + 4*s.p.NumberMargin + s.p.NumberGap
					clear := limit
					for j := range n {
						if j != i {
							clear = math.Min(clear, geom.Distance(box, disc[j]))
						}
					}
					if v := (clear - cand.dist) - 0.5*cand.dist; v > score {
						clearance[i][k] = clear - cand.dist
						best, score = c, v
					}
				}
				a.labels[i][k] = best
			}
		}
	}
	worst := math.Inf(1)
	for _, c := range clearance {
		worst = math.Min(worst, slices.Min(c))
	}
	return worst
}

// A shift of s bins rotates a paper-frame shape counter-clockwise by s·binDeg
// into the disc frame, so the disc angle is -s·binDeg.
func (it *itemData) cutDisc(shift int, g grid) geom.Region {
	return it.source.Rotate(float64(shift) * g.binDeg())
}

func (g grid) angleOf(shift int) float64 {
	return math.Mod(360-float64(shift)*g.binDeg(), 360)
}

func (g grid) shiftOf(angle float64) int {
	s := int(math.Round(-angle / g.binDeg()))
	return ((s % g.bins) + g.bins) % g.bins
}

// Logf receives progress messages. It may be called from another goroutine.
type Logf func(format string, args ...any)

// Solve places every item. The same input and seed always give the same result.
// logf, if not nil, reports progress; long searches report periodically.
func Solve(items []Item, p project.Params, seed uint64, logf Logf) (*Result, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if len(items) == 0 {
		return nil, errors.New("layout: nothing to place")
	}
	s := &solver{g: newGrid(p), p: p, items: make([]itemData, len(items))}
	cutouts := make([]geom.Region, len(items))
	for i, it := range items {
		cutouts[i] = it.Cutout
	}
	demand := MeasureDemand(cutouts, p)
	fail := func(seg int, format string, args ...any) error {
		return &Failure{Segment: seg, Message: fmt.Sprintf(format, args...), Demand: demand}
	}
	if demand.Peak > 1 {
		return nil, fail(0, "at radius %.1f mm the cutouts need %.0f%% of the circle; move or scale the drawing, or split segments",
			demand.At, demand.Peak*100)
	}
	art := p.Derived().ArtRadius
	rimNeed := 0.0
	for i, it := range items {
		if r := it.Cutout.MaxRadius(); r > art+0.01 {
			return nil, fail(i+1, "segment %d reaches radius %.1f mm, beyond the art radius %.1f mm", i+1, r, art)
		}
		b := rimBoxes(i+1, len(it.Cutout.Polygons()), p).Rotate(-textRotation(p)).Bounds()
		rimNeed += (b.Size().X + p.RimNumberGap) / p.Derived().DigitsOuter
	}
	if rimNeed > 2*math.Pi {
		return nil, fail(0, "%d numbers do not fit around the rim; merge segments or enlarge the disc", len(items))
	}

	var wg sync.WaitGroup
	errs := make([]error, len(items))
	limit := make(chan struct{}, runtime.NumCPU())
	for i := range items {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			n := i + 1
			c := items[i].Cutout
			rim := rimBoxes(n, len(c.Polygons()), p)
			d := itemData{
				source: c,
				cut:    s.g.raster(c, 0), web: s.g.raster(c, p.MinWeb),
				rim: s.g.raster(rim, 0), rimG: s.g.raster(rim, p.RimNumberGap),
				shift: -1,
			}
			d.weight = d.web.count()
			if a := items[i].Angle; a != nil {
				d.shift = s.g.shiftOf(*a)
			}
			for _, part := range c.Polygons() {
				var ms []labelMasks
				for _, cand := range candidates(n, part, c, p) {
					ms = append(ms, labelMasks{
						candidate: cand,
						raw:       s.g.raster(cand.box, 0),
						gap:       s.g.raster(cand.box, p.NumberGap),
						amb:       s.g.raster(cand.box, math.Max(p.NumberGap, cand.dist+p.NumberMargin)),
					})
				}
				if len(ms) == 0 {
					errs[i] = fail(n, "no room for the number beside a cutout of segment %d; move or scale the drawing", n)
				}
				d.parts = append(d.parts, ms)
			}
			s.items[i] = d
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}

	positions := 0
	for _, it := range s.items {
		for _, part := range it.parts {
			positions += len(part)
		}
	}
	logf("placing %d segments (%d candidate number positions), up to %d restarts", len(items), positions, p.Restarts)
	var finished, found atomic.Int64
	stop := heartbeat(func() {
		logf("still searching: %d of up to %d restarts finished, %d solved", finished.Load(), p.Restarts, found.Load())
	})
	defer stop()

	// Restarts run in fixed batches, so stopping early stays deterministic.
	results := make([]attempt, 0, p.Restarts)
	succeeded := 0
	for len(results) < p.Restarts && succeeded < enough {
		first := len(results)
		results = results[:min(p.Restarts, first+batch)]
		var next atomic.Int64
		next.Store(int64(first))
		for range runtime.NumCPU() {
			wg.Add(1)
			go func() {
				defer wg.Done()
				o := s.g.newOccupancy()
				for {
					r := int(next.Add(1) - 1)
					if r >= len(results) {
						return
					}
					results[r] = s.try(r, seed, o)
					if results[r].ok {
						found.Add(1)
					}
					finished.Add(1)
				}
			}()
		}
		wg.Wait()
		for _, a := range results[first:] {
			if a.ok {
				succeeded++
			}
		}
	}

	solved := 0
	for _, a := range results {
		if a.ok {
			solved++
		}
	}
	if solved == 0 {
		// Report the segment that blocked the most complete attempts.
		count := make([]int, len(items))
		most := 0
		for _, a := range results {
			most = max(most, a.placed)
		}
		for _, a := range results {
			if a.placed >= most-1 {
				count[a.failed]++
			}
		}
		worst := 0
		for i, c := range count {
			if c > count[worst] {
				worst = i
			}
		}
		locked := ""
		if items[worst].Angle != nil {
			locked = " (it is locked; unlock it or change its angle)"
		}
		return nil, fail(worst+1, "no layout found: segment %d would not fit%s; at most %d of %d segments were placed in %d attempts. Peak fill is %.0f%% at radius %.1f mm",
			worst+1, locked, most, len(items), len(results), demand.Peak*100, demand.At)
	}

	stop()
	logf("%d of %d restarts solved; choosing the clearest", solved, len(results))
	// Among the best spread rotations, prefer the clearest numbering.
	var finalists []attempt
	for _, a := range results {
		if a.ok {
			finalists = append(finalists, a)
		}
	}
	slices.SortStableFunc(finalists, func(a, b attempt) int { return cmp.Compare(b.score, a.score) })
	finalists = finalists[:min(len(finalists), shortlist)]
	clarity := make([]float64, len(finalists))
	for k := range finalists {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			clarity[k] = s.polish(&finalists[k])
		}()
	}
	wg.Wait()
	pick, value := 0, math.Inf(-1)
	for k, a := range finalists {
		// Clearance beyond a few margins no longer helps a reader.
		if v := clarityWeight*math.Min(clarity[k], 3*p.NumberMargin+p.NumberGap) + a.score; v > value {
			pick, value = k, v
		}
	}
	a := finalists[pick]
	res := &Result{Solved: solved, Clarity: clarity[pick], Placements: make([]Placement, len(items))}
	for i := range items {
		pl := Placement{Angle: s.g.angleOf(a.shifts[i])}
		for k, c := range a.labels[i] {
			pl.Labels = append(pl.Labels, s.items[i].parts[k][c].at)
		}
		res.Placements[i] = pl
	}
	if len(items) > 1 {
		res.Spread = 360
		for i := range items {
			for j := range i {
				d := math.Abs(res.Placements[i].Angle - res.Placements[j].Angle)
				res.Spread = math.Min(res.Spread, math.Min(d, 360-d))
			}
		}
	}
	return res, nil
}

// heartbeat calls report at intervals until the returned function is called,
// which waits for any call in progress.
func heartbeat(report func()) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(progressInterval)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				report()
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(done)
		wg.Wait()
	})
}

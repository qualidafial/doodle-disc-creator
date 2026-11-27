package layout

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Item is one segment to place. Item i carries number i+1, unless the numbers
// are to run in order around the disc; see Result.Order.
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
	// Order is set when numbers run in order around the disc: item Order[k]
	// received number k+1. Placements stay indexed by item.
	Order []int `json:"order,omitempty"`
	// Kept is set when no new layout was made and the one already there stands.
	Kept bool `json:"kept,omitempty"`
}

// Demand is the fraction of each radius that the cutouts need, webs included.
// Above 1 no layout exists.
type Demand struct {
	Step float64   `json:"step"` // mm between rows
	Fill []float64 `json:"fill"`
	Peak float64   `json:"peak"`
	At   float64   `json:"at"` // radius of the peak
	// Marks is the further fraction that rim marks take at the radii where
	// cutouts reach into their band, and is nil if none do. It is not part of
	// Peak.
	Marks []float64 `json:"marks,omitempty"`
}

// Failure explains why no layout was found.
type Failure struct {
	Segment int    `json:"segment"` // 1-based; 0 if not specific
	Message string `json:"message"`
	Demand  Demand `json:"demand"`
	// format and args made the message.
	format string
	args   []any
}

func (f *Failure) Error() string { return f.Message }

// segNo is a segment number among the arguments of a failure message, so that
// the message can follow a renumbering.
type segNo int

// Renumber returns the failure as it reads once each segment number n has become
// to(n). A message naming two segments still names the lower first, and blames
// the higher.
func (f *Failure) Renumber(to func(int) int) *Failure {
	out := *f
	out.args = slices.Clone(f.args)
	var at, numbers []int
	for i, a := range out.args {
		if n, ok := a.(segNo); ok {
			at, numbers = append(at, i), append(numbers, to(int(n)))
		}
	}
	slices.Sort(numbers)
	for k, i := range at {
		out.args[i] = segNo(numbers[k])
	}
	// The segment at fault is one of those the message names.
	if out.Segment > 0 && len(numbers) > 0 {
		out.Segment = numbers[len(numbers)-1]
	}
	out.Message = fmt.Sprintf(out.format, out.args...)
	return &out
}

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
	if slices.ContainsFunc(cutouts, func(c geom.Region) bool { return inBand(c, p) }) {
		d.Marks = make([]float64, g.rows)
		first := int(p.Derived().ArtRadius / g.dr)
		for i, c := range cutouts {
			m := g.raster(rimBoxes(i+1, len(c.Polygons()), p), -g.dr/2)
			for k, r := range m.rows {
				if r >= first && total[r] > 0 {
					d.Marks[r] += float64(mask{data: m.data[k*g.words : (k+1)*g.words]}.count()) / float64(g.bins)
				}
			}
		}
	}
	return d
}

type labelMasks struct {
	candidate
	raw, gap, amb mask
	band          bool // reaches into the rim band
}

type itemData struct {
	// source is the cutout in the paper frame, turned for a locked segment by
	// what its angle is off the grid. The rasters and number boxes are turned
	// likewise, so that its shift stands for exactly the locked angle.
	source    geom.Region
	cut, web  mask
	rim, rimG mask
	// For the rim band: whether the cutout reaches into it and, if so, the
	// cutout padded by the number gap; and, if any cutout does, the area this
	// segment's rim mark may cover, plain and padded.
	band        bool
	cutN        mask
	mark, markN mask
	parts       [][]labelMasks
	shift       int      // locked shift, or -1
	lock        *float64 // locked angle, in [0, 360)
	weight      int
	// first is the index of each part's first candidate among all candidates,
	// and firstPart that of the first part among all parts.
	first     []int
	firstPart int
}

type occupancy struct {
	cut, labelGap, marks bitmap
}

func (g grid) newOccupancy() *occupancy {
	return &occupancy{g.newBitmap(), g.newBitmap(), g.newBitmap()}
}

func (o *occupancy) reset() {
	clear(o.cut)
	clear(o.labelGap)
	clear(o.marks)
}

type solver struct {
	g     grid
	p     project.Params
	items []itemData
	// band is set when some cutout reaches into the rim band.
	band bool
	// Totals over all items, and the pairwise collision tables.
	candidates, parts int
	pair              [][]angles // [i][j]: rotations of j relative to i that collide
	near              [][]uint64 // see nearSet
}

func (s *solver) labelFits(o *occupancy, c *labelMasks, sh int) bool {
	return !s.g.hits(o.labelGap, c.raw, sh) && !s.g.hits(o.cut, c.amb, sh) &&
		!(c.band && s.g.hits(o.marks, c.gap, sh))
}

func (s *solver) binDist(a, b int) int {
	d := (a - b + s.g.bins) % s.g.bins
	return min(d, s.g.bins-d)
}

// Restart limits.
const (
	batch = 32
	// enough successful restarts to choose from.
	enough = 24
	// quickBatches look for several solutions before settling for any.
	quickBatches = 2
	// shortlist is the number of restarts compared for number clarity.
	shortlist = 8
	// clarityWeight trades mm of number clearance against degrees of spread.
	clarityWeight = 6.0
	// progressInterval is how often a long search reports.
	progressInterval = 2 * time.Second
)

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
						s.g.add(o.cut, other.cut, a.shifts[j])
						s.g.add(o.marks, other.mark, a.shifts[j])
					}
					for m, c := range a.labels[j] {
						switch {
						case j != i:
							s.g.add(o.labelGap, other.parts[m][c].gap, a.shifts[j])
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

// normalAngle returns an angle as one in [0, 360).
func normalAngle(a float64) *float64 {
	a = math.Mod(a, 360)
	if a < 0 {
		a += 360
	}
	// Adding to a tiny negative angle can round up to a whole turn, and -0 is 0.
	if a >= 360 || a == 0 {
		a = 0
	}
	return &a
}

// angleAt is the disc angle of item i at a shift: exactly the locked angle for a
// locked item.
func (s *solver) angleAt(i, shift int) float64 {
	if a := s.items[i].lock; a != nil {
		return *a
	}
	return s.g.angleOf(shift)
}

// Logf receives progress messages. It may be called from another goroutine.
type Logf func(format string, args ...any)

// Solve places every item. The same input and seed always give the same result.
// logf, if not nil, reports progress; long searches report periodically.
//
// With numbers in order around the disc, the order of the items does not affect
// the result either, so laying out a renumbered drawing again changes nothing.
func Solve(items []Item, p project.Params, seed uint64, logf Logf) (*Result, error) {
	sorted, at := searchOrder(items, p)
	res, err := solve(sorted, at, p, seed, logf)
	if err != nil {
		return nil, err
	}
	res.restore(at)
	return res, nil
}

// searchOrder returns the items in the order they are searched, and at, where
// at[k] is the caller's index of the item searched k-th.
func searchOrder(items []Item, p project.Params) (sorted []Item, at []int) {
	at = make([]int, len(items))
	for i := range at {
		at[i] = i
	}
	if p.NumbersInOrder {
		slices.SortStableFunc(at, func(a, b int) int { return compareItems(items[a], items[b]) })
	}
	sorted = make([]Item, len(items))
	for k, i := range at {
		sorted[k] = items[i]
	}
	return sorted, at
}

// restore turns a result in search order into one in the caller's order.
func (r *Result) restore(at []int) {
	placements := make([]Placement, len(at))
	for k, i := range at {
		placements[i] = r.Placements[k]
	}
	r.Placements = placements
	for n, k := range r.Order {
		r.Order[n] = at[k]
	}
}

// room is the number whose size is reserved for item i of n. When the numbers
// are assigned afterwards, any item may receive the longest.
func room(i, n int, p project.Params) int {
	if p.NumbersInOrder {
		return n
	}
	return i + 1
}

// newSolver rasterises the items, given in search order, with at most
// perCutout number positions beside each cutout.
func newSolver(items []Item, p project.Params, perCutout int) *solver {
	s := &solver{g: newGrid(p), p: p, items: make([]itemData, len(items))}
	s.band = slices.ContainsFunc(items, func(it Item) bool { return inBand(it.Cutout, p) })
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	for i := range items {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			n := room(i, len(items), p)
			c := items[i].Cutout
			d := itemData{shift: -1}
			// trim turns paper geometry so that a whole shift gives the locked
			// angle.
			trim := func(r geom.Region) geom.Region { return r }
			if a := items[i].Angle; a != nil {
				d.shift, d.lock = s.g.shiftOf(*a), normalAngle(*a)
				if off := math.Remainder(s.g.angleOf(d.shift)-*d.lock, 360); math.Abs(off) > 1e-9 {
					trim = func(r geom.Region) geom.Region { return r.Rotate(off) }
				}
			}
			d.source = trim(c)
			rim := trim(rimBoxes(n, len(c.Polygons()), p))
			d.cut, d.web = s.g.raster(d.source, 0), s.g.raster(d.source, p.MinWeb)
			d.rim, d.rimG = s.g.raster(rim, 0), s.g.raster(rim, p.RimNumberGap)
			d.weight = d.web.count()
			// own is the room of this segment's rim mark, in the paper frame.
			var own geom.Region
			if s.band {
				own = rimRoom(i, len(items), len(c.Polygons()), p)
				mark := trim(own)
				d.mark, d.markN = s.g.raster(mark, 0), s.g.raster(mark, p.NumberGap)
				if d.band = inBand(c, p); d.band {
					d.cutN = s.g.raster(d.source, p.NumberGap)
				}
			}
			for _, part := range c.Polygons() {
				all := candidates(n, part, c, p, false)
				if d.band {
					// A number stays clear of its own rim mark at any angle.
					all = slices.DeleteFunc(all, func(k candidate) bool {
						return inBand(k.box, p) && meetsRim(k.box, own, p)
					})
				}
				var ms []labelMasks
				for _, cand := range spread(all, perCutout) {
					band := d.band && inBand(cand.box, p)
					cand.box = trim(cand.box)
					ms = append(ms, labelMasks{
						candidate: cand,
						raw:       s.g.raster(cand.box, 0),
						gap:       s.g.raster(cand.box, p.NumberGap),
						amb:       s.g.raster(cand.box, math.Max(p.NumberGap, cand.dist+p.NumberMargin)),
						band:      band,
					})
				}
				d.parts = append(d.parts, ms)
			}
			s.items[i] = d
		}()
	}
	wg.Wait()
	return s
}

// solve is Solve for items in search order; at gives the numbers by which
// failures refer to them.
func solve(items []Item, at []int, p project.Params, seed uint64, logf Logf) (*Result, error) {
	name := func(i int) segNo { return segNo(at[i] + 1) }
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if len(items) == 0 {
		return nil, errors.New("layout: nothing to place")
	}
	cutouts := make([]geom.Region, len(items))
	for i, it := range items {
		cutouts[i] = it.Cutout
	}
	demand := MeasureDemand(cutouts, p)
	fail := func(seg segNo, format string, args ...any) error {
		return &Failure{Segment: int(seg), Message: fmt.Sprintf(format, args...), Demand: demand,
			format: format, args: args}
	}
	if demand.Peak > 1 {
		return nil, fail(0, "at radius %.1f mm the cutouts need %.0f%% of the circle; move or scale the drawing, or split segments",
			demand.At, demand.Peak*100)
	}
	reach := p.Derived().CutRadius
	rimNeed := 0.0
	for i, it := range items {
		if r := it.Cutout.MaxRadius(); r > reach+0.01 {
			return nil, fail(name(i), "segment %d reaches radius %.1f mm, beyond the %.1f mm that cutouts may reach", name(i), r, reach)
		}
		if _, never := alwaysOwnRim(it.Cutout, i, len(items), p); never {
			return nil, fail(name(i), ownRimMessage, name(i))
		}
		if inBand(it.Cutout, p) && meetsRim(it.Cutout, rimRoom(i, len(items), len(it.Cutout.Polygons()), p), p) {
			return nil, fail(name(i), ownRoomMessage, name(i))
		}
		b := rimBoxes(room(i, len(items), p), len(it.Cutout.Polygons()), p).Rotate(-textRotation(p)).Bounds()
		rimNeed += (b.Size().X + p.RimNumberGap) / p.Derived().DigitsOuter
	}
	if rimNeed > 2*math.Pi {
		return nil, fail(0, "%d numbers do not fit around the rim; merge segments or enlarge the disc", len(items))
	}

	s := newSolver(items, p, maxCandidates)
	for i, it := range s.items {
		if slices.ContainsFunc(it.parts, func(part []labelMasks) bool { return len(part) == 0 }) {
			return nil, fail(name(i), "no room for the number beside a cutout of segment %d; move or scale the drawing", name(i))
		}
	}

	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	positions := 0
	for _, it := range s.items {
		for _, part := range it.parts {
			positions += len(part)
		}
	}
	logf("placing %d segments (%d candidate number positions), up to %d restarts", len(items), positions, p.Restarts)
	s.prepare()
	if i, j, locked, found := s.exclusion(); found {
		a, b := min(name(i), name(j)), max(name(i), name(j))
		if locked {
			return nil, fail(b, "locked segments %d and %d collide; unlock one or change its angle", a, b)
		}
		return nil, fail(b, "segments %d and %d cannot both fit at any angles; move or scale the drawing, or split one of them", a, b)
	}
	var finished, found atomic.Int64
	stop := heartbeat(func() {
		logf("still searching: %d of up to %d restarts finished, %d solved", finished.Load(), p.Restarts, found.Load())
	})
	defer stop()

	// Restarts run in fixed batches, so stopping early stays deterministic.
	results := make([]attempt, 0, p.Restarts)
	succeeded := 0
	walkers := make([]*walker, runtime.NumCPU())
	// history carries the segments that blocked one batch into the next.
	history := make([]float64, len(items))
	// proof is an attempt that examined every possibility and found none.
	var proof *attempt
	for len(results) < p.Restarts && succeeded < enough && proof == nil {
		// Once the quick batches are spent, one solution will do.
		if succeeded > 0 && len(results) >= quickBatches*batch {
			break
		}
		first := len(results)
		results = results[:min(p.Restarts, first+batch)]
		var next atomic.Int64
		next.Store(int64(first))
		for k := range walkers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					r := int(next.Add(1) - 1)
					if r >= len(results) {
						return
					}
					if walkers[k] == nil {
						walkers[k] = s.newWalker()
					}
					results[r] = walkers[k].try(r, seed, history)
					if results[r].ok {
						found.Add(1)
					}
					finished.Add(1)
				}
			}()
		}
		wg.Wait()
		for r, a := range results[first:] {
			if a.impossible && proof == nil {
				proof = &results[first+r]
			}
			if a.ok {
				succeeded++
			}
			for i, v := range a.blame {
				history[i] += v / float64(len(results)-first)
			}
		}
	}

	solved := 0
	for _, a := range results {
		if a.ok {
			solved++
		}
	}
	if solved == 0 && proof != nil {
		locked := ""
		if items[proof.failed].Angle != nil {
			locked = " (it is locked; unlock it or change its angle)"
		}
		return nil, fail(name(proof.failed), "no arrangement of angles fits: segment %d cannot be placed with the others%s; move or scale the drawing, or split segments",
			name(proof.failed), locked)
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
		return nil, fail(name(worst), "no layout found after %d attempts: segment %d would not fit%s; at most %d of %d segments were placed. Peak fill is %.0f%% at radius %.1f mm",
			len(results), name(worst), locked, most, len(items), demand.Peak*100, demand.At)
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
		pl := Placement{Angle: s.angleAt(i, a.shifts[i])}
		for k, c := range a.labels[i] {
			pl.Labels = append(pl.Labels, s.items[i].parts[k][c].at)
		}
		res.Placements[i] = pl
	}
	if p.NumbersInOrder {
		res.number(items, len(items), p)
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

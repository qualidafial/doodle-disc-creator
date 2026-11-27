package layout

import (
	"cmp"
	"errors"
	"math"
	"math/bits"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// A compromise is wanted when the search finds no layout. It places as many
// segments as it can clear of each other, then puts each remaining one where it
// does the least harm.
//
// The first stage is a repair search: it repeatedly takes a segment that is left
// out, puts it where it displaces the least, and sets aside whatever it
// displaced. A segment's weight grows each time it is displaced, so the search
// does not go round in circles.

const (
	// Attempts run in fixed batches, so stopping early stays deterministic.
	compromiseAttempts = 48
	compromiseBatch    = 16
	// movesPerItem and maxMoves bound the moves of one attempt.
	movesPerItem = 40
	maxMoves     = 1200
	// Beyond this many segments one batch of attempts has to do.
	manySegments = 48
	// rotationSample is the number of equally harmless rotations compared.
	rotationSample = 24
	// A compromise examines about this many number positions in total, but at
	// least leastPositions beside each cutout.
	compromisePositions = 3000
	leastPositions      = 24
	// conflictCharge, in mm², is added to the overlap of any two segments that
	// do not fit, so that those without overlapping cutouts count too.
	conflictCharge = 4.0
	// rimCharge, far beyond any overlap, is added where a rim mark is crowded.
	rimCharge = 1e5
	// restPasses is how often each segment left out is moved again.
	restPasses = 4
	// compromiseShortlist is the number of attempts measured exactly.
	compromiseShortlist = 6
)

// Compromise returns the least bad complete layout it finds for items that have
// no valid one: every item has an angle and every cutout a number. Locked
// angles are kept. The result is graded by Damage and normally leaves all but a
// few segments free of problems; it may happen to pass Verify. The same input
// and seed always give the same result.
func Compromise(items []Item, p project.Params, seed uint64, logf Logf) (*Result, error) {
	if len(items) == 0 {
		return nil, errors.New("layout: nothing to place")
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	logf("looking for the least bad placement of %d segments", len(items))
	sorted, at := searchOrder(items, p)
	cutouts := 0
	for _, it := range sorted {
		cutouts += len(it.Cutout.Polygons())
	}
	s := newSolver(sorted, p, max(leastPositions, min(maxCandidates, compromisePositions/max(1, cutouts))))
	s.prepare()
	cost := s.conflictCosts()

	var attempts []compromise
	fitters := make([]*fitter, runtime.NumCPU())
	limit := compromiseAttempts
	if len(items) > manySegments {
		limit = compromiseBatch
	}
	for len(attempts) < limit && !slices.ContainsFunc(attempts, func(c compromise) bool { return c.out == 0 }) {
		first := len(attempts)
		attempts = append(attempts, make([]compromise, compromiseBatch)...)
		var next atomic.Int64
		next.Store(int64(first))
		var wg sync.WaitGroup
		for k := range fitters {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					r := int(next.Add(1) - 1)
					if r >= len(attempts) {
						return
					}
					if fitters[k] == nil {
						fitters[k] = s.newFitter(cost)
					}
					attempts[r] = fitters[k].try(r, seed)
				}
			}()
		}
		wg.Wait()
	}
	slices.SortStableFunc(attempts, func(a, b compromise) int {
		return cmp.Or(cmp.Compare(a.out, b.out), cmp.Compare(a.area, b.area))
	})

	// The raster errs on the side of caution and does not see whether the disc
	// holds together, so exact measurement picks among the best.
	var best *Result
	var least Damage
	var seen [][]int
	longest := 0
	if p.NumbersInOrder {
		longest = len(items)
	}
	for _, a := range attempts {
		if len(seen) == compromiseShortlist {
			break
		}
		if slices.ContainsFunc(seen, func(sh []int) bool { return slices.Equal(sh, a.shifts) }) {
			continue
		}
		seen = append(seen, a.shifts)
		angles := make([]float64, len(items))
		prefer := make([][]geom.Pt, len(items))
		for i := range sorted {
			angles[i] = s.angleAt(i, a.shifts[i])
			if a.labels[i] == nil {
				continue
			}
			for k, c := range a.labels[i] {
				if c >= 0 {
					prefer[i] = append(prefer[i], s.items[i].parts[k][c].at)
				}
			}
			if len(prefer[i]) != len(a.labels[i]) {
				prefer[i] = nil
			}
		}
		res := arrange(sorted, angles, prefer, longest, p)
		numbered, placements := res.InOrder(sorted)
		if d := Assess(Verify(numbered, placements, p)); best == nil || d.Compare(least) < 0 {
			best, least = res, d
		}
		if least.Problems == 0 {
			break
		}
	}
	best.restore(at)
	logf("least bad placement: %d of %d segments in the way, %d problems", least.Segments, len(items), least.Problems)
	return best, nil
}

// conflictCosts gives, for every pair of segments and every rotation of the
// second relative to the first, how badly they conflict: zero where they fit,
// and otherwise a charge plus the area where their cutouts are too close, and
// much more where one's rim mark is crowded by the other's mark or cutouts.
func (s *solver) conflictCosts() [][][]float32 {
	n, w := len(s.items), s.g.words
	half := make([]mask, n)
	for i := range s.items {
		half[i] = s.g.raster(s.items[i].source, math.Max(0, s.p.MinWeb/2-s.g.dr/2))
	}
	cost := make([][][]float32, n)
	for i := range cost {
		cost[i] = make([][]float32, n)
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	for i := range n {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			turned, tmp := make(angles, w), make(angles, 2*w)
			cell := s.g.dr * s.g.dr * 2 * math.Pi / float64(s.g.bins)
			for j := i + 1; j < n; j++ {
				there, back := make([]float32, s.g.bins), make([]float32, s.g.bins)
				a, b := half[i], half[j]
				rims := s.collisions(s.items[i].rimG, s.items[j].rim, s.items[j].rimG, s.items[i].rim, tmp)
				// A cutout in a rim mark spoils it just the same.
				for x, word := range s.intoMarks(i, j, tmp) {
					rims[x] |= word
				}
				for d := range s.g.bins {
					if !s.pair[i][j].has(d) {
						continue
					}
					area := 0.0
					x := 0
					for k, row := range b.rows {
						for x < len(a.rows) && a.rows[x] < row {
							x++
						}
						if x == len(a.rows) {
							break
						}
						if a.rows[x] != row {
							continue
						}
						clear(turned)
						orRot(turned, b.data[k*w:(k+1)*w], d)
						shared := 0
						for y, v := range a.data[x*w : (x+1)*w] {
							shared += bits.OnesCount64(v & turned[y])
						}
						area += float64(shared) * (float64(row) + 0.5) * cell
					}
					v := float32(conflictCharge + area)
					if rims.has(d) {
						v += rimCharge
					}
					there[d], back[(s.g.bins-d)%s.g.bins] = v, v
				}
				cost[i][j], cost[j][i] = there, back
			}
		}()
	}
	wg.Wait()
	return cost
}

// compromise is the outcome of one attempt.
type compromise struct {
	shifts []int
	// labels holds the numbers chosen for each segment placed clear of the
	// others, and nil for the rest.
	labels [][]int
	out    int     // segments that could not be placed clear
	area   float64 // total conflict cost
}

// fitter runs one attempt at a time.
type fitter struct {
	s    *solver
	cost [][][]float32

	rng    *rand.Rand
	in     []bool // placed clear of each other
	shifts []int
	chosen []int // number candidate of each part of a placed segment
	weight []float64

	pending []bool // parts awaiting a number
	labels  bitmap // the other numbers
	scratch bitmap
	open    []angles // rotations clear of the placed segments
	load    []float64
}

func (s *solver) newFitter(cost [][][]float32) *fitter {
	n := len(s.items)
	f := &fitter{
		s: s, cost: cost, in: make([]bool, n), shifts: make([]int, n), chosen: make([]int, s.parts),
		weight: make([]float64, n), pending: make([]bool, s.parts), labels: s.g.newBitmap(),
		scratch: s.g.newBitmap(), open: make([]angles, n), load: make([]float64, s.g.bins),
	}
	for i := range f.open {
		f.open[i] = make(angles, s.g.words)
	}
	return f
}

// clashes reports whether segment u at shift sh conflicts with placed segment j.
func (f *fitter) clashes(j, u, sh int) bool {
	return f.s.pair[j][u].has((sh - f.shifts[j] + f.s.g.bins) % f.s.g.bins)
}

func (f *fitter) eject(j int) {
	f.in[j] = false
	f.weight[j]++
}

func (f *fitter) try(attempt int, seed uint64) compromise {
	s := f.s
	n := len(s.items)
	f.rng = rand.New(rand.NewPCG(seed, 1<<32+uint64(attempt)))
	clear(f.in)
	clear(f.shifts)
	clear(f.chosen)
	for i := range f.weight {
		f.weight[i] = 1
	}
	most := -1
	var in []bool
	var shifts, chosen []int
	var out []int
	for move := 0; ; move++ {
		out = out[:0]
		for i := range n {
			if !f.in[i] {
				out = append(out, i)
			}
		}
		if n-len(out) > most {
			most = n - len(out)
			in, shifts, chosen = slices.Clone(f.in), slices.Clone(f.shifts), slices.Clone(f.chosen)
		}
		if len(out) == 0 || move >= min(movesPerItem*n, maxMoves) {
			break
		}
		// Early moves take the larger segments first.
		u := out[f.rng.IntN(len(out))]
		if move < n {
			size := 0.0
			for _, i := range out {
				if v := float64(s.items[i].weight) * (0.5 + f.rng.Float64()); v > size {
					u, size = i, v
				}
			}
		}
		f.move(u, out)
	}
	copy(f.in, in)
	copy(f.shifts, shifts)
	copy(f.chosen, chosen)
	return f.rest()
}

// move places segment u, one of those left out, where it displaces the least
// weight, preferring where it leaves the others left out the most room.
func (f *fitter) move(u int, out []int) {
	s := f.s
	clear(f.load)
	turned := make(angles, s.g.words)
	for j := range s.items {
		if !f.in[j] {
			continue
		}
		clear(turned)
		orRot(turned, s.pair[j][u], f.shifts[j])
		for start, length := range turned.runs() {
			for b := start; b < start+length; b++ {
				f.load[b] += f.weight[j]
			}
		}
	}
	var best []int
	if sh := s.items[u].shift; sh >= 0 {
		best = []int{sh}
	} else {
		least := slices.Min(f.load)
		for b, v := range f.load {
			if v == least {
				best = append(best, b)
			}
		}
	}
	for _, o := range out {
		r := f.open[o]
		for k := range r {
			r[k] = ^uint64(0)
		}
		for j := range s.items {
			if f.in[j] {
				without(r, r, s.pair[j][o], f.shifts[j])
			}
		}
	}
	sh, room := best[0], -1.0
	offset := f.rng.IntN(len(best))
	sample := min(len(best), rotationSample)
	for k := range sample {
		b := best[(offset+k*len(best)/sample)%len(best)]
		left := 0
		for _, o := range out {
			if o == u {
				continue
			}
			without(turned, f.open[o], s.pair[u][o], b)
			left += turned.count()
		}
		if v := float64(left+1) * (1 + randomness*f.rng.Float64()); v > room {
			sh, room = b, v
		}
	}
	for j := range s.items {
		if f.in[j] && f.clashes(j, u, sh) {
			f.eject(j)
		}
	}
	f.in[u], f.shifts[u] = true, sh
	f.number(u)
}

// blocks reports whether segment j keeps number candidate c of segment x, both
// placed, from being used.
func (f *fitter) blocks(j, x, c int) bool {
	return f.s.nearSet(j, c).has((f.shifts[x] - f.shifts[j] + f.s.g.bins) % f.s.g.bins)
}

// redraw rebuilds the bitmap of the numbers that are settled.
func (f *fitter) redraw() {
	s := f.s
	clear(f.labels)
	for j := range s.items {
		if !f.in[j] {
			continue
		}
		it := &s.items[j]
		for k, cands := range it.parts {
			if slot := it.firstPart + k; !f.pending[slot] && len(cands) > 0 {
				s.g.add(f.labels, cands[f.chosen[slot]].gap, f.shifts[j])
			}
		}
	}
}

// number gives numbers to segment u, just placed, and moves those it disturbed.
// Segments whose numbers no longer fit are set aside. u itself always stays,
// displacing whatever keeps its numbers off the disc.
func (f *fitter) number(u int) {
	s := f.s
	clear(f.pending)
	var queue []numberRef
	need := func(j, k int) {
		f.pending[s.items[j].firstPart+k] = true
		queue = append(queue, numberRef{item: j, part: k})
	}
	for k := range s.items[u].parts {
		need(u, k)
	}
	for j := range s.items {
		if !f.in[j] || j == u {
			continue
		}
		it := &s.items[j]
		for k, cands := range it.parts {
			if len(cands) > 0 && f.blocks(u, j, it.first[k]+f.chosen[it.firstPart+k]) {
				need(j, k)
			}
		}
	}
	f.redraw()
	for next := 0; next < len(queue); next++ {
		x, k := queue[next].item, queue[next].part
		it := &s.items[x]
		cands := it.parts[k]
		// A part without any position is left to the final placing of numbers.
		if !f.in[x] || len(cands) == 0 {
			continue
		}
		slot := it.firstPart + k
		pick, found := 0, false
		// For u, the position displacing the least weight, if none is free.
		cheapest := math.Inf(1)
		start := f.rng.IntN(len(cands))
		for y := range cands {
			c := (start + y) % len(cands)
			weight := 0.0
			for j := range s.items {
				if f.in[j] && j != x && f.blocks(j, x, it.first[k]+c) {
					weight += f.weight[j]
					if x != u {
						break
					}
				}
			}
			if weight == 0 && !s.g.hits(f.labels, cands[c].raw, f.shifts[x]) {
				pick, found = c, true
				break
			}
			if weight < cheapest {
				pick, cheapest = c, weight
			}
		}
		if !found {
			if x != u {
				f.eject(x)
				f.redraw()
				continue
			}
			for j := range s.items {
				if f.in[j] && j != u && f.blocks(j, u, it.first[k]+pick) {
					f.eject(j)
				}
			}
			// Numbers of the others in the way must move too.
			clear(f.scratch)
			s.g.add(f.scratch, cands[pick].gap, f.shifts[u])
			for j := range s.items {
				if !f.in[j] || j == u {
					continue
				}
				o := &s.items[j]
				for m, theirs := range o.parts {
					if other := o.firstPart + m; !f.pending[other] && len(theirs) > 0 &&
						s.g.hits(f.scratch, theirs[f.chosen[other]].raw, f.shifts[j]) {
						need(j, m)
					}
				}
			}
			f.redraw()
		}
		f.chosen[slot], f.pending[slot] = pick, false
		s.g.add(f.labels, cands[pick].gap, f.shifts[x])
	}
}

// rest places the segments left out, each where it conflicts least with all the
// others, and measures the outcome.
func (f *fitter) rest() compromise {
	s := f.s
	n := len(s.items)
	var out []int
	placed := slices.Clone(f.in)
	for i := range n {
		if !f.in[i] {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Compare(s.items[b].weight, s.items[a].weight) })
	for range restPasses {
		for _, o := range out {
			if sh := s.items[o].shift; sh >= 0 {
				f.shifts[o], placed[o] = sh, true
				continue
			}
			clear(f.load)
			for j := range n {
				if j == o || !placed[j] {
					continue
				}
				at := f.shifts[j]
				for d, v := range f.cost[j][o] {
					if v != 0 {
						f.load[(at+d)%s.g.bins] += float64(v)
					}
				}
			}
			start := f.rng.IntN(s.g.bins)
			if placed[o] {
				// Stay unless somewhere is better.
				start = f.shifts[o]
			}
			best := start
			for y := range s.g.bins {
				if b := (start + y) % s.g.bins; f.load[b] < f.load[best] {
					best = b
				}
			}
			f.shifts[o], placed[o] = best, true
		}
	}
	c := compromise{shifts: slices.Clone(f.shifts), labels: make([][]int, n), out: len(out)}
	for i := range n {
		for j := i + 1; j < n; j++ {
			c.area += float64(f.cost[i][j][(f.shifts[j]-f.shifts[i]+s.g.bins)%s.g.bins])
		}
		if !f.in[i] {
			continue
		}
		it := &s.items[i]
		c.labels[i] = make([]int, len(it.parts))
		for k, cands := range it.parts {
			c.labels[i][k] = -1
			if len(cands) > 0 {
				c.labels[i][k] = f.chosen[it.firstPart+k]
			}
		}
	}
	return c
}

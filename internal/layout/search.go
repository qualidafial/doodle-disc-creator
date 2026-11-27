package layout

import (
	"cmp"
	"math"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
)

// Search limits. The first batch of restarts is quick; each later one may try
// twice as hard as the one before, up to 1<<maxDoublings times.
const (
	// samples is the number of rotations compared when placing a segment.
	samples = 16
	// baseTries bounds the rotations examined while none of them works.
	baseTries = 64
	// baseBranches is the number of rotations a segment may be retried at.
	baseBranches = 4
	// branchGap keeps those rotations apart, as a fraction of the circle.
	branchGap = 1.0 / 32
	// backtracksPerItem bounds the repair work of one quick restart.
	backtracksPerItem = 4
	maxDoublings      = 4
	// randomness blurs the choice between similarly good rotations.
	randomness = 0.3
)

// prepare tabulates, for every pair of segments, the relative rotations at which
// they collide. All constraints between two segments depend only on their
// rotation difference, so each table is turned into place during the search.
func (s *solver) prepare() {
	n := len(s.items)
	for j := range s.items {
		it := &s.items[j]
		it.first = make([]int, len(it.parts))
		for k, cands := range it.parts {
			it.first[k] = s.candidates
			s.candidates += len(cands)
		}
		it.firstPart = s.parts
		s.parts += len(it.parts)
	}
	w := s.g.words
	s.pair = make([][]angles, n)
	for i := range s.pair {
		s.pair[i] = make([]angles, n)
	}
	s.near = make([][]uint64, n)
	var wg sync.WaitGroup
	limit := make(chan struct{}, runtime.NumCPU())
	for i := range s.items {
		wg.Add(1)
		limit <- struct{}{}
		go func() {
			defer func() { <-limit; wg.Done() }()
			a := &s.items[i]
			tmp := make(angles, 2*w)
			s.near[i] = make([]uint64, s.candidates*w)
			for j := range s.items {
				if i == j {
					continue
				}
				b := &s.items[j]
				if j > i {
					cut := s.collisions(a.web, b.cut, b.web, a.cut, tmp)
					rim := s.collisions(a.rimG, b.rim, b.rimG, a.rim, tmp)
					for x := range cut {
						cut[x] |= rim[x]
					}
					for x, word := range s.intoMarks(i, j, tmp) {
						cut[x] |= word
					}
					s.pair[i][j], s.pair[j][i] = cut, cut.mirrored()
				}
				for k, cands := range b.parts {
					for c := range cands {
						near := s.nearSet(i, b.first[k]+c)
						s.g.addForbidden(near, a.cut, cands[c].amb, tmp)
						if cands[c].band {
							s.g.addForbidden(near, a.mark, cands[c].gap, tmp)
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	s.measureLocked()
	// Two segments also exclude each other where either would be left without a
	// position for one of its numbers.
	for i := range s.items {
		for j := i + 1; j < n; j++ {
			open := s.pair[i][j].inverse()
			s.keepNumbered(open, i, j)
			back := open.mirrored()
			s.keepNumbered(back, j, i)
			s.pair[j][i] = back.inverse()
			s.pair[i][j] = s.pair[j][i].mirrored()
		}
	}
}

// intoMarks is the rotations of segment j relative to i at which the cutouts of
// either come too close to the rim mark of the other.
func (s *solver) intoMarks(i, j int, tmp angles) angles {
	a, b := &s.items[i], &s.items[j]
	out := make(angles, s.g.words)
	if a.band {
		copy(out, s.collisions(a.cutN, b.mark, b.markN, a.cut, tmp))
	}
	if b.band {
		for x, word := range s.collisions(a.markN, b.cut, b.cutN, a.mark, tmp) {
			out[x] |= word
		}
	}
	return out
}

// measureLocked settles by exact distances, as Verify measures them, how locked
// segments bear on each other. They cannot move, and the raster errs on the side
// of caution, so it alone could rule out an arrangement that is valid.
func (s *solver) measureLocked() {
	for i := range s.items {
		a := &s.items[i]
		if a.lock == nil {
			continue
		}
		turn := float64(a.shift) * s.g.binDeg()
		cut := a.source.Rotate(turn)
		for j := range s.items {
			b := &s.items[j]
			if i == j || b.lock == nil {
				continue
			}
			offset := (b.shift - a.shift + s.g.bins) % s.g.bins
			other := float64(b.shift) * s.g.binDeg()
			if j > i && s.pair[i][j].has(offset) {
				theirs := b.source.Rotate(other)
				if geom.Distance(cut, theirs) >= s.p.MinWeb-tol &&
					geom.Distance(s.rimOf(i), s.rimOf(j)) >= s.p.RimNumberGap-tol &&
					!(a.band && meetsRim(cut, s.markOf(j), s.p)) &&
					!(b.band && meetsRim(theirs, s.markOf(i), s.p)) {
					s.pair[i][j].unset(offset)
					s.pair[j][i].unset((s.g.bins - offset) % s.g.bins)
				}
			}
			for k, cands := range b.parts {
				for c := range cands {
					near := s.nearSet(i, b.first[k]+c)
					if !near.has(offset) {
						continue
					}
					box := cands[c].box.Rotate(other)
					need := math.Max(s.p.NumberGap, cands[c].dist+s.p.NumberMargin)
					if geom.Distance(box, cut) >= need-tol && !(cands[c].band && meetsRim(box, s.markOf(i), s.p)) {
						near.unset(offset)
					}
				}
			}
		}
	}
}

// rimOf returns the rim marks reserved for locked item i, in the disc frame.
func (s *solver) rimOf(i int) geom.Region {
	it := &s.items[i]
	parts := len(it.source.Polygons())
	return rimBoxes(room(i, len(s.items), s.p), parts, s.p).Rotate(-*it.lock)
}

// markOf is rimOf for the rim band: the area its mark may cover.
func (s *solver) markOf(i int) geom.Region {
	it := &s.items[i]
	return rimRoom(i, len(s.items), len(it.source.Polygons()), s.p).Rotate(-*it.lock)
}

// keepNumbered removes from open the offsets of segment j relative to i at which
// the cutouts of i leave some cutout of j without a position for its number.
func (s *solver) keepNumbered(open angles, i, j int) {
	it := &s.items[j]
	some := make(angles, s.g.words)
	for k, cands := range it.parts {
		// Only a compromise goes on past a part with no position at all.
		if len(cands) == 0 {
			continue
		}
		clear(some)
		for c := range cands {
			for x, word := range s.nearSet(i, it.first[k]+c) {
				some[x] |= ^word
			}
		}
		for x := range open {
			open[x] &= some[x]
		}
	}
}

// exclusion reports two segments that cannot both be placed, whatever the
// others do: any two without a rotation difference that suits them, or two
// locked at a difference that does not.
func (s *solver) exclusion() (i, j int, locked, found bool) {
	for i := range s.items {
		for j := i + 1; j < len(s.items); j++ {
			forbidden := s.pair[i][j]
			a, b := s.items[i].shift, s.items[j].shift
			switch {
			case forbidden.count() == s.g.bins:
				return i, j, false, true
			case a >= 0 && b >= 0 && forbidden.has((b-a+s.g.bins)%s.g.bins):
				return i, j, true, true
			}
		}
	}
	return 0, 0, false, false
}

// collisions is the offsets of b relative to a at which they are too close.
// Either segment's padded raster against the other's plain one proves a pair
// apart, so only offsets rejected both ways count.
func (s *solver) collisions(aPad, b, bPad, a mask, tmp angles) angles {
	ab, ba := make(angles, s.g.words), make(angles, s.g.words)
	s.g.addForbidden(ab, aPad, b, tmp)
	s.g.addForbidden(ba, bPad, a, tmp)
	for x, word := range ba.mirrored() {
		ab[x] &= word
	}
	return ab
}

// nearSet is the offsets at which number candidate c of another segment is too
// close to the cutouts of segment i.
func (s *solver) nearSet(i, c int) angles {
	w := s.g.words
	return s.near[i][c*w : (c+1)*w]
}

// state is what remains possible after some segments have been placed.
type state struct {
	rot    []uint64 // rotations still open to each unplaced segment
	number []uint64 // rotations still open to each number candidate
	chosen []int    // a mutually compatible candidate for each placed part
}

// walker runs one restart at a time: a depth-first search that always places
// the segment with the fewest rotations left, backing up when some segment is
// left with none.
type walker struct {
	s      *solver
	states []state // by depth
	trial  state   // scratch for comparing rotations
	shifts []int
	placed []int // items in placement order
	done   []bool
	labels bitmap // numbers chosen so far

	rng        *rand.Rand
	tight      bool
	jitter     []float64
	blame      []float64 // how often each item brought a branch to an end
	backtracks int
	level      int // doublings of the search limits
	deepest    int
	failed     int
	// anywhere means nothing is locked. truncated is set once the search
	// passes over any possibility.
	anywhere, truncated bool
}

func (s *solver) newWalker() *walker {
	n := len(s.items)
	newState := func() state {
		return state{
			rot:    make([]uint64, n*s.g.words),
			number: make([]uint64, s.candidates*s.g.words),
			chosen: make([]int, s.parts),
		}
	}
	w := &walker{
		s: s, states: make([]state, n+1), trial: newState(),
		shifts: make([]int, n), done: make([]bool, n), labels: s.g.newBitmap(),
		jitter: make([]float64, n), blame: make([]float64, n),
	}
	for i := range w.states {
		w.states[i] = newState()
	}
	return w
}

func (w *walker) rot(st *state, i int) angles {
	n := w.s.g.words
	return st.rot[i*n : (i+1)*n]
}

func (w *walker) number(st *state, c int) angles {
	n := w.s.g.words
	return st.number[c*n : (c+1)*n]
}

// start resets the state before anything is placed.
func (w *walker) start() {
	s := w.s
	st := &w.states[0]
	for c := range st.number {
		st.number[c] = ^uint64(0)
	}
	clear(st.rot)
	for i := range s.items {
		r := w.rot(st, i)
		if sh := s.items[i].shift; sh >= 0 {
			r.set(sh)
		} else {
			for k := range r {
				r[k] = ^uint64(0)
			}
		}
	}
	w.placed = w.placed[:0]
	clear(w.done)
}

// forward places item i at shift sh on top of parent, narrowing the other
// unplaced segments into child. It stops at the first segment left without a
// rotation, or placed segment left without a position for a number, and returns
// it. room measures the share of rotations the unplaced segments keep.
func (w *walker) forward(parent, child *state, i, sh int, unplaced []int) (room float64, blocked int, ok bool) {
	s := w.s
	for _, j := range w.placed {
		it := &s.items[j]
		at := w.shifts[j]
		offset := (at - sh + s.g.bins) % s.g.bins
		for k, cands := range it.parts {
			open := false
			for c := it.first[k]; c < it.first[k]+len(cands) && !open; c++ {
				open = w.number(parent, c).has(at) && !s.nearSet(i, c).has(offset)
			}
			if !open {
				return 0, j, false
			}
		}
	}
	least, sum, others := 1.0, 0.0, 0
	union := make(angles, s.g.words)
	for _, j := range unplaced {
		if j == i {
			continue
		}
		it := &s.items[j]
		before := w.rot(parent, j)
		r := w.rot(child, j)
		without(r, before, s.pair[i][j], sh)
		if r.empty() {
			return 0, j, false
		}
		// Each cutout also needs somewhere left for its number.
		for k, cands := range it.parts {
			clear(union)
			for c := it.first[k]; c < it.first[k]+len(cands); c++ {
				v := w.number(child, c)
				without(v, w.number(parent, c), s.nearSet(i, c), sh)
				for x, word := range v {
					union[x] |= word
				}
			}
			for x := range r {
				r[x] &= union[x]
			}
			if r.empty() {
				return 0, j, false
			}
		}
		share := float64(r.count()) / float64(before.count())
		least, sum, others = math.Min(least, share), sum+share, others+1
	}
	if others > 0 {
		room = least + sum/float64(others)
	}
	return room, 0, true
}

// commit places item i at shift sh, building the state one level down. It fails
// if no compatible set of numbers can be found.
func (w *walker) commit(depth, i, sh int, unplaced []int) bool {
	s := w.s
	parent, child := &w.states[depth], &w.states[depth+1]
	if _, _, ok := w.forward(parent, child, i, sh, unplaced); !ok {
		return false
	}
	for _, j := range w.placed {
		it := &s.items[j]
		for k, cands := range it.parts {
			for c := it.first[k]; c < it.first[k]+len(cands); c++ {
				without(w.number(child, c), w.number(parent, c), s.nearSet(i, c), sh)
			}
		}
	}
	it := &s.items[i]
	for k, cands := range it.parts {
		for c := it.first[k]; c < it.first[k]+len(cands); c++ {
			copy(w.number(child, c), w.number(parent, c))
		}
	}
	w.shifts[i], w.done[i] = sh, true
	w.placed = append(w.placed, i)
	if w.chooseNumbers(parent, child, i) {
		return true
	}
	w.undo()
	return false
}

func (w *walker) undo() {
	last := len(w.placed) - 1
	w.done[w.placed[last]] = false
	w.placed = w.placed[:last]
}

// numberRef is a part of a placed item that needs a number.
type numberRef struct{ item, part, open int }

// chooseNumbers keeps the numbers already chosen where they remain valid and
// picks new ones for the rest, including those of item i, just placed. If they
// cannot be added that way, it chooses all numbers afresh, the most
// constrained first.
func (w *walker) chooseNumbers(parent, child *state, i int) bool {
	s := w.s
	clear(w.labels)
	var open []numberRef
	for _, j := range w.placed {
		it := &s.items[j]
		for k := range it.parts {
			slot := it.firstPart + k
			c := parent.chosen[slot]
			if j != i && w.number(child, it.first[k]+c).has(w.shifts[j]) {
				child.chosen[slot] = c
				s.g.add(w.labels, it.parts[k][c].gap, w.shifts[j])
			} else {
				open = append(open, numberRef{item: j, part: k})
			}
		}
	}
	if w.fill(child, open) {
		return true
	}
	clear(w.labels)
	open = open[:0]
	for _, j := range w.placed {
		it := &s.items[j]
		for k, cands := range it.parts {
			r := numberRef{item: j, part: k}
			for c := range cands {
				if w.number(child, it.first[k]+c).has(w.shifts[j]) {
					r.open++
				}
			}
			open = append(open, r)
		}
	}
	slices.SortStableFunc(open, func(a, b numberRef) int { return cmp.Compare(a.open, b.open) })
	return w.fill(child, open)
}

// fill chooses a number for each listed part, clear of those in w.labels.
func (w *walker) fill(child *state, open []numberRef) bool {
	s := w.s
	for _, r := range open {
		it := &s.items[r.item]
		cands := it.parts[r.part]
		sh := w.shifts[r.item]
		start := w.rng.IntN(len(cands))
		found := false
		for x := range cands {
			c := (start + x) % len(cands)
			if w.number(child, it.first[r.part]+c).has(sh) && !s.g.hits(w.labels, cands[c].raw, sh) {
				child.chosen[it.firstPart+r.part] = c
				s.g.add(w.labels, cands[c].gap, sh)
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// next picks the segment to place: locked ones, then the one with the fewest
// rotations left, favouring those that have ended branches before.
func (w *walker) next(depth int, unplaced []int) int {
	s := w.s
	best, key := -1, math.Inf(1)
	for _, j := range unplaced {
		var v float64
		switch {
		case s.items[j].shift >= 0:
			v = -w.jitter[j]
		case depth == 0:
			// Nothing distinguishes the segments yet but their size.
			v = 1 / (1 + float64(s.items[j].weight)*w.jitter[j])
		default:
			v = float64(w.rot(&w.states[depth], j).count()) * w.jitter[j] / (1 + w.blame[j])
		}
		if v < key || v == key && s.items[j].weight > s.items[best].weight {
			best, key = j, v
		}
	}
	return best
}

type option struct {
	shift int
	score float64
}

// options compares a spread of the rotations open to item i and returns the best
// few, preferring those that leave the others most room and, except in tight
// restarts, those far from the rotations already used. If none works it returns
// the segment most often left without a place.
func (w *walker) options(depth, i int, unplaced []int) (shifts []int, blocked int) {
	s := w.s
	parent := &w.states[depth]
	set := w.rot(parent, i)
	var open, edges []int
	for b := range s.g.bins {
		if !set.has(b) {
			continue
		}
		open = append(open, b)
		if !set.has((b+1)%s.g.bins) || !set.has((b+s.g.bins-1)%s.g.bins) {
			edges = append(edges, b)
		}
	}
	if depth == 0 && w.anywhere {
		// All constraints depend on differences between rotations, so with
		// nothing locked any one rotation of the first segment will do.
		sh := w.rng.IntN(s.g.bins)
		if _, j, ok := w.forward(parent, &w.trial, i, sh, unplaced); !ok {
			return nil, j
		}
		return []int{sh}, i
	}
	// The order of examination: when packing tightly, positions against a
	// neighbour first; then evenly spaced ones; then any others.
	var order []int
	if w.tight {
		w.rng.Shuffle(len(edges), func(a, b int) { edges[a], edges[b] = edges[b], edges[a] })
		order = append(order, edges[:min(len(edges), samples/2)]...)
	}
	offset := w.rng.IntN(len(open))
	even := min(len(open), samples)
	for k := range even {
		order = append(order, open[(offset+k*len(open)/even)%len(open)])
	}
	for _, k := range w.rng.Perm(len(open)) {
		order = append(order, open[k])
	}

	var found []option
	tried := make(angles, s.g.words)
	blocks := make([]int, len(s.items))
	count := 0
	for _, sh := range order {
		if tried.has(sh) {
			continue
		}
		if count >= baseTries<<w.level || count >= samples && len(found) > 0 {
			break
		}
		tried.set(sh)
		count++
		room, j, ok := w.forward(parent, &w.trial, i, sh, unplaced)
		if !ok {
			blocks[j]++
			continue
		}
		score := room + randomness*w.rng.Float64()
		if !w.tight && len(w.placed) > 0 {
			near := s.g.bins
			for _, j := range w.placed {
				near = min(near, s.binDist(sh, w.shifts[j]))
			}
			score += math.Min(1, float64(near*len(s.items))/float64(s.g.bins))
		}
		found = append(found, option{sh, score})
	}
	if count < len(open) {
		w.truncated = true
	}
	if len(found) == 0 {
		most := i
		for j, n := range blocks {
			if n > blocks[most] {
				most = j
			}
		}
		return nil, most
	}
	slices.SortStableFunc(found, func(a, b option) int { return cmp.Compare(b.score, a.score) })
	apart := int(branchGap * float64(s.g.bins))
	for _, o := range found {
		if !slices.ContainsFunc(shifts, func(sh int) bool { return s.binDist(sh, o.shift) < apart }) {
			if shifts = append(shifts, o.shift); len(shifts) == baseBranches+w.level {
				break
			}
		}
	}
	if len(shifts) < len(found) {
		w.truncated = true
	}
	return shifts, i
}

// descend places the remaining segments, given depth already placed.
func (w *walker) descend(depth int) bool {
	n := len(w.s.items)
	if depth == n {
		return true
	}
	var unplaced []int
	for j := range n {
		if !w.done[j] {
			unplaced = append(unplaced, j)
		}
	}
	// The segments with the fewest rotations are the likeliest to be blocked,
	// so checking them first rejects bad rotations sooner.
	left := make([]int, n)
	for _, j := range unplaced {
		left[j] = w.rot(&w.states[depth], j).count()
	}
	slices.SortStableFunc(unplaced, func(a, b int) int { return cmp.Compare(left[a], left[b]) })

	i := w.next(depth, unplaced)
	shifts, blocked := w.options(depth, i, unplaced)
	for _, sh := range shifts {
		if w.backtracks > backtracksPerItem*n<<w.level {
			w.truncated = true
			return false
		}
		if !w.commit(depth, i, sh, unplaced) {
			// Numbers are chosen greedily, so another choice might have done.
			w.truncated = true
			continue
		}
		if w.descend(depth + 1) {
			return true
		}
		w.undo()
		w.backtracks++
	}
	w.blame[blocked]++
	if depth >= w.deepest {
		w.deepest, w.failed = depth, blocked
	}
	return false
}

type attempt struct {
	ok     bool
	shifts []int
	labels [][]int
	failed int // item blocking the deepest dead end
	// impossible is set when every possibility was examined without success.
	impossible bool
	placed     int // most items placed at once
	blame      []float64
	score      float64
}

// try runs one randomized search. Two restarts in three also spread rotations
// apart, for concealment; the third packs for crowded discs. history weights the
// items that blocked earlier restarts.
func (w *walker) try(restart int, seed uint64, history []float64) attempt {
	s := w.s
	n := len(s.items)
	w.rng = rand.New(rand.NewPCG(seed, uint64(restart)))
	w.tight = restart%3 == 2
	for i := range w.jitter {
		w.jitter[i] = 1
		if restart > 1 {
			w.jitter[i] = 0.6 + 0.8*w.rng.Float64()
		}
	}
	copy(w.blame, history)
	w.level = min(restart/batch, maxDoublings)
	w.backtracks, w.deepest, w.failed = 0, 0, 0
	w.truncated = false
	w.anywhere = !slices.ContainsFunc(s.items, func(it itemData) bool { return it.shift >= 0 })
	w.start()

	ok := w.descend(0)
	a := attempt{ok: ok, failed: w.failed, placed: w.deepest, blame: make([]float64, n), impossible: !ok && !w.truncated}
	for i := range a.blame {
		a.blame[i] = w.blame[i] - history[i]
	}
	if !ok {
		return a
	}
	a.placed = n
	a.shifts = slices.Clone(w.shifts)
	a.labels = make([][]int, n)
	for i := range a.labels {
		it := &s.items[i]
		a.labels[i] = slices.Clone(w.states[n].chosen[it.firstPart : it.firstPart+len(it.parts)])
	}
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

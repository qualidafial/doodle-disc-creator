package layout

import (
	"iter"
	"math/bits"
)

// angles is a circular set of rotations, one bit per bin.
type angles []uint64

func (a angles) has(i int) bool { return a[i>>6]&(1<<(i&63)) != 0 }

func (a angles) set(i int) { a[i>>6] |= 1 << (i & 63) }

func (a angles) unset(i int) { a[i>>6] &^= 1 << (i & 63) }

func (a angles) count() int {
	n := 0
	for _, v := range a {
		n += bits.OnesCount64(v)
	}
	return n
}

func (a angles) empty() bool {
	for _, v := range a {
		if v != 0 {
			return false
		}
	}
	return true
}

// inverse returns the rotations not in the set.
func (a angles) inverse() angles {
	out := make(angles, len(a))
	for i, v := range a {
		out[i] = ^v
	}
	return out
}

// mirrored returns the set with every rotation reversed.
func (a angles) mirrored() angles {
	// Reversing the whole bit string maps bin i to n-1-i; one turn more gives -i.
	n := len(a)
	rev := make(angles, n)
	for i, v := range a {
		rev[n-1-i] = bits.Reverse64(v)
	}
	out := make(angles, n)
	orRot(out, rev, 1)
	return out
}

// orRot adds to dst the set src turned s bins, 0 ≤ s < bins. dst and src must
// not overlap.
func orRot(dst, src angles, s int) {
	w := len(src)
	r := uint(s & 63)
	j := w - s>>6
	if j == w {
		j = 0
	}
	prev := src[(j+w-1)%w]
	for i := range dst {
		cur := src[j]
		// A shift of 64 yields zero in Go, covering r == 0.
		dst[i] |= cur<<r | prev>>(64-r)
		prev = cur
		if j++; j == w {
			j = 0
		}
	}
}

// without sets dst to a minus the set b turned s bins. dst may be a.
func without(dst, a, b angles, s int) {
	w := len(b)
	r := uint(s & 63)
	j := w - s>>6
	if j == w {
		j = 0
	}
	prev := b[(j+w-1)%w]
	a = a[:len(dst)]
	for i := range dst {
		cur := b[j]
		dst[i] = a[i] &^ (cur<<r | prev>>(64-r))
		prev = cur
		if j++; j == w {
			j = 0
		}
	}
}

// runs yields the start and length of each run of consecutive members. A run
// across bin 0 is yielded in two parts.
func (a angles) runs() iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		n := len(a) * 64
		for i := 0; i < n; {
			v := a[i>>6] >> (i & 63)
			if v == 0 {
				i = (i>>6 + 1) * 64
				continue
			}
			i += bits.TrailingZeros64(v)
			start := i
			for i < n {
				ones := bits.TrailingZeros64(^(a[i>>6] >> (i & 63)))
				i += ones
				if ones == 0 || i&63 != 0 {
					break
				}
			}
			if !yield(start, i-start) {
				return
			}
		}
	}
}

// addForbidden adds to dst every offset d for which mask a, turned s bins,
// overlaps mask b turned s+d bins. tmp must hold two sets.
func (g grid) addForbidden(dst angles, a, b mask, tmp angles) {
	w := g.words
	grown, prior := tmp[:w], tmp[w:2*w]
	i := 0
	for k, row := range b.rows {
		for i < len(a.rows) && a.rows[i] < row {
			i++
		}
		if i == len(a.rows) {
			return
		}
		if a.rows[i] != row {
			continue
		}
		own := angles(a.data[i*w : (i+1)*w])
		for start, length := range angles(b.data[k*w : (k+1)*w]).runs() {
			// The offsets are x − y for x in own and y in the run: own grown
			// upward by the run length, then turned back past the run's end.
			copy(grown, own)
			for have := 1; have < length; {
				step := min(have, length-have)
				copy(prior, grown)
				orRot(grown, prior, step)
				have += step
			}
			orRot(dst, grown, (g.bins-(start+length-1)%g.bins)%g.bins)
		}
	}
}

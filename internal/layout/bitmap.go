package layout

import (
	"math"
	"math/bits"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// grid is a polar raster of the disc: rows of constant radius, each a circular
// bitset over angle. Rotating a shape is a circular shift.
type grid struct {
	rows, words int
	bins        int // words × 64
	dr          float64
}

func newGrid(p project.Params) grid {
	words := max(1, (p.AngleBins+32)/64)
	return grid{
		rows:  int(math.Ceil(p.Derived().Radius / p.RadialStep)),
		words: words,
		bins:  words * 64,
		dr:    p.RadialStep,
	}
}

func (g grid) binDeg() float64 { return 360 / float64(g.bins) }

// mask is the sparse raster of one shape in the paper frame.
type mask struct {
	rows []int
	data []uint64 // words per listed row
}

type bitmap []uint64

func (g grid) newBitmap() bitmap { return make(bitmap, g.rows*g.words) }

// raster marks every cell the region may touch. The region is first padded by
// half a row plus gap, so two masks that do not intersect are guaranteed to be
// at least gap apart.
func (g grid) raster(r geom.Region, gap float64) mask {
	shape := geom.Offset(r, gap+g.dr/2)
	var m mask
	if len(shape) == 0 {
		return m
	}
	lo, hi := math.Inf(1), shape.MaxRadius()
	if shape.Contains(geom.Pt{}) {
		lo = 0
	}
	for _, ring := range shape {
		for i, a := range ring {
			lo = math.Min(lo, geom.SegmentDist(geom.Pt{}, a, ring[(i+1)%len(ring)]))
		}
	}
	first := max(0, int(lo/g.dr)-1)
	last := min(g.rows-1, int(hi/g.dr)+1)
	row := make([]uint64, g.words)
	var angles []float64
	for i := first; i <= last; i++ {
		rad := (float64(i) + 0.5) * g.dr
		angles = angles[:0]
		for _, ring := range shape {
			for k, a := range ring {
				d := ring[(k+1)%len(ring)].Sub(a)
				// |a + t·d| = rad
				qa, qb, qc := d.Dot(d), 2*a.Dot(d), a.Dot(a)-rad*rad
				disc := qb*qb - 4*qa*qc
				if qa == 0 || disc < 0 {
					continue
				}
				sq := math.Sqrt(disc)
				for _, t := range [2]float64{(-qb - sq) / (2 * qa), (-qb + sq) / (2 * qa)} {
					if t >= 0 && t < 1 {
						q := a.Add(d.Mul(t))
						angles = append(angles, math.Mod(math.Atan2(q.Y, q.X)+2*math.Pi, 2*math.Pi))
					}
				}
			}
		}
		clear(row)
		inside := func(a float64) bool {
			s, c := math.Sincos(a)
			return shape.Contains(geom.Pt{X: rad * c, Y: rad * s})
		}
		set := false
		if len(angles) == 0 {
			if inside(0.1234) {
				for w := range row {
					row[w] = ^uint64(0)
				}
				set = true
			}
		} else {
			slices.Sort(angles)
			per := float64(g.bins) / (2 * math.Pi)
			for k, a := range angles {
				b := angles[(k+1)%len(angles)]
				if k == len(angles)-1 {
					b += 2 * math.Pi
				}
				if b-a < 1e-9 || !inside((a+b)/2) {
					continue
				}
				for bin := int(math.Floor(a * per)); bin <= int(math.Floor(b*per)); bin++ {
					j := bin % g.bins
					row[j/64] |= 1 << (j % 64)
				}
				set = true
			}
		}
		if set {
			m.rows = append(m.rows, i)
			m.data = append(m.data, row...)
		}
	}
	return m
}

// hits reports whether m, rotated by shift bins, overlaps the bitmap.
func (g grid) hits(b bitmap, m mask, shift int) bool {
	q, s := shift/64, uint(shift%64)
	w := g.words
	for k, r := range m.rows {
		src := m.data[k*w : (k+1)*w]
		dst := b[r*w : (r+1)*w]
		j := (w - q) % w
		prev := src[(j+w-1)%w]
		for i := range w {
			cur := src[j]
			// A shift of 64 yields zero in Go, covering s == 0.
			if dst[i]&(cur<<s|prev>>(64-s)) != 0 {
				return true
			}
			prev = cur
			if j++; j == w {
				j = 0
			}
		}
	}
	return false
}

// add sets the cells of m, rotated by shift bins.
func (g grid) add(b bitmap, m mask, shift int) {
	q, s := shift/64, uint(shift%64)
	w := g.words
	for k, r := range m.rows {
		src := m.data[k*w : (k+1)*w]
		dst := b[r*w : (r+1)*w]
		j := (w - q) % w
		prev := src[(j+w-1)%w]
		for i := range w {
			cur := src[j]
			dst[i] |= cur<<s | prev>>(64-s)
			prev = cur
			if j++; j == w {
				j = 0
			}
		}
	}
}

func (m mask) count() int {
	n := 0
	for _, v := range m.data {
		n += bits.OnesCount64(v)
	}
	return n
}

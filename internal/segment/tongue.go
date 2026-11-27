package segment

import (
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// boundaryStep is the sample spacing along a cutout outline.
const boundaryStep = 0.4

// resample returns points spaced evenly around a ring.
func resample(ring geom.Path, step float64) geom.Path {
	var length float64
	for i, a := range ring {
		length += a.Dist(ring[(i+1)%len(ring)])
	}
	n := max(3, int(math.Ceil(length/step)))
	step = length / float64(n)
	out := make(geom.Path, 0, n)
	var walked float64
	for i, a := range ring {
		b := ring[(i+1)%len(ring)]
		l := a.Dist(b)
		for len(out) < n && float64(len(out))*step < walked+l {
			out = append(out, a.Lerp(b, (float64(len(out))*step-walked)/l))
		}
		walked += l
	}
	return out
}

// Tongues returns the long narrow peninsulas of disc material that a cutout
// wraps around, which break easily. A tongue is flagged when two points of one
// outline are closer than the minimum neck across the material, the outline
// between them turns back on itself (its sides are parallel or pinch together),
// and it reaches farther than the longest allowed tongue.
//
// Sides that diverge by at least the taper angle are allowed at any length, so
// an inside corner may come to a point.
func Tongues(cutout geom.Region, p project.Params) []geom.Region {
	var out []geom.Region
	for _, ring := range cutout {
		// Outer outlines only; a hole is an island and reported as such.
		if ring.SignedArea() <= 0 {
			continue
		}
		pts := resample(ring, boundaryStep)
		n := len(pts)
		var length float64
		for i := range pts {
			length += pts[i].Dist(pts[(i+1)%n])
		}
		step := length / float64(n)

		// heading[i] is the unwrapped direction of the edge leaving point i,
		// continued for a second lap.
		heading := make([]float64, 2*n)
		var prev geom.Pt
		for i := range heading {
			d := pts[(i+1)%n].Sub(pts[i%n])
			if i > 0 {
				heading[i] = heading[i-1] + math.Atan2(prev.Cross(d), prev.Dot(d))*180/math.Pi
			}
			prev = d
		}

		// The outline winds counter-clockwise, so going around material that
		// juts into the cutout turns clockwise.
		limit := -(180 - p.TaperDeg)
		first := int(2*p.MaxTongue/step) + 1
		type span struct{ from, count int }
		var found []span
		for i := range pts {
			for m := n - 1; m >= first; m-- {
				j := (i + m) % n
				if heading[i+m-1]-heading[i] > limit || pts[i].Dist(pts[j]) >= p.MinNeck {
					continue
				}
				if cutout.Contains(pts[i].Lerp(pts[j], 0.5)) {
					continue
				}
				found = append(found, span{i, m})
				break
			}
		}
		// Report each tongue once, by its longest span.
		slices.SortStableFunc(found, func(a, b span) int { return b.count - a.count })
		covered := make([]bool, n)
		for _, s := range found {
			overlap := 0
			for k := range s.count + 1 {
				if covered[(s.from+k)%n] {
					overlap++
				}
			}
			if overlap*2 > s.count {
				continue
			}
			tongue := make(geom.Path, 0, s.count+1)
			for k := range s.count + 1 {
				tongue = append(tongue, pts[(s.from+k)%n])
				covered[(s.from+k)%n] = true
			}
			out = append(out, geom.Region{tongue.Reversed()})
		}
	}
	return out
}

package layout

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// tol absorbs arc approximation and coordinate rounding.
const tol = 0.03

// DiscCircle returns the outline of the disc.
func DiscCircle(p project.Params) geom.Path {
	return geom.Circle(geom.Pt{}, p.Derived().Radius, 360)
}

// Verify measures a finished layout with exact distances, independently of the
// raster search. Each issue names the segments involved and the area of the disc
// at fault.
func Verify(items []Item, pl []Placement, p project.Params) []segment.Issue {
	var out []segment.Issue
	// bad reports a problem of segment seg, or of seg and other.
	bad := func(seg, other int, code string, area geom.Region, format string, args ...any) {
		out = append(out, segment.Issue{Level: segment.Error, Code: code, Segment: seg, Other: other,
			Message: fmt.Sprintf(format, args...), Disc: area})
	}
	type placed struct {
		cut, rim geom.Region
		labels   []geom.Region
		own      []float64
	}
	reach := p.Derived().CutRadius
	ps := make([]placed, len(items))
	for i, it := range items {
		n := i + 1
		parts := it.Cutout.Polygons()
		if len(pl[i].Labels) != len(parts) {
			bad(n, 0, "stale", nil, "layout is out of date for segment %d", n)
			return out
		}
		turn := -pl[i].Angle
		ps[i].cut = it.Cutout.Rotate(turn)
		ps[i].rim = rimBoxes(n, len(parts), p).Rotate(turn)
		if r := it.Cutout.MaxRadius(); r > reach+tol {
			bad(n, 0, "outside", geom.Difference(ps[i].cut, geom.Region{geom.Circle(geom.Pt{}, reach, 360)}),
				"segment %d reaches beyond the %.1f mm that cutouts may reach", n, reach)
		}
		for k, at := range pl[i].Labels {
			cand := CutoutNumberBox(n, at, p)
			turned := cand.Rotate(turn)
			d := geom.Distance(cand, parts[k].Region())
			if d < p.NumberGap-tol || d > p.NumberMaxDist+tol || geom.Distance(cand, it.Cutout) < p.NumberGap-tol {
				bad(n, 0, "number-own", turned, "number %d is badly placed beside its cutout", n)
			}
			if cand.MaxRadius() > reach+tol {
				bad(n, 0, "number-outside", turned, "number %d reaches beyond the %.1f mm that numbers may reach", n, reach)
			}
			ps[i].labels = append(ps[i].labels, turned)
			ps[i].own = append(ps[i].own, d)
		}
		for a := range ps[i].labels {
			for b := range a {
				if geom.Distance(ps[i].labels[a], ps[i].labels[b]) < p.NumberGap-tol {
					bad(n, 0, "number-number", geom.Union(ps[i].labels[a], ps[i].labels[b]), "numbers of segment %d collide", n)
				}
			}
		}
	}
	// Cutouts and their numbers keep clear of every rim mark, their own
	// segment's included. Whatever ends nearer the centre than the number gap
	// from the innermost mark cannot be too close to any.
	marksFrom := math.Inf(1)
	for i := range ps {
		marksFrom = math.Min(marksFrom, innermost(ps[i].rim))
	}
	inReach := func(r geom.Region) bool { return r.MaxRadius()+p.NumberGap-tol > marksFrom }
	crowded := func(shape, mark geom.Region) geom.Region {
		return geom.Intersect(geom.Offset(shape, p.NumberGap/2), geom.Offset(mark, p.NumberGap/2))
	}
	for i, a := range ps {
		for j, b := range ps {
			if inReach(a.cut) && meetsRim(a.cut, b.rim, p) {
				if i == j {
					bad(i+1, 0, "rim-cut", crowded(a.cut, b.rim),
						"segment %d runs into its own rim mark; add a cut there, or move or scale the drawing", i+1)
				} else {
					bad(i+1, j+1, "rim-cut", crowded(a.cut, b.rim), "cutout %d runs into rim mark %d", i+1, j+1)
				}
			}
			for _, l := range a.labels {
				if inReach(l) && meetsRim(l, b.rim, p) {
					other := j + 1
					if i == j {
						other = 0
					}
					bad(i+1, other, "rim-number", geom.Union(l, crowded(l, b.rim)), "number %d is too close to rim mark %d", i+1, j+1)
				}
			}
		}
	}
	for i := range ps {
		for j := range ps {
			if i == j {
				continue
			}
			a, b := ps[i], ps[j]
			if j > i {
				if d := geom.Distance(a.cut, b.cut); d < p.MinWeb-tol {
					// Where the two come closer than the web allows.
					area := geom.Intersect(geom.Offset(a.cut, p.MinWeb/2), geom.Offset(b.cut, p.MinWeb/2))
					if d == 0 {
						bad(i+1, j+1, "web", area, "cutouts %d and %d overlap", i+1, j+1)
					} else {
						bad(i+1, j+1, "web", area, "cutouts %d and %d are %.2f mm apart", i+1, j+1, d)
					}
				}
				if geom.Distance(a.rim, b.rim) < p.RimNumberGap-tol {
					bad(i+1, j+1, "rim", geom.Union(a.rim, b.rim), "rim numbers %d and %d are too close", i+1, j+1)
				}
			}
			for k, l := range a.labels {
				if d := geom.Distance(l, b.cut); d < max(p.NumberGap, a.own[k]+p.NumberMargin)-tol {
					bad(i+1, j+1, "ambiguous", l, "number %d is ambiguous: %.2f mm from cutout %d", i+1, d, j+1)
				}
				if j > i {
					for _, m := range b.labels {
						if geom.Distance(l, m) < p.NumberGap-tol {
							bad(i+1, j+1, "number-number", geom.Union(l, m), "numbers %d and %d collide", i+1, j+1)
						}
					}
				}
			}
		}
	}
	// The disc must stay in one piece once necks near the web limit are ignored.
	var cuts []geom.Region
	for _, q := range ps {
		cuts = append(cuts, q.cut)
	}
	material := geom.Difference(geom.Region{DiscCircle(p)}, geom.Union(cuts...))
	if held := geom.Offset(material, -0.45*p.MinWeb).Polygons(); len(held) > 1 {
		// All but the largest part are at risk.
		main := 0
		for k, q := range held {
			if q.Outer.SignedArea() > held[main].Outer.SignedArea() {
				main = k
			}
		}
		var loose geom.Region
		for k, q := range held {
			if k != main {
				loose = append(loose, q.Region()...)
			}
		}
		loose = geom.Offset(loose, 0.45*p.MinWeb)
		var near []int
		var beside []string
		for i, q := range ps {
			if geom.Distance(q.cut, loose) < p.MinWeb {
				near, beside = append(near, i+1), append(beside, strconv.Itoa(i+1))
			}
		}
		message := "part of the disc is held by less than the minimum web"
		if len(beside) > 0 {
			message += ", beside " + list("cutout", beside)
		}
		bad(0, 0, "weak", loose, "%s", message)
		out[len(out)-1].Near = near
	}
	return out
}

// list names one or more numbered things, as "cutouts 1, 2 and 5".
func list(noun string, numbers []string) string {
	if len(numbers) == 1 {
		return noun + " " + numbers[0]
	}
	last := len(numbers) - 1
	return noun + "s " + strings.Join(numbers[:last], ", ") + " and " + numbers[last]
}

// CutoutNumberBox returns the area reserved for the number beside a cutout.
func CutoutNumberBox(n int, at geom.Pt, p project.Params) geom.Region {
	return place(numberStyle(p).Box(n), at, p)
}

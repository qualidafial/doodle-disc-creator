package layout

import (
	"fmt"

	"doodledisc/internal/geom"
	"doodledisc/internal/project"
	"doodledisc/internal/segment"
)

// tol absorbs arc approximation and coordinate rounding.
const tol = 0.03

// DiscCircle returns the outline of the disc.
func DiscCircle(p project.Params) geom.Path {
	return geom.Circle(geom.Pt{}, p.Derived().Radius, 360)
}

// Verify measures a finished layout with exact distances, independently of the
// raster search.
func Verify(items []Item, pl []Placement, p project.Params) []segment.Issue {
	var out []segment.Issue
	bad := func(seg int, code, format string, args ...any) {
		out = append(out, segment.Issue{Level: segment.Error, Code: code, Segment: seg, Message: fmt.Sprintf(format, args...)})
	}
	type placed struct {
		cut, rim geom.Region
		labels   []geom.Region
		own      []float64
	}
	art := p.Derived().ArtRadius
	ps := make([]placed, len(items))
	for i, it := range items {
		n := i + 1
		parts := it.Cutout.Polygons()
		if len(pl[i].Labels) != len(parts) {
			bad(n, "stale", "layout is out of date for segment %d", n)
			return out
		}
		turn := -pl[i].Angle
		ps[i].cut = it.Cutout.Rotate(turn)
		ps[i].rim = rimBoxes(n, len(parts), p).Rotate(turn)
		if r := it.Cutout.MaxRadius(); r > art+tol {
			bad(n, "outside", "segment %d reaches beyond the art radius", n)
		}
		for k, at := range pl[i].Labels {
			cand := CutoutNumberBox(n, at, p)
			d := geom.Distance(cand, parts[k].Region())
			if d < p.NumberGap-tol || d > p.NumberMaxDist+tol || geom.Distance(cand, it.Cutout) < p.NumberGap-tol {
				bad(n, "number-own", "number %d is badly placed beside its cutout", n)
			}
			if cand.MaxRadius() > art+tol {
				bad(n, "number-outside", "number %d reaches beyond the art radius", n)
			}
			ps[i].labels = append(ps[i].labels, cand.Rotate(turn))
			ps[i].own = append(ps[i].own, d)
		}
		for a := range ps[i].labels {
			for b := range a {
				if geom.Distance(ps[i].labels[a], ps[i].labels[b]) < p.NumberGap-tol {
					bad(n, "number-number", "numbers of segment %d collide", n)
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
					bad(i+1, "web", "cutouts %d and %d are %.2f mm apart", i+1, j+1, d)
				}
				if geom.Distance(a.rim, b.rim) < p.RimNumberGap-tol {
					bad(i+1, "rim", "rim numbers %d and %d are too close", i+1, j+1)
				}
			}
			for k, l := range a.labels {
				if d := geom.Distance(l, b.cut); d < max(p.NumberGap, a.own[k]+p.NumberMargin)-tol {
					bad(i+1, "ambiguous", "number %d is ambiguous: %.2f mm from cutout %d", i+1, d, j+1)
				}
				if j > i {
					for _, m := range b.labels {
						if geom.Distance(l, m) < p.NumberGap-tol {
							bad(i+1, "number-number", "numbers %d and %d collide", i+1, j+1)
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
	if len(geom.Offset(material, -0.45*p.MinWeb).Polygons()) > 1 {
		bad(0, "weak", "part of the disc is held by less than the minimum web")
	}
	return out
}

// CutoutNumberBox returns the area reserved for the number beside a cutout.
func CutoutNumberBox(n int, at geom.Pt, p project.Params) geom.Region {
	return place(numberStyle(p).Box(n), at, p)
}

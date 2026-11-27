// Package layout chooses a disc rotation for every segment and positions the
// numbers so that nothing collides.
//
// Everything belonging to a segment is defined upright in the paper frame and
// rotated by -angle into the disc frame.
package layout

import (
	"math"

	"github.com/qualidafial/doodle-disc-creator/internal/font"
	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

const (
	candidateSpacing = 1.2 // mm between number candidates along a cutout
	maxCandidates    = 160 // per cutout
)

// textRotation is the rotation of all lettering in the paper frame: upright
// when the marker is at 12 o'clock.
func textRotation(p project.Params) float64 { return p.MarkerDeg - 90 }

// place rotates a region about the origin by the text rotation and moves it.
func place(r geom.Region, at geom.Pt, p project.Params) geom.Region {
	return r.Rotate(textRotation(p)).Translate(at)
}

// edgeInset keeps the raised tick from sharing edges with the disc outline,
// which would make the mesh non-manifold. It is far below printer resolution.
const edgeInset = 0.02

// tick returns the raised rim tick at 12 o'clock: rounded at its inner end and
// cut flush with the disc edge, to line up with the mark on the frame.
func tick(p project.Params) geom.Region {
	radius := p.Derived().Radius
	r := p.Stroke() / 2
	line := geom.Path{{Y: radius - p.TickLength + r}, {Y: radius + r}}
	edge := geom.Region{geom.Circle(geom.Pt{}, radius-edgeInset, 720)}
	return geom.Intersect(geom.Stroke(line, false, r), edge)
}

// rimBoxes returns the collision areas of rim number n, its tick and the
// direction arrows for the given count of cutout numbers, at the marker in the
// paper frame.
func rimBoxes(n, count int, p project.Params) geom.Region {
	d := p.Derived()
	s := font.StyleFor(p, p.RimDigitHeight)
	_, h := s.Size(n)
	box := s.Box(n).Translate(geom.Pt{Y: d.BandInner + h/2})
	mark := geom.Box(
		geom.Pt{X: -p.Stroke() / 2, Y: d.Radius - p.TickLength},
		geom.Pt{X: p.Stroke() / 2, Y: d.Radius})
	out := append(box, mark).Rotate(textRotation(p))
	for _, c := range arrowCentres(n, count, p) {
		out = append(out, geom.Circle(c, p.ArrowLength/2, 48))
	}
	return out
}

// RimMarks returns the raised rim number, tick and any direction arrows for
// number n, whose cutout numbers are at labels, at the marker in the paper
// frame.
func RimMarks(n int, labels []geom.Pt, p project.Params) geom.Region {
	d := p.Derived()
	s := font.StyleFor(p, p.RimDigitHeight)
	_, h := s.Size(n)
	text := s.Render(n).Translate(geom.Pt{Y: d.BandInner + h/2})
	return geom.Union(geom.Union(text, tick(p)).Rotate(textRotation(p)), arrows(n, labels, p))
}

func numberStyle(p project.Params) font.Style { return font.StyleFor(p, p.CutoutDigitHeight) }

// CutoutNumber returns the raised number beside a cutout, in the paper frame.
func CutoutNumber(n int, at geom.Pt, p project.Params) geom.Region {
	return place(numberStyle(p).Render(n), at, p)
}

// candidate is a possible number position beside a cutout.
type candidate struct {
	at   geom.Pt
	box  geom.Region
	dist float64 // to its own cutout
}

// candidates rings one cutout polygon with positions for number n that keep
// clear of the whole segment. They stay inside the inner art area unless the
// cutout itself reaches into the rim band; rim marks are not considered here.
// With loose set, it keeps every position, valid or not, for use where there is
// no valid one.
func candidates(n int, part geom.Polygon, whole geom.Region, p project.Params, loose bool) []candidate {
	s := font.StyleFor(p, p.CutoutDigitHeight)
	w, h := s.Size(n)
	box := s.Box(n)
	rot := textRotation(p)
	own := part.Region()
	limit := p.Derived().ArtRadius
	if inBand(own, p) {
		limit = p.Derived().CutRadius
	}
	near := math.Min(p.NumberMaxDist, p.NumberGap+0.05)
	far := math.Min(p.NumberMaxDist-0.05, p.NumberGap+1.2)
	dists := []float64{near}
	if far > near+0.2 {
		dists = append(dists, far, math.Max(far, p.NumberMaxDist-0.1))
	}

	var out []candidate
	for _, ring := range own {
		carry := 0.0
		for i, a := range ring {
			b := ring[(i+1)%len(ring)]
			l := a.Dist(b)
			for ; carry < l; carry += candidateSpacing {
				// The normal pointing out of the material-free area.
				q := a.Lerp(b, carry/l)
				prev, next := ring[(i+len(ring)-1)%len(ring)], ring[(i+2)%len(ring)]
				t := b.Sub(a)
				if l < 1 {
					t = next.Sub(prev)
				}
				if t.Len() == 0 {
					continue
				}
				normal := geom.Pt{X: t.Y, Y: -t.X}.Mul(1 / t.Len())
				local := normal.Rotate(-rot)
				ext := math.Abs(local.X)*w/2 + math.Abs(local.Y)*h/2
				for _, d := range dists {
					at := q.Add(normal.Mul(d + ext))
					if !loose && at.Len()+math.Min(w, h)/2 > limit {
						continue
					}
					lb := place(box, at, p)
					if !loose && lb.MaxRadius() > limit {
						continue
					}
					dist := geom.Distance(lb, own)
					if !loose && (dist < p.NumberGap || dist > p.NumberMaxDist || geom.Distance(lb, whole) < p.NumberGap) {
						continue
					}
					out = append(out, candidate{at, lb, dist})
				}
			}
			carry -= l
		}
	}
	return spread(out, maxCandidates)
}

// spread keeps at most n candidates, evenly spread around the outline.
func spread(all []candidate, n int) []candidate {
	if len(all) <= n {
		return all
	}
	kept := make([]candidate, n)
	for i := range kept {
		kept[i] = all[i*len(all)/n]
	}
	return kept
}

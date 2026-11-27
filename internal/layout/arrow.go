package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/font"
	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

const (
	arrowHead    = 0.45 // length of a head stroke, as a fraction of the arrow
	arrowHeadDeg = 35   // angle between a head stroke and the shaft
)

// arrowCentres returns where the direction arrows of rim number n sit, in the
// paper frame: one per cutout number, beside the rim number, alternating right
// and left of it along the rim. Each arrow stays within a circle of diameter
// ArrowLength about its centre. The result is ordered left to right.
func arrowCentres(n, count int, p project.Params) []geom.Pt {
	if !p.DirectionArrows {
		return nil
	}
	w, h := font.StyleFor(p, p.RimDigitHeight).Size(n)
	radius := p.Derived().BandInner + h/2
	var offsets []float64
	for i := range count {
		d := w/2 + p.NumberGap + p.ArrowLength/2 + float64(i/2)*(p.ArrowLength+p.NumberGap)
		if i%2 == 1 {
			d = -d
		}
		offsets = append(offsets, d)
	}
	slices.Sort(offsets)
	out := make([]geom.Pt, len(offsets))
	for i, d := range offsets {
		at := geom.Pt{Y: radius}.Rotate(-d / radius * 180 / math.Pi)
		out[i] = at.Rotate(textRotation(p))
	}
	return out
}

// arrow draws an arrow centred at c pointing along the unit vector u.
func arrow(c, u geom.Pt, p project.Params) geom.Region {
	r := p.Stroke() / 2
	reach := p.ArrowLength/2 - r
	tip := c.Add(u.Mul(reach))
	parts := []geom.Region{geom.Stroke(geom.Path{c.Sub(u.Mul(reach)), tip}, false, r)}
	for _, side := range []float64{arrowHeadDeg, -arrowHeadDeg} {
		end := tip.Sub(u.Rotate(side).Mul(arrowHead * p.ArrowLength))
		parts = append(parts, geom.Stroke(geom.Path{end, tip}, false, r))
	}
	// Round the inside corners, as for lettering.
	return geom.Offset(geom.Offset(geom.Union(parts...), p.Nozzle/2), -p.Nozzle/2)
}

// arrows draws the direction arrows of rim number n toward the cutout numbers at
// labels, in the paper frame. Cutout numbers and arrows rotate together, so the
// directions hold in the disc frame.
func arrows(n int, labels []geom.Pt, p project.Params) geom.Region {
	centres := arrowCentres(n, len(labels), p)
	if centres == nil {
		return nil
	}
	// Pair arrows with numbers from left to right, so that they do not cross.
	across := geom.Pt{X: 1}.Rotate(textRotation(p))
	targets := slices.Clone(labels)
	slices.SortStableFunc(targets, func(a, b geom.Pt) int {
		return cmp.Compare(a.Dot(across), b.Dot(across))
	})
	var out []geom.Region
	for i, c := range centres {
		d := targets[i].Sub(c)
		if d.Len() == 0 {
			continue
		}
		out = append(out, arrow(c, d.Mul(1/d.Len()), p))
	}
	return geom.Union(out...)
}

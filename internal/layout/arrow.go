package layout

import (
	"cmp"
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

const (
	arrowHead    = 0.45 // length of a head stroke, as a fraction of the arrow
	arrowHeadDeg = 35   // angle between a head stroke and the shaft
)

// arrowCentres returns where the direction arrows of a rim number sit, in the
// paper frame: one per cutout number, in a row under the rim number, so that
// they take radius from the art rather than room around the rim. Each arrow
// stays within a circle of diameter ArrowLength about its centre. The result is
// ordered left to right.
func arrowCentres(count int, p project.Params) []geom.Pt {
	if !p.DirectionArrows {
		return nil
	}
	radius := p.Derived().BandInner + p.ArrowLength/2
	out := make([]geom.Pt, count)
	for i := range out {
		d := (float64(i) - float64(count-1)/2) * (p.ArrowLength + p.NumberGap)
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

// arrows draws the direction arrows of a rim number toward the cutout numbers at
// labels, in the paper frame. Cutout numbers and arrows rotate together, so the
// directions hold in the disc frame.
func arrows(labels []geom.Pt, p project.Params) geom.Region {
	centres := arrowCentres(len(labels), p)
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

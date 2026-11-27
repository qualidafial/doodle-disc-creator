package segment

import (
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// markHidden flags the pieces that lie mostly inside the project's hidden
// parts. Going by the greater share lets hidden pieces survive being cut, and
// keeps a piece visible when a sliver of hidden art is merged into it.
func markHidden(pieces []Piece, proj *project.Project) {
	if len(proj.Hidden) == 0 {
		return
	}
	areas := map[int]geom.Region{}
	for _, h := range proj.Hidden {
		if h.Area != nil {
			areas[h.Element] = geom.Union(areas[h.Element], h.Area.Map(proj.Transform.Apply))
		}
	}
	for k := range pieces {
		pc := &pieces[k]
		if pc.Kind == svgimport.Fill {
			pc.Hidden = geom.Intersect(pc.core, areas[pc.Element]).Area() > pc.core.Area()/2
			continue
		}
		var covered float64
		for _, h := range proj.Hidden {
			if h.Element != pc.Element || h.Area != nil {
				continue
			}
			// Closed strokes wrap, so compare a turn either way as well.
			for _, turn := range []float64{-1, 0, 1} {
				covered += math.Max(0, math.Min(pc.T1, h.To+turn)-math.Max(pc.T0, h.From+turn))
			}
		}
		pc.Hidden = covered > (pc.T1-pc.T0)/2
	}
}

// HiddenPart is the record that hides exactly this piece.
func (pc *Piece) HiddenPart(t project.Transform) project.Hidden {
	h := project.Hidden{Element: pc.Element}
	if pc.Kind == svgimport.Fill {
		h.Area = pc.core.Map(t.Invert)
	} else {
		h.From, h.To = pc.T0, pc.T1
	}
	return h
}

// HiddenParts lists the hidden pieces, which is the canonical form of the
// project's hidden parts.
func HiddenParts(pieces []Piece, t project.Transform) []project.Hidden {
	var out []project.Hidden
	for k := range pieces {
		if pieces[k].Hidden {
			out = append(out, pieces[k].HiddenPart(t))
		}
	}
	return out
}

// keepHidden adjusts a suggested split so that the hidden parts stay as they
// are: hidden strokes keep their ends and get no cuts inside, and filled shapes
// with a hidden part keep their cuts.
func keepHidden(els []Element, proj *project.Project, before []project.FillCut) {
	filled := map[int]bool{}
	for _, h := range proj.Hidden {
		if h.Area != nil {
			filled[h.Element] = true
		}
	}
	proj.FillCuts = slices.DeleteFunc(proj.FillCuts, func(c project.FillCut) bool { return filled[c.Element] })
	for _, c := range before {
		if filled[c.Element] {
			proj.FillCuts = append(proj.FillCuts, c)
		}
	}
	proj.StrokeCuts = slices.DeleteFunc(proj.StrokeCuts, func(c project.StrokeCut) bool {
		return slices.ContainsFunc(proj.Hidden, func(h project.Hidden) bool {
			if h.Element != c.Element || h.Area != nil {
				return false
			}
			for _, t := range []float64{c.T, c.T + 1} {
				if t >= h.From-1e-9 && t <= h.To+1e-9 {
					return true
				}
			}
			return false
		})
	})
	for _, h := range proj.Hidden {
		if h.Area != nil || h.Element >= len(els) {
			continue
		}
		// A wholly hidden stroke needs no cuts.
		if h.To-h.From >= 1-1e-9 {
			continue
		}
		for _, t := range []float64{h.From, h.To} {
			if els[h.Element].Closed {
				t -= math.Floor(t)
			} else if t <= 1e-9 || t >= 1-1e-9 {
				continue
			}
			proj.StrokeCuts = append(proj.StrokeCuts, project.StrokeCut{Element: h.Element, T: t})
		}
	}
}

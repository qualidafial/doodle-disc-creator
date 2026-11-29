// Package font renders segment numbers as rounded single-stroke digits.
// Numbers beside cutouts are underlined to mark the bottom, since several read
// the same (0, 1, 8) or as another number (6, 9) upside down. Rim numbers are
// not: the disc edge shows which way up they are.
//
// Every line has the same width, a whole number of nozzle widths, with round
// ends and rounded junctions so that it prints cleanly as raised relief.
package font

import (
	"fmt"
	"strconv"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// Style is the shared lettering geometry.
type Style struct {
	Height, Stroke, Spacing, Aspect, UnderlineGap float64
	// Plain leaves out the underline.
	Plain bool
	// Fillet rounds the inside corners where strokes meet.
	Fillet float64
}

// StyleFor builds an underlined style for digits of the given height.
func StyleFor(p project.Params, height float64) Style {
	return Style{
		Height: height, Stroke: p.Stroke(), Spacing: p.DigitSpacing,
		Aspect: p.DigitAspect, UnderlineGap: p.UnderlineGap, Fillet: p.Nozzle / 2,
	}
}

// RimStyle is the style of the rim numbers.
func RimStyle(p project.Params) Style {
	s := StyleFor(p, p.RimDigitHeight)
	s.Plain = true
	return s
}

// Design cell of the glyph centrelines, y down.
const cellW, cellH = 6.0, 10.0

// glyphs are centrelines in SVG path syntax. Corners are curves.
var glyphs = [10]string{
	0: "M3 0C5 0 6 1.6 6 3.5V6.5C6 8.4 5 10 3 10C1 10 0 8.4 0 6.5V3.5C0 1.6 1 0 3 0Z",
	1: "M1 2.4L2.9 .5Q3.8 -.3 3.8 1V10",
	2: "M.3 2.8C.3 1.1 1.5 0 3 0C4.6 0 5.8 1.1 5.8 2.7C5.8 4 5 4.9 3.8 6L1 8.6Q-.5 10 1.4 10H6",
	3: "M.3 1C1.1 .3 2 0 3 0C4.6 0 5.6 .9 5.6 2.3C5.6 3.8 4.3 4.8 2.4 4.8C4.6 4.8 6 5.8 6 7.4C6 9 4.7 10 3 10C1.8 10 .8 9.7 0 9",
	// Open at the top: a closed 4 has too small an opening to print.
	4: "M1.2 0L.2 5.6Q0 7 1.4 7H6M4.6 2.8V10",
	5: "M5.4 0H2Q1 0 .9 .9L.6 4.6C1.3 4 2.1 3.8 3 3.8C4.8 3.8 6 5 6 6.9C6 8.8 4.7 10 2.9 10C1.8 10 .9 9.6 .3 9",
	6: "M5 .5C4.4 .2 3.8 0 3.2 0C1.2 0 0 2.2 0 5.5V6.9C0 8.7 1.3 10 3 10C4.7 10 6 8.7 6 6.9C6 5.2 4.7 3.9 3 3.9C1.3 3.9 0 5.2 0 6.9",
	7: "M0 0H4.8Q6.5 0 5.8 1.5L2.2 10",
	8: "M3 0C4.5 0 5.5 1 5.5 2.4C5.5 3.8 4.5 4.8 3 4.8C1.5 4.8 .5 3.8 .5 2.4C.5 1 1.5 0 3 0Z" +
		"M3 4.8C4.8 4.8 6 5.9 6 7.4C6 8.9 4.8 10 3 10C1.2 10 0 8.9 0 7.4C0 5.9 1.2 4.8 3 4.8Z",
	// 9 is 6 turned through 180°.
	9: "M1 9.5C1.6 9.8 2.2 10 2.8 10C4.8 10 6 7.8 6 4.5V3.1C6 1.3 4.7 0 3 0C1.3 0 0 1.3 0 3.1C0 4.8 1.3 6.1 3 6.1C4.7 6.1 6 4.8 6 3.1",
}

func (s Style) cell() (w, h float64) {
	h = s.Height - s.Stroke
	return s.Aspect * h, h
}

// Size returns the width and height of a rendered number.
func (s Style) Size(n int) (w, h float64) {
	k := float64(len(strconv.Itoa(n)))
	cw, _ := s.cell()
	h = s.Height
	if !s.Plain {
		h += s.UnderlineGap + s.Stroke
	}
	return k*(cw+s.Stroke) + (k-1)*s.Spacing, h
}

// Render returns the area of non-negative number n, centred on the origin.
func (s Style) Render(n int) geom.Region {
	w, h := s.Size(n)
	cw, ch := s.cell()
	r := s.Stroke / 2
	base := h/2 - s.Height + r
	var parts []geom.Region
	x := -w/2 + r
	for _, c := range strconv.Itoa(n) {
		lines, err := svgimport.PathLines(glyphs[c-'0'], func(v geom.Pt) geom.Pt {
			return geom.Pt{X: x + v.X/cellW*cw, Y: base + (1-v.Y/cellH)*ch}
		}, 0.005)
		if err != nil {
			panic(fmt.Sprintf("font: glyph %q: %v", c, err))
		}
		for _, l := range lines {
			parts = append(parts, geom.Stroke(l.Path, l.Closed, r))
		}
		x += cw + s.Stroke + s.Spacing
	}
	if !s.Plain {
		y := -h/2 + r
		parts = append(parts, geom.Stroke(geom.Path{{X: -w/2 + r, Y: y}, {X: w/2 - r, Y: y}}, false, r))
	}
	return geom.Offset(geom.Offset(geom.Union(parts...), s.Fillet), -s.Fillet)
}

// Box returns the bounding rectangle of number n, centred on the origin.
func (s Style) Box(n int) geom.Region {
	w, h := s.Size(n)
	return geom.Region{geom.Box(geom.Pt{X: -w / 2, Y: -h / 2}, geom.Pt{X: w / 2, Y: h / 2})}
}

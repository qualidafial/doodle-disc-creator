package pipeline

import (
	"github.com/qualidafial/doodle-disc-creator/internal/font"
	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Coupon returns a small calibration plate for the current parameters.
//
// Top row: slots whose nominal width is the stroke pen allowance changed by -0.4,
// -0.2, 0, +0.2 and +0.4 mm (left to right), print compensation included.
// Middle row: slot pairs separated by 0.5, 0.75, 1, 1.5 and 2 × the minimum
// web. Bottom row: the raised digits 1 to 10 at the cutout digit height.
func Coupon(p project.Params) (mesh.Plate, error) {
	if err := p.Validate(); err != nil {
		return mesh.Plate{}, err
	}
	grow := p.Derived().StrokeGrow
	const slot, margin = 12.0, 4.0
	var cuts, marks []geom.Region
	line := func(x, y float64, r float64) {
		cuts = append(cuts, geom.Stroke(geom.Path{{X: x, Y: y}, {X: x, Y: y + slot}}, false, r))
	}
	pitch := 2*(p.PenAllowance+p.MinWeb*2) + 4

	st := font.StyleFor(p, p.CutoutDigitHeight)
	_, labelH := st.Size(10)
	digitY := margin + labelH/2
	webY := digitY + labelH/2 + margin
	widthY := webY + slot + 2*margin

	for i, d := range []float64{-0.4, -0.2, 0, 0.2, 0.4} {
		line(margin+pitch/2+float64(i)*pitch, widthY, max(0.05, grow+d/2))
	}
	for i, k := range []float64{0.5, 0.75, 1, 1.5, 2} {
		x := margin + pitch/2 + float64(i)*pitch
		off := (2*grow + k*p.MinWeb) / 2
		line(x-off, webY, grow)
		line(x+off, webY, grow)
	}
	width := 2*margin + 5*pitch
	x := margin
	for n := 1; n <= 10; n++ {
		w, _ := st.Size(n)
		marks = append(marks, st.Render(n).Translate(geom.Pt{X: x + w/2, Y: digitY}))
		x += w + 2
	}
	width = max(width, x+margin)
	height := widthY + slot + margin
	return mesh.Plate{
		Outline: geom.Box(geom.Pt{}, geom.Pt{X: width, Y: height}),
		Cutouts: geom.Union(cuts...), Raised: geom.Union(marks...),
		Thickness: p.Thickness, Relief: p.ReliefHeight,
	}, nil
}

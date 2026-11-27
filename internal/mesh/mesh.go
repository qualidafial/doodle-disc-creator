// Package mesh extrudes the disc into a watertight triangle mesh and writes it
// as binary STL or SVG.
package mesh

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/rclancey/go-earcut"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
)

// Vertex is a mesh point.
type Vertex struct{ X, Y, Z float64 }

// Triangle winds counter-clockwise seen from outside the solid.
type Triangle [3]Vertex

// Plate is a flat part: a solid base with through cutouts, and raised shapes
// standing on its top face. Raised shapes must lie within the base.
type Plate struct {
	Outline   geom.Path
	Cutouts   geom.Region
	Raised    geom.Region
	Thickness float64 // base
	Relief    float64 // height of raised shapes above the base
}

// Body returns the plate area left after the through cutouts.
func (p Plate) Body() geom.Region {
	return geom.Difference(geom.Region{p.Outline}, p.Cutouts)
}

type builder struct {
	tris []Triangle
}

// face triangulates a horizontal polygon at height z.
func (b *builder) face(poly geom.Polygon, z float64, up bool) error {
	var data []float64
	var holes []int
	var pts []geom.Pt
	for i, ring := range poly.Region() {
		if i > 0 {
			holes = append(holes, len(pts))
		}
		for _, q := range ring {
			pts = append(pts, q)
			data = append(data, q.X, q.Y)
		}
	}
	idx, err := earcut.Earcut(data, holes, 2)
	if err != nil {
		return fmt.Errorf("mesh: triangulation: %w", err)
	}
	for i := 0; i+2 < len(idx); i += 3 {
		a, c, d := pts[idx[i]], pts[idx[i+1]], pts[idx[i+2]]
		if (c.Sub(a).Cross(d.Sub(a)) > 0) != up {
			c, d = d, c
		}
		b.tris = append(b.tris, Triangle{{a.X, a.Y, z}, {c.X, c.Y, z}, {d.X, d.Y, z}})
	}
	return nil
}

// walls extrudes a ring that has solid material on its left.
func (b *builder) walls(ring geom.Path, z0, z1 float64) {
	for i, p := range ring {
		q := ring[(i+1)%len(ring)]
		a, c := Vertex{p.X, p.Y, z0}, Vertex{q.X, q.Y, z0}
		d, e := Vertex{q.X, q.Y, z1}, Vertex{p.X, p.Y, z1}
		b.tris = append(b.tris, Triangle{a, c, d}, Triangle{a, d, e})
	}
}

// Build meshes the plate. The base top, raised walls and raised tops share
// vertices exactly, so no three-dimensional boolean operations are needed. All
// relief starts at the same height, so one filament change colours it.
func Build(p Plate) ([]Triangle, error) {
	body := p.Body()
	if len(body) == 0 {
		return nil, errors.New("mesh: the cutouts remove the whole plate")
	}
	raised := geom.Union(p.Raised)
	if out := geom.Difference(raised, body); out.Area() > 1e-3 {
		return nil, errors.New("mesh: a raised shape overhangs a cutout or the outline")
	}
	b := &builder{}
	top := p.Thickness
	peak := top + p.Relief

	for _, poly := range geom.Nest(body) {
		if err := b.face(poly, 0, false); err != nil {
			return nil, err
		}
		for _, ring := range poly.Region() {
			b.walls(ring, 0, top)
		}
	}
	// The exposed part of the base top surrounds the raised shapes.
	for _, poly := range geom.Nest(append(append(geom.Region{}, body...), raised...)) {
		if err := b.face(poly, top, true); err != nil {
			return nil, err
		}
	}
	for _, poly := range geom.Nest(raised) {
		if err := b.face(poly, peak, true); err != nil {
			return nil, err
		}
		for _, ring := range poly.Region() {
			b.walls(ring, top, peak)
		}
	}
	if err := CheckClosed(b.tris); err != nil {
		return nil, err
	}
	return b.tris, nil
}

// CheckClosed verifies that every directed edge has exactly one opposite, which
// means the surface is closed and consistently oriented.
func CheckClosed(tris []Triangle) error {
	type edge struct{ a, b Vertex }
	count := make(map[edge]int, len(tris)*3)
	for _, t := range tris {
		for i := range 3 {
			count[edge{t[i], t[(i+1)%3]}]++
		}
	}
	bad := 0
	var first edge
	for e, n := range count {
		if n != 1 || count[edge{e.b, e.a}] != 1 {
			bad++
			first = e
		}
	}
	if bad > 0 {
		return fmt.Errorf("mesh: not watertight: %d bad edges, e.g. %v – %v", bad, first.a, first.b)
	}
	return nil
}

// WriteSTL writes binary STL.
func WriteSTL(w io.Writer, tris []Triangle) error {
	bw := bufio.NewWriter(w)
	header := make([]byte, 80)
	copy(header, "doodledisc")
	if _, err := bw.Write(header); err != nil {
		return err
	}
	if err := binary.Write(bw, binary.LittleEndian, uint32(len(tris))); err != nil {
		return err
	}
	var rec [50]byte
	for _, t := range tris {
		ux, uy, uz := t[1].X-t[0].X, t[1].Y-t[0].Y, t[1].Z-t[0].Z
		vx, vy, vz := t[2].X-t[0].X, t[2].Y-t[0].Y, t[2].Z-t[0].Z
		n := [3]float64{uy*vz - uz*vy, uz*vx - ux*vz, ux*vy - uy*vx}
		if l := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2]); l > 0 {
			n = [3]float64{n[0] / l, n[1] / l, n[2] / l}
		}
		vals := [12]float64{n[0], n[1], n[2],
			t[0].X, t[0].Y, t[0].Z, t[1].X, t[1].Y, t[1].Z, t[2].X, t[2].Y, t[2].Z}
		for i, v := range vals {
			binary.LittleEndian.PutUint32(rec[i*4:], math.Float32bits(float32(v)))
		}
		if _, err := bw.Write(rec[:]); err != nil {
			return err
		}
	}
	return bw.Flush()
}

func svgPath(r geom.Region) string {
	var s strings.Builder
	for _, ring := range r {
		for i, q := range ring {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			fmt.Fprintf(&s, "%s%.4f %.4f", cmd, q.X, -q.Y)
		}
		s.WriteString("Z")
	}
	return s.String()
}

// WriteSVG draws the plate at true size for checking on screen or paper.
func WriteSVG(w io.Writer, p Plate) error {
	b := geom.Region{p.Outline}.Bounds()
	size := b.Size()
	_, err := fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" width="%.3fmm" height="%.3fmm" viewBox="%.4f %.4f %.4f %.4f">
<path fill="#bbb" stroke="#000" stroke-width="0.1" d="%s"/>
<path fill="#333" d="%s"/>
</svg>
`, size.X, size.Y, b.Min.X, -b.Max.Y, size.X, size.Y, svgPath(p.Body()), svgPath(p.Raised))
	return err
}

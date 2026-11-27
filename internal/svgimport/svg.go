// Package svgimport converts an SVG document into flattened stroke paths and
// filled regions, in millimetres with y pointing up.
package svgimport

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
)

// Kind distinguishes stroked centrelines from filled areas.
type Kind string

const (
	Stroke Kind = "stroke"
	Fill   Kind = "fill"
)

// Element is one independently splittable part of a drawing.
type Element struct {
	Kind   Kind
	Path   geom.Path   // stroke centreline; a closed path does not repeat its first point
	Closed bool        // stroke only
	Width  float64     // stroke width
	Region geom.Region // fill: one connected polygon
}

// Drawing is the imported artwork.
type Drawing struct {
	Elements []Element
	Warnings []string
}

const (
	svgNS = "http://www.w3.org/2000/svg"
	// flatten tolerance as a fraction of the drawing's diagonal
	relTolerance = 1.0 / 4000
	maxShapes    = 5000
)

type style struct {
	fill, stroke               string
	fillOpacity, strokeOpacity float64
	width                      float64
	evenOdd                    bool
	hidden                     bool
}

type state struct {
	m     matrix
	style style
}

type shape struct {
	subpaths []subpath
	style    style
	scale    float64
}

type parser struct {
	rules    []rule
	shapes   []shape
	warnings map[string]int
}

func (p *parser) warn(format string, args ...any) {
	p.warnings[fmt.Sprintf(format, args...)]++
}

// Parse reads an SVG document.
func Parse(data []byte) (*Drawing, error) {
	p := &parser{warnings: map[string]int{}}
	if err := p.collectStyles(data); err != nil {
		return nil, err
	}
	if err := p.walk(data); err != nil {
		return nil, err
	}
	d := &Drawing{Elements: p.build()}
	for w, n := range p.warnings {
		if n > 1 {
			w = fmt.Sprintf("%s (×%d)", w, n)
		}
		d.Warnings = append(d.Warnings, w)
	}
	slices.Sort(d.Warnings)
	if len(d.Elements) == 0 {
		msg := "svg: no drawable geometry"
		if len(d.Warnings) > 0 {
			msg += ": " + strings.Join(d.Warnings, "; ")
		}
		return nil, errors.New(msg)
	}
	return d, nil
}

func newDecoder(data []byte) *xml.Decoder {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	d.Entity = xml.HTMLEntity
	return d
}

func (p *parser) collectStyles(data []byte) error {
	d := newDecoder(data)
	inStyle := false
	var css strings.Builder
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			inStyle = t.Name.Local == "style"
		case xml.EndElement:
			inStyle = false
		case xml.CharData:
			if inStyle {
				css.Write(t)
				css.WriteByte('\n')
			}
		}
	}
	p.parseCSS(css.String())
	return nil
}

func (p *parser) walk(data []byte) error {
	d := newDecoder(data)
	stack := []state{{
		m:     identity,
		style: style{fill: "black", stroke: "none", fillOpacity: 1, strokeOpacity: 1, width: 1},
	}}
	seenRoot := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("svg: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.StartElement:
			skip := func() error { return d.Skip() }
			if t.Name.Space != "" && t.Name.Space != svgNS {
				if err := skip(); err != nil {
					return fmt.Errorf("svg: %w", err)
				}
				continue
			}
			name := t.Name.Local
			if !seenRoot && name != "svg" {
				return fmt.Errorf("svg: root element is <%s>, not <svg>", name)
			}
			attrs := map[string]string{}
			for _, a := range t.Attr {
				if a.Name.Space == "" {
					attrs[a.Name.Local] = strings.TrimSpace(a.Value)
				}
			}
			props := p.properties(name, attrs)
			st := stack[len(stack)-1]
			applyStyle(&st.style, props)
			opacity, hasOpacity := parseOpacity(props["opacity"])
			drop := false
			switch name {
			case "defs", "clipPath", "mask", "symbol", "marker", "pattern", "metadata",
				"title", "desc", "style", "script", "linearGradient", "radialGradient", "filter":
				drop = true
			case "text", "use", "image", "foreignObject":
				p.warn("<%s> is not supported and was skipped; convert it to paths", name)
				drop = true
			}
			if props["display"] == "none" || (hasOpacity && opacity == 0) {
				drop = true
			}
			if drop {
				if err := skip(); err != nil {
					return fmt.Errorf("svg: %w", err)
				}
				continue
			}
			for _, k := range []string{"clip-path", "mask"} {
				if v := props[k]; v != "" && v != "none" {
					p.warn("%s is ignored; the unclipped shape is used", k)
				}
			}
			if v := props["stroke-dasharray"]; v != "" && v != "none" {
				p.warn("dashed strokes are treated as solid")
			}
			if v := attrs["transform"]; v != "" {
				m, err := parseTransform(v)
				if err != nil {
					return fmt.Errorf("svg: <%s>: %w", name, err)
				}
				st.m = st.m.mul(m)
			}
			if name == "svg" {
				m, err := viewportMatrix(attrs, !seenRoot)
				if err != nil {
					return fmt.Errorf("svg: %w", err)
				}
				st.m = st.m.mul(m)
				seenRoot = true
			}
			stack = append(stack, st)

			subs, err := shapePaths(name, attrs)
			if err != nil {
				return fmt.Errorf("svg: <%s>: %w", name, err)
			}
			if subs == nil {
				switch name {
				case "svg", "g", "a", "switch", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
				default:
					p.warn("unknown element <%s>", name)
				}
				continue
			}
			if st.style.hidden {
				continue
			}
			for i := range subs {
				subs[i] = subs[i].transform(st.m)
			}
			if len(p.shapes) >= maxShapes {
				return fmt.Errorf("svg: more than %d shapes", maxShapes)
			}
			p.shapes = append(p.shapes, shape{subs, st.style, math.Sqrt(math.Abs(st.m.det()))})
		}
	}
	if !seenRoot {
		return errors.New("svg: no <svg> element")
	}
	return nil
}

func visible(paint string, opacity float64) bool {
	if opacity <= 0 {
		return false
	}
	switch strings.ReplaceAll(strings.ToLower(paint), " ", "") {
	case "", "none", "transparent":
		return false
	case "white", "#fff", "#ffffff", "rgb(255,255,255)", "rgb(100%,100%,100%)":
		// White is treated as paper, not as something to draw.
		return false
	}
	return true
}

func (p *parser) build() []Element {
	box := geom.EmptyRect()
	for _, s := range p.shapes {
		for _, sp := range s.subpaths {
			box = sp.extend(box)
		}
	}
	if box.Empty() {
		return nil
	}
	tol := math.Max(box.Size().Len()*relTolerance, 1e-6)

	var out []Element
	for _, s := range p.shapes {
		lines := make([]geom.Path, len(s.subpaths))
		closed := make([]bool, len(s.subpaths))
		for i, sp := range s.subpaths {
			line := sp.flatten(tol)
			// SVG is y-down.
			for j := range line {
				line[j].Y = -line[j].Y
			}
			closed[i] = sp.closed
			if len(line) > 2 && line[0].Dist(line[len(line)-1]) <= tol {
				line = line[:len(line)-1]
				closed[i] = true
			}
			lines[i] = line
		}
		width := s.style.width * s.scale
		stroked := visible(s.style.stroke, s.style.strokeOpacity) && width > 0
		var fill geom.Region
		if visible(s.style.fill, s.style.fillOpacity) {
			rule := geom.NonZero
			if s.style.evenOdd {
				rule = geom.EvenOdd
			}
			fill = geom.Normalize(lines, rule)
		}
		if fill.Area() > tol*tol {
			if stroked {
				all := []geom.Region{fill}
				for i, line := range lines {
					all = append(all, geom.Stroke(line, closed[i], width/2))
				}
				fill = geom.Union(all...)
			}
			for _, poly := range fill.Polygons() {
				out = append(out, Element{Kind: Fill, Region: poly.Region()})
			}
			continue
		}
		if !stroked {
			continue
		}
		for i, line := range lines {
			if len(line) == 0 {
				continue
			}
			out = append(out, Element{Kind: Stroke, Path: line, Closed: closed[i] && len(line) > 2, Width: width})
		}
	}
	return out
}

// viewportMatrix maps an <svg> element's user units to millimetres for the
// root, or to the parent's user units when nested.
func viewportMatrix(attrs map[string]string, root bool) (matrix, error) {
	const pxToMM = 25.4 / 96
	var vb []float64
	if v := attrs["viewBox"]; v != "" {
		nums, err := parseNumbers(v)
		if err != nil || len(nums) != 4 || nums[2] <= 0 || nums[3] <= 0 {
			return identity, fmt.Errorf("bad viewBox %q", v)
		}
		vb = nums
	}
	w, wok := parseLength(attrs["width"])
	h, hok := parseLength(attrs["height"])
	m := identity
	if root {
		m = matrix{a: pxToMM, d: pxToMM}
	} else {
		x, _ := parseLength(attrs["x"])
		y, _ := parseLength(attrs["y"])
		m = matrix{a: 1, d: 1, e: x, f: y}
	}
	if vb == nil {
		return m, nil
	}
	s := math.Inf(1)
	if wok && w > 0 {
		s = w / vb[2]
	}
	if hok && h > 0 {
		s = math.Min(s, h/vb[3])
	}
	if math.IsInf(s, 1) {
		s = 1
	}
	return m.mul(matrix{a: s, d: s, e: -vb[0] * s, f: -vb[1] * s}), nil
}

// parseLength converts an absolute SVG length to px. Percentages and empty
// values report false.
func parseLength(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	units := []struct {
		suffix string
		px     float64
	}{
		{"mm", 96 / 25.4}, {"cm", 96 / 2.54}, {"in", 96}, {"pt", 96.0 / 72},
		{"pc", 16}, {"px", 1}, {"Q", 96 / 101.6},
	}
	k := 1.0
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			v, k = strings.TrimSpace(strings.TrimSuffix(v, u.suffix)), u.px
			break
		}
	}
	x, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
		return 0, false
	}
	return x * k, true
}

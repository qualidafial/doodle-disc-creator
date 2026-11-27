package svgimport

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
)

type pt = geom.Pt

// matrix maps (x, y) to (a·x + c·y + e, b·x + d·y + f).
type matrix struct{ a, b, c, d, e, f float64 }

var identity = matrix{a: 1, d: 1}

func (m matrix) apply(p pt) pt {
	return pt{X: m.a*p.X + m.c*p.Y + m.e, Y: m.b*p.X + m.d*p.Y + m.f}
}

func (m matrix) mul(n matrix) matrix {
	return matrix{
		a: m.a*n.a + m.c*n.b, b: m.b*n.a + m.d*n.b,
		c: m.a*n.c + m.c*n.d, d: m.b*n.c + m.d*n.d,
		e: m.a*n.e + m.c*n.f + m.e, f: m.b*n.e + m.d*n.f + m.f,
	}
}

func (m matrix) det() float64 { return m.a*m.d - m.b*m.c }

func parseTransform(s string) (matrix, error) {
	out := identity
	for {
		s = strings.TrimLeft(s, " \t\r\n,")
		if s == "" {
			return out, nil
		}
		name, rest, ok := strings.Cut(s, "(")
		if !ok {
			return out, fmt.Errorf("bad transform %q", s)
		}
		args, after, ok := strings.Cut(rest, ")")
		if !ok {
			return out, fmt.Errorf("bad transform %q", s)
		}
		s = after
		v, err := parseNumbers(args)
		if err != nil {
			return out, err
		}
		var m matrix
		n := len(v)
		switch name = strings.TrimSpace(name); {
		case name == "matrix" && n == 6:
			m = matrix{v[0], v[1], v[2], v[3], v[4], v[5]}
		case name == "translate" && n >= 1:
			m = matrix{a: 1, d: 1, e: v[0]}
			if n > 1 {
				m.f = v[1]
			}
		case name == "scale" && n >= 1:
			m = matrix{a: v[0], d: v[0]}
			if n > 1 {
				m.d = v[1]
			}
		case name == "rotate" && (n == 1 || n == 3):
			sin, cos := math.Sincos(v[0] * math.Pi / 180)
			m = matrix{a: cos, b: sin, c: -sin, d: cos}
			if n == 3 {
				m = matrix{a: 1, d: 1, e: v[1], f: v[2]}.mul(m).mul(matrix{a: 1, d: 1, e: -v[1], f: -v[2]})
			}
		case name == "skewX" && n == 1:
			m = matrix{a: 1, d: 1, c: math.Tan(v[0] * math.Pi / 180)}
		case name == "skewY" && n == 1:
			m = matrix{a: 1, d: 1, b: math.Tan(v[0] * math.Pi / 180)}
		default:
			return out, fmt.Errorf("bad transform %s(%s)", name, args)
		}
		out = out.mul(m)
	}
}

// scanner reads the number syntax shared by path data and attribute lists.
type scanner struct {
	s string
	i int
}

func (s *scanner) skip() {
	for s.i < len(s.s) && strings.IndexByte(" \t\r\n\f,", s.s[s.i]) >= 0 {
		s.i++
	}
}

func (s *scanner) number() (float64, error) {
	s.skip()
	start := s.i
	digits := func() {
		for s.i < len(s.s) && s.s[s.i] >= '0' && s.s[s.i] <= '9' {
			s.i++
		}
	}
	sign := func() {
		if s.i < len(s.s) && (s.s[s.i] == '+' || s.s[s.i] == '-') {
			s.i++
		}
	}
	sign()
	digits()
	if s.i < len(s.s) && s.s[s.i] == '.' {
		s.i++
		digits()
	}
	if s.i+1 < len(s.s) && (s.s[s.i] == 'e' || s.s[s.i] == 'E') && strings.IndexByte("+-0123456789", s.s[s.i+1]) >= 0 {
		s.i++
		sign()
		digits()
	}
	v, err := strconv.ParseFloat(s.s[start:s.i], 64)
	if err != nil || math.IsInf(v, 0) {
		return 0, fmt.Errorf("bad number at offset %d", start)
	}
	return v, nil
}

// flag reads an arc flag, which may be packed against the next token.
func (s *scanner) flag() (bool, error) {
	s.skip()
	if s.i < len(s.s) && (s.s[s.i] == '0' || s.s[s.i] == '1') {
		s.i++
		return s.s[s.i-1] == '1', nil
	}
	return false, fmt.Errorf("bad arc flag at offset %d", s.i)
}

func parseNumbers(v string) ([]float64, error) {
	s := &scanner{s: v}
	var out []float64
	for s.skip(); s.i < len(s.s); s.skip() {
		x, err := s.number()
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

type seg struct {
	c1, c2, end pt
	line        bool
}

type subpath struct {
	start  pt
	segs   []seg
	closed bool
}

func (s subpath) transform(m matrix) subpath {
	out := subpath{start: m.apply(s.start), closed: s.closed, segs: make([]seg, len(s.segs))}
	for i, g := range s.segs {
		out.segs[i] = seg{m.apply(g.c1), m.apply(g.c2), m.apply(g.end), g.line}
	}
	return out
}

func (s subpath) extend(b geom.Rect) geom.Rect {
	b = b.Add(s.start)
	for _, g := range s.segs {
		if !g.line {
			b = b.Add(g.c1).Add(g.c2)
		}
		b = b.Add(g.end)
	}
	return b
}

func (s subpath) flatten(tol float64) geom.Path {
	out := geom.Path{s.start}
	add := func(p pt) {
		if p.Dist(out[len(out)-1]) > tol/10 {
			out = append(out, p)
		}
	}
	var cubic func(a, b, c, d pt, depth int)
	cubic = func(a, b, c, d pt, depth int) {
		if depth >= 18 || (geom.SegmentDist(b, a, d) <= tol && geom.SegmentDist(c, a, d) <= tol) {
			add(d)
			return
		}
		ab, bc, cd := a.Lerp(b, 0.5), b.Lerp(c, 0.5), c.Lerp(d, 0.5)
		abc, bcd := ab.Lerp(bc, 0.5), bc.Lerp(cd, 0.5)
		m := abc.Lerp(bcd, 0.5)
		cubic(a, ab, abc, m, depth+1)
		cubic(m, bcd, cd, d, depth+1)
	}
	cur := s.start
	for _, g := range s.segs {
		if g.line {
			add(g.end)
		} else {
			cubic(cur, g.c1, g.c2, g.end, 0)
		}
		cur = g.end
	}
	return out
}

// builder accumulates subpaths from drawing commands.
type builder struct {
	out  []subpath
	cur  subpath
	pos  pt
	open bool
}

func (b *builder) move(p pt) {
	b.flush()
	b.cur = subpath{start: p}
	b.pos = p
	b.open = true
}

func (b *builder) ensure() {
	if !b.open {
		b.move(b.pos)
	}
}

func (b *builder) line(p pt) {
	b.ensure()
	b.cur.segs = append(b.cur.segs, seg{end: p, line: true})
	b.pos = p
}

func (b *builder) cubic(c1, c2, p pt) {
	b.ensure()
	b.cur.segs = append(b.cur.segs, seg{c1: c1, c2: c2, end: p})
	b.pos = p
}

func (b *builder) quad(c, p pt) {
	b.cubic(b.pos.Lerp(c, 2.0/3), p.Lerp(c, 2.0/3), p)
}

func (b *builder) close() {
	if !b.open {
		return
	}
	b.cur.closed = true
	start := b.cur.start
	if b.pos != start {
		b.line(start)
	}
	b.flush()
	b.pos = start
}

func (b *builder) flush() {
	// A lone moveto draws nothing, but "M x y Z" and "M x y h 0" are dots.
	if b.open && (len(b.cur.segs) > 0 || b.cur.closed) {
		b.out = append(b.out, b.cur)
	}
	b.open = false
}

// arc appends an elliptical arc using the endpoint parameterisation of the SVG
// specification (appendix F.6).
func (b *builder) arc(rx, ry, rotDeg float64, large, sweep bool, end pt) {
	start := b.pos
	rx, ry = math.Abs(rx), math.Abs(ry)
	if start == end {
		return
	}
	if rx == 0 || ry == 0 {
		b.line(end)
		return
	}
	half := start.Sub(end).Mul(0.5).Rotate(-rotDeg)
	if l := (half.X*half.X)/(rx*rx) + (half.Y*half.Y)/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*half.Y*half.Y - ry*ry*half.X*half.X
	den := rx*rx*half.Y*half.Y + ry*ry*half.X*half.X
	k := math.Sqrt(math.Max(0, num/den))
	if large == sweep {
		k = -k
	}
	cp := pt{X: k * rx * half.Y / ry, Y: -k * ry * half.X / rx}
	center := cp.Rotate(rotDeg).Add(start.Lerp(end, 0.5))
	a0 := math.Atan2((half.Y-cp.Y)/ry, (half.X-cp.X)/rx)
	a1 := math.Atan2((-half.Y-cp.Y)/ry, (-half.X-cp.X)/rx)
	delta := a1 - a0
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	} else if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	n := max(1, int(math.Ceil(math.Abs(delta)/(math.Pi/2)-1e-9)))
	step := delta / float64(n)
	h := 4.0 / 3 * math.Tan(step/4)
	point := func(a float64) (p, d pt) {
		sin, cos := math.Sincos(a)
		return pt{X: rx * cos, Y: ry * sin}.Rotate(rotDeg).Add(center),
			pt{X: -rx * sin, Y: ry * cos}.Rotate(rotDeg)
	}
	for i := range n {
		p0, d0 := point(a0 + float64(i)*step)
		p1, d1 := point(a0 + float64(i+1)*step)
		if i == n-1 {
			p1 = end
		}
		b.cubic(p0.Add(d0.Mul(h)), p1.Sub(d1.Mul(h)), p1)
	}
}

func parsePath(d string) ([]subpath, error) {
	s := &scanner{s: d}
	b := &builder{}
	var cmd, prev byte
	var ctrl pt // last control point, for S and T
	for {
		s.skip()
		if s.i >= len(s.s) {
			break
		}
		if c := s.s[s.i]; (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			cmd = c
			s.i++
		} else if cmd == 0 || cmd == 'z' || cmd == 'Z' {
			return nil, fmt.Errorf("bad path data at offset %d", s.i)
		}
		if prev == 0 && cmd != 'M' && cmd != 'm' {
			return nil, errors.New("path data must start with a moveto")
		}
		rel := cmd >= 'a'
		up := cmd &^ 0x20
		var err error
		num := func() float64 {
			if err != nil {
				return 0
			}
			var v float64
			v, err = s.number()
			return v
		}
		point := func() pt {
			p := pt{X: num(), Y: num()}
			if rel {
				p = p.Add(b.pos)
			}
			return p
		}
		reflect := func(kinds string) pt {
			if strings.IndexByte(kinds, prev&^0x20) >= 0 {
				return b.pos.Mul(2).Sub(ctrl)
			}
			return b.pos
		}
		switch up {
		case 'M':
			p := point()
			if err == nil {
				b.move(p)
				// Further coordinate pairs are lineto.
				cmd = 'L' | (cmd & 0x20)
			}
		case 'L':
			if p := point(); err == nil {
				b.line(p)
			}
		case 'H':
			x := num()
			if rel {
				x += b.pos.X
			}
			if err == nil {
				b.line(pt{X: x, Y: b.pos.Y})
			}
		case 'V':
			y := num()
			if rel {
				y += b.pos.Y
			}
			if err == nil {
				b.line(pt{X: b.pos.X, Y: y})
			}
		case 'C':
			c1, c2, p := point(), point(), point()
			if err == nil {
				b.cubic(c1, c2, p)
				ctrl = c2
			}
		case 'S':
			c1 := reflect("CS")
			c2, p := point(), point()
			if err == nil {
				b.cubic(c1, c2, p)
				ctrl = c2
			}
		case 'Q':
			c, p := point(), point()
			if err == nil {
				b.quad(c, p)
				ctrl = c
			}
		case 'T':
			c := reflect("QT")
			if p := point(); err == nil {
				b.quad(c, p)
				ctrl = c
			}
		case 'A':
			rx, ry, rot := num(), num(), num()
			var large, sweep bool
			if err == nil {
				large, err = s.flag()
			}
			if err == nil {
				sweep, err = s.flag()
			}
			if p := point(); err == nil {
				b.arc(rx, ry, rot, large, sweep, p)
			}
		case 'Z':
			b.close()
		default:
			return nil, fmt.Errorf("unknown path command %q", cmd)
		}
		if err != nil {
			return nil, err
		}
		prev = cmd
	}
	b.flush()
	return b.out, nil
}

// shapePaths returns the outline of a drawable element, or nil.
func shapePaths(name string, attrs map[string]string) ([]subpath, error) {
	num := func(k string) float64 {
		v, _ := parseLength(attrs[k])
		return v
	}
	b := &builder{}
	switch name {
	case "path":
		return parsePath(attrs["d"])
	case "line":
		b.move(pt{X: num("x1"), Y: num("y1")})
		b.line(pt{X: num("x2"), Y: num("y2")})
	case "polyline", "polygon":
		v, err := parseNumbers(attrs["points"])
		if err != nil {
			return nil, err
		}
		for i := 0; i+1 < len(v); i += 2 {
			if i == 0 {
				b.move(pt{X: v[0], Y: v[1]})
			} else {
				b.line(pt{X: v[i], Y: v[i+1]})
			}
		}
		if name == "polygon" {
			b.close()
		}
	case "circle", "ellipse":
		cx, cy := num("cx"), num("cy")
		rx, ry := num("rx"), num("ry")
		if name == "circle" {
			rx, ry = num("r"), num("r")
		}
		if rx <= 0 || ry <= 0 {
			return nil, nil
		}
		b.move(pt{X: cx + rx, Y: cy})
		b.arc(rx, ry, 0, false, true, pt{X: cx - rx, Y: cy})
		b.arc(rx, ry, 0, false, true, pt{X: cx + rx, Y: cy})
		b.close()
	case "rect":
		x, y, w, h := num("x"), num("y"), num("width"), num("height")
		if w <= 0 || h <= 0 {
			return nil, nil
		}
		rx, okx := parseLength(attrs["rx"])
		ry, oky := parseLength(attrs["ry"])
		if !okx {
			rx = ry
		}
		if !oky {
			ry = rx
		}
		rx, ry = math.Min(math.Max(rx, 0), w/2), math.Min(math.Max(ry, 0), h/2)
		corner := func(p pt) {
			if rx > 0 && ry > 0 {
				b.arc(rx, ry, 0, false, true, p)
			}
		}
		b.move(pt{X: x + rx, Y: y})
		b.line(pt{X: x + w - rx, Y: y})
		corner(pt{X: x + w, Y: y + ry})
		b.line(pt{X: x + w, Y: y + h - ry})
		corner(pt{X: x + w - rx, Y: y + h})
		b.line(pt{X: x + rx, Y: y + h})
		corner(pt{X: x, Y: y + h - ry})
		b.line(pt{X: x, Y: y + ry})
		corner(pt{X: x + rx, Y: y})
		b.close()
	default:
		return nil, nil
	}
	b.flush()
	return b.out, nil
}

// Line is a flattened subpath.
type Line struct {
	Path   geom.Path
	Closed bool
}

// PathLines parses SVG path data, maps its control points with the affine
// function f and flattens the result to within tol.
func PathLines(d string, f func(geom.Pt) geom.Pt, tol float64) ([]Line, error) {
	subs, err := parsePath(d)
	if err != nil {
		return nil, err
	}
	o, x, y := f(pt{}), f(pt{X: 1}), f(pt{Y: 1})
	m := matrix{x.X - o.X, x.Y - o.Y, y.X - o.X, y.Y - o.Y, o.X, o.Y}
	out := make([]Line, len(subs))
	for i, s := range subs {
		path := s.transform(m).flatten(tol)
		if s.closed && len(path) > 2 && path[0].Dist(path[len(path)-1]) <= tol {
			path = path[:len(path)-1]
		}
		out[i] = Line{path, s.closed}
	}
	return out, nil
}

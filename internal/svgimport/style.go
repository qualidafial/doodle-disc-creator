package svgimport

import (
	"slices"
	"strconv"
	"strings"
)

// rule is a CSS rule with a simple selector: any of tag, .class and #id.
type rule struct {
	tag, id string
	classes []string
	decls   map[string]string
}

func (r rule) specificity() int {
	n := len(r.classes) * 10
	if r.id != "" {
		n += 100
	}
	if r.tag != "" {
		n++
	}
	return n
}

func parseDecls(s string) map[string]string {
	out := map[string]string{}
	for _, d := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func (p *parser) parseCSS(css string) {
	for {
		i := strings.Index(css, "/*")
		if i < 0 {
			break
		}
		j := strings.Index(css[i+2:], "*/")
		if j < 0 {
			css = css[:i]
			break
		}
		css = css[:i] + css[i+2+j+2:]
	}
	for {
		sel, rest, ok := strings.Cut(css, "{")
		if !ok {
			return
		}
		body, after, ok := strings.Cut(rest, "}")
		if !ok {
			return
		}
		css = after
		decls := parseDecls(body)
		for _, s := range strings.Split(sel, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if strings.ContainsAny(s, " >+~[:@*") {
				p.warn("unsupported CSS selector %q was ignored", s)
				continue
			}
			r := rule{decls: decls}
			for len(s) > 0 {
				end := strings.IndexAny(s[1:], ".#")
				if end < 0 {
					end = len(s)
				} else {
					end++
				}
				part := s[:end]
				s = s[end:]
				switch part[0] {
				case '.':
					r.classes = append(r.classes, part[1:])
				case '#':
					r.id = part[1:]
				default:
					r.tag = part
				}
			}
			p.rules = append(p.rules, r)
		}
	}
}

var presentation = []string{
	"fill", "stroke", "fill-opacity", "stroke-opacity", "stroke-width", "fill-rule",
	"display", "visibility", "opacity", "clip-path", "mask", "stroke-dasharray",
}

// properties resolves an element's own style: presentation attributes, then
// stylesheet rules by specificity, then the style attribute.
func (p *parser) properties(tag string, attrs map[string]string) map[string]string {
	out := map[string]string{}
	for _, k := range presentation {
		if v, ok := attrs[k]; ok {
			out[k] = v
		}
	}
	classes := strings.Fields(attrs["class"])
	var match []rule
	for _, r := range p.rules {
		if (r.tag != "" && r.tag != tag) || (r.id != "" && r.id != attrs["id"]) {
			continue
		}
		if slices.ContainsFunc(r.classes, func(c string) bool { return !slices.Contains(classes, c) }) {
			continue
		}
		match = append(match, r)
	}
	slices.SortStableFunc(match, func(a, b rule) int { return a.specificity() - b.specificity() })
	for _, r := range match {
		for k, v := range r.decls {
			out[k] = v
		}
	}
	for k, v := range parseDecls(attrs["style"]) {
		out[k] = v
	}
	return out
}

func parseOpacity(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	k := 1.0
	if strings.HasSuffix(v, "%") {
		v, k = strings.TrimSuffix(v, "%"), 0.01
	}
	x, err := strconv.ParseFloat(v, 64)
	return x * k, err == nil
}

func applyStyle(s *style, props map[string]string) {
	get := func(k string) (string, bool) {
		v, ok := props[k]
		return v, ok && v != "" && v != "inherit"
	}
	if v, ok := get("fill"); ok {
		s.fill = v
	}
	if v, ok := get("stroke"); ok {
		s.stroke = v
	}
	if v, ok := parseOpacity(props["fill-opacity"]); ok {
		s.fillOpacity = v
	}
	if v, ok := parseOpacity(props["stroke-opacity"]); ok {
		s.strokeOpacity = v
	}
	if v, ok := get("stroke-width"); ok {
		if w, ok := parseLength(v); ok {
			s.width = w
		}
	}
	if v, ok := get("fill-rule"); ok {
		s.evenOdd = v == "evenodd"
	}
	if v, ok := get("visibility"); ok {
		s.hidden = v == "hidden" || v == "collapse"
	}
}

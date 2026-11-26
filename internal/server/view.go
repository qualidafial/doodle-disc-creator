package server

import (
	"strconv"
	"strings"

	"doodledisc/internal/geom"
	"doodledisc/internal/layout"
	"doodledisc/internal/pipeline"
	"doodledisc/internal/project"
	"doodledisc/internal/segment"
	"doodledisc/internal/svgimport"
)

// pathData renders a region as SVG path data in y-up millimetres.
func pathData(r geom.Region) string {
	var b strings.Builder
	num := func(v float64) { b.WriteString(strconv.FormatFloat(v, 'f', 3, 64)) }
	for _, ring := range r {
		for i, q := range ring {
			if i == 0 {
				b.WriteByte('M')
			} else {
				b.WriteByte('L')
			}
			num(q.X)
			b.WriteByte(' ')
			num(q.Y)
		}
		b.WriteByte('Z')
	}
	return b.String()
}

type elementView struct {
	Kind   svgimport.Kind `json:"kind"`
	Closed bool           `json:"closed"`
	// Path is the stroke centreline, or nil for a fill.
	Path  geom.Path   `json:"path,omitempty"`
	Rings geom.Region `json:"rings,omitempty"`
}

type pieceView struct {
	Element int            `json:"element"`
	Segment int            `json:"segment"` // 0-based; -1 if hidden
	Kind    svgimport.Kind `json:"kind"`
	// Hide is what to add to the project to hide this piece, and what to
	// remove to restore it.
	Hide   project.Hidden `json:"hide"`
	Anchor project.Anchor `json:"anchor"`
	Path   geom.Path      `json:"path,omitempty"`
	Closed bool           `json:"closed"`
	Cutout string         `json:"cutout"`
	// Line and Width, or Area, are the piece as drawn in the source art, without
	// overlap or cutout allowance.
	Line  geom.Path `json:"line,omitempty"`
	Width float64   `json:"width,omitempty"`
	Area  string    `json:"area,omitempty"`
}

type segmentView struct {
	Cutout string `json:"cutout"`
	// Rim and Numbers are the raised marks in the paper frame; rotate by -angle for
	// the disc frame. Present once laid out.
	Rim     string `json:"rim,omitempty"`
	Numbers string `json:"numbers,omitempty"`
}

type view struct {
	Project        *project.Project     `json:"project"`
	Derived        project.Layout       `json:"derived"`
	ParamWarnings  []project.FieldError `json:"paramWarnings"`
	ImportWarnings []string             `json:"importWarnings"`
	Elements       []elementView        `json:"elements"`
	Pieces         []pieceView          `json:"pieces"`
	Segments       []segmentView        `json:"segments"`
	Issues         []issueView          `json:"issues"`
	Demand         layout.Demand        `json:"demand"`
	Laid           bool                 `json:"laid"`
	Result         any                  `json:"result,omitempty"`
}

type issueView struct {
	Level   segment.Level `json:"level"`
	Code    string        `json:"code"`
	Segment int           `json:"segment"`
	Message string        `json:"message"`
	Area    string        `json:"area,omitempty"`
}

func buildView(s *pipeline.State, result any) view {
	p := s.Project.Params
	eff := s.Project.Effective()
	v := view{
		Project: s.Project, Derived: p.Derived(), ParamWarnings: p.Warnings(),
		ImportWarnings: s.Drawing.Warnings, Demand: s.Demand(), Laid: s.Laid, Result: result,
		Elements: make([]elementView, len(s.Elements)),
		Pieces:   make([]pieceView, len(s.Pieces)),
		Segments: make([]segmentView, len(s.Groups)),
		Issues:   []issueView{},
	}
	for i, e := range s.Elements {
		v.Elements[i] = elementView{Kind: e.Kind, Closed: e.Closed, Path: e.Path, Rings: e.Region}
	}
	for i, g := range s.Groups {
		v.Segments[i].Cutout = pathData(g.Cutout)
		if sg := s.Project.Segments[i]; s.Laid && sg.Angle != nil {
			v.Segments[i].Rim = pathData(layout.RimMarks(i+1, sg.Labels, eff))
			var numbers []geom.Region
			for _, at := range sg.Labels {
				numbers = append(numbers, layout.CutoutNumber(i+1, at, eff))
			}
			v.Segments[i].Numbers = pathData(geom.Union(numbers...))
		}
		for _, k := range g.Pieces {
			v.Pieces[k].Segment = i
		}
	}
	for k, pc := range s.Pieces {
		line, area := pc.Source(s.Elements)
		of := v.Pieces[k].Segment
		if pc.Hidden {
			of = -1
		}
		v.Pieces[k] = pieceView{
			Element: pc.Element, Segment: of, Kind: pc.Kind, Anchor: pc.Anchor,
			Hide: pc.HiddenPart(s.Project.Transform),
			Path: pc.Path, Closed: pc.Closed, Cutout: pathData(pc.Cutout),
			Line: line, Width: pc.Width, Area: pathData(area),
		}
	}
	for _, i := range s.Issues {
		v.Issues = append(v.Issues, issueView{i.Level, i.Code, i.Segment, i.Message, pathData(i.Region)})
	}
	return v
}

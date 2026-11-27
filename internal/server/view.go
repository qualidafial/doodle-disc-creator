package server

import (
	"strconv"
	"strings"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/pipeline"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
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
	// Placed means there is a layout to show, and Laid that it is also valid
	// and can be exported.
	Placed bool `json:"placed"`
	Laid   bool `json:"laid"`
	// Holes is the union of all cutouts on the disc, given for an invalid
	// layout, whose cutouts may overlap.
	Holes  string `json:"holes,omitempty"`
	Result any    `json:"result,omitempty"`
}

type issueView struct {
	Level   segment.Level `json:"level"`
	Code    string        `json:"code"`
	Segment int           `json:"segment"`
	// Other is the second segment of a conflict between two.
	Other int `json:"other,omitempty"`
	// Near is the segments next to a problem of the whole disc.
	Near    []int  `json:"near,omitempty"`
	Message string `json:"message"`
	// Area is the part at fault in the drawing, and Disc that on the disc.
	Area string `json:"area,omitempty"`
	Disc string `json:"disc,omitempty"`
}

func buildView(s *pipeline.State, result any) view {
	p := s.Project.Params
	eff := s.Project.Effective()
	v := view{
		Project: s.Project, Derived: p.Derived(), ParamWarnings: p.Warnings(),
		ImportWarnings: s.Drawing.Warnings, Demand: s.Demand(), Placed: s.Placed, Laid: s.Laid, Result: result,
		Elements: make([]elementView, len(s.Elements)),
		Pieces:   make([]pieceView, len(s.Pieces)),
		Segments: make([]segmentView, len(s.Groups)),
		Issues:   []issueView{},
	}
	for i, e := range s.Elements {
		v.Elements[i] = elementView{Kind: e.Kind, Closed: e.Closed, Path: e.Path, Rings: e.Region}
	}
	var turned []geom.Region // cutouts on the disc, for an invalid layout
	for i, g := range s.Groups {
		v.Segments[i].Cutout = pathData(g.Cutout)
		if sg := s.Project.Segments[i]; s.Placed && sg.Angle != nil {
			if !s.Laid {
				turned = append(turned, g.Cutout.Rotate(-*sg.Angle))
			}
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
	if turned != nil {
		// Just inside the outline, so that no hole shares an edge with it.
		inside := geom.Region{geom.Circle(geom.Pt{}, p.Derived().Radius-0.01, 360)}
		v.Holes = pathData(geom.Intersect(geom.Union(turned...), inside))
	}
	for _, i := range s.Issues {
		v.Issues = append(v.Issues, issueView{Level: i.Level, Code: i.Code, Segment: i.Segment, Other: i.Other,
			Near: i.Near, Message: i.Message, Area: pathData(i.Region), Disc: pathData(i.Disc)})
	}
	return v
}

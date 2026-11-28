package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
)

// Version of the project file format.
const Version = 1

// Transform maps source drawing coordinates to the paper frame:
// p' = rotate(scale·p) + offset.
type Transform struct {
	Scale     float64 `json:"scale"`
	DX        float64 `json:"dx"`
	DY        float64 `json:"dy"`
	RotateDeg float64 `json:"rotateDeg"`
}

// Apply maps a source point to the paper frame.
func (t Transform) Apply(p geom.Pt) geom.Pt {
	return p.Mul(t.Scale).Rotate(t.RotateDeg).Add(geom.Pt{X: t.DX, Y: t.DY})
}

// Invert maps a paper point back to source coordinates.
func (t Transform) Invert(p geom.Pt) geom.Pt {
	return p.Sub(geom.Pt{X: t.DX, Y: t.DY}).Rotate(-t.RotateDeg).Mul(1 / t.Scale)
}

// StrokeCut splits stroke element Element at fraction T of its length.
type StrokeCut struct {
	Element int     `json:"element"`
	T       float64 `json:"t"`
}

// FillCut splits fill element Element along segment AB (source coordinates).
type FillCut struct {
	Element int     `json:"element"`
	A       geom.Pt `json:"a"`
	B       geom.Pt `json:"b"`
}

// Anchor identifies a piece by a location inside it, so assignments survive
// edits to other cuts. Stroke pieces use T; fill pieces use P (source
// coordinates).
type Anchor struct {
	Element int      `json:"element"`
	T       float64  `json:"t,omitempty"`
	P       *geom.Pt `json:"p,omitempty"`
}

// Hidden is a part of the drawing left off the disc: fractions From to To of a
// stroke (To may exceed 1 on a closed one), or an area of a filled shape in
// source coordinates. A piece mostly inside hidden parts is hidden.
type Hidden struct {
	Element int         `json:"element"`
	From    float64     `json:"from,omitempty"`
	To      float64     `json:"to,omitempty"`
	Area    geom.Region `json:"area,omitempty"`
}

// Segment is one numbered set of pieces. Its number is its list position + 1.
type Segment struct {
	Anchors []Anchor `json:"anchors"`
	// Angle is the counter-clockwise disc rotation, in degrees, that brings
	// this segment's number to the marker. Nil until laid out.
	Angle *float64 `json:"angle,omitempty"`
	// Labels holds the centre of one number per disjoint cutout, in the paper
	// frame, in the order of the cutout's polygons.
	Labels []geom.Pt `json:"labels,omitempty"`
	Locked bool      `json:"locked,omitempty"`
}

// Suppressed is a number whose pieces are all hidden, kept so that it can come
// back as it was. At is its place in the list of all numbers, shown and
// suppressed, counted from 0.
type Suppressed struct {
	Segment
	At int `json:"at"`
}

// Project is the saved document.
type Project struct {
	Version int `json:"version"`
	// Name is the imported file name without extension; exports take it.
	Name       string      `json:"name,omitempty"`
	SVG        string      `json:"svg"`
	Params     Params      `json:"params"`
	Transform  Transform   `json:"transform"`
	StrokeCuts []StrokeCut `json:"strokeCuts"`
	FillCuts   []FillCut   `json:"fillCuts"`
	Segments   []Segment   `json:"segments"`
	Hidden     []Hidden    `json:"hidden,omitempty"`
	// Suppressed is the numbers of the hidden pieces, in list order. They have
	// no part in a layout.
	Suppressed []Suppressed `json:"suppressed,omitempty"`
	Seed       uint64       `json:"seed"`
	// DigitHeight is the reduced digit height the layout needed, or zero.
	DigitHeight float64 `json:"digitHeight,omitempty"`
	// Failure is why the last layout failed, kept for as long as what it left
	// behind is unchanged.
	Failure *Failure `json:"failure,omitempty"`
}

// Failure records a failed layout.
type Failure struct {
	Message string `json:"message"`
	// Layout is the LayoutKey of the project the message applies to.
	Layout string `json:"layout"`
}

// negativeZero matches -0 as a whole JSON number.
var negativeZero = regexp.MustCompile(`-0([,}\]])`)

// LayoutKey identifies everything a layout depends on and consists of: the
// settings, the placing and splitting of the drawing, and the rotations, locks
// and number positions.
func (p *Project) LayoutKey() string {
	type placed struct {
		Angle  *float64  `json:"angle"`
		Locked bool      `json:"locked"`
		Labels []geom.Pt `json:"labels,omitempty"`
	}
	segments := make([]placed, len(p.Segments))
	for i, s := range p.Segments {
		segments[i] = placed{s.Angle, s.Locked, s.Labels}
	}
	data, err := json.Marshal(struct {
		Params      Params
		Transform   Transform
		StrokeCuts  []StrokeCut `json:",omitempty"`
		FillCuts    []FillCut   `json:",omitempty"`
		Segments    []placed
		DigitHeight float64
	}{p.Params, p.Transform, p.StrokeCuts, p.FillCuts, segments, p.DigitHeight})
	if err != nil {
		// Only values that JSON cannot hold, which a decoded project has none of.
		panic(err)
	}
	// A browser writes -0 back as 0.
	data = negativeZero.ReplaceAll(data, []byte("0$1"))
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// Decode parses a project file. Parameters absent from the file take the
// values in base.
func Decode(data []byte, base Params) (*Project, error) {
	p := &Project{Params: base}
	if err := json.Unmarshal(data, p); err != nil {
		return nil, fmt.Errorf("project: %w", err)
	}
	if p.Version != Version {
		return nil, fmt.Errorf("project: unsupported version %d", p.Version)
	}
	if p.Transform.Scale <= 0 {
		return nil, fmt.Errorf("project: transform scale must be positive")
	}
	return p, nil
}

// Effective returns the parameters the current layout was made with.
func (p *Project) Effective() Params { return p.Params.WithDigitHeight(p.DigitHeight) }

// ClearLayout removes placements, keeping locked angles.
func (p *Project) ClearLayout() {
	p.DigitHeight, p.Failure = 0, nil
	for i := range p.Segments {
		s := &p.Segments[i]
		s.Labels = nil
		if !s.Locked {
			s.Angle = nil
		}
	}
}

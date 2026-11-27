// Package project defines the saved document and every tunable parameter.
// Dimensions, printer settings and user-facing tuning belong in Params; only
// internal search heuristics are constants elsewhere.
package project

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// Params holds all dimensions (millimetres and degrees) and tuning values.
// The struct tags are the single source for defaults and the settings UI.
type Params struct {
	DiscDiameter float64 `json:"discDiameter" group:"Disc" label:"Diameter" unit:"mm" default:"120" min:"20" max:"500"`
	Thickness    float64 `json:"thickness" group:"Disc" label:"Base thickness (cutout layer)" unit:"mm" default:"1.0" min:"0.2" max:"10"`
	RimReserve   float64 `json:"rimReserve" group:"Disc" label:"Rim numbers and cutouts: distance inside disc edge" unit:"mm" default:"3" min:"0" max:"50"`
	MarkerDeg    float64 `json:"markerDeg" group:"Disc" label:"Frame marker angle (CCW from 3 o'clock)" unit:"deg" default:"90" min:"-360" max:"360"`
	// DirectionArrows adds, beside each rim number, an arrow pointing at its
	// cutout number.
	DirectionArrows bool `json:"directionArrows" group:"Disc" label:"Direction arrows beside rim numbers" default:"false"`
	// NumbersInOrder makes layout renumber the segments so that the numbers run
	// clockwise around the disc.
	NumbersInOrder bool `json:"numbersInOrder" group:"Disc" label:"Number segments in order around the disc" default:"true"`

	Nozzle      float64 `json:"nozzle" group:"Printer" label:"Nozzle width" unit:"mm" default:"0.4" min:"0.1" max:"2"`
	LayerHeight float64 `json:"layerHeight" group:"Printer" label:"Layer height" unit:"mm" default:"0.2" min:"0.04" max:"1"`
	PrintComp   float64 `json:"printComp" group:"Printer" label:"Print compensation per side" unit:"mm" default:"0.1" min:"-1" max:"1"`

	// PenAllowance applies to strokes: even a hairline needs a channel that a
	// blunt pencil fits into. Filled shapes are wide enough to need only
	// FillAllowance, enough to get the pencil close to their edges.
	PenAllowance  float64 `json:"penAllowance" group:"Spacing" label:"Pen allowance for strokes (diameter)" unit:"mm" default:"1.5" min:"0.1" max:"10"`
	FillAllowance float64 `json:"fillAllowance" group:"Spacing" label:"Pen allowance for fills (diameter)" unit:"mm" default:"0.5" min:"0" max:"10"`

	MinWeb       float64 `json:"minWeb" group:"Spacing" label:"Min web between cutouts" unit:"mm" default:"1.5" min:"0.1" max:"20"`
	MinNeck      float64 `json:"minNeck" group:"Spacing" label:"Min neck (tongue width limit)" unit:"mm" default:"3" min:"0" max:"20"`
	NumberGap    float64 `json:"numberGap" group:"Spacing" label:"Min gap around numbers" unit:"mm" default:"0.8" min:"0.1" max:"10"`
	RimNumberGap float64 `json:"rimNumberGap" group:"Spacing" label:"Min gap between rim numbers" unit:"mm" default:"1.5" min:"0.1" max:"20"`
	ArtMargin    float64 `json:"artMargin" group:"Spacing" label:"Gap between auto-fit area and rim numbers" unit:"mm" default:"1" min:"0" max:"20"`
	MaxArtRadius float64 `json:"maxArtRadius" group:"Spacing" label:"Max art radius (0 = up to the rim reserve)" unit:"mm" default:"0" min:"0" max:"250"`

	MinDigitHeight    float64 `json:"minDigitHeight" group:"Printer" label:"Smallest printable digit height" unit:"mm" default:"4" min:"0.5" max:"30"`
	ShrinkDigitHeight float64 `json:"shrinkDigitHeight" group:"Numbers" label:"Smallest digit height when crowded (auto-shrink floor)" unit:"mm" default:"3.5" min:"0.5" max:"30"`
	RimDigitHeight    float64 `json:"rimDigitHeight" group:"Numbers" label:"Rim digit height" unit:"mm" default:"4" min:"1" max:"30"`
	CutoutDigitHeight float64 `json:"cutoutDigitHeight" group:"Numbers" label:"Cutout digit height" unit:"mm" default:"4" min:"1" max:"30"`
	StrokeLines       int     `json:"strokeLines" group:"Numbers" label:"Raised stroke width (nozzle widths)" unit:"" default:"2" min:"1" max:"10"`
	DigitSpacing      float64 `json:"digitSpacing" group:"Numbers" label:"Space between digits" unit:"mm" default:"0.5" min:"0" max:"5"`
	DigitAspect       float64 `json:"digitAspect" group:"Numbers" label:"Digit width / height" unit:"" default:"0.65" min:"0.2" max:"1.5"`
	UnderlineGap      float64 `json:"underlineGap" group:"Numbers" label:"Gap above underline" unit:"mm" default:"0.5" min:"0" max:"5"`
	ReliefHeight      float64 `json:"reliefHeight" group:"Numbers" label:"Raised number and tick height" unit:"mm" default:"0.2" min:"0.04" max:"5"`
	TickLength        float64 `json:"tickLength" group:"Numbers" label:"Rim tick length" unit:"mm" default:"1.5" min:"0.2" max:"20"`
	TickGap           float64 `json:"tickGap" group:"Numbers" label:"Gap between tick and digits" unit:"mm" default:"0.4" min:"0" max:"5"`
	ArrowLength       float64 `json:"arrowLength" group:"Numbers" label:"Direction arrow length" unit:"mm" default:"4" min:"1" max:"30"`
	NumberMaxDist     float64 `json:"numberMaxDist" group:"Numbers" label:"Max distance from number to its cutout" unit:"mm" default:"3" min:"0.1" max:"30"`
	NumberMargin      float64 `json:"numberMargin" group:"Numbers" label:"Extra distance to other cutouts" unit:"mm" default:"1.5" min:"0" max:"20"`

	Overlap        float64 `json:"overlap" group:"Splitting" label:"Overlap at cuts" unit:"mm" default:"0" min:"0" max:"10"`
	CornerDeg      float64 `json:"cornerDeg" group:"Splitting" label:"Always split corners sharper than (turn; 180 = never)" unit:"deg" default:"180" min:"10" max:"180"`
	MaxTurnDeg     float64 `json:"maxTurnDeg" group:"Splitting" label:"Max turning per piece" unit:"deg" default:"270" min:"30" max:"720"`
	MaxTongue      float64 `json:"maxTongue" group:"Splitting" label:"Longest narrow tongue (narrower than min neck)" unit:"mm" default:"6" min:"0.5" max:"200"`
	TaperDeg       float64 `json:"taperDeg" group:"Splitting" label:"Pointed tongues allowed: sides diverging at least" unit:"deg" default:"15" min:"1" max:"90"`
	MinPiece       float64 `json:"minPiece" group:"Splitting" label:"Shortest auto-split piece" unit:"mm" default:"3" min:"0.5" max:"50"`
	MaxPieceLength float64 `json:"maxPieceLength" group:"Splitting" label:"Longest auto-split piece" unit:"mm" default:"45" min:"5" max:"2000"`
	TargetSegments int     `json:"targetSegments" group:"Splitting" label:"Target segment count" unit:"" default:"12" min:"1" max:"200"`

	AngleBins  int     `json:"angleBins" group:"Layout" label:"Angle steps per turn (rounded to 64s)" unit:"" default:"768" min:"64" max:"4096"`
	RadialStep float64 `json:"radialStep" group:"Layout" label:"Radial resolution" unit:"mm" default:"0.25" min:"0.05" max:"2"`
	Restarts   int     `json:"restarts" group:"Layout" label:"Search restarts" unit:"" default:"200" min:"1" max:"100000"`
	MaxDemand  float64 `json:"maxDemand" group:"Layout" label:"Auto-fit peak fill target" unit:"" default:"0.7" min:"0.1" max:"1"`
}

// Preset is a named set of material-dependent overrides.
type Preset struct {
	Name   string             `json:"name"`
	Values map[string]float64 `json:"values"`
}

// Presets returns the built-in material presets.
func Presets() []Preset {
	return []Preset{
		{Name: "PLA", Values: map[string]float64{"printComp": 0.1}},
		{Name: "PETG", Values: map[string]float64{"printComp": 0.15}},
	}
}

// Field describes one parameter for the settings UI.
type Field struct {
	Name    string  `json:"name"`
	Group   string  `json:"group"`
	Label   string  `json:"label"`
	Unit    string  `json:"unit"`
	Integer bool    `json:"integer"`
	Boolean bool    `json:"boolean"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
}

func tagFloat(f reflect.StructField, key string) float64 {
	v, err := strconv.ParseFloat(f.Tag.Get(key), 64)
	if err != nil {
		panic(fmt.Sprintf("params: field %s: bad %s tag", f.Name, key))
	}
	return v
}

// Fields lists every parameter in declaration order.
func Fields() []Field {
	t := reflect.TypeFor[Params]()
	out := make([]Field, t.NumField())
	for i := range out {
		f := t.Field(i)
		out[i] = Field{
			Name: f.Tag.Get("json"), Group: f.Tag.Get("group"), Label: f.Tag.Get("label"),
			Unit: f.Tag.Get("unit"), Integer: f.Type.Kind() == reflect.Int,
			Boolean: f.Type.Kind() == reflect.Bool,
		}
		if !out[i].Boolean {
			out[i].Min, out[i].Max = tagFloat(f, "min"), tagFloat(f, "max")
		}
	}
	return out
}

// Defaults returns the built-in parameter values.
func Defaults() Params {
	var p Params
	v := reflect.ValueOf(&p).Elem()
	for i := range v.NumField() {
		f := v.Type().Field(i)
		switch v.Field(i).Kind() {
		case reflect.Bool:
			v.Field(i).SetBool(f.Tag.Get("default") == "true")
		case reflect.Int:
			v.Field(i).SetInt(int64(tagFloat(f, "default")))
		default:
			v.Field(i).SetFloat(tagFloat(f, "default"))
		}
	}
	return p
}

// Overlay decodes JSON on top of base, so absent fields keep base values.
// Unknown fields are an error.
func Overlay(base Params, data []byte) (Params, error) {
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if err := d.Decode(&base); err != nil {
		return base, fmt.Errorf("params: %w", err)
	}
	return base, nil
}

// Layout holds the radii derived from Params.
type Layout struct {
	Radius      float64 `json:"radius"`      // disc
	DigitsOuter float64 `json:"digitsOuter"` // top of rim digits
	BandInner   float64 `json:"bandInner"`   // bottom of rim underline
	// ArtRadius bounds the inner art area, which import and auto-fit keep to.
	// Nothing inside it can meet a rim mark.
	ArtRadius float64 `json:"artRadius"`
	// CutRadius is as far as any cutout or cutout number may reach. Between the
	// two radii they must keep clear of the rim marks.
	CutRadius  float64 `json:"cutRadius"`
	StrokeGrow float64 `json:"strokeGrow"` // slot growth beyond each side of a stroke
	FillGrow   float64 `json:"fillGrow"`   // opening growth beyond a filled shape
}

// Stroke is the width of every raised line: a whole number of nozzle widths.
func (p Params) Stroke() float64 { return float64(p.StrokeLines) * p.Nozzle }

// WithDigitHeight returns p with both digit heights limited to h. Zero leaves p
// unchanged.
func (p Params) WithDigitHeight(h float64) Params {
	if h > 0 {
		p.RimDigitHeight = math.Min(p.RimDigitHeight, h)
		p.CutoutDigitHeight = math.Min(p.CutoutDigitHeight, h)
		// Arrows may not outgrow the rim number band.
		p.ArrowLength = math.Min(p.ArrowLength, p.RimDigitHeight+p.UnderlineGap+p.Stroke())
	}
	return p
}

// ShrinkHeights lists the digit heights to try, in order, when the configured
// size does not fit: steps of half a nozzle width down to the floor.
func (p Params) ShrinkHeights() []float64 {
	var out []float64
	top := math.Max(p.RimDigitHeight, p.CutoutDigitHeight)
	for h := top - p.Nozzle/2; h > p.ShrinkDigitHeight+1e-6; h -= p.Nozzle / 2 {
		out = append(out, math.Round(h*1000)/1000)
	}
	if top > p.ShrinkDigitHeight+1e-6 {
		out = append(out, p.ShrinkDigitHeight)
	}
	return out
}

// Derived computes the radial layout.
func (p Params) Derived() Layout {
	l := Layout{Radius: p.DiscDiameter / 2}
	// The tick runs inward from the disc edge; the digits must clear it.
	l.DigitsOuter = l.Radius - math.Max(p.RimReserve, p.TickLength+p.TickGap)
	l.BandInner = l.DigitsOuter - p.RimDigitHeight - p.UnderlineGap - p.Stroke()
	l.ArtRadius = l.BandInner - p.ArtMargin
	// Cutouts may use the rim number band between the marks. The strip outside
	// the rim reserve stays clear for the frame, and a web remains at the disc
	// edge (decision 0024). A maximum art radius, when set, limits everything.
	l.CutRadius = math.Max(l.ArtRadius, l.Radius-math.Max(p.RimReserve, p.MinWeb))
	if p.MaxArtRadius > 0 {
		l.ArtRadius, l.CutRadius = p.MaxArtRadius, p.MaxArtRadius
	}
	l.StrokeGrow = p.PenAllowance/2 + p.PrintComp
	l.FillGrow = p.FillAllowance/2 + p.PrintComp
	return l
}

// FieldError names the parameter at fault.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e FieldError) Error() string { return e.Field + ": " + e.Message }

// Errors is a non-empty list of field errors.
type Errors []FieldError

func (e Errors) Error() string {
	s := make([]string, len(e))
	for i, f := range e {
		s[i] = f.Error()
	}
	return "invalid parameters: " + strings.Join(s, "; ")
}

func wholeLayers(v, layer float64) bool {
	n := v / layer
	return math.Abs(n-math.Round(n)) < 1e-6 && math.Round(n) >= 1
}

// Validate rejects parameter sets that cannot produce a disc.
func (p Params) Validate() error {
	var errs Errors
	bad := func(field, format string, args ...any) {
		errs = append(errs, FieldError{field, fmt.Sprintf(format, args...)})
	}
	v := reflect.ValueOf(p)
	for i, f := range Fields() {
		var x float64
		if f.Boolean {
			continue
		}
		if f.Integer {
			x = float64(v.Field(i).Int())
		} else {
			x = v.Field(i).Float()
		}
		if math.IsNaN(x) || x < f.Min || x > f.Max {
			bad(f.Name, "must be between %g and %g", f.Min, f.Max)
		}
	}
	if len(errs) > 0 {
		return errs
	}
	l := p.Derived()
	if l.BandInner <= 0 {
		bad("discDiameter", "too small for the rim reserve and rim numbers")
	} else if l.ArtRadius <= 0 {
		bad("artMargin", "leaves no art area")
	} else if l.ArtRadius > l.BandInner-p.NumberGap+1e-9 {
		field := "artMargin"
		if p.MaxArtRadius > 0 {
			field = "maxArtRadius"
		}
		bad(field, "art radius %.2f overlaps the rim numbers (limit %.2f)", l.ArtRadius, l.BandInner-p.NumberGap)
	}
	if l.StrokeGrow <= 0 {
		bad("printComp", "cancels the pen allowance for strokes")
	} else if l.FillGrow < 0 {
		bad("printComp", "cancels the pen allowance for fills")
	}
	if !wholeLayers(p.Thickness, p.LayerHeight) {
		bad("thickness", "must be a whole number of %g mm layers", p.LayerHeight)
	}
	if !wholeLayers(p.ReliefHeight, p.LayerHeight) {
		bad("reliefHeight", "must be a whole number of %g mm layers", p.LayerHeight)
	}
	if p.NumberMaxDist < p.NumberGap {
		bad("numberMaxDist", "must be at least the number gap")
	}
	for _, h := range []struct {
		field  string
		height float64
	}{{"rimDigitHeight", p.RimDigitHeight}, {"cutoutDigitHeight", p.CutoutDigitHeight}, {"shrinkDigitHeight", p.ShrinkDigitHeight}} {
		if h.height <= 2*p.Stroke() {
			bad(h.field, "must exceed twice the digit stroke")
		}
	}
	if p.DirectionArrows {
		if p.ArrowLength <= 2*p.Stroke() {
			bad("arrowLength", "must exceed twice the stroke width")
		} else if band := l.DigitsOuter - l.BandInner; p.ArrowLength > band+1e-9 {
			bad("arrowLength", "must fit beside the rim numbers (at most %.2f)", band)
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Warnings reports valid but poorly printable settings.
func (p Params) Warnings() []FieldError {
	var w []FieldError
	add := func(field, msg string) { w = append(w, FieldError{field, msg}) }
	const eps = 1e-9
	if p.MinWeb < 3*p.Nozzle-eps {
		add("minWeb", "below 3 × nozzle width; webs will be weak")
	}
	for _, h := range []struct {
		field  string
		height float64
	}{{"rimDigitHeight", p.RimDigitHeight}, {"cutoutDigitHeight", p.CutoutDigitHeight}} {
		if h.height < p.MinDigitHeight-eps {
			add(h.field, fmt.Sprintf("below the smallest printable digit height of %g mm", p.MinDigitHeight))
		}
		// The upper bowl of an 8 is the smallest opening in any digit.
		if (h.height-p.Stroke())/2-p.Stroke() < p.Nozzle-eps {
			add(h.field, "too small for the stroke width; openings in the digits will fill in")
		}
	}
	if p.DigitSpacing < p.Nozzle-eps {
		add("digitSpacing", "below the nozzle width; digits will merge")
	}
	if p.UnderlineGap < p.Nozzle-eps {
		add("underlineGap", "below the nozzle width; underline will merge with the digits")
	}
	return w
}

// Package pipeline ties import, segmentation, layout and meshing together
// around a project document.
package pipeline

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// State is everything derived from a project.
type State struct {
	Project  *project.Project
	Drawing  *svgimport.Drawing
	Elements []segment.Element
	Pieces   []segment.Piece
	Groups   []segment.Group
	Issues   []segment.Issue
	// Placed reports whether the project holds a complete layout of the current
	// segments, and Laid whether that layout also passes verification. Only
	// then can the disc be exported.
	Placed, Laid bool
	// Progress, if set, reports on long operations. It may be called from
	// another goroutine.
	Progress layout.Logf
}

func (s *State) logf(format string, args ...any) {
	if s.Progress != nil {
		s.Progress(format, args...)
	}
}

// Open derives the state of a project. It normalises proj.Segments.
func Open(proj *project.Project) (*State, error) {
	if err := proj.Params.Validate(); err != nil {
		return nil, err
	}
	d, err := svgimport.Parse([]byte(proj.SVG))
	if err != nil {
		return nil, err
	}
	s := &State{Project: proj, Drawing: d}
	s.derive()
	return s, nil
}

func (s *State) derive() {
	p := s.Project
	s.Elements = segment.Place(s.Drawing, p.Transform, p.Params)
	s.Pieces = segment.Pieces(s.Elements, p)
	p.Hidden = segment.HiddenParts(s.Pieces, p.Transform)
	p.Segments, p.Suppressed = segment.SortNumbers(s.Pieces, p.Segments, p.Suppressed, p.Transform)
	p.Segments, s.Groups = segment.Assign(s.Pieces, p.Segments, p.Transform)
	s.Issues = s.check()
	// The reason a layout failed goes once anything it concerned changes.
	if p.Failure != nil && p.Failure.Layout != p.LayoutKey() {
		p.Failure = nil
	}
	s.Placed, s.Laid = false, false
	pl, ok := s.placements()
	if !ok {
		return
	}
	problems := layout.Verify(s.items(false), pl, p.Effective())
	// A layout made for other cutouts cannot be shown at all.
	stale := slices.ContainsFunc(problems, func(i segment.Issue) bool { return i.Code == "stale" })
	s.Placed, s.Laid = !stale, len(problems) == 0
	if s.Placed {
		problems = s.showFaultsOnDisc(pl, problems)
	}
	for _, i := range problems {
		i.Code = "layout-" + i.Code
		if stale {
			i.Level = segment.Warning
		}
		s.Issues = append(s.Issues, i)
	}
	if s.Placed && p.DigitHeight > 0 {
		msg := fmt.Sprintf("numbers shrunk to %g mm", p.DigitHeight)
		if s.Laid {
			msg += " to fit"
		}
		if p.DigitHeight < p.Params.MinDigitHeight {
			msg += fmt.Sprintf(", below the printable minimum of %g mm", p.Params.MinDigitHeight)
		}
		s.Issues = append(s.Issues, segment.Issue{Level: segment.Warning, Code: "shrunk", Message: msg})
	}
}

// showFaultsOnDisc marks the errors of the split, already listed, on the disc of
// a layout too, and returns the layout's problems without those that only report
// the same faults again.
func (s *State) showFaultsOnDisc(pl []layout.Placement, problems []segment.Issue) []segment.Issue {
	listed := map[string]bool{}
	var islands []geom.Region
	for k := range s.Issues {
		i := &s.Issues[k]
		if i.Level != segment.Error {
			continue
		}
		i.Disc = i.Region.Rotate(-pl[i.Segment-1].Angle)
		listed[fmt.Sprint(i.Code, i.Segment)] = true
		if i.Code == "island" {
			islands = append(islands, i.Disc)
		}
	}
	// Allows for rounding in the outline of an island.
	enclosed := geom.Offset(geom.Union(islands...), 0.1)
	return slices.DeleteFunc(problems, func(i segment.Issue) bool {
		switch i.Code {
		case "outside":
			return listed[fmt.Sprint("outside", i.Segment)]
		case "rim-cut":
			return i.Other == 0 && listed[fmt.Sprint("own-rim", i.Segment)]
		case "weak":
			// An island is held by nothing, but the disc may be weak elsewhere.
			return len(islands) > 0 && geom.Difference(i.Disc, enclosed).Area() < 0.01
		}
		return false
	})
}

// New imports a drawing, fits it to the art area and suggests a split.
func New(svg string, params project.Params) (*State, error) {
	if err := params.Validate(); err != nil {
		return nil, err
	}
	d, err := svgimport.Parse([]byte(svg))
	if err != nil {
		return nil, err
	}
	proj := &project.Project{
		Version: project.Version, SVG: svg, Params: params, Seed: 1,
		Transform: fit(d, params),
	}
	s := &State{Project: proj, Drawing: d}
	s.Suggest()
	return s, nil
}

// fit centres the drawing and scales it to fill the art area.
func fit(d *svgimport.Drawing, p project.Params) project.Transform {
	// Each point has a half width that scales with the drawing, and a cutout
	// growth that does not.
	var pts []geom.Pt
	var half, grow []float64
	box := geom.EmptyRect()
	l := p.Derived()
	for _, e := range d.Elements {
		rings, w, g := e.Region, 0.0, l.FillGrow
		if e.Kind == svgimport.Stroke {
			rings, w, g = geom.Region{e.Path}, e.Width/2, l.StrokeGrow
		}
		for _, ring := range rings {
			for _, q := range ring {
				pts, half, grow = append(pts, q), append(half, w), append(grow, g)
				box = box.Add(q)
			}
		}
	}
	c := box.Center()
	scale := math.Inf(1)
	for i, q := range pts {
		if r := q.Dist(c) + half[i]; r > 0 {
			scale = math.Min(scale, (l.ArtRadius-grow[i]-0.1)/r)
		}
	}
	if math.IsInf(scale, 1) || scale <= 0 {
		scale = 1
	}
	return project.Transform{Scale: scale, DX: -c.X * scale, DY: -c.Y * scale}
}

// Suggest replaces cuts and segments with an automatic split.
func (s *State) Suggest() {
	s.Elements = segment.Place(s.Drawing, s.Project.Transform, s.Project.Params)
	segment.Suggest(s.Elements, s.Project)
	s.derive()
}

// Cut adds cuts to the split, dividing the numbers they sever. The layout goes.
func (s *State) Cut(strokes []project.StrokeCut, fills []project.FillCut) {
	segment.Cut(s.Elements, s.Project, strokes, fills)
	s.Project.ClearLayout()
	s.derive()
}

func (s *State) items(locks bool) []layout.Item {
	items := make([]layout.Item, len(s.Groups))
	for i, g := range s.Groups {
		items[i].Cutout = g.Cutout
		if sg := s.Project.Segments[i]; locks && sg.Locked && sg.Angle != nil {
			items[i].Angle = sg.Angle
		}
	}
	return items
}

func (s *State) placements() ([]layout.Placement, bool) {
	if len(s.Project.Segments) == 0 {
		return nil, false
	}
	out := make([]layout.Placement, len(s.Project.Segments))
	for i, sg := range s.Project.Segments {
		if sg.Angle == nil || len(sg.Labels) == 0 {
			return nil, false
		}
		out[i] = layout.Placement{Angle: *sg.Angle, Labels: sg.Labels}
	}
	return out, true
}

// Demand is the radial demand of the current segments.
func (s *State) Demand() layout.Demand {
	var cuts []geom.Region
	for _, g := range s.Groups {
		cuts = append(cuts, g.Cutout)
	}
	return layout.MeasureDemand(cuts, s.Project.Params)
}

// LayoutError reports that no valid layout was found, and that the project now
// holds the least bad one instead, for the operator to see and repair.
type LayoutError struct{ Err error }

func (e *LayoutError) Error() string { return e.Err.Error() }
func (e *LayoutError) Unwrap() error { return e.Err }

// Layout places every segment and stores the result in the project. If the
// segments do not fit with numbers at the configured size, the numbers shrink,
// no further than needed and never below the configured floor.
//
// If there is no valid layout, the project receives a complete one with
// problems, which block export, and the error is a *LayoutError.
//
// A valid layout already there with rotations locked, as after a repair by
// hand, is never traded for a worse one. With every rotation locked it stays as
// it is.
func (s *State) Layout() (*layout.Result, error) {
	items := s.items(true)
	holds := s.holdsLocks()
	if holds && !slices.ContainsFunc(items, func(it layout.Item) bool { return it.Angle == nil }) {
		return s.keep(), nil
	}
	if err := s.blocked(); err != nil {
		return s.compromise(items, 0, err)
	}
	base := s.Project.Params
	// solve tries one digit height; zero means the configured size.
	solve := func(height float64, restarts int) (*layout.Result, error) {
		p := base.WithDigitHeight(height)
		p.Restarts = restarts
		logf := func(format string, args ...any) {
			s.logf("digits %g mm: "+format, append([]any{p.CutoutDigitHeight}, args...)...)
		}
		return layout.Solve(items, p, s.Project.Seed, logf)
	}

	height := 0.0
	res, failed := solve(0, base.Restarts)
	if failed != nil {
		var f *layout.Failure
		if !errors.As(failed, &f) {
			return nil, failed
		}
		shrink := base.ShrinkHeights()
		// Smaller numbers cannot help cutouts that do not fit at all.
		if f.Demand.Peak > 1 || len(shrink) == 0 {
			return s.compromise(items, 0, failed)
		}
		// Smaller numbers are not worth giving up full-size ones for.
		if holds && s.Project.DigitHeight == 0 {
			return s.keep(), nil
		}
		s.logf("%v", failed)
		s.logf("shrinking numbers: checking that the %g mm floor fits", shrink[len(shrink)-1])
		last := len(shrink) - 1
		var err error
		height = shrink[last]
		if res, err = solve(height, base.Restarts); err != nil {
			return s.compromise(items, height, failed)
		}
		s.logf("the floor fits; looking for a larger size that also does")
		// Bisect for the largest of the intermediate sizes that fits.
		for lo, hi := 0, last-1; lo <= hi; {
			mid := (lo + hi) / 2
			if r, err := solve(shrink[mid], min(base.Restarts, quickRestarts)); err == nil {
				res, height, hi = r, shrink[mid], mid-1
			} else {
				lo = mid + 1
			}
		}
	}

	p := base.WithDigitHeight(height)
	numbered, placements := res.InOrder(items)
	problems := layout.Verify(numbered, placements, p)
	if holds && (len(problems) > 0 || height > 0 && height < s.Project.DigitHeight) {
		return s.keep(), nil
	}
	s.store(res, height)
	if len(problems) > 0 {
		return nil, s.failed(fmt.Errorf("layout failed verification: %s", problems[0].Message))
	}
	s.logf("laid out with %g mm digits: closest rotations %.1f° apart, least number clearance %.1f mm",
		p.CutoutDigitHeight, res.Spread, res.Clarity)
	return res, nil
}

// holdsLocks reports whether the project holds a layout that can be exported
// and has locked rotations to keep.
func (s *State) holdsLocks() bool {
	return s.Laid &&
		!slices.ContainsFunc(s.Issues, func(i segment.Issue) bool { return i.Level == segment.Error }) &&
		slices.ContainsFunc(s.Project.Segments, func(sg project.Segment) bool { return sg.Locked })
}

// keep answers a request for a layout with the one already there.
func (s *State) keep() *layout.Result {
	s.logf("keeping the current layout, which is valid and holds the locked rotations")
	pl, _ := s.placements()
	return &layout.Result{Kept: true, Placements: pl}
}

// failed records why the layout just stored is not a success.
func (s *State) failed(cause error) error {
	s.Project.Failure = &project.Failure{Message: cause.Error(), Layout: s.Project.LayoutKey()}
	return &LayoutError{cause}
}

// check validates the segments, without regard to any layout.
func (s *State) check() []segment.Issue {
	p := s.Project.Params
	out := segment.Check(s.Groups, p)
	// A segment that runs into its own rim mark even with the smallest digits
	// allowed fits nowhere.
	if shrink := p.ShrinkHeights(); len(shrink) > 0 {
		p = p.WithDigitHeight(shrink[len(shrink)-1])
	}
	return append(out, layout.CheckRim(s.items(false), p)...)
}

// blocked reports a fault of the segments themselves that rules out any layout.
func (s *State) blocked() error {
	for _, i := range s.check() {
		if i.Level == segment.Error {
			// A layout is shown all the same, so say what it is worth.
			return fmt.Errorf("no layout can be valid until this is fixed: %s", i.Message)
		}
	}
	return nil
}

// compromise stores the least bad layout in place of one that failed for the
// given cause, with digits of the given height or, if that does no more harm, of
// the configured size. Should the layout turn out to be valid after all, it is a
// success.
func (s *State) compromise(items []layout.Item, height float64, cause error) (*layout.Result, error) {
	if s.holdsLocks() {
		return s.keep(), nil
	}
	base := s.Project.Params
	s.logf("%v", cause)
	res, err := layout.Compromise(items, base.WithDigitHeight(height), s.Project.Seed, s.Progress)
	if err != nil {
		// With nothing to place there is nothing to show either.
		return nil, cause
	}
	damage := func(r *layout.Result, height float64) layout.Damage {
		numbered, placements := r.InOrder(items)
		return layout.Assess(layout.Verify(numbered, placements, base.WithDigitHeight(height)))
	}
	if height > 0 {
		angles := make([]float64, len(items))
		for i, pl := range res.Placements {
			angles[i] = pl.Angle
		}
		full := layout.Arrange(items, angles, nil, base)
		if damage(full, 0).Compare(damage(res, height)) <= 0 {
			res, height = full, 0
		}
	}
	fault := s.blocked()
	valid := fault == nil && damage(res, height).Problems == 0
	s.store(res, height)
	if valid {
		s.logf("the least bad layout has no problems after all")
		return res, nil
	}
	// The cause names segments by their numbers before this layout.
	if fault != nil {
		cause = s.blocked()
	}
	var f *layout.Failure
	if res.Order != nil && errors.As(cause, &f) {
		now := make([]int, len(res.Order))
		for k, i := range res.Order {
			now[i] = k
		}
		cause = f.Renumber(func(n int) int { return now[n-1] + 1 })
	}
	return nil, s.failed(cause)
}

// store puts a layout of the current segments in the project.
func (s *State) store(res *layout.Result, height float64) {
	s.Project.DigitHeight, s.Project.Failure = height, nil
	for i := range s.Project.Segments {
		a := res.Placements[i].Angle
		s.Project.Segments[i].Angle = &a
		s.Project.Segments[i].Labels = res.Placements[i].Labels
	}
	if res.Order != nil {
		// The list of segments is the numbering, so it takes the new order.
		ordered := make([]project.Segment, len(res.Order))
		for k, i := range res.Order {
			ordered[k] = s.Project.Segments[i]
		}
		s.Project.Segments = ordered
	}
	s.derive()
}

// Adjust keeps every stored rotation, as after one has been edited or a number
// suppressed, and places the numbers again, moving only those whose positions no
// longer work. A number joining the layout is given a rotation; see seat. With
// numbers in order around the disc it renumbers to suit the rotations. Whether
// the result is valid shows in Laid and the issues. A project without a layout
// or a rotation for every segment is left as it is.
func (s *State) Adjust() {
	s.seat()
	items := s.items(false)
	if len(items) == 0 {
		return
	}
	angles := make([]float64, len(items))
	keep := make([][]geom.Pt, len(items))
	for i, sg := range s.Project.Segments {
		if sg.Angle == nil {
			return
		}
		angles[i] = *sg.Angle
		if len(sg.Labels) == len(items[i].Cutout.Polygons()) {
			keep[i] = sg.Labels
		}
	}
	s.store(layout.Arrange(items, angles, keep, s.Project.Effective()), s.Project.DigitHeight)
}

// Plate returns the finished disc. It requires a verified layout.
func (s *State) Plate() (mesh.Plate, error) {
	p := s.Project.Effective()
	pl, ok := s.placements()
	if !ok || !s.Placed {
		return mesh.Plate{}, errors.New("lay out the disc before exporting")
	}
	for _, i := range s.Issues {
		if i.Level == segment.Error {
			return mesh.Plate{}, fmt.Errorf("cannot export: %s", i.Message)
		}
	}
	if !s.Laid {
		return mesh.Plate{}, errors.New("cannot export: the layout has errors")
	}
	var cuts, marks []geom.Region
	for i, g := range s.Groups {
		n, turn := i+1, -pl[i].Angle
		cuts = append(cuts, g.Cutout.Rotate(turn))
		marks = append(marks, layout.RimMarks(n, pl[i].Labels, p).Rotate(turn))
		for _, at := range pl[i].Labels {
			marks = append(marks, layout.CutoutNumber(n, at, p).Rotate(turn))
		}
	}
	return mesh.Plate{
		Outline: layout.DiscCircle(p), Cutouts: geom.Union(cuts...), Raised: geom.Union(marks...),
		Thickness: p.Thickness, Relief: p.ReliefHeight,
	}, nil
}

// visible is the drawing without its hidden parts, in source coordinates.
func (s *State) visible() *svgimport.Drawing {
	if len(s.Project.Hidden) == 0 {
		return s.Drawing
	}
	t := s.Project.Transform
	out := &svgimport.Drawing{}
	for _, pc := range s.Pieces {
		if pc.Hidden {
			continue
		}
		line, area := pc.Source(s.Elements)
		out.Elements = append(out.Elements, svgimport.Element{
			Kind: pc.Kind, Path: line.Map(t.Invert), Closed: pc.Closed,
			Width: pc.Width / t.Scale, Region: area.Map(t.Invert),
		})
	}
	return out
}

// quickRestarts bounds trial layouts, as made while auto-fitting.
const (
	quickRestarts = 48
	// fitSteps is the number of drawing sizes auto-fit tries.
	fitSteps = 20
)

// AutoFit looks for the largest scale, with a position, at which a trial layout
// succeeds. At each scale the position with the least radial demand is tried,
// provided its peak meets the target. It returns the resulting peak demand.
func (s *State) AutoFit() (float64, error) {
	p := s.Project.Params
	art := p.Derived().ArtRadius
	rotate := s.Project.Transform.RotateDeg
	if len(s.Groups) == 0 {
		return 0, errors.New("auto-fit: every part of the drawing is suppressed")
	}
	// Only what goes on the disc has to fit.
	base := fit(s.visible(), p)
	// Centre of the drawing in source coordinates.
	centre := base.Invert(geom.Pt{})

	// Full-size numbers are preferred; the floor is a last resort.
	heights := []float64{0}
	if shrink := p.ShrinkHeights(); len(shrink) > 0 {
		heights = append(heights, shrink[len(shrink)-1])
	}
	for _, h := range heights {
		trial := p.WithDigitHeight(h)
		trial.Restarts = min(p.Restarts, quickRestarts)
		for k := range fitSteps {
			t := project.Transform{Scale: base.Scale * math.Pow(0.94, float64(k)), RotateDeg: rotate}
			home := geom.Pt{}.Sub(centre.Mul(t.Scale).Rotate(t.RotateDeg))
			t.DX, t.DY = home.X, home.Y
			proj := *s.Project
			proj.Transform = t
			els := segment.Place(s.Drawing, t, p)
			_, groups := segment.Assign(segment.Pieces(els, &proj), proj.Segments, t)
			reach := 0.0
			for _, g := range groups {
				reach = math.Max(reach, g.Cutout.MaxRadius())
			}
			found, peak := t, math.Inf(1)
			// Translation moves cutouts rigidly, so they are computed once per scale.
			slack := art - reach*0.6
			for ring := range 5 {
				r := slack * float64(ring) / 4
				steps := 1
				if ring > 0 {
					steps = 12
				}
				for a := range steps {
					d := geom.Pt{X: r}.Rotate(360 * float64(a) / float64(steps))
					var cuts []geom.Region
					fits := true
					for _, g := range groups {
						c := g.Cutout.Translate(d)
						if c.MaxRadius() > art {
							fits = false
							break
						}
						cuts = append(cuts, c)
					}
					if !fits {
						continue
					}
					if v := layout.MeasureDemand(cuts, p).Peak; v < peak {
						peak, found = v, t
						found.DX, found.DY = t.DX+d.X, t.DY+d.Y
					}
				}
			}
			step := fmt.Sprintf("scale %.3f (%d of %d)", t.Scale, k+1, fitSteps)
			if h > 0 {
				step += fmt.Sprintf(", digits %g mm", h)
			}
			if math.IsInf(peak, 1) {
				s.logf("%s: does not fit inside the art area", step)
				continue
			}
			if peak > p.MaxDemand {
				s.logf("%s: peak fill %.0f%% is over the %.0f%% target", step, peak*100, p.MaxDemand*100)
				continue
			}
			items := make([]layout.Item, len(groups))
			for i, g := range groups {
				items[i].Cutout = g.Cutout.Translate(geom.Pt{X: found.DX - t.DX, Y: found.DY - t.DY})
			}
			s.logf("%s: trying a layout", step)
			if _, err := layout.Solve(items, trial, s.Project.Seed, s.Progress); err != nil {
				s.logf("%s: %v", step, err)
				continue
			}
			// Locked rotations were chosen for where the drawing was.
			if found != s.Project.Transform {
				for i := range s.Project.Segments {
					s.Project.Segments[i].Locked = false
				}
				for i := range s.Project.Suppressed {
					s.Project.Suppressed[i].Locked = false
				}
			}
			s.Project.Transform = found
			s.Project.ClearLayout()
			s.derive()
			s.logf("%s: fits", step)
			return peak, nil
		}
	}
	return 0, errors.New("auto-fit: no size and position gave a layout; add cuts, reduce the segment count or enlarge the disc")
}

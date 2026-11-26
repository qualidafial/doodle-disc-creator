// Package pipeline ties import, segmentation, layout and meshing together
// around a project document.
package pipeline

import (
	"errors"
	"fmt"
	"math"

	"doodledisc/internal/geom"
	"doodledisc/internal/layout"
	"doodledisc/internal/mesh"
	"doodledisc/internal/project"
	"doodledisc/internal/segment"
	"doodledisc/internal/svgimport"
)

// State is everything derived from a project.
type State struct {
	Project  *project.Project
	Drawing  *svgimport.Drawing
	Elements []segment.Element
	Pieces   []segment.Piece
	Groups   []segment.Group
	Issues   []segment.Issue
	// Laid reports whether the project holds a complete layout that passes
	// verification.
	Laid bool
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
	p.Segments, s.Groups = segment.Assign(s.Pieces, p.Segments, p.Transform)
	s.Issues = segment.Check(s.Groups, p.Params)
	s.Laid = false
	if pl, ok := s.placements(); ok {
		eff := p.Effective()
		problems := layout.Verify(s.items(false), pl, eff)
		if len(problems) == 0 {
			s.Laid = true
			if p.DigitHeight > 0 {
				msg := fmt.Sprintf("numbers shrunk to %g mm to fit", p.DigitHeight)
				if p.DigitHeight < p.Params.MinDigitHeight {
					msg += fmt.Sprintf(", below the printable minimum of %g mm", p.Params.MinDigitHeight)
				}
				s.Issues = append(s.Issues, segment.Issue{Level: segment.Warning, Code: "shrunk", Message: msg})
			}
		} else {
			for _, i := range problems {
				i.Level = segment.Warning
				i.Code = "layout-" + i.Code
				s.Issues = append(s.Issues, i)
			}
		}
	}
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

// Layout places every segment and stores the result in the project. If the
// segments do not fit with numbers at the configured size, the numbers shrink,
// no further than needed and never below the configured floor.
func (s *State) Layout() (*layout.Result, error) {
	for _, i := range segment.Check(s.Groups, s.Project.Params) {
		if i.Level == segment.Error {
			return nil, fmt.Errorf("fix this before laying out: %s", i.Message)
		}
	}
	items := s.items(true)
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
		shrink := base.ShrinkHeights()
		// Smaller numbers cannot help cutouts that do not fit at all.
		if !errors.As(failed, &f) || f.Demand.Peak > 1 || len(shrink) == 0 {
			return nil, failed
		}
		s.logf("%v", failed)
		s.logf("shrinking numbers: checking that the %g mm floor fits", shrink[len(shrink)-1])
		last := len(shrink) - 1
		var err error
		height = shrink[last]
		if res, err = solve(height, base.Restarts); err != nil {
			return nil, failed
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
	if problems := layout.Verify(numbered, placements, p); len(problems) > 0 {
		return nil, fmt.Errorf("layout failed verification: %s", problems[0].Message)
	}
	s.Project.DigitHeight = height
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
	s.logf("laid out with %g mm digits: closest rotations %.1f° apart, least number clearance %.1f mm",
		p.CutoutDigitHeight, res.Spread, res.Clarity)
	return res, nil
}

// Plate returns the finished disc. It requires a verified layout.
func (s *State) Plate() (mesh.Plate, error) {
	p := s.Project.Effective()
	pl, ok := s.placements()
	if !ok || !s.Laid {
		return mesh.Plate{}, errors.New("lay out the disc before exporting")
	}
	for _, i := range s.Issues {
		if i.Level == segment.Error {
			return mesh.Plate{}, fmt.Errorf("cannot export: %s", i.Message)
		}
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
			s.Project.Transform = found
			s.Project.ClearLayout()
			s.derive()
			s.logf("%s: fits", step)
			return peak, nil
		}
	}
	return 0, errors.New("auto-fit: no size and position gave a layout; add cuts, reduce the segment count or enlarge the disc")
}

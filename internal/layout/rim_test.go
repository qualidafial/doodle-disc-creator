package layout

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// The default disc's rim marks begin at radius 51.7 and cutouts may reach 57.
// rimmed has two cutouts in that band, away from the marker, and some inside.
func rimmed() []Item {
	items := []Item{{Cutout: arc(54, 170, 40)}, {Cutout: arc(54.5, 300, 25)}}
	for i := range 6 {
		items = append(items, Item{Cutout: arc(18+5*float64(i), float64(65*i), 40)})
	}
	return items
}

func codes(issues []segment.Issue) (out []string) {
	for _, i := range issues {
		out = append(out, i.Code)
	}
	return out
}

// rimClearance measures, with no shortcut, the least distance from any cutout or
// cutout number to any rim mark.
func rimClearance(items []Item, res *Result, p project.Params) float64 {
	numbered, pl := res.InOrder(items)
	least := 1e9
	for j := range numbered {
		mark := RimMarks(j+1, pl[j].Labels, p).Rotate(-pl[j].Angle)
		for i := range numbered {
			shapes := []geom.Region{numbered[i].Cutout}
			for _, at := range pl[i].Labels {
				shapes = append(shapes, CutoutNumber(i+1, at, p))
			}
			for _, s := range shapes {
				least = min(least, geom.Distance(s.Rotate(-pl[i].Angle), mark))
			}
		}
	}
	return least
}

// Cutouts in the rim band lay out with every rim mark, as actually drawn, clear
// of them.
func TestRimBandKeepsMarksClear(t *testing.T) {
	for _, arrows := range []bool{false, true} {
		for _, inOrder := range []bool{false, true} {
			p := project.Defaults()
			p.DirectionArrows, p.NumbersInOrder = arrows, inOrder
			items := rimmed()
			for seed := range uint64(2) {
				res, err := Solve(items, p, seed, nil)
				if err != nil {
					t.Fatalf("arrows %v, in order %v: %v", arrows, inOrder, err)
				}
				if issues := check(items, res, p); len(issues) > 0 {
					t.Errorf("arrows %v, in order %v, seed %d: %+v", arrows, inOrder, seed, issues)
				}
				if d := rimClearance(items, res, p); d < p.NumberGap-tol {
					t.Errorf("arrows %v, in order %v, seed %d: %.2f mm from a rim mark", arrows, inOrder, seed, d)
				}
			}
		}
	}
}

// Turning another segment's indicator onto a cutout in the band is excluded by
// the search and reported by Verify.
func TestRimBandExcludesRotations(t *testing.T) {
	p := project.Defaults()
	p.NumbersInOrder = false
	items := rimmed()
	res, err := Solve(items, p, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Segment 3's mark sits at the marker, 90°; turn it onto the middle of
	// segment 1's cutout, at 190° on the paper.
	bad := res.Placements[0].Angle + 90 - 190
	pl := slices.Clone(res.Placements)
	pl[2].Angle = bad
	issues := Verify(items, pl, p)
	if !slices.ContainsFunc(issues, func(i segment.Issue) bool {
		return i.Code == "rim-cut" && i.Segment == 1 && i.Other == 3 && i.Disc.Area() > 0
	}) {
		t.Errorf("not reported: %+v", issues)
	}
	if d := Assess(issues); d.Rims == 0 {
		t.Errorf("damage %+v", d)
	}
	s := newSolver(items, p, maxCandidates)
	s.prepare()
	at := func(angle float64) int { return s.g.shiftOf(angle) }
	offset := (at(bad) - at(res.Placements[0].Angle) + s.g.bins) % s.g.bins
	if !s.pair[0][2].has(offset) {
		t.Error("the search allows it")
	}

	// Locked there, the layout fails and names both.
	lock := res.Placements[0].Angle
	items[0].Angle, items[2].Angle = &lock, &bad
	if _, err := Solve(items, p, 1, nil); err == nil || !strings.Contains(err.Error(), "locked segments 1 and 3 collide") {
		t.Errorf("got %v", err)
	}
}

// Many cutouts in the band crowd out rim marks; a compromise still marks only a
// few segments.
func TestRimBandCompromise(t *testing.T) {
	p := project.Defaults()
	var items []Item
	for i := range 4 {
		items = append(items, Item{Cutout: arc(54, 150, 80+float64(i))})
	}
	for i := range 4 {
		items = append(items, Item{Cutout: arc(25+4*float64(i), float64(80*i), 30)})
	}
	var f *Failure
	if _, err := Solve(items, p, 1, nil); !errors.As(err, &f) {
		t.Fatalf("want a failure, got %v", err)
	}
	res, err := Compromise(items, p, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	complete(t, items, res, p)
	issues := check(items, res, p)
	d := Assess(issues)
	if d.Segments < 1 || d.Segments > 2 {
		t.Errorf("damage %+v: %v", d, codes(issues))
	}
}

// A cutout in the room of its own rim mark fits at no angle.
func TestOwnRimMark(t *testing.T) {
	p := project.Defaults()
	// Across the marker, in the band.
	items := []Item{{Cutout: arc(30, 0, 40)}, {Cutout: arc(54, 80, 20)}}
	issues := CheckRim(items, p)
	if len(issues) != 1 || issues[0].Segment != 2 || issues[0].Code != "own-rim" || issues[0].Region.Area() <= 0 ||
		!strings.Contains(issues[0].Message, "segment 2 runs into its own rim number") {
		t.Fatalf("got %+v", issues)
	}
	_, err := Solve(items, p, 1, nil)
	var f *Failure
	if !errors.As(err, &f) || f.Segment != 2 || f.Message != issues[0].Message {
		t.Fatalf("got %v", err)
	}
	// Verify agrees at whatever angle.
	for _, angle := range []float64{0, 77, 200} {
		res := Arrange(items, []float64{0, angle}, nil, p)
		own := false
		for _, i := range check(items, res, p) {
			own = own || i.Code == "rim-cut" && i.Other == 0 && strings.Contains(i.Message, "its own rim mark")
		}
		if !own {
			t.Errorf("angle %g: not reported", angle)
		}
	}
}

// Numbering around the disc keeps every segment room for the longest number,
// which some cutouts have only for a short one.
func TestOwnRimRoom(t *testing.T) {
	p := project.Defaults()
	d := p.Derived()
	narrow, wide := rimBoxes(1, 1, p).Bounds(), rimBoxes(10, 1, p).Bounds()
	if wide.Size().X <= narrow.Size().X {
		t.Fatal("two digits are no wider than one")
	}
	// A dot beside the rim number, between the two widths.
	x := (narrow.Max.X+wide.Max.X)/2 + p.NumberGap + 0.2
	items := []Item{{Cutout: geom.Region{geom.Circle(geom.Pt{X: x, Y: d.BandInner + 1.5}, 0.2, 24)}}}
	for i := range 9 {
		items = append(items, Item{Cutout: arc(10+4*float64(i), float64(70*i), 20)})
	}
	if issues := CheckRim(items, p); len(issues) > 0 {
		t.Fatalf("it fits with a short number: %+v", issues)
	}
	if _, err := Solve(items, p, 1, nil); err == nil || !strings.Contains(err.Error(), "the room kept for its own rim number") {
		t.Fatalf("got %v", err)
	}
	p.NumbersInOrder = false
	res, err := Solve(items, p, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if issues := check(items, res, p); len(issues) > 0 {
		t.Errorf("%+v", issues)
	}
}

// The frame's strip stays clear, and only cutouts in the band change anything.
func TestRimBandLimits(t *testing.T) {
	p := project.Defaults()
	if l := p.Derived(); l.CutRadius != 57 || l.ArtRadius >= l.CutRadius {
		t.Fatalf("%+v", l)
	}
	items := []Item{{Cutout: arc(56.5, 180, 20)}}
	if _, err := Solve(items, p, 1, nil); err == nil || !strings.Contains(err.Error(), "beyond the 57.0 mm that cutouts may reach") {
		t.Errorf("got %v", err)
	}
	inner := []Item{{Cutout: arc(40, 0, 60)}}
	if d := MeasureDemand([]geom.Region{inner[0].Cutout}, p); d.Marks != nil {
		t.Error("marks counted for an inner drawing")
	}
	if s := newSolver(inner, p, maxCandidates); s.band || s.items[0].mark.rows != nil {
		t.Error("an inner drawing gets rim band rasters")
	}
	band := MeasureDemand([]geom.Region{arc(54, 180, 20)}, p)
	if band.Marks == nil || slices.Max(band.Marks) <= 0 {
		t.Error("no marks counted in the band")
	}
	// A maximum art radius limits everything.
	p.MaxArtRadius = 48
	if l := p.Derived(); l.CutRadius != 48 || l.ArtRadius != 48 {
		t.Errorf("%+v", l)
	}
	// A wide web keeps cutouts from the edge when the reserve is small.
	p = project.Defaults()
	p.RimReserve = 0
	if l := p.Derived(); l.CutRadius != 60-p.MinWeb {
		t.Errorf("%+v", l)
	}
}

package segment

import (
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

func TestHiddenParts(t *testing.T) {
	// A ring, a line and a bar.
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100mm" height="100mm" viewBox="-50 -50 100 100">` +
		`<circle r="30" fill="none" stroke="black"/><path d="M-20 0H20" fill="none" stroke="black"/>` +
		`<rect x="-15" y="8" width="30" height="5"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := project.Defaults()
	proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
	els := Place(d, proj.Transform, p)
	// apply derives the pieces and puts the hidden parts in canonical form, as
	// the pipeline does.
	apply := func() (hidden, shown []Piece) {
		pieces := Pieces(els, proj)
		proj.Hidden = HiddenParts(pieces, proj.Transform)
		var groups []Group
		proj.Segments, groups = Assign(pieces, proj.Segments, proj.Transform)
		numbered := 0
		for _, g := range groups {
			for _, k := range g.Pieces {
				if pieces[k].Hidden {
					t.Error("a hidden piece has a number")
				}
				numbered++
			}
		}
		for _, pc := range pieces {
			if pc.Hidden {
				hidden = append(hidden, pc)
			} else {
				shown = append(shown, pc)
			}
		}
		if numbered != len(shown) {
			t.Errorf("%d of %d visible pieces numbered", numbered, len(shown))
		}
		return hidden, shown
	}
	check := func(when string, wantHidden, wantShown int) {
		t.Helper()
		hidden, shown := apply()
		if len(hidden) != wantHidden || len(shown) != wantShown {
			t.Errorf("%s: %d hidden and %d shown, want %d and %d", when, len(hidden), len(shown), wantHidden, wantShown)
		}
	}

	// Hide half the ring and the whole bar.
	proj.StrokeCuts = []project.StrokeCut{{Element: 0, T: 0.25}, {Element: 0, T: 0.75}}
	pieces := Pieces(els, proj)
	for _, pc := range pieces {
		if pc.Element == 2 || pc.Element == 0 && pc.T0 == 0.75 {
			proj.Hidden = append(proj.Hidden, pc.HiddenPart(proj.Transform))
		}
	}
	check("hidden", 2, 2)

	// The parts follow a change of size and position.
	proj.Transform = project.Transform{Scale: 0.7, DX: 4, DY: -3, RotateDeg: 25}
	els = Place(d, proj.Transform, p)
	check("moved", 2, 2)

	// Cutting a hidden piece leaves both halves hidden. The ring's hidden half
	// runs through the start of the path.
	proj.StrokeCuts = append(proj.StrokeCuts, project.StrokeCut{Element: 0, T: 0.9})
	check("cut", 3, 2)

	// A suggested split keeps the same art hidden.
	Suggest(els, proj)
	hidden, _ := apply()
	var ring float64
	for _, pc := range hidden {
		if pc.Element == 0 {
			ring += pc.T1 - pc.T0
		}
	}
	if ring < 0.499 || ring > 0.501 {
		t.Errorf("after a suggested split %.3f of the ring is hidden, want half", ring)
	}
	for _, pc := range Pieces(els, proj) {
		if pc.Element == 2 && !pc.Hidden {
			t.Error("after a suggested split the bar is visible")
		}
	}

	// Without cuts, wholly hidden shapes stay hidden and merged ones return.
	proj.StrokeCuts, proj.FillCuts, proj.Segments = nil, nil, nil
	proj.StrokeCuts = []project.StrokeCut{{Element: 0, T: 0}}
	proj.Hidden = append(proj.Hidden[:0:0], project.Hidden{Element: 0, From: 0.8, To: 1.1})
	for _, pc := range Pieces(els, proj) {
		if pc.Element == 2 {
			proj.Hidden = append(proj.Hidden, pc.HiddenPart(proj.Transform))
		}
		if pc.Kind == svgimport.Fill && pc.Element != 2 {
			t.Fatal("unexpected fill")
		}
	}
	check("cleared", 1, 2)
}

func TestSortNumbers(t *testing.T) {
	proj := &project.Project{Params: project.Defaults(), Transform: project.Transform{Scale: 1}}
	els := drawing(t, line("M-20 0H0")+line("M-20 10H0")+line("M-20 20H0"))
	pieces := Pieces(els, proj)
	angle := 40.0
	segs := []project.Segment{
		{Anchors: []project.Anchor{pieces[0].Anchor}},
		{Anchors: []project.Anchor{pieces[1].Anchor, pieces[2].Anchor}, Angle: &angle, Locked: true},
	}
	var supp []project.Suppressed
	sortWith := func(hidden ...int) {
		proj.Hidden = nil
		for _, k := range hidden {
			proj.Hidden = append(proj.Hidden, pieces[k].HiddenPart(proj.Transform))
		}
		pieces = Pieces(els, proj)
		segs, supp = SortNumbers(pieces, segs, supp, proj.Transform)
	}

	// A merged number is suppressed whole, and one before it keeps its place.
	sortWith(1, 2)
	sortWith(0, 1, 2)
	if len(segs) != 0 || len(supp) != 2 || supp[0].At != 0 || supp[1].At != 1 || len(supp[1].Anchors) != 2 {
		t.Fatalf("all hidden: %d shown, suppressed %+v", len(segs), supp)
	}
	sortWith()
	if len(supp) != 0 || len(segs) != 2 || len(segs[1].Anchors) != 2 || !segs[1].Locked || *segs[1].Angle != angle {
		t.Fatalf("all shown: %+v, %d suppressed", segs, len(supp))
	}

	// Part of a number leaves as a number of its own, without the lock.
	sortWith(2)
	if len(segs) != 2 || len(segs[1].Anchors) != 1 || len(supp) != 1 || supp[0].At != 2 || supp[0].Locked {
		t.Fatalf("part hidden: %+v, suppressed %+v", segs, supp)
	}

	// Hidden pieces of no number are given one.
	segs, supp = nil, nil
	sortWith(0)
	if len(segs) != 0 || len(supp) != 1 {
		t.Fatalf("unlisted: %d shown, %d suppressed", len(segs), len(supp))
	}
}

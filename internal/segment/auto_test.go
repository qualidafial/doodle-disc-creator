package segment

import (
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/svgimport"
)

// A closed loop must be split so that no segment encloses an island.
func TestClosedLoopSplit(t *testing.T) {
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="80" fill="none" stroke="black"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := project.Defaults()
	proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
	els := Place(d, proj.Transform, p)
	Suggest(els, proj)
	_, groups := Assign(Pieces(els, proj), proj.Segments, proj.Transform)
	if len(groups) < 2 {
		t.Fatalf("segments = %d", len(groups))
	}
	for _, i := range Check(groups, p) {
		if i.Level == Error && i.Code == "island" {
			t.Error(i.Message)
		}
	}
}

// Small pieces are merged only where their cutouts connect.
func TestMergeJoinsOnlyConnected(t *testing.T) {
	// Two crossing lines, and one apart from both.
	d, err := svgimport.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" fill="none" stroke="black">` +
		`<path d="M0 0H20"/><path d="M10 -10V10"/><path d="M0 20H20"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	p := project.Defaults()
	p.TargetSegments = 1
	proj := &project.Project{Params: p, Transform: project.Transform{Scale: 1}}
	Suggest(Place(d, proj.Transform, p), proj)
	if len(proj.Segments) != 2 || len(proj.Segments[0].Anchors) != 2 {
		t.Fatalf("segments = %+v", proj.Segments)
	}
}

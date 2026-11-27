package mesh_test

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/font"
	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

// Many holes and islands stress the triangulator; Build fails unless the
// result is watertight.
func TestBuildManyShapes(t *testing.T) {
	p := project.Defaults()
	s := font.StyleFor(p, p.CutoutDigitHeight)
	rng := rand.New(rand.NewPCG(7, 7))
	for round := range 3 {
		var cuts, marks []geom.Region
		for row := range 10 {
			for col := range 10 {
				at := geom.Pt{X: float64(col)*11 + rng.Float64(), Y: float64(row)*11 + rng.Float64()}
				if (row+col+round)%3 == 0 {
					cuts = append(cuts, geom.Stroke(geom.Path{at, at.Add(geom.Pt{X: 4 * rng.Float64(), Y: 3 * rng.Float64()})}, false, 1.5))
					continue
				}
				marks = append(marks, s.Render(rng.IntN(100)).Rotate(0).Translate(at))
			}
		}
		plate := mesh.Plate{
			Outline: geom.Box(geom.Pt{X: -10, Y: -10}, geom.Pt{X: 120, Y: 120}),
			Cutouts: geom.Union(cuts...), Raised: geom.Union(marks...), Thickness: 1, Relief: 0.2,
		}
		tris, err := mesh.Build(plate)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		var b bytes.Buffer
		if err := mesh.WriteSTL(&b, tris); err != nil {
			t.Fatal(err)
		}
		if b.Len() != 84+50*len(tris) {
			t.Fatalf("STL is %d bytes for %d triangles", b.Len(), len(tris))
		}
	}
}

func TestOverhangRejected(t *testing.T) {
	square := func(a, b float64) geom.Region {
		return geom.Region{geom.Box(geom.Pt{X: a, Y: a}, geom.Pt{X: b, Y: b})}
	}
	_, err := mesh.Build(mesh.Plate{
		Outline: square(0, 10)[0], Cutouts: square(2, 5), Raised: square(4, 7), Thickness: 1, Relief: 0.2,
	})
	if err == nil {
		t.Fatal("want an error")
	}
}

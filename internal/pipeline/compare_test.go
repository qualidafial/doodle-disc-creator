package pipeline

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qualidafial/doodle-disc-creator/internal/geom"
	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
	"github.com/qualidafial/doodle-disc-creator/internal/segment"
)

// TestLayoutBenchmark measures the layout search, for comparing versions of it:
//
//	LAYOUT_BENCH=1 go test -run LayoutBenchmark -timeout 60m -v ./internal/pipeline
//
// It uses only exported layout functions, so it can be copied to another
// revision. Set LAYOUT_BENCH_SVG to a list of files, separated like PATH, to
// measure other drawings, and LAYOUT_BENCH_SEEDS or LAYOUT_BENCH_RESTARTS to
// change the seeds per case or the restarts allowed to each.
func TestLayoutBenchmark(t *testing.T) {
	if os.Getenv("LAYOUT_BENCH") == "" {
		t.Skip("set LAYOUT_BENCH=1 to run")
	}
	type drawing struct {
		name, svg string
		segments  int // target segment count
	}
	var drawings []drawing
	for _, n := range []int{12, 20} {
		for _, name := range []string{"face.svg", "shapes.svg"} {
			drawings = append(drawings, drawing{name, load(t, name), n})
		}
		drawings = append(drawings,
			drawing{"rings", benchRings(), n},
			drawing{"flower", benchFlower(), n},
			drawing{"house", benchHouse(), n},
			drawing{"spiral", benchSpiral(), n})
	}
	if list := os.Getenv("LAYOUT_BENCH_SVG"); list != "" {
		drawings = nil
		for _, path := range strings.Split(list, string(os.PathListSeparator)) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			drawings = append(drawings, drawing{path, string(b), 12})
		}
	}
	seeds := envInt(t, "LAYOUT_BENCH_SEEDS", 5)
	var runs, solved int
	var solveTime, failTime, fitTime time.Duration
	var spread, clarity, fitted float64
	var fits, tried int
	for _, d := range drawings {
		params := project.Defaults()
		params.TargetSegments = d.segments
		params.Restarts = envInt(t, "LAYOUT_BENCH_RESTARTS", params.Restarts)
		s, err := New(d.svg, params)
		if err != nil {
			t.Fatalf("%s: %v", d.name, err)
		}
		for _, fraction := range []float64{0.9, 0.75, 0.65, 0.55, 0.45} {
			items, peak, ok := benchPosition(s, fraction)
			if !ok || peak > 0.9 {
				continue
			}
			n, spreads, clear := 0, 0.0, 0.0
			var good, bad time.Duration
			why := ""
			for seed := range seeds {
				start := time.Now()
				res, err := layout.Solve(items, params, uint64(seed+1), nil)
				took := time.Since(start)
				if err != nil {
					bad += took
					why = "\n\t" + err.Error()
					continue
				}
				numbered, placements := res.InOrder(items)
				if problems := layout.Verify(numbered, placements, params); len(problems) > 0 {
					t.Errorf("%s at %.2f, seed %d: %s", d.name, fraction, seed+1, problems[0].Message)
				}
				good += took
				n++
				spreads += res.Spread
				clear += res.Clarity
			}
			t.Logf("%-11s %2d segments, size %.2f, peak %2.0f%%: solved %d/%d  %s solved, %s failed  spread %5.1f°  clarity %.2f%s",
				d.name, len(items), fraction, peak*100, n, seeds,
				mean(good, n), mean(bad, seeds-n), spreads/float64(max(n, 1)), clear/float64(max(n, 1)), why)
			runs, solved = runs+seeds, solved+n
			solveTime, failTime = solveTime+good, failTime+bad
			spread, clarity = spread+spreads, clarity+clear
		}
		for seed := range 2 {
			s, err := New(d.svg, params)
			if err != nil {
				t.Fatal(err)
			}
			s.Project.Seed = uint64(seed + 1)
			full := s.Project.Transform.Scale
			start := time.Now()
			_, err = s.AutoFit()
			took := time.Since(start)
			fitTime += took
			tried++
			if err != nil {
				t.Logf("%-11s %2d segments, auto-fit seed %d: failed after %.1fs", d.name, len(s.Groups), seed+1, took.Seconds())
				continue
			}
			size := s.Project.Transform.Scale / full
			fits++
			fitted += size
			t.Logf("%-11s %2d segments, auto-fit seed %d: size %.2f in %.1fs", d.name, len(s.Groups), seed+1, size, took.Seconds())
		}
	}
	t.Logf("TOTAL fixed positions: solved %d/%d; mean %s solved, %s failed; spread %.1f°; clarity %.2f",
		solved, runs, mean(solveTime, solved), mean(failTime, runs-solved),
		spread/float64(max(solved, 1)), clarity/float64(max(solved, 1)))
	t.Logf("TOTAL auto-fit: %d/%d fitted; mean size %.3f; mean %s",
		fits, tried, fitted/float64(max(fits, 1)), mean(fitTime, tried))
}

func envInt(t *testing.T, name string, otherwise int) int {
	v := os.Getenv(name)
	if v == "" {
		return otherwise
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return n
}

func mean(total time.Duration, n int) string {
	if n == 0 {
		return "    -"
	}
	return fmt.Sprintf("%4.1fs", total.Seconds()/float64(n))
}

// benchPosition scales the drawing to a fraction of its initial size and moves
// it to the least demanding of a few positions. The choice does not depend on
// the search being measured.
func benchPosition(s *State, fraction float64) ([]layout.Item, float64, bool) {
	p := s.Project.Params
	art := p.Derived().ArtRadius
	base := fit(s.Drawing, p)
	centre := base.Invert(geom.Pt{})
	t := project.Transform{Scale: base.Scale * fraction}
	home := geom.Pt{}.Sub(centre.Mul(t.Scale))
	t.DX, t.DY = home.X, home.Y
	proj := *s.Project
	proj.Transform = t
	proj.Segments = slices.Clone(proj.Segments)
	els := segment.Place(s.Drawing, t, p)
	_, groups := segment.Assign(segment.Pieces(els, &proj), proj.Segments, t)
	reach := 0.0
	for _, g := range groups {
		reach = math.Max(reach, g.Cutout.MaxRadius())
	}
	var best []layout.Item
	peak := math.Inf(1)
	for ring := range 5 {
		r := (art - reach*0.6) * float64(ring) / 4
		for a := range 12 {
			d := geom.Pt{X: r}.Rotate(float64(30 * a))
			var cuts []geom.Region
			var items []layout.Item
			for _, g := range groups {
				c := g.Cutout.Translate(d)
				if c.MaxRadius() > art {
					break
				}
				cuts = append(cuts, c)
				items = append(items, layout.Item{Cutout: c})
			}
			if len(items) < len(groups) {
				continue
			}
			if v := layout.MeasureDemand(cuts, p).Peak; v < peak {
				peak, best = v, items
			}
		}
	}
	return best, peak, best != nil
}

func benchSVG(body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
		`<g fill="none" stroke="black" stroke-width="1">` + body + `</g></svg>`
}

func benchRings() string {
	var b strings.Builder
	for y := range 3 {
		for x := range 3 {
			fmt.Fprintf(&b, `<circle cx="%d" cy="%d" r="%d"/>`, 20+30*x, 20+30*y, 8+(x+y)%3*2)
		}
	}
	return benchSVG(b.String())
}

func benchFlower() string {
	var b strings.Builder
	b.WriteString(`<circle cx="50" cy="38" r="9"/><path d="M50 62 C 48 75, 52 85, 50 98"/>`)
	b.WriteString(`<path d="M50 82 Q 66 66 78 76 Q 64 88 50 82"/>`)
	for a := range 6 {
		fmt.Fprintf(&b, `<path transform="rotate(%d 50 38)" d="M44 29 C 36 2, 64 2, 56 29"/>`, 60*a)
	}
	return benchSVG(b.String())
}

func benchHouse() string {
	return benchSVG(`<path d="M20 50 V90 H80 V50"/><path d="M12 54 L50 24 L88 54"/>` +
		`<path d="M44 90 V68 H58 V90"/><rect x="27" y="60" width="11" height="11"/>` +
		`<rect x="64" y="60" width="11" height="11"/><path d="M66 36 V24 H74 V43"/>` +
		`<circle cx="18" cy="18" r="8"/><path d="M18 3 V0 M33 18 H37 M29 29 L33 33 M3 18 H0"/>` +
		`<path d="M2 92 Q 25 86 40 93 M60 93 Q 80 86 98 92"/>`)
}

func benchSpiral() string {
	var b strings.Builder
	b.WriteString(`<path d="M50 50`)
	for k := 1; k <= 400; k++ {
		a := float64(k) / 400 * 3.5 * 2 * math.Pi
		r := float64(k) / 400 * 45
		fmt.Fprintf(&b, " L%.2f %.2f", 50+r*math.Cos(a), 50+r*math.Sin(a))
	}
	b.WriteString(`"/>`)
	return benchSVG(b.String())
}

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

func TestAPI(t *testing.T) {
	h := New(project.Defaults(), true)
	call := func(method, path, host string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Host = host
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const local = "127.0.0.1:8080"
	for _, path := range []string{"/", "/app.js", "/style.css", "/api/config"} {
		if w := call("GET", path, local, nil); w.Code != http.StatusOK {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := call("GET", "/api/config", "evil.example", nil); w.Code != http.StatusForbidden {
		t.Errorf("foreign host: %d", w.Code)
	}

	svg, err := os.ReadFile("../../testdata/face.svg")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"svg": string(svg), "params": map[string]any{"discDiameter": 140}})
	step := func(path string, body []byte) (proj json.RawMessage) {
		w := call("POST", path, local, body)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var v struct{ Project json.RawMessage }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Project
	}
	proj := step("/api/new", body)

	if w := call("POST", "/api/export/stl", local, proj); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("export before layout: %d", w.Code)
	}
	// The log package serialises writes, and the search stops reporting before
	// the request returns.
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	proj = step("/api/autofit", proj)
	proj = step("/api/layout", proj)
	log.SetOutput(os.Stderr)
	for _, want := range []string{
		"auto-fit #1 +0.0s: started on", "trying a layout", "fits", "auto-fit #1 +",
		"layout #2 +0.0s: started on", "digits 4 mm: placing", "restarts solved", "laid out with 4 mm digits", "done",
	} {
		if !strings.Contains(logged.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, logged.String())
		}
	}
	for _, path := range []string{"/api/export/stl", "/api/export/svg"} {
		if w := call("POST", path, local, proj); w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := call("POST", "/api/coupon", local, []byte(`{}`)); w.Code != http.StatusOK {
		t.Errorf("coupon: %d %s", w.Code, w.Body)
	}

	bad := call("POST", "/api/coupon", local, []byte(`{"thickness":1.1}`))
	var e errorBody
	if err := json.Unmarshal(bad.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if bad.Code != http.StatusUnprocessableEntity || len(e.Fields) != 1 || e.Fields[0].Field != "thickness" {
		t.Errorf("invalid params: %d %+v", bad.Code, e)
	}

	r := httptest.NewRequest("POST", "/api/new", bytes.NewReader(body))
	r.Host = local
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("without content type: %d", w.Code)
	}
}

// A failed layout comes back with its error, can be repaired, and cannot be
// exported until then.
func TestFailedLayout(t *testing.T) {
	h := New(project.Defaults(), true)
	type reply struct {
		Error   string
		Failure *struct{ Message string }
		View    *json.RawMessage
	}
	type state struct {
		Project      *project.Project
		Placed, Laid bool
		Holes        string
		Segments     []struct{ Rim, Numbers string }
		Issues       []struct {
			Level, Code, Message, Disc string
			Segment, Other             int
		}
	}
	post := func(path string, v any) *httptest.ResponseRecorder {
		body, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", path, bytes.NewReader(body))
		r.Host = "localhost"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	decode := func(data []byte, v any) {
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatal(err)
		}
	}
	ok := func(path string, v any) (s state) {
		w := post(path, v)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		decode(w.Body.Bytes(), &s)
		return s
	}
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)

	// Two strokes that cross at any rotations: the layout fails, but is shown.
	crossed := ok("/api/new", map[string]any{"svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
		<g fill="none" stroke="black"><path d="M20 50H80"/><path d="M20 51H80"/></g></svg>`})
	w := post("/api/layout", crossed.Project)
	var e reply
	decode(w.Body.Bytes(), &e)
	if w.Code != http.StatusUnprocessableEntity || e.Failure == nil || e.Error == "" || e.View == nil {
		t.Fatalf("layout: %d %s", w.Code, w.Body)
	}
	var shown state
	decode(*e.View, &shown)
	if !shown.Placed || shown.Laid {
		t.Errorf("failed layout: placed %v, laid %v", shown.Placed, shown.Laid)
	}

	// Two strokes that collide at equal rotations, and room to spare.
	s := ok("/api/new", map[string]any{"svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
		<g fill="none" stroke="black"><path d="M40 20H60"/><path d="M40 21H60"/><path d="M40 80H60"/></g></svg>`})
	for i, angle := range []float64{0, 0, 100} {
		s.Project.Segments[i].Angle = &angle
	}
	failed := ok("/api/adjust", s.Project)
	check := func(s state) {
		t.Helper()
		if !s.Placed || s.Laid || s.Holes == "" {
			t.Errorf("placed %v, laid %v, holes %q", s.Placed, s.Laid, s.Holes)
		}
		for i, sg := range s.Segments {
			if sg.Rim == "" || sg.Numbers == "" {
				t.Errorf("segment %d has no marks", i+1)
			}
		}
		web := false
		for _, i := range s.Issues {
			web = web || i.Code == "layout-web" && i.Level == "error" && i.Segment > 0 && i.Other > 0 && i.Disc != ""
		}
		if !web {
			t.Errorf("no overlap reported: %+v", s.Issues)
		}
	}
	check(failed)
	check(ok("/api/view", failed.Project))
	// A failed layout can be asked where a segment is free to go.
	var turnable struct{ Clear string }
	c := post("/api/clearance?segment=0", failed.Project)
	decode(c.Body.Bytes(), &turnable)
	if c.Code != http.StatusOK || len(turnable.Clear) != 768 || strings.Trim(turnable.Clear, "01") != "" || !strings.Contains(turnable.Clear, "1") {
		t.Errorf("clearance: %d %s", c.Code, c.Body)
	}
	unplaced := *failed.Project
	unplaced.Segments = slices.Clone(unplaced.Segments)
	unplaced.Segments[2].Angle = nil
	for path, want := range map[string]int{"/api/clearance?segment=x": 400, "/api/clearance?segment=3": 422} {
		if w := post(path, failed.Project); w.Code != want {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := post("/api/clearance?segment=0", &unplaced); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("clearance without a layout: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/export/stl", "/api/export/svg"} {
		if w := post(path, failed.Project); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "cannot export") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}

	// Turn one of the clashing pair until nothing is in the way.
	repaired := failed
	i := slices.IndexFunc(repaired.Project.Segments, func(sg project.Segment) bool { return *sg.Angle == 0 })
	anchors := repaired.Project.Segments[i].Anchors
	for angle := 7.0; angle < 360 && !repaired.Laid; angle += 40 {
		i = slices.IndexFunc(repaired.Project.Segments, func(sg project.Segment) bool {
			return reflect.DeepEqual(sg.Anchors, anchors)
		})
		*repaired.Project.Segments[i].Angle = angle
		repaired = ok("/api/adjust", repaired.Project)
	}
	if !repaired.Laid || !repaired.Placed || repaired.Holes != "" {
		t.Fatalf("not repaired: %+v", repaired.Issues)
	}
	if w := post("/api/export/stl", repaired.Project); w.Code != http.StatusOK {
		t.Errorf("export: %d %s", w.Code, w.Body)
	}
}

// Cutting through a chain of strokes leaves each side a number of its own.
func TestCut(t *testing.T) {
	h := New(project.Defaults(), true)
	post := func(path string, body any) *project.Project {
		data, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, bytes.NewReader(data))
		r.Host = "localhost"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var v struct{ Project *project.Project }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Project
	}
	proj := &project.Project{
		Version: project.Version, Params: project.Defaults(), Transform: project.Transform{Scale: 1},
		SVG: `<svg xmlns="http://www.w3.org/2000/svg" fill="none" stroke="black">` +
			`<path d="M-30 0H-10"/><path d="M-10 0H10"/><path d="M10 0H30"/></svg>`,
		Segments: []project.Segment{{Anchors: []project.Anchor{
			{Element: 0, T: 0.5}, {Element: 1, T: 0.5}, {Element: 2, T: 0.5},
		}}},
	}
	got := post("/api/cut", map[string]any{
		"project": proj, "strokeCuts": []project.StrokeCut{{Element: 1, T: 0.5}},
	})
	if len(got.StrokeCuts) != 1 || len(got.Segments) != 2 {
		t.Fatalf("cuts = %v, segments = %v", got.StrokeCuts, got.Segments)
	}
	for i, s := range got.Segments {
		if len(s.Anchors) != 2 {
			t.Errorf("number %d has %v", i+1, s.Anchors)
		}
	}
}

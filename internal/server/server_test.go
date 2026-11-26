package server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"doodledisc/internal/project"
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

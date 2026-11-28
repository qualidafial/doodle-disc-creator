// Package server exposes the pipeline as a stateless JSON API and serves the
// browser UI. The browser holds the project document.
package server

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/qualidafial/doodle-disc-creator/internal/layout"
	"github.com/qualidafial/doodle-disc-creator/internal/mesh"
	"github.com/qualidafial/doodle-disc-creator/internal/pipeline"
	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

//go:embed web
var webFiles embed.FS

const maxBody = 20 << 20

type server struct {
	defaults project.Params
	requests atomic.Uint64 // numbers long requests in the log
}

// New returns the HTTP handler. defaults seeds new projects. If loopback is
// true, requests whose Host header is not a loopback name are refused, which
// blocks DNS rebinding against a local server.
func New(defaults project.Params, loopback bool) http.Handler {
	s := &server{defaults: defaults}
	static, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/new", s.create)
	mux.HandleFunc("POST /api/view", s.view(func(*pipeline.State) (any, error) { return nil, nil }))
	mux.HandleFunc("POST /api/cut", s.cut)
	mux.HandleFunc("POST /api/suggest", s.view(func(st *pipeline.State) (any, error) {
		st.Suggest()
		return nil, nil
	}))
	mux.HandleFunc("POST /api/autofit", s.view(s.logged("auto-fit", func(st *pipeline.State) (any, error) {
		_, err := st.AutoFit()
		return nil, err
	})))
	mux.HandleFunc("POST /api/layout", s.view(s.logged("layout", func(st *pipeline.State) (any, error) {
		return st.Layout()
	})))
	mux.HandleFunc("POST /api/adjust", s.view(func(st *pipeline.State) (any, error) {
		st.Adjust()
		return nil, nil
	}))
	mux.HandleFunc("POST /api/clearance", s.clearance)
	mux.HandleFunc("POST /api/export/stl", s.export("doodle-disc.stl", "model/stl", writeSTL))
	mux.HandleFunc("POST /api/export/svg", s.export("doodle-disc.svg", "image/svg+xml", mesh.WriteSVG))
	mux.HandleFunc("POST /api/coupon", s.coupon)

	if !loopback {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "unexpected Host header", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeSTL(w io.Writer, p mesh.Plate) error {
	tris, err := mesh.Build(p)
	if err != nil {
		return err
	}
	return mesh.WriteSTL(w, tris)
}

func reply(w http.ResponseWriter, status int, v any) {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(v); err != nil {
		log.Printf("encode: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(b.Bytes())
}

type errorBody struct {
	Error   string               `json:"error"`
	Fields  []project.FieldError `json:"fields,omitempty"`
	Failure *layout.Failure      `json:"failure,omitempty"`
	// View is the new state of a project that a failed action still changed.
	View *view `json:"view,omitempty"`
}

func describe(err error) errorBody {
	body := errorBody{Error: err.Error()}
	var fields project.Errors
	if errors.As(err, &fields) {
		body.Fields = fields
	}
	errors.As(err, &body.Failure)
	return body
}

func fail(w http.ResponseWriter, status int, err error) {
	reply(w, status, describe(err))
}

// read decodes a JSON request. Requiring the JSON content type forces a CORS
// preflight, so other sites cannot post here.
func read(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.Header.Get("Content-Type") != "application/json" {
		fail(w, http.StatusUnsupportedMediaType, errors.New("content type must be application/json"))
		return nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, err)
		return nil, false
	}
	return data, true
}

func (s *server) config(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]any{
		"defaults": s.defaults,
		"fields":   project.Fields(),
		"presets":  project.Presets(),
	})
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	data, ok := read(w, r)
	if !ok {
		return
	}
	req := struct {
		Name   string          `json:"name"`
		SVG    string          `json:"svg"`
		Params json.RawMessage `json:"params"`
	}{}
	if err := json.Unmarshal(data, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	params := s.defaults
	if len(req.Params) > 0 {
		var err error
		if params, err = project.Overlay(params, req.Params); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	st, err := pipeline.New(req.SVG, params)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	st.Project.Name = req.Name
	reply(w, http.StatusOK, buildView(st, nil))
}

// cut adds cuts to the posted project's split and returns the new state.
func (s *server) cut(w http.ResponseWriter, r *http.Request) {
	data, ok := read(w, r)
	if !ok {
		return
	}
	var req struct {
		Project    json.RawMessage     `json:"project"`
		StrokeCuts []project.StrokeCut `json:"strokeCuts"`
		FillCuts   []project.FillCut   `json:"fillCuts"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	st, ok := s.openProject(w, req.Project)
	if !ok {
		return
	}
	st.Cut(req.StrokeCuts, req.FillCuts)
	reply(w, http.StatusOK, buildView(st, nil))
}

// open reads a project from the request body.
func (s *server) open(w http.ResponseWriter, r *http.Request) (*pipeline.State, bool) {
	data, ok := read(w, r)
	if !ok {
		return nil, false
	}
	return s.openProject(w, data)
}

func (s *server) openProject(w http.ResponseWriter, data []byte) (*pipeline.State, bool) {
	proj, err := project.Decode(data, s.defaults)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return nil, false
	}
	st, err := pipeline.Open(proj)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return nil, false
	}
	return st, true
}

// logged reports the start, progress and outcome of a long action. Messages
// carry a request number, since requests may overlap, and the time since the
// start.
func (s *server) logged(name string, action func(*pipeline.State) (any, error)) func(*pipeline.State) (any, error) {
	return func(st *pipeline.State) (any, error) {
		id, start := s.requests.Add(1), time.Now()
		st.Progress = func(format string, args ...any) {
			prefix := []any{name, id, time.Since(start).Seconds()}
			log.Printf("%s #%d +%.1fs: "+format, append(prefix, args...)...)
		}
		st.Progress("started on %q with %d segments", st.Project.Name, len(st.Groups))
		result, err := action(st)
		if err != nil {
			st.Progress("failed: %v", err)
		} else {
			st.Progress("done")
		}
		return result, err
	}
}

// view applies an action to the posted project and returns the new state.
func (s *server) view(action func(*pipeline.State) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, ok := s.open(w, r)
		if !ok {
			return
		}
		result, err := action(st)
		if err != nil {
			body := describe(err)
			var kept *pipeline.LayoutError
			if errors.As(err, &kept) {
				v := buildView(st, nil)
				body.View = &v
			}
			reply(w, http.StatusUnprocessableEntity, body)
			return
		}
		reply(w, http.StatusOK, buildView(st, result))
	}
}

func download(w http.ResponseWriter, name, contentType string, write func(io.Writer) error) {
	var b bytes.Buffer
	if err := write(&b); err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write(b.Bytes())
}

func (s *server) export(name, contentType string, write func(io.Writer, mesh.Plate) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, ok := s.open(w, r)
		if !ok {
			return
		}
		plate, err := st.Plate()
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, err)
			return
		}
		download(w, name, contentType, func(out io.Writer) error { return write(out, plate) })
	}
}

func (s *server) coupon(w http.ResponseWriter, r *http.Request) {
	data, ok := read(w, r)
	if !ok {
		return
	}
	params, err := project.Overlay(s.defaults, data)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	plate, err := pipeline.Coupon(params)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	download(w, "coupon.stl", "model/stl", func(out io.Writer) error { return writeSTL(out, plate) })
}

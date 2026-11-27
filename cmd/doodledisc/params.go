package main

import (
	"encoding/json"
	"io"

	"github.com/qualidafial/doodle-disc-creator/internal/project"
)

func writeParams(w io.Writer, p project.Params) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(p)
}

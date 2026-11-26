package main

import (
	"encoding/json"
	"io"

	"doodledisc/internal/project"
)

func writeParams(w io.Writer, p project.Params) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(p)
}

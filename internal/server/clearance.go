package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// clearance says to which angles a segment of the posted layout looks free to
// be turned, as a string with one character per evenly spaced angle from 0: 1
// if clear, 0 if likely to conflict.
func (s *server) clearance(w http.ResponseWriter, r *http.Request) {
	segment, err := strconv.Atoi(r.URL.Query().Get("segment"))
	if err != nil {
		fail(w, http.StatusBadRequest, errors.New("segment must be a whole number"))
		return
	}
	st, ok := s.open(w, r)
	if !ok {
		return
	}
	free, err := st.Clearance(segment)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err)
		return
	}
	var b strings.Builder
	for _, f := range free {
		if f {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	reply(w, http.StatusOK, map[string]string{"clear": b.String()})
}

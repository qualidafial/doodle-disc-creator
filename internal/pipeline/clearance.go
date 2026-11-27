package pipeline

import (
	"errors"
	"fmt"

	"github.com/qualidafial/doodle-disc-creator/internal/layout"
)

// Clearance reports the angles to which a segment of the stored layout, valid
// or not, looks free to be turned; see layout.Clearance.
func (s *State) Clearance(segment int) ([]bool, error) {
	pl, ok := s.placements()
	if !ok || !s.Placed {
		return nil, errors.New("there is no layout to turn")
	}
	if segment < 0 || segment >= len(pl) {
		return nil, fmt.Errorf("there is no segment %d", segment+1)
	}
	rot := make([]float64, len(pl))
	for i := range pl {
		rot[i] = pl[i].Angle
	}
	return layout.Clearance(s.items(false), rot, segment, s.Project.Effective()), nil
}

// Package runtime maps a harness's resources to the native state its
// runtime expects. It does no I/O.
package runtime

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/geoberle/harnessy/internal/config"
)

// Link is a symlink inside a harness dir.
type Link struct {
	// Path is relative to the harness dir.
	Path string `json:"path"`
	// Target is absolute.
	Target string `json:"target"`
}

// State is the native state a harness should have.
type State struct {
	// Links are sorted by path.
	Links []Link
}

// Desired maps a harness and the catalog to its runtime's native state.
func Desired(harness config.Harness, catalog config.Catalog) (State, error) {
	var skillsDir string
	switch harness.Runtime {
	case config.Claude:
		skillsDir = "skills"
	default:
		return State{}, fmt.Errorf("unsupported runtime %q", harness.Runtime)
	}
	var state State
	for _, skill := range harness.Skills {
		state.Links = append(state.Links, Link{Path: filepath.Join(skillsDir, skill), Target: catalog.Skills[skill]})
	}
	sort.Slice(state.Links, func(i, j int) bool { return state.Links[i].Path < state.Links[j].Path })
	return state, nil
}

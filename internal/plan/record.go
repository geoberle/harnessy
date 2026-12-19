package plan

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/geoberle/harnessy/internal/runtime"
)

// Record is the rollout record of one harness: everything Harnessy owns in
// it. It is the only basis for removing anything later.
type Record struct {
	Dir   string         `json:"dir"`
	Links []runtime.Link `json:"links,omitempty"`
}

// Marshal renders the record as it is stored.
func (r Record) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// loadRecord returns the stored record, or nil when the harness has none.
func loadRecord(path string) (*Record, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, err
	}
	return &record, nil
}

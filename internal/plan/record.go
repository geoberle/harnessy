package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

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
	// The record decides what gets removed, so it must not point outside
	// the harness dir.
	if !filepath.IsAbs(record.Dir) || filepath.Clean(record.Dir) != record.Dir {
		return nil, fmt.Errorf("dir %q must be absolute and clean", record.Dir)
	}
	for _, link := range record.Links {
		if !filepath.IsLocal(link.Path) {
			return nil, fmt.Errorf("link path %q must lie inside the harness dir", link.Path)
		}
		if !filepath.IsAbs(link.Target) {
			return nil, fmt.Errorf("link target %q must be absolute", link.Target)
		}
	}
	return &record, nil
}

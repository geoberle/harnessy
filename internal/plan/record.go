package plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geoberle/harnessy/internal/runtime"
)

// Record is the rollout record of one harness: everything Harnessy owns in
// it. It is the only basis for removing anything later.
type Record struct {
	// ConfigDir is the absolute path of the config dir that owns the
	// record.
	ConfigDir string         `json:"configDir,omitempty"`
	Dir       string         `json:"dir"`
	Links     []runtime.Link `json:"links,omitempty"`
	Files     []FileRecord   `json:"files,omitempty"`
	// Entries are the owned entries in native files, sorted by path, then
	// key.
	Entries []EntryRecord `json:"entries,omitempty"`
	// CopyDirs hold the copies of rewritten skills, relative to the
	// harness dir.
	CopyDirs []string `json:"copyDirs,omitempty"`
	// T3Entries are the owned entries in T3 Code's settings file.
	T3Entries []EntryRecord `json:"t3Entries,omitempty"`
	// T3ManifestHidden are the models hiddenModels holds only because T3's
	// model manifest lists them.
	T3ManifestHidden []string `json:"t3ManifestHidden,omitempty"`
}

// FileRecord is a file Harnessy generated, with the content hash it wrote.
type FileRecord struct {
	// Path is relative to the harness dir.
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// EntryRecord is an owned entry in a native file, with the content hash of
// the value Harnessy wrote.
type EntryRecord struct {
	// Path is the native file, relative to the harness dir.
	Path string   `json:"path"`
	Key  []string `json:"key"`
	// Match addresses an element of the list at Key; see package native.
	Match map[string]string `json:"match,omitempty"`
	Hash  string            `json:"hash"`
	// Setting marks an entry from the harness's settings: once no longer
	// declared it is dropped from the record and stays in place, instead
	// of being removed.
	Setting bool `json:"setting,omitempty"`
}

// OwnedBy reports whether configDir is the owner the record names, reached
// through that path or another.
func (r Record) OwnedBy(configDir string) bool {
	return r.ConfigDir == configDir || sameDir(r.ConfigDir, configDir)
}

// Marshal renders the record as it is stored.
func (r Record) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// RecordPath is where the rollout record of the harness name is stored
// below stateDir.
func RecordPath(stateDir, name string) string {
	return filepath.Join(stateDir, "records", name+".json")
}

// LoadRecord returns the stored record, or nil when the harness has none.
func LoadRecord(path string) (*Record, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseRecord(data)
}

// ParseRecord parses a stored record and checks that it stays inside the
// harness dir.
func ParseRecord(data []byte) (*Record, error) {
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, err
	}
	// The record decides what gets removed, so it must not point outside
	// the harness dir.
	if !filepath.IsAbs(record.Dir) || filepath.Clean(record.Dir) != record.Dir {
		return nil, fmt.Errorf("dir %q must be absolute and clean", record.Dir)
	}
	if len(record.ConfigDir) > 0 && (!filepath.IsAbs(record.ConfigDir) || filepath.Clean(record.ConfigDir) != record.ConfigDir) {
		return nil, fmt.Errorf("config dir %q must be absolute and clean", record.ConfigDir)
	}
	for _, link := range record.Links {
		if !filepath.IsLocal(link.Path) {
			return nil, fmt.Errorf("link path %q must lie inside the harness dir", link.Path)
		}
		if !filepath.IsAbs(link.Target) {
			return nil, fmt.Errorf("link target %q must be absolute", link.Target)
		}
	}
	for _, dir := range record.CopyDirs {
		if !filepath.IsLocal(dir) {
			return nil, fmt.Errorf("dir path %q must lie inside the harness dir", dir)
		}
	}
	for _, file := range record.Files {
		if !filepath.IsLocal(file.Path) {
			return nil, fmt.Errorf("file path %q must lie inside the harness dir", file.Path)
		}
		if !strings.HasPrefix(file.Hash, "sha256:") {
			return nil, fmt.Errorf("file hash %q must be a sha256 hash", file.Hash)
		}
	}
	for _, entry := range record.Entries {
		if !filepath.IsLocal(entry.Path) {
			return nil, fmt.Errorf("entry path %q must lie inside the harness dir", entry.Path)
		}
		if err := checkEntryRecord(entry); err != nil {
			return nil, err
		}
	}
	for _, entry := range record.T3Entries {
		if !filepath.IsLocal(entry.Path) {
			return nil, fmt.Errorf("t3 entry path %q must lie inside T3's state dir", entry.Path)
		}
		if err := checkEntryRecord(entry); err != nil {
			return nil, err
		}
	}
	return &record, nil
}

func checkEntryRecord(entry EntryRecord) error {
	if len(entry.Key) == 0 || slices.Contains(entry.Key, "") {
		return fmt.Errorf("entry key %q in %s must have no empty parts", entry.Key, entry.Path)
	}
	if entry.Match != nil && len(entry.Match) == 0 {
		return fmt.Errorf("entry match of %q in %s must not be empty", entry.Key, entry.Path)
	}
	if !strings.HasPrefix(entry.Hash, "sha256:") {
		return fmt.Errorf("entry hash %q must be a sha256 hash", entry.Hash)
	}
	return nil
}

// Package native reads and writes the native config files a runtime shares
// with Harnessy, such as Claude's .claude.json, Codex's config.toml and
// OpenCode's opencode.json, and T3 Code's settings.json. Harnessy owns
// single entries in them, each addressed by a key path, and for an entry in
// a list by a match: the list's first element that is a map holding every
// field of the match. Everything else in a file is kept as it is.
//
// A file is a document: a map decoded from JSON (.json) or TOML (.toml).
// Rewriting a document keeps every value but not its formatting: JSON keys
// come out sorted and indented by two spaces, and TOML keys come out sorted
// without comments.
package native

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Read decodes the document at path. A missing or empty file is an empty
// document.
func Read(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Decode(path, data)
}

// Decode decodes data, read from the file at path, as a document in the
// format of path. Empty data is an empty document.
func Decode(path string, data []byte) (map[string]any, error) {
	doc, err := decode(path, data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

func decode(path string, data []byte) (map[string]any, error) {
	doc := map[string]any{}
	if len(bytes.TrimSpace(data)) == 0 {
		return doc, nil
	}
	switch filepath.Ext(path) {
	case ".json":
		decoder := json.NewDecoder(bytes.NewReader(data))
		// Numbers stay as written, so a rewrite can't round them.
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return nil, err
		}
		if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("must hold a single JSON object")
		}
	case ".toml":
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported native file format %q", filepath.Ext(path))
	}
	return doc, nil
}

// Encode renders doc in the format of path.
func Encode(path string, doc map[string]any) ([]byte, error) {
	var out bytes.Buffer
	switch filepath.Ext(path) {
	case ".json":
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(doc); err != nil {
			return nil, err
		}
	case ".toml":
		if err := toml.NewEncoder(&out).Encode(doc); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported native file format %q", filepath.Ext(path))
	}
	return out.Bytes(), nil
}

// Get returns the value at key, or with a match the element it matches in
// the list at key, and whether there is one. A value on the way that is not
// a map, or not a list where a match needs one, is an error, since no entry
// can be set below it.
func Get(doc map[string]any, key []string, match map[string]string) (any, bool, error) {
	var value any = doc
	for i, name := range key {
		parent, ok := value.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("%s is not a map", Path(key[:i]))
		}
		value, ok = parent[name]
		if !ok {
			return nil, false, nil
		}
	}
	if match == nil {
		return value, true, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, false, fmt.Errorf("%s is not a list", Path(key))
	}
	if i := matchIndex(list, match); i >= 0 {
		return list[i], true, nil
	}
	return nil, false, nil
}

// Set puts value at key, creating the maps on the way, or with a match
// replaces the element it matches in the list at key, or appends value to
// the list, created if need be. A value on the way that is not a map, or not
// a list where a match needs one, is an error, since replacing it would drop
// an entry Harnessy does not own.
func Set(doc map[string]any, key []string, match map[string]string, value any) error {
	parent := doc
	for i, name := range key[:len(key)-1] {
		child, ok := parent[name]
		if !ok {
			child = map[string]any{}
			parent[name] = child
		}
		parent, ok = child.(map[string]any)
		if !ok {
			return fmt.Errorf("%s is not a map", Path(key[:i+1]))
		}
	}
	name := key[len(key)-1]
	if match == nil {
		parent[name] = value
		return nil
	}
	current, ok := parent[name]
	if !ok {
		current = []any{}
	}
	list, ok := current.([]any)
	if !ok {
		return fmt.Errorf("%s is not a list", Path(key))
	}
	if i := matchIndex(list, match); i >= 0 {
		list[i] = value
	} else {
		list = append(list, value)
	}
	parent[name] = list
	return nil
}

// Delete removes the value at key, or with a match the element it matches
// in the list at key. The maps and lists on the way stay, even when they
// are left empty, since Harnessy doesn't own them.
func Delete(doc map[string]any, key []string, match map[string]string) {
	parent := doc
	for _, name := range key[:len(key)-1] {
		child, ok := parent[name].(map[string]any)
		if !ok {
			return
		}
		parent = child
	}
	name := key[len(key)-1]
	if match == nil {
		delete(parent, name)
		return
	}
	list, ok := parent[name].([]any)
	if !ok {
		return
	}
	if i := matchIndex(list, match); i >= 0 {
		parent[name] = slices.Delete(list, i, i+1)
	}
}

// matchIndex returns the index of the first element of list that is a map
// holding every field of match, or -1.
func matchIndex(list []any, match map[string]string) int {
	return slices.IndexFunc(list, func(element any) bool {
		fields, ok := element.(map[string]any)
		if !ok {
			return false
		}
		for name, want := range match {
			if value, ok := fields[name].(string); !ok || value != want {
				return false
			}
		}
		return true
	})
}

// Hash is the content hash of value, computed from its JSON rendering with
// sorted keys: formatting and key order don't change it. JSON numbers hash
// as written, so 1 and 1.0 differ.
func Hash(value any) (string, error) {
	// encoding/json sorts map keys, so equal values render the same.
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// HashAt returns the content hash of the value Get returns, and whether
// there is one.
func HashAt(doc map[string]any, key []string, match map[string]string) (string, bool, error) {
	value, ok, err := Get(doc, key, match)
	if err != nil || !ok {
		return "", false, err
	}
	hash, err := Hash(value)
	return hash, true, err
}

// Path renders a key for people to read.
func Path(key []string) string {
	return strings.Join(key, ".")
}

// MatchPath renders a key and match for people to read, such as
// favorites[model=x,provider=y].
func MatchPath(key []string, match map[string]string) string {
	if match == nil {
		return Path(key)
	}
	var fields []string
	for _, name := range slices.Sorted(maps.Keys(match)) {
		fields = append(fields, name+"="+match[name])
	}
	return Path(key) + "[" + strings.Join(fields, ",") + "]"
}

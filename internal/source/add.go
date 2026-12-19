package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"go.yaml.in/yaml/v3"
)

// Add records the locked source, as Lock returns it, in
// catalog/sources.yaml and harnessy.lock below configDir. A repo that
// sources.yaml doesn't declare is appended as a new source; a declared one
// must have the same ref, and gets the paths its entry lacks appended.
// Comments in sources.yaml survive, but the file is written back in a
// canonical layout.
func Add(configDir string, locked Source) error {
	if !ValidRef(locked.Ref) {
		return fmt.Errorf("source %s: ref: %q must be a full commit SHA or a tag name", locked.Repo, locked.Ref)
	}
	for _, p := range locked.Paths {
		if !ValidPath(p.Path) {
			return fmt.Errorf("source %s: path %q must be a relative, slash-separated path inside the repo, outside .git and without glob or control characters", locked.Repo, p.Path)
		}
		if len(p.As) > 0 && !ValidName(p.As) {
			return fmt.Errorf("source %s: path %s: as: %q is not a valid skill name", locked.Repo, p.Path, p.As)
		}
	}
	sourcesPath := filepath.Join(configDir, sourcesName)
	doc, err := addPaths(sourcesPath, locked)
	if err != nil {
		return fmt.Errorf("sources file %s: %w", sourcesPath, err)
	}
	if err := WriteLock(configDir, []Source{locked}); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sourcesPath), 0755); err != nil {
		return err
	}
	return WriteYAML(sourcesPath, doc)
}

// addPaths returns the YAML node tree of the sources file with the locked
// source added.
func addPaths(sourcesPath string, locked Source) (*yaml.Node, error) {
	var doc yaml.Node
	data, err := os.ReadFile(sourcesPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("must be a mapping")
	}
	sources := value(root, "sources")
	if sources == nil {
		sources = &yaml.Node{Kind: yaml.SequenceNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "sources"}, sources)
	}
	if sources.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("sources: must be a plain sequence, not an alias")
	}
	for _, entry := range sources.Content {
		repo := value(entry, "repo")
		if repo == nil || repo.Value != locked.Repo {
			continue
		}
		ref, paths := value(entry, "ref"), value(entry, "paths")
		if ref == nil || ref.Value != locked.Ref {
			return nil, fmt.Errorf("source %s: declared at another ref than %s", locked.Repo, locked.Ref)
		}
		if paths == nil || paths.Kind != yaml.SequenceNode {
			return nil, fmt.Errorf("source %s: paths must be a plain sequence, not an alias, to be extended", locked.Repo)
		}
		var declared []string
		for _, p := range paths.Content {
			if path := value(p, "path"); path != nil {
				declared = append(declared, path.Value)
			}
		}
		for _, p := range locked.Paths {
			if slices.Contains(declared, p.Path) {
				continue
			}
			var node yaml.Node
			if err := node.Encode(pathEntry{Path: p.Path, As: p.As}); err != nil {
				return nil, err
			}
			paths.Content = append(paths.Content, &node)
		}
		return &doc, nil
	}
	entry := sourceEntry{Repo: locked.Repo, Ref: locked.Ref}
	for _, p := range locked.Paths {
		entry.Paths = append(entry.Paths, pathEntry{Path: p.Path, As: p.As})
	}
	var node yaml.Node
	if err := node.Encode(entry); err != nil {
		return nil, err
	}
	sources.Content = append(sources.Content, &node)
	return &doc, nil
}

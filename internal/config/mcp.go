package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"

	"go.yaml.in/yaml/v3"
)

// MCPType is how a runtime reaches an MCP server.
type MCPType string

const (
	// MCPHTTP is an MCP server reached over streamable HTTP.
	MCPHTTP MCPType = "http"
	// MCPStdio is an MCP server the runtime starts as a local process.
	MCPStdio MCPType = "stdio"
)

// MCPServer is one MCP server declared in catalog/mcp.yaml.
type MCPServer struct {
	Type MCPType `yaml:"type"`
	// URL is set for an http server.
	URL string `yaml:"url,omitempty"`
	// BearerTokenEnv optionally names the env var an http server's bearer
	// token is read from at launch. The token itself is never written.
	BearerTokenEnv string `yaml:"bearerTokenEnv,omitempty"`
	// Command, Args and Env are set for a stdio server.
	Command string                 `yaml:"command,omitempty"`
	Args    []string               `yaml:"args,omitempty"`
	Env     map[string]MCPEnvValue `yaml:"env,omitempty"`
}

// MCPEnvValue is a stdio server's env value: a literal, or {fromEnv: VAR},
// which each runtime passes on from its launch env by reference. Harnessy
// never reads VAR, and VAR must be the value's own key, since Codex can only
// pass a variable on under its own name.
type MCPEnvValue struct {
	Literal string
	// FromEnv names the launch env var, or is empty for a literal.
	FromEnv string
	// invalid marks a value that is neither, reported by checkMCPServer so
	// the error can name its server and key.
	invalid bool
}

func (v *MCPEnvValue) UnmarshalYAML(node *yaml.Node) error {
	switch {
	case node.Kind == yaml.ScalarNode && node.Tag == "!!str":
		v.Literal = node.Value
	case node.Kind == yaml.MappingNode && len(node.Content) == 2 && node.Content[0].Value == "fromEnv" && node.Content[1].Tag == "!!str" && len(node.Content[1].Value) > 0:
		v.FromEnv = node.Content[1].Value
	default:
		v.invalid = true
	}
	return nil
}

func (v MCPEnvValue) MarshalYAML() (any, error) {
	if len(v.FromEnv) > 0 {
		return map[string]string{"fromEnv": v.FromEnv}, nil
	}
	return v.Literal, nil
}

// envName is what each runtime's env reference syntax accepts as a name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func loadMCP(file string) (map[string]MCPServer, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]MCPServer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var servers map[string]MCPServer
	if err := decodeStrict(data, &servers); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if len(name) == 0 {
			return nil, fmt.Errorf("mcp server name: must not be empty")
		}
		if err := checkMCPServer(servers[name]); err != nil {
			return nil, fmt.Errorf("mcp server %q: %w", name, err)
		}
	}
	if servers == nil {
		servers = map[string]MCPServer{}
	}
	return servers, nil
}

func checkMCPServer(server MCPServer) error {
	switch server.Type {
	case MCPHTTP:
		if len(server.URL) == 0 {
			return fmt.Errorf("url: required for type http")
		}
		if len(server.BearerTokenEnv) > 0 && !envName.MatchString(server.BearerTokenEnv) {
			return fmt.Errorf("bearerTokenEnv: %q is not an env var name", server.BearerTokenEnv)
		}
		if len(server.Command) > 0 || len(server.Args) > 0 || len(server.Env) > 0 {
			return fmt.Errorf("command, args and env: only for type stdio")
		}
	case MCPStdio:
		if len(server.Command) == 0 {
			return fmt.Errorf("command: required for type stdio")
		}
		if len(server.URL) > 0 || len(server.BearerTokenEnv) > 0 {
			return fmt.Errorf("url and bearerTokenEnv: only for type http")
		}
		for _, key := range slices.Sorted(maps.Keys(server.Env)) {
			value := server.Env[key]
			if value.invalid {
				return fmt.Errorf("env %q: must be a string or {fromEnv: %s}; quote a number or bool to make it a string", key, key)
			}
			if len(value.FromEnv) > 0 && value.FromEnv != key {
				return fmt.Errorf("env %q: fromEnv %s must be %s, as a variable is passed on under its own name; set %s in the harness env instead", key, value.FromEnv, key, key)
			}
			if len(value.FromEnv) > 0 && !envName.MatchString(key) {
				return fmt.Errorf("env %q: fromEnv needs an env var name", key)
			}
		}
	case "":
		return fmt.Errorf("type: required")
	default:
		return fmt.Errorf("type: unsupported %q, want http or stdio", server.Type)
	}
	return nil
}

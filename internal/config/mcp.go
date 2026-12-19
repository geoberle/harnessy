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
	"strings"
	"unicode"
	"unicode/utf8"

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
	// BearerTokenFile is the absolute path of an http server's token file.
	BearerTokenFile string `yaml:"bearerTokenFile,omitempty"`
	// Command, Args and Env are set for a stdio server.
	Command string                 `yaml:"command,omitempty"`
	Args    []string               `yaml:"args,omitempty"`
	Env     map[string]MCPEnvValue `yaml:"env,omitempty"`
}

// MCPEnvValue is a stdio server's env value, either a literal or a file path.
type MCPEnvValue struct {
	Literal  string
	FromFile string
	// invalid marks a value that is neither, reported by checkMCPServer so
	// the error can name its server and key.
	invalid bool
}

func (v *MCPEnvValue) UnmarshalYAML(node *yaml.Node) error {
	switch {
	case node.Kind == yaml.ScalarNode && node.Tag == "!!str":
		v.Literal = node.Value
	case node.Kind == yaml.MappingNode && len(node.Content) == 2 && node.Content[0].Value == "fromFile" && node.Content[1].Tag == "!!str" && len(node.Content[1].Value) > 0:
		v.FromFile = node.Content[1].Value
	default:
		v.invalid = true
	}
	return nil
}

func (v MCPEnvValue) MarshalYAML() (any, error) {
	if len(v.FromFile) > 0 {
		return map[string]string{"fromFile": v.FromFile}, nil
	}
	return v.Literal, nil
}

// envName is a shell variable name safe to use in an assignment.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var runtimeReference = regexp.MustCompile(`(\$\{|\{env:|\{file:)[^}]*\}`)

// CheckMCPEnvLiteral rejects references that runtimes expand differently.
func CheckMCPEnvLiteral(key, value string) error {
	if runtimeReference.MatchString(value) {
		return fmt.Errorf("env %q: literal must not contain runtime references", key)
	}
	return nil
}

func loadMCP(file, home string) (map[string]MCPServer, error) {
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
		server := servers[name]
		if err := checkMCPServer(&server, home); err != nil {
			return nil, fmt.Errorf("mcp server %q: %w", name, err)
		}
		servers[name] = server
	}
	if servers == nil {
		servers = map[string]MCPServer{}
	}
	return servers, nil
}

func checkMCPServer(server *MCPServer, home string) error {
	switch server.Type {
	case MCPHTTP:
		if len(server.URL) == 0 {
			return fmt.Errorf("url: required for type http")
		}
		if len(server.BearerTokenFile) > 0 {
			path, err := mcpSecretFile(server.BearerTokenFile, home)
			if err != nil {
				return fmt.Errorf("bearerTokenFile: %w", err)
			}
			server.BearerTokenFile = path
		}
		if len(server.Command) > 0 || len(server.Args) > 0 || len(server.Env) > 0 {
			return fmt.Errorf("command, args and env: only for type stdio")
		}
	case MCPStdio:
		if len(server.Command) == 0 {
			return fmt.Errorf("command: required for type stdio")
		}
		if len(server.URL) > 0 || len(server.BearerTokenFile) > 0 {
			return fmt.Errorf("url and bearerTokenFile: only for type http")
		}
		for _, key := range slices.Sorted(maps.Keys(server.Env)) {
			value := server.Env[key]
			if value.invalid {
				return fmt.Errorf("env %q: must be a string or {fromFile: path}; quote a number or bool to make it a string", key)
			}
			if len(value.FromFile) == 0 {
				if err := CheckMCPEnvLiteral(key, value.Literal); err != nil {
					return err
				}
				continue
			}
			if !envName.MatchString(key) {
				return fmt.Errorf("env %q: fromFile needs an env var name", key)
			}
			path, err := mcpSecretFile(value.FromFile, home)
			if err != nil {
				return fmt.Errorf("env %q: fromFile: %w", key, err)
			}
			server.Env[key] = MCPEnvValue{FromFile: path}
		}
	case "":
		return fmt.Errorf("type: required")
	default:
		return fmt.Errorf("type: unsupported %q, want http or stdio", server.Type)
	}
	return nil
}

// mcpSecretFile returns only the path. The header helper inserts the
// file's single line directly into a JSON string.
func mcpSecretFile(file, home string) (string, error) {
	path, err := expandDir(file, home)
	if err != nil {
		return "", err
	}
	if err := checkPrivateFile(path); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSuffix(string(data), "\n")
	if len(value) == 0 || !utf8.ValidString(value) || strings.ContainsAny(value, `"\`) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%s must hold one non-empty UTF-8 line without control characters, double quotes or backslashes", path)
	}
	return path, nil
}

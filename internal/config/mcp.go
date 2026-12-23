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
	"time"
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
	// Headers are set for an http server, keyed by header name.
	Headers map[string]MCPValue `yaml:"headers,omitempty"`
	// Command, Args, Cwd and Env are set for a stdio server. Cwd is absolute.
	Command string              `yaml:"command,omitempty"`
	Args    []string            `yaml:"args,omitempty"`
	Cwd     string              `yaml:"cwd,omitempty"`
	Env     map[string]MCPValue `yaml:"env,omitempty"`
	// StartupTimeout and ToolTimeout are nil unless declared.
	StartupTimeout *time.Duration `yaml:"startupTimeout,omitempty"`
	ToolTimeout    *time.Duration `yaml:"toolTimeout,omitempty"`
}

// MCPValue is a stdio server's env value or an http server's header value,
// either a literal or a file path.
type MCPValue struct {
	Literal  string
	FromFile string
	// invalid marks a value that is neither, reported by CheckMCPServer so
	// the error can name its server and key.
	invalid bool
}

func (v *MCPValue) UnmarshalYAML(node *yaml.Node) error {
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

func (v MCPValue) MarshalYAML() (any, error) {
	if len(v.FromFile) > 0 {
		return map[string]string{"fromFile": v.FromFile}, nil
	}
	return v.Literal, nil
}

// envName is a shell variable name safe to use in an assignment.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// headerName is an HTTP field name: a token of RFC 9110.
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// headerLiteral is an HTTP field value of visible ASCII, spaces and tabs,
// which every runtime's HTTP client accepts.
var headerLiteral = regexp.MustCompile(`^[\x20-\x7e\t]*$`)

var runtimeReference = regexp.MustCompile(`(\$\{|\{env:|\{file:)[^}]*\}`)

// CheckMCPEnvLiteral rejects references that runtimes expand differently.
func CheckMCPEnvLiteral(key, value string) error {
	return checkMCPLiteral(fmt.Sprintf("env %q", key), value)
}

func checkMCPLiteral(label, value string) error {
	if runtimeReference.MatchString(value) {
		return fmt.Errorf("%s: literal must not contain runtime references", label)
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
		if err := CheckMCPServer(&server, home); err != nil {
			return nil, fmt.Errorf("mcp server %q: %w", name, err)
		}
		servers[name] = server
	}
	if servers == nil {
		servers = map[string]MCPServer{}
	}
	return servers, nil
}

// CheckMCPServer checks a server as catalog/mcp.yaml declares it, and
// replaces each of its paths with its absolute form.
func CheckMCPServer(server *MCPServer, home string) error {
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
		if len(server.Command) > 0 || len(server.Args) > 0 || len(server.Cwd) > 0 || len(server.Env) > 0 {
			return fmt.Errorf("command, args, cwd and env: only for type stdio")
		}
		if err := checkMCPHeaders(server, home); err != nil {
			return err
		}
	case MCPStdio:
		if len(server.Command) == 0 {
			return fmt.Errorf("command: required for type stdio")
		}
		if len(server.URL) > 0 || len(server.BearerTokenFile) > 0 || len(server.Headers) > 0 {
			return fmt.Errorf("url, bearerTokenFile and headers: only for type http")
		}
		if len(server.Cwd) > 0 {
			cwd, err := expandDir(server.Cwd, home)
			if err != nil {
				return fmt.Errorf("cwd: %w", err)
			}
			server.Cwd = cwd
		}
		for _, key := range slices.Sorted(maps.Keys(server.Env)) {
			value := server.Env[key]
			if len(value.FromFile) > 0 && !envName.MatchString(key) {
				return fmt.Errorf("env %q: fromFile needs an env var name", key)
			}
			value, err := checkMCPValue(fmt.Sprintf("env %q", key), value, home)
			if err != nil {
				return err
			}
			server.Env[key] = value
		}
	case "":
		return fmt.Errorf("type: required")
	default:
		return fmt.Errorf("type: unsupported %q, want http or stdio", server.Type)
	}
	// Claude and OpenCode take timeouts in whole ms.
	if server.StartupTimeout != nil && (*server.StartupTimeout < time.Millisecond || *server.StartupTimeout%time.Millisecond != 0) {
		return fmt.Errorf("startupTimeout: must be whole milliseconds, at least 1ms")
	}
	// Claude's per-server timeout is at least 1000 ms.
	if server.ToolTimeout != nil && (*server.ToolTimeout < time.Second || *server.ToolTimeout%time.Millisecond != 0) {
		return fmt.Errorf("toolTimeout: must be whole milliseconds, at least 1s")
	}
	return nil
}

// checkMCPHeaders checks an http server's headers and replaces each file
// path with its absolute form.
func checkMCPHeaders(server *MCPServer, home string) error {
	seen := map[string]string{}
	if len(server.BearerTokenFile) > 0 {
		seen["authorization"] = "bearerTokenFile"
	}
	for _, name := range slices.Sorted(maps.Keys(server.Headers)) {
		value := server.Headers[name]
		if !headerName.MatchString(name) {
			return fmt.Errorf("header %q: not a valid header name", name)
		}
		if other, ok := seen[strings.ToLower(name)]; ok {
			return fmt.Errorf("header %q: already set by %s", name, other)
		}
		seen[strings.ToLower(name)] = fmt.Sprintf("header %q", name)
		if !headerLiteral.MatchString(value.Literal) {
			return fmt.Errorf("header %q: literal must hold only visible ASCII, spaces and tabs", name)
		}
		value, err := checkMCPValue(fmt.Sprintf("header %q", name), value, home)
		if err != nil {
			return err
		}
		server.Headers[name] = value
	}
	return nil
}

// checkMCPValue checks an env or header value, labelled for errors, and
// returns it with a file path in its absolute form.
func checkMCPValue(label string, value MCPValue, home string) (MCPValue, error) {
	if value.invalid {
		return MCPValue{}, fmt.Errorf("%s: must be a string or {fromFile: path}; quote a number or bool to make it a string", label)
	}
	if len(value.FromFile) == 0 {
		return value, checkMCPLiteral(label, value.Literal)
	}
	path, err := mcpSecretFile(value.FromFile, home)
	if err != nil {
		return MCPValue{}, fmt.Errorf("%s: fromFile: %w", label, err)
	}
	return MCPValue{FromFile: path}, nil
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

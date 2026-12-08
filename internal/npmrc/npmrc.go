// Package npmrc loads npm-compatible .npmrc configuration: registries, auth
// tokens, engine-strict, and release-age policy keys.
package npmrc

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultRegistry is the public npm registry.
const DefaultRegistry = "https://registry.npmjs.org/"

// Item is one configuration value and the file it came from.
type Item struct {
	Value  string
	Source string
}

// Config is the merged project and user configuration.
type Config struct {
	values map[string]Item
	lists  map[string][]Item
	auth   []authEntry
}

type authEntry struct {
	prefix string
	header string
}

// Load reads the user .npmrc and then the project .npmrc. Missing files are
// ignored.
func Load(projectDir string) Config {
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".npmrc"))
	}
	paths = append(paths, filepath.Join(projectDir, ".npmrc"))
	return LoadFiles(paths...)
}

// LoadFiles reads the given files in order; later files override earlier ones.
func LoadFiles(paths ...string) Config {
	config := Config{values: map[string]Item{}, lists: map[string][]Item{}}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		config.merge(parse(string(data), path))
	}
	config.buildAuth()
	return config
}

func (c *Config) merge(other Config) {
	for key, item := range other.values {
		c.values[key] = item
	}
	for key, items := range other.lists {
		c.lists[key] = items
	}
}

func parse(data, source string) Config {
	config := Config{values: map[string]Item{}, lists: map[string][]Item{}}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, raw, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value := "true"
		if found {
			value = parseValue(raw)
		}
		item := Item{Value: value, Source: source}
		if base, ok := strings.CutSuffix(key, "[]"); ok {
			config.lists[base] = append(config.lists[base], item)
			continue
		}
		config.values[key] = item
	}
	return config
}

func parseValue(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') {
		quote := value[0]
		if end := strings.LastIndexByte(value, quote); end > 0 {
			return value[1:end]
		}
	}
	if i := strings.IndexAny(value, "#;"); i >= 0 {
		if i == 0 || value[i-1] == ' ' || value[i-1] == '\t' {
			value = strings.TrimSpace(value[:i])
		}
	}
	return value
}

// Get returns a scalar value and its source path.
func (c Config) Get(key string) (string, string, bool) {
	if item, ok := c.values[key]; ok {
		return item.Value, item.Source, true
	}
	lower := strings.ToLower(key)
	for candidate, item := range c.values {
		if strings.ToLower(candidate) == lower {
			return item.Value, item.Source, true
		}
	}
	return "", "", false
}

// Bool reports whether a boolean configuration key is enabled.
func (c Config) Bool(key string) bool {
	value, _, ok := c.Get(key)
	if !ok {
		return false
	}
	switch strings.ToLower(value) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// List returns list values for key, including repeated key[] entries and
// scalar values split on commas or whitespace.
func (c Config) List(key string) []string {
	seen := map[string]struct{}{}
	var values []string
	add := func(value string) {
		for _, field := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\n'
		}) {
			if field == "" {
				continue
			}
			if _, ok := seen[field]; ok {
				continue
			}
			seen[field] = struct{}{}
			values = append(values, field)
		}
	}
	for _, item := range c.lists[key] {
		add(item.Value)
	}
	if value, _, ok := c.Get(key); ok {
		add(value)
	}
	return values
}

// ListSource returns the source of a list or scalar configuration value.
func (c Config) ListSource(key string) string {
	if items, ok := c.lists[key]; ok && len(items) > 0 {
		return items[0].Source
	}
	_, source, _ := c.Get(key)
	return source
}

// RegistryURL returns the registry base URL for a package.
func (c Config) RegistryURL(pkg string) string {
	if scope, ok := scopeOf(pkg); ok {
		if value, _, found := c.Get(scope + ":registry"); found && value != "" {
			return value
		}
	}
	if value, _, found := c.Get("registry"); found && value != "" {
		return value
	}
	return DefaultRegistry
}

func scopeOf(pkg string) (string, bool) {
	if !strings.HasPrefix(pkg, "@") {
		return "", false
	}
	scope, _, ok := strings.Cut(pkg, "/")
	return scope, ok
}

// PackumentURL joins a registry base URL and a package name. Scoped names use
// npm's %2F encoding.
func PackumentURL(base, pkg string) string {
	encoded := strings.ReplaceAll(pkg, "/", "%2F")
	return strings.TrimSuffix(base, "/") + "/" + encoded
}

// AuthHeader returns the Authorization header for rawURL, or "".
func (c Config) AuthHeader(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	target := "//" + u.Host + u.Path
	for _, entry := range c.auth {
		if strings.HasPrefix(target, entry.prefix) {
			return entry.header
		}
	}
	return ""
}

func (c *Config) buildAuth() {
	prefixes := map[string]map[string]Item{}
	for key, item := range c.values {
		if !strings.HasPrefix(key, "//") {
			continue
		}
		i := strings.LastIndex(key, ":")
		if i < 0 {
			continue
		}
		prefix := key[:i]
		field := key[i+1:]
		switch field {
		case "_authToken", "_auth", "username", "_password":
		default:
			continue
		}
		if prefixes[prefix] == nil {
			prefixes[prefix] = map[string]Item{}
		}
		prefixes[prefix][field] = item
	}
	for prefix, fields := range prefixes {
		header := authFrom(prefix, fields)
		if header == "" {
			continue
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		c.auth = append(c.auth, authEntry{prefix: prefix, header: header})
	}
	sort.SliceStable(c.auth, func(i, j int) bool {
		return len(c.auth[i].prefix) > len(c.auth[j].prefix)
	})
}

func authFrom(prefix string, fields map[string]Item) string {
	if item, ok := fields["_authToken"]; ok && item.Value != "" {
		return "Bearer " + item.Value
	}
	if item, ok := fields["_auth"]; ok && item.Value != "" {
		return "Basic " + item.Value
	}
	username, hasUser := fields["username"]
	password, hasPass := fields["_password"]
	if hasUser && hasPass {
		decoded, err := base64.StdEncoding.DecodeString(password.Value)
		if err != nil {
			return ""
		}
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(username.Value+":"+string(decoded)))
	}
	if prefix == "" {
		return ""
	}
	return ""
}

// Errorf formats an npmrc-related error with the source path.
func Errorf(source, format string, args ...any) error {
	return fmt.Errorf("%s: %s", source, fmt.Sprintf(format, args...))
}

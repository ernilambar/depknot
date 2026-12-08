package gomod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/mod/module"
)

// defaultProxy is the Go toolchain's built-in GOPROXY.
const defaultProxy = "https://proxy.golang.org"

// settings is the resolved Go networking configuration.
type settings struct {
	proxy        string
	proxyProblem string
	noProxy      []string
	toolchain    string
}

// private reports whether pkg must bypass the proxy. GONOPROXY falls back to
// GOPRIVATE, matching the toolchain.
func (s settings) private(pkg string) bool {
	return len(s.noProxy) > 0 && module.MatchPrefixPatterns(strings.Join(s.noProxy, ","), pkg)
}

// loadSettings reads Go configuration from the environment, falling back to
// `go env -json` so `go env -w` settings are honored.
func loadSettings() settings {
	values := goEnvValues("GOPROXY", "GOPRIVATE", "GONOPROXY", "GOTOOLCHAIN")
	proxy, problem := parseProxy(values["GOPROXY"])
	toolchain := values["GOTOOLCHAIN"]
	if toolchain == "" {
		toolchain = "auto"
	}
	return settings{
		proxy:        proxy,
		proxyProblem: problem,
		noProxy:      privatePatterns(values["GONOPROXY"], values["GOPRIVATE"]),
		toolchain:    toolchain,
	}
}

func goEnvValues(keys ...string) map[string]string {
	values := make(map[string]string, len(keys))
	missing := make([]string, 0, len(keys))
	for _, key := range keys {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			missing = append(missing, key)
			continue
		}
		values[key] = value
	}
	if len(missing) == 0 {
		return values
	}
	for key, value := range queryGoEnv(missing) {
		if values[key] == "" {
			values[key] = strings.TrimSpace(value)
		}
	}
	return values
}

func queryGoEnv(keys []string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := append([]string{"env", "-json"}, keys...)
	out, err := exec.CommandContext(ctx, "go", args...).Output()
	if err != nil {
		return nil
	}
	values := map[string]string{}
	if err := json.Unmarshal(out, &values); err != nil {
		return nil
	}
	return values
}

// parseProxy returns the first usable proxy URL. The proxy protocol is the
// only registry lookup the tool performs; direct and file:// modes are not
// queried.
func parseProxy(raw string) (string, string) {
	entries := splitList(raw)
	if len(entries) == 0 {
		entries = []string{defaultProxy, "direct"}
	}
	first := entries[0]
	switch first {
	case "off":
		return "", "GOPROXY=off; module downloads are disabled."
	case "direct":
		return "", "GOPROXY=direct; VCS lookups are not performed."
	}
	if !strings.HasPrefix(first, "https://") && !strings.HasPrefix(first, "http://") {
		return "", fmt.Sprintf("GOPROXY=%s is not an HTTP proxy; module lookups are not performed.", first)
	}
	return strings.TrimRight(first, "/"), ""
}

// splitList splits a comma- or pipe-separated Go environment list.
func splitList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '|' })
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}

func privatePatterns(noProxy, private string) []string {
	patterns := splitList(noProxy)
	if len(patterns) == 0 {
		patterns = splitList(private)
	}
	return patterns
}

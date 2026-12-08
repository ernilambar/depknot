package bun

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type bunfigSettings struct {
	MinimumReleaseAge       string
	MinimumReleaseAgeSet    bool
	MinimumReleaseAgeSource string
	Excludes                []string
	ExcludesSet             bool
	ExcludesSource          string
	Err                     string
}

type bunfigValue struct {
	scalar string
	list   []string
	isList bool
}

func loadBunfig(projectDir string) bunfigSettings {
	var settings bunfigSettings
	for _, file := range bunfigFiles(projectDir) {
		data, err := os.ReadFile(file)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			settings.Err = fmt.Sprintf("read %s: %v", file, err)
			return settings
		}
		values, err := parseBunfig(data)
		if err != nil {
			settings.Err = fmt.Sprintf("parse %s: %v", file, err)
			return settings
		}
		if value, ok := values["install.minimumReleaseAge"]; ok {
			if value.isList {
				settings.Err = fmt.Sprintf("%s: minimumReleaseAge must be a number or string", file)
				return settings
			}
			settings.MinimumReleaseAge = value.scalar
			settings.MinimumReleaseAgeSet = true
			settings.MinimumReleaseAgeSource = file
		}
		if value, ok := values["install.minimumReleaseAgeExcludes"]; ok {
			if !value.isList {
				settings.Err = fmt.Sprintf("%s: minimumReleaseAgeExcludes must be an array", file)
				return settings
			}
			settings.Excludes = value.list
			settings.ExcludesSet = true
			settings.ExcludesSource = file
		}
	}
	return settings
}

func bunfigFiles(projectDir string) []string {
	var files []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		files = append(files, filepath.Join(xdg, ".bunfig.toml"))
	} else if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, ".bunfig.toml"))
	}
	return append(files, filepath.Join(projectDir, "bunfig.toml"))
}

// parseBunfig extracts only the release-age keys from Bun's TOML config. It is
// deliberately narrow: unrelated settings are skipped rather than validated.
func parseBunfig(data []byte) (map[string]bunfigValue, error) {
	values := map[string]bunfigValue{}
	lines := strings.Split(string(data), "\n")
	section := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(stripTOMLComment(lines[i]))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		equals := indexOutsideString(line, '=')
		if equals < 0 {
			continue
		}
		key := strings.TrimSpace(line[:equals])
		raw := strings.TrimSpace(line[equals+1:])
		for bracketDepth(raw) > 0 && i+1 < len(lines) {
			i++
			raw += "\n" + stripTOMLComment(lines[i])
		}
		fullKey := key
		if section != "" {
			fullKey = section + "." + key
		}
		fullKey = strings.Trim(fullKey, `"'`)
		switch fullKey {
		case "install.minimumReleaseAge", "install.minimumReleaseAgeExcludes":
			value, err := parseBunfigValue(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", fullKey, err)
			}
			values[fullKey] = value
		}
	}
	return values, nil
}

func parseBunfigValue(raw string) (bunfigValue, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		if !strings.HasSuffix(trimmed, "]") {
			return bunfigValue{}, fmt.Errorf("unterminated array")
		}
		body := trimmed[1 : len(trimmed)-1]
		parts := splitTOMLList(body)
		list := make([]string, 0, len(parts))
		for _, part := range parts {
			if strings.TrimSpace(part) == "" {
				continue
			}
			value, err := tomlString(part)
			if err != nil {
				return bunfigValue{}, err
			}
			list = append(list, value)
		}
		return bunfigValue{list: list, isList: true}, nil
	}
	value, err := tomlString(trimmed)
	if err != nil {
		return bunfigValue{}, err
	}
	return bunfigValue{scalar: value}, nil
}

func tomlString(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("empty value")
	}
	if value[0] != '"' && value[0] != '\'' {
		return value, nil
	}
	if len(value) < 2 || value[len(value)-1] != value[0] {
		return "", fmt.Errorf("unterminated string")
	}
	if value[0] == '\'' {
		return value[1 : len(value)-1], nil
	}
	var b strings.Builder
	for i := 1; i < len(value)-1; i++ {
		if value[i] != '\\' || i+1 >= len(value)-1 {
			b.WriteByte(value[i])
			continue
		}
		i++
		switch value[i] {
		case '"', '\\':
			b.WriteByte(value[i])
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		default:
			b.WriteByte('\\')
			b.WriteByte(value[i])
		}
	}
	return b.String(), nil
}

// tomlScanner tracks quoted strings while scanning a single TOML line or
// value. It is intentionally small: bunfig values here are scalars and flat
// string arrays.
type tomlScanner struct {
	quote   byte
	escaped bool
}

// inString consumes c when the scanner is inside a string and reports whether
// it did.
func (s *tomlScanner) inString(c byte) bool {
	if s.quote == 0 {
		return false
	}
	if s.quote == '\'' {
		if c == '\'' {
			s.quote = 0
		}
		return true
	}
	switch {
	case s.escaped:
		s.escaped = false
	case c == '\\':
		s.escaped = true
	case c == '"':
		s.quote = 0
	}
	return true
}

func splitTOMLList(raw string) []string {
	var parts []string
	start := 0
	var scanner tomlScanner
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if scanner.inString(c) {
			continue
		}
		switch c {
		case '"', '\'':
			scanner.quote = c
		case ',':
			parts = append(parts, raw[start:i])
			start = i + 1
		}
	}
	parts = append(parts, raw[start:])
	return parts
}

func stripTOMLComment(line string) string {
	var scanner tomlScanner
	for i := 0; i < len(line); i++ {
		c := line[i]
		if scanner.inString(c) {
			continue
		}
		switch c {
		case '"', '\'':
			scanner.quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

func indexOutsideString(raw string, target byte) int {
	var scanner tomlScanner
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if scanner.inString(c) {
			continue
		}
		switch c {
		case '"', '\'':
			scanner.quote = c
		default:
			if c == target {
				return i
			}
		}
	}
	return -1
}

func bracketDepth(raw string) int {
	depth := 0
	var scanner tomlScanner
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if scanner.inString(c) {
			continue
		}
		switch c {
		case '"', '\'':
			scanner.quote = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		}
	}
	return depth
}

package npm

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Manifest is the subset of package.json this tool reads.
type Manifest struct {
	Name                 string            `json:"name"`
	PackageManager       string            `json:"packageManager"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	Workspaces           json.RawMessage   `json:"workspaces"`
	Engines              map[string]string `json:"engines"`
}

// ReadManifest reads a package.json manifest.
func ReadManifest(file string) (Manifest, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Manifest{}, fmt.Errorf("read %s: %w", file, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse %s: %w", file, err)
	}
	return manifest, nil
}

// workspacePatterns reads npm's workspaces field, which may be an array or an
// object with a packages array.
func workspacePatterns(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return list
	}
	var object struct {
		Packages []string `json:"packages"`
	}
	if err := json.Unmarshal(raw, &object); err == nil {
		return object.Packages
	}
	return nil
}

// workspaceDirs expands workspace patterns to directories containing a
// package.json, relative to root.
func workspaceDirs(root string, patterns []string) []string {
	seen := map[string]struct{}{}
	var dirs []string
	add := func(dir string) {
		info, err := os.Stat(filepath.Join(root, dir, "package.json"))
		if err != nil || info.IsDir() {
			return
		}
		if _, ok := seen[dir]; ok {
			return
		}
		seen[dir] = struct{}{}
		dirs = append(dirs, dir)
	}
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" || strings.HasPrefix(pattern, "!") {
			continue
		}
		if !strings.Contains(pattern, "**") {
			matches, err := filepath.Glob(filepath.Join(root, pattern))
			if err != nil {
				continue
			}
			for _, match := range matches {
				rel, err := filepath.Rel(root, match)
				if err == nil {
					add(rel)
				}
			}
			continue
		}
		re := globToRegexp(pattern)
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				return nil
			}
			switch entry.Name() {
			case "node_modules", ".git":
				return filepath.SkipDir
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			if rel == "." {
				return nil
			}
			if re.MatchString(filepath.ToSlash(rel)) {
				add(rel)
			}
			return nil
		})
	}
	sort.Strings(dirs)
	return dirs
}

func globToRegexp(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				b.WriteString(".*")
				i++
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// DirectConstraint returns the effective registry name and range for a
// manifest dependency. Local, git, and catalog protocols report false.
func DirectConstraint(name, raw string) (registryName, effective string, ok bool) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "workspace:") || strings.HasPrefix(lower, "link:") ||
		strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "portal:") ||
		strings.HasPrefix(lower, "catalog:") || strings.HasPrefix(lower, "git+") ||
		strings.HasPrefix(lower, "git:") || strings.HasPrefix(lower, "github:") ||
		strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return "", "", false
	}
	if rest, found := strings.CutPrefix(raw, "npm:"); found {
		target := rest
		version := "*"
		if i := strings.LastIndex(rest, "@"); i > 0 {
			target = rest[:i]
			version = rest[i+1:]
		}
		if target == "" {
			return "", "", false
		}
		return target, version, true
	}
	return name, raw, true
}

// manifestDisplay converts a workspace directory to the manifest path shown in
// reports. The root manifest is empty, meaning the project manifest.
func manifestDisplay(workspaceDir string) string {
	if workspaceDir == "" {
		return ""
	}
	return path.Join(filepath.ToSlash(workspaceDir), "package.json")
}

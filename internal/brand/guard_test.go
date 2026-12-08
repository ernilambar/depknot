package brand

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestNameStaysInBrandPackage fails when the tool's name appears in Go source
// outside this package, except as part of the module path in an import.
func TestNameStaysInBrandPackage(t *testing.T) {
	root := moduleRoot(t)
	module := modulePath(t, root)
	needle := strings.ToLower(Name)
	importLine := importLinePattern(module)
	scanned := 0

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if strings.HasPrefix(filepath.ToSlash(rel), "internal/brand/") {
			return nil
		}
		src, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		scanned++
		for i, line := range strings.Split(string(src), "\n") {
			if lineNamesTool(line, importLine, needle) {
				t.Errorf("%s:%d contains the tool name; use brand.Name, brand.EnvPrefix, or brand.RepoURL instead", rel, i+1)
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if scanned == 0 {
		t.Fatalf("guard scanned no Go files under %s", root)
	}
}

func importLinePattern(module string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*(?:import\s+)?(?:[A-Za-z_][A-Za-z0-9_]*\s+|\.\s+|_\s+)?"[^"]*` +
		regexp.QuoteMeta(module) + `[^"]*"\s*(?://.*)?$`)
}

func lineNamesTool(line string, importLine *regexp.Regexp, needle string) bool {
	if importLine.MatchString(line) {
		return false
	}
	return strings.Contains(strings.ToLower(line), needle)
}

func TestGuardOnlyExemptsImportPaths(t *testing.T) {
	module := "example.com/sampletool"
	importLine := importLinePattern(module)
	needle := "sampletool"

	exempt := []string{
		`import "example.com/sampletool/x"`,
		"\tsample \"example.com/sampletool/x\"",
		"\t_ \"example.com/sampletool/x\" // register",
	}
	for _, line := range exempt {
		if lineNamesTool(line, importLine, needle) {
			t.Errorf("line %q should be exempt as an import", line)
		}
	}

	violations := []string{
		`var url = "example.com/sampletool/x"`,
		`const msg = "sampletool is running"`,
	}
	for _, line := range violations {
		if !lineNamesTool(line, importLine, needle) {
			t.Errorf("line %q should be flagged", line)
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found in any parent directory")
		}
		dir = parent
	}
}

func modulePath(t *testing.T, root string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	t.Fatal("go.mod has no module directive")
	return ""
}

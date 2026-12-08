package bun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseBunfigReleaseAgeKeys(t *testing.T) {
	data := `# global settings
[install]
minimumReleaseAge = 259200 # three days
minimumReleaseAgeExcludes = [
  "left-pad",   # trusted
  'typescript@5.4.5',
]
`
	values, err := parseBunfig([]byte(data))
	if err != nil {
		t.Fatalf("parseBunfig: %v", err)
	}
	age, ok := values["install.minimumReleaseAge"]
	if !ok || age.isList || age.scalar != "259200" {
		t.Errorf("minimumReleaseAge = %+v", age)
	}
	excludes := values["install.minimumReleaseAgeExcludes"]
	if !excludes.isList || len(excludes.list) != 2 {
		t.Fatalf("minimumReleaseAgeExcludes = %+v", excludes)
	}
	if excludes.list[0] != "left-pad" || excludes.list[1] != "typescript@5.4.5" {
		t.Errorf("excludes = %+v", excludes.list)
	}
}

func TestParseBunfigDottedKey(t *testing.T) {
	values, err := parseBunfig([]byte("install.minimumReleaseAge = \"3d\"\n"))
	if err != nil {
		t.Fatalf("parseBunfig: %v", err)
	}
	age := values["install.minimumReleaseAge"]
	if age.scalar != "3d" {
		t.Errorf("minimumReleaseAge = %+v", age)
	}
}

func TestParseBunfigMalformedTargetValue(t *testing.T) {
	_, err := parseBunfig([]byte("[install]\nminimumReleaseAgeExcludes = [\"left-pad\"\n"))
	if err == nil || !strings.Contains(err.Error(), "unterminated array") {
		t.Fatalf("parseBunfig error = %v", err)
	}
}

func TestLoadBunfigValidatesValueTypes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bunfig.toml"), []byte("[install]\nminimumReleaseAge = [\"3d\"]\n"), 0o600); err != nil {
		t.Fatalf("write bunfig.toml: %v", err)
	}
	settings := loadBunfig(dir)
	if settings.Err == "" || !strings.Contains(settings.Err, "minimumReleaseAge must be a number or string") {
		t.Fatalf("settings = %+v", settings)
	}
}

package policy

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/npmrc"
)

func npmConfig(t *testing.T, content string) npmrc.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".npmrc")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write .npmrc: %v", err)
	}
	return npmrc.LoadFiles(path)
}

func TestParseNpmMinReleaseAge(t *testing.T) {
	got := ParseNpm(npmConfig(t, "min-release-age=3\nmin-release-age-exclude=vendor/*,other/pkg\n"))
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if got.Duration != 72*time.Hour {
		t.Errorf("duration = %s", got.Duration)
	}
	if got.Source != ".npmrc: min-release-age 3" {
		t.Errorf("source = %q", got.Source)
	}
	if len(got.Ignore) != 2 || got.Ignore[0].Pattern != "vendor/*" || got.Ignore[1].Pattern != "other/pkg" {
		t.Errorf("ignore = %+v", got.Ignore)
	}
}

func TestParseNpmBefore(t *testing.T) {
	got := ParseNpm(npmConfig(t, "before=2026-01-02\n"))
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if !got.Cutoff.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("cutoff = %s", got.Cutoff)
	}
	if got.Duration != 0 {
		t.Errorf("duration = %s", got.Duration)
	}
}

func TestParseNpmRejectsConflictingSettings(t *testing.T) {
	got := ParseNpm(npmConfig(t, "min-release-age=3\nbefore=2026-01-02\n"))
	if got.Err == "" {
		t.Fatal("Err = empty, want mutual exclusion error")
	}
}

func TestParseNpmRejectsInvalidAge(t *testing.T) {
	for _, value := range []string{"soon", "-1", "1.5"} {
		got := ParseNpm(npmConfig(t, "min-release-age="+value+"\n"))
		if got.Err == "" {
			t.Errorf("min-release-age=%s: Err = empty", value)
		}
	}
}

func TestParsePnpmWorkspace(t *testing.T) {
	minutes := int64(10080)
	got := ParsePnpm(PnpmSettings{
		MinimumReleaseAge: &minutes,
		Excludes:          []string{"@wordpress/prettier-config", "wp-prettier", "exact@1.2.3"},
	}, npmConfig(t, ""), "12.4.1")
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if got.Duration != 7*24*time.Hour {
		t.Errorf("duration = %s", got.Duration)
	}
	if got.Source != "pnpm-workspace.yaml: minimumReleaseAge 10080" {
		t.Errorf("source = %q", got.Source)
	}
	if len(got.Ignore) != 3 {
		t.Fatalf("ignore = %+v", got.Ignore)
	}
	if got.Ignore[2].Pattern != "exact" || got.Ignore[2].Constraint != "1.2.3" {
		t.Errorf("exact version rule = %+v", got.Ignore[2])
	}
}

func TestParsePnpmDefaultGate(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    time.Duration
		notes   string
	}{
		{"11.0.0", 24 * time.Hour, ""},
		{"12.4.1", 24 * time.Hour, ""},
		{"10.16.0", 0, ""},
		{"", 0, "pnpm_version_unknown"},
	} {
		got := ParsePnpm(PnpmSettings{}, npmConfig(t, ""), tc.version)
		if got.Duration != tc.want {
			t.Errorf("version %q: duration = %s, want %s", tc.version, got.Duration, tc.want)
		}
		if tc.notes != "" {
			found := false
			for _, note := range got.Notes {
				if note.Code == tc.notes {
					found = true
				}
			}
			if !found {
				t.Errorf("version %q: notes = %+v, want %s", tc.version, got.Notes, tc.notes)
			}
		}
	}
}

func TestParsePnpmExplicitZeroDisablesDefault(t *testing.T) {
	zero := int64(0)
	got := ParsePnpm(PnpmSettings{MinimumReleaseAge: &zero}, npmConfig(t, ""), "12.0.0")
	if got.Duration != 0 {
		t.Errorf("duration = %s, want disabled", got.Duration)
	}
	if got.Source != "pnpm-workspace.yaml: minimumReleaseAge 0" {
		t.Errorf("source = %q", got.Source)
	}
}

func TestParsePnpmNpmrcMinutes(t *testing.T) {
	got := ParsePnpm(PnpmSettings{}, npmConfig(t, "minimumReleaseAge=4320\n"), "10.16.0")
	if got.Duration != 72*time.Hour {
		t.Errorf("duration = %s", got.Duration)
	}
	if got.Source != ".npmrc: minimumReleaseAge 4320" {
		t.Errorf("source = %q", got.Source)
	}
}

func TestParseBunMinimumReleaseAge(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{"259200", 72 * time.Hour},
		{"90m", 90 * time.Minute},
		{"12 hours", 12 * time.Hour},
		{"3d", 72 * time.Hour},
		{"2 weeks", 14 * 24 * time.Hour},
	} {
		got := ParseBun(BunSettings{
			MinimumReleaseAge:       tc.value,
			MinimumReleaseAgeSet:    true,
			MinimumReleaseAgeSource: "bunfig.toml",
		})
		if got.Err != "" {
			t.Errorf("%q: Err = %q", tc.value, got.Err)
			continue
		}
		if got.Duration != tc.want {
			t.Errorf("%q: duration = %s, want %s", tc.value, got.Duration, tc.want)
		}
		if got.Source != "bunfig.toml: minimumReleaseAge "+tc.value {
			t.Errorf("%q: source = %q", tc.value, got.Source)
		}
	}
}

func TestParseBunRejectsInvalidAge(t *testing.T) {
	for _, value := range []string{"soon", "-1", "3 fortnights", "1e3"} {
		got := ParseBun(BunSettings{MinimumReleaseAge: value, MinimumReleaseAgeSet: true})
		if got.Err == "" {
			t.Errorf("%q: Err = empty", value)
		}
	}
}

func TestParseBunExcludes(t *testing.T) {
	got := ParseBun(BunSettings{
		Excludes:       []string{"left-pad", "typescript@5.4.5", "esbuild@0.21.4 || 0.21.5", "vite@^5", "broken@"},
		ExcludesSet:    true,
		ExcludesSource: "bunfig.toml",
	})
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if len(got.Ignore) != 3 {
		t.Fatalf("ignore = %+v", got.Ignore)
	}
	if got.Ignore[1].Pattern != "typescript" || got.Ignore[1].Constraint != "5.4.5" {
		t.Errorf("exact rule = %+v", got.Ignore[1])
	}
	if got.Ignore[2].Pattern != "esbuild" || got.Ignore[2].Constraint != "0.21.4 || 0.21.5" {
		t.Errorf("alternative rule = %+v", got.Ignore[2])
	}
	if len(got.Notes) != 2 {
		t.Fatalf("notes = %+v", got.Notes)
	}
	for _, note := range got.Notes {
		if note.Code != "invalid_release_age_exclude" {
			t.Errorf("note = %+v", note)
		}
	}
}

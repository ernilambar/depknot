package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/npmrc"
)

// NodeReleaseAge is a normalized npm-family release-age policy.
type NodeReleaseAge struct {
	Duration time.Duration
	Cutoff   time.Time
	Source   string
	Ignore   []IgnoreRule
	Notes    []Note
	Err      string
}

// PnpmSettings is the pnpm-specific configuration read from
// pnpm-workspace.yaml.
type PnpmSettings struct {
	MinimumReleaseAge *int64
	Excludes          []string
	StrictPeers       bool
	EngineStrict      bool
}

// ParseNpm reads npm's min-release-age and before settings from .npmrc.
func ParseNpm(cfg npmrc.Config) NodeReleaseAge {
	var result NodeReleaseAge
	minAge, minSource, hasMinAge := cfg.Get("min-release-age")
	before, beforeSource, hasBefore := cfg.Get("before")
	if hasMinAge && hasBefore {
		result.Err = "min-release-age and before are mutually exclusive"
		return result
	}
	if hasMinAge {
		days, err := strconv.Atoi(strings.TrimSpace(minAge))
		if err != nil || days < 0 {
			result.Err = fmt.Sprintf("min-release-age %q is not a non-negative number of days", minAge)
			return result
		}
		result.Duration = time.Duration(days) * 24 * time.Hour
		result.Source = fmt.Sprintf("%s: min-release-age %s", displaySource(minSource), minAge)
	}
	if hasBefore {
		cutoff, err := parseBefore(before)
		if err != nil {
			result.Err = fmt.Sprintf("before %q: %v", before, err)
			return result
		}
		result.Cutoff = cutoff
		result.Source = fmt.Sprintf("%s: before %s", displaySource(beforeSource), before)
	}
	excludes := cfg.List("min-release-age-exclude")
	ignore, err := parseNodeIgnores(excludes)
	if err != nil {
		result.Err = fmt.Sprintf("min-release-age-exclude: %v", err)
		return result
	}
	result.Ignore = ignore
	return result
}

// ParsePnpm reads minimumReleaseAge settings from pnpm-workspace.yaml or
// .npmrc, falling back to pnpm 11's one-day default when the manager version is
// known to be at least 11.
func ParsePnpm(settings PnpmSettings, cfg npmrc.Config, managerVersion string) NodeReleaseAge {
	var result NodeReleaseAge
	excludes := settings.Excludes
	switch {
	case settings.MinimumReleaseAge != nil:
		result.Duration = time.Duration(*settings.MinimumReleaseAge) * time.Minute
		result.Source = fmt.Sprintf("pnpm-workspace.yaml: minimumReleaseAge %d", *settings.MinimumReleaseAge)
		if len(excludes) == 0 {
			excludes = cfg.List("minimumReleaseAgeExclude")
		}
	case hasNpmrc(cfg, "minimumReleaseAge"):
		value, source, _ := cfg.Get("minimumReleaseAge")
		duration, err := parseMinutes(value)
		if err != nil {
			result.Err = fmt.Sprintf("minimumReleaseAge %q: %v", value, err)
			return result
		}
		result.Duration = duration
		result.Source = fmt.Sprintf("%s: minimumReleaseAge %s", displaySource(source), value)
		if len(excludes) == 0 {
			excludes = cfg.List("minimumReleaseAgeExclude")
		}
	case hasNpmrc(cfg, "minimum-release-age"):
		value, source, _ := cfg.Get("minimum-release-age")
		duration, err := parseMinutes(value)
		if err != nil {
			result.Err = fmt.Sprintf("minimum-release-age %q: %v", value, err)
			return result
		}
		result.Duration = duration
		result.Source = fmt.Sprintf("%s: minimum-release-age %s", displaySource(source), value)
		if len(excludes) == 0 {
			excludes = cfg.List("minimumReleaseAgeExclude")
		}
	}
	if result.Duration == 0 && result.Source == "" {
		major, ok := managerMajor(managerVersion)
		switch {
		case !ok:
			result.Notes = append(result.Notes, Note{
				Code:    "pnpm_version_unknown",
				Message: "pnpm version could not be determined; no default release-age gate is applied (pnpm 11+ defaults to one day).",
			})
		case major >= 11:
			result.Duration = 24 * time.Hour
			result.Source = "pnpm 11 default (minimumReleaseAge 1440)"
		}
	}
	if len(excludes) > 0 {
		ignore, err := parseNodeIgnores(excludes)
		if err != nil {
			result.Err = fmt.Sprintf("minimumReleaseAgeExclude: %v", err)
			return result
		}
		result.Ignore = ignore
	}
	return result
}

func hasNpmrc(cfg npmrc.Config, key string) bool {
	_, _, ok := cfg.Get(key)
	return ok
}

func parseMinutes(value string) (time.Duration, error) {
	minutes, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || minutes < 0 {
		return 0, fmt.Errorf("want a non-negative number of minutes")
	}
	return time.Duration(minutes) * time.Minute, nil
}

func managerMajor(version string) (int, bool) {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	majorText, _, found := strings.Cut(version, ".")
	if !found || majorText == "" {
		return 0, false
	}
	major, err := strconv.Atoi(majorText)
	if err != nil {
		return 0, false
	}
	return major, true
}

func parseNodeIgnores(entries []string) ([]IgnoreRule, error) {
	rules := make([]IgnoreRule, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		rule := IgnoreRule{Pattern: entry}
		if i := strings.LastIndex(entry, "@"); i > 0 {
			rule.Pattern = entry[:i]
			rule.Constraint = entry[i+1:]
		}
		if rule.Pattern == "" {
			return nil, fmt.Errorf("empty package name")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func parseBefore(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("want an RFC 3339 timestamp or YYYY-MM-DD date")
}

func displaySource(path string) string {
	if path == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if path == filepath.Join(home, ".npmrc") {
			return "~/.npmrc"
		}
		if strings.HasPrefix(path, home+string(filepath.Separator)) {
			return "~" + strings.TrimPrefix(path, home)
		}
	}
	if filepath.Base(path) == ".npmrc" {
		return ".npmrc"
	}
	return path
}

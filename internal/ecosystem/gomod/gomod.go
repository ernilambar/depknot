// Package gomod implements Go module manifests, proxy metadata, and runtime
// detection.
package gomod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Go reads Go modules. A Go value is bound to the project most recently passed
// to Parse.
type Go struct {
	client     *registry.Client
	versionFn  func() (string, bool)
	settingsFn func() settings

	settingsOnce sync.Once
	settingsVal  settings

	replaces       map[string]string
	excludes       map[string]struct{}
	directive      string
	toolchain      string
	toolchainKnown bool
	toolchainMode  string
}

// New returns a Go module metadata source.
func New(client *registry.Client) *Go {
	return &Go{client: client, versionFn: detectGoVersion, settingsFn: loadSettings}
}

// Name returns the ecosystem name.
func (g *Go) Name() string { return "go" }

// Policy returns the zero policy: the Go toolchain has no release-age setting.
func (g *Go) Policy(ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	return ecosystem.ReleaseAgePolicy{}, nil
}

// GoDirective returns the main module's go line.
func (g *Go) GoDirective() string { return g.directive }

// GoRuntime returns the local toolchain version, whether it was inspected, and
// the GOTOOLCHAIN mode.
func (g *Go) GoRuntime() (string, bool, string) {
	return g.toolchain, g.toolchainKnown, g.toolchainMode
}

// Replaced reports the replacement target for a required module version.
func (g *Go) Replaced(name, version string) (string, bool) {
	if target, ok := g.replaces[name+"@"+version]; ok {
		return target, true
	}
	target, ok := g.replaces[name]
	return target, ok
}

// Excluded reports whether the main module excludes module at version.
func (g *Go) Excluded(name, version string) bool {
	_, ok := g.excludes[name+"@"+version]
	return ok
}

func (g *Go) proxySettings() settings {
	g.settingsOnce.Do(func() { g.settingsVal = g.settingsFn() })
	return g.settingsVal
}

// Versions lists tagged versions for one module. Publication times and
// requirements are fetched lazily by Details; retraction and deprecation data
// come from the highest version's go.mod.
func (g *Go) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	base, err := g.moduleBase(pkg)
	if err != nil {
		return nil, err
	}
	data, err := g.client.Get(ctx, base+"/@v/list")
	if err != nil && !registry.IsNotFound(err) {
		return nil, err
	}
	versions := parseVersionList(data)
	if len(versions) == 0 {
		latest, latestErr := g.latestVersion(ctx, base)
		if latestErr != nil {
			return nil, latestErr
		}
		if latest != "" {
			versions = []string{latest}
		}
	}
	if len(versions) == 0 {
		return []ecosystem.Release{}, nil
	}
	releases := make([]ecosystem.Release, 0, len(versions))
	for _, version := range versions {
		releases = append(releases, ecosystem.Release{Version: version})
	}
	sort.SliceStable(releases, func(i, j int) bool {
		return semver.Compare(releases[i].Version, releases[j].Version) < 0
	})

	highest := releases[len(releases)-1].Version
	if file, modErr := g.fetchModfile(ctx, base, highest); modErr == nil {
		deprecated := ""
		if file.Module != nil {
			deprecated = file.Module.Deprecated
		}
		for i := range releases {
			releases[i].Retracted = isRetracted(file.Retract, releases[i].Version)
			releases[i].Deprecated = deprecated
		}
	}
	return releases, nil
}

// Details fetches one version's publication time, go directive, and
// requirements.
func (g *Go) Details(ctx context.Context, pkg, version string) (ecosystem.Release, error) {
	base, err := g.moduleBase(pkg)
	if err != nil {
		return ecosystem.Release{}, err
	}
	escaped, err := module.EscapeVersion(version)
	if err != nil {
		return ecosystem.Release{}, fmt.Errorf("invalid Go version %q: %w", version, err)
	}
	data, err := g.client.Get(ctx, base+"/@v/"+escaped+".info")
	if err != nil {
		return ecosystem.Release{}, err
	}
	var info struct {
		Version string
		Time    time.Time
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return ecosystem.Release{}, fmt.Errorf("decode %s@%s info: %w", pkg, version, err)
	}
	file, err := g.fetchModfile(ctx, base, version)
	if err != nil {
		return ecosystem.Release{}, err
	}
	release := ecosystem.Release{
		Version:           version,
		PublishedAt:       info.Time,
		PublishedAtSource: ecosystem.PublishTimeAuthor,
		Requires:          map[string]string{},
		Engines:           map[string]string{},
	}
	if file.Go != nil {
		release.Engines["go"] = file.Go.Version
	}
	for _, req := range file.Require {
		release.Requires[req.Mod.Path] = req.Mod.Version
	}
	return release, nil
}

// NewerMajor probes the module paths for the next major versions, at most five
// times, and stops at the first missing path. It returns the newest version in
// the highest major found.
func (g *Go) NewerMajor(ctx context.Context, modulePath string) (string, string, bool) {
	prefix, pathMajor, ok := module.SplitPathVersion(modulePath)
	if !ok {
		return "", "", false
	}
	major := 1
	if pathMajor != "" {
		parsed, ok := majorFromPathMajor(pathMajor)
		if !ok {
			return "", "", false
		}
		major = parsed
	}
	foundPath, foundVersion := "", ""
	for next := major + 1; next <= major+5; next++ {
		candidate := nextModulePath(prefix, pathMajor, modulePath, next)
		versions, err := g.listVersions(ctx, candidate)
		if err != nil {
			break
		}
		newest := newestVersion(versions)
		if newest == "" {
			break
		}
		foundPath, foundVersion = candidate, newest
	}
	if foundPath == "" {
		return "", "", false
	}
	return foundPath, foundVersion, true
}

func (g *Go) listVersions(ctx context.Context, pkg string) ([]string, error) {
	base, err := g.moduleBase(pkg)
	if err != nil {
		return nil, err
	}
	data, err := g.client.Get(ctx, base+"/@v/list")
	if err != nil {
		return nil, err
	}
	return parseVersionList(data), nil
}

func (g *Go) latestVersion(ctx context.Context, base string) (string, error) {
	data, err := g.client.Get(ctx, base+"/@latest")
	if err != nil {
		return "", err
	}
	var latest struct {
		Version string
	}
	if err := json.Unmarshal(data, &latest); err != nil {
		return "", fmt.Errorf("decode %s/@latest: %w", base, err)
	}
	if !semver.IsValid(latest.Version) {
		return "", nil
	}
	return latest.Version, nil
}

// ParseError reports a go.mod file that could not be parsed.
type ParseError struct {
	Err error
}

// Error implements error.
func (e *ParseError) Error() string { return e.Err.Error() }

// Unwrap returns the underlying parse error.
func (e *ParseError) Unwrap() error { return e.Err }

// ParseFailure marks the error as an unparsable manifest.
func (e *ParseError) ParseFailure() bool { return true }

func (g *Go) fetchModfile(ctx context.Context, base, version string) (*modfile.File, error) {
	escaped, err := module.EscapeVersion(version)
	if err != nil {
		return nil, fmt.Errorf("invalid Go version %q: %w", version, err)
	}
	data, err := g.client.Get(ctx, base+"/@v/"+escaped+".mod")
	if err != nil {
		return nil, err
	}
	file, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		return nil, &ParseError{Err: err}
	}
	return file, nil
}

func (g *Go) moduleBase(pkg string) (string, error) {
	settings := g.proxySettings()
	if settings.proxyProblem != "" {
		return "", errors.New(settings.proxyProblem)
	}
	if settings.private(pkg) {
		return "", fmt.Errorf("private module %s; proxy not queried", pkg)
	}
	escaped, err := module.EscapePath(pkg)
	if err != nil {
		return "", fmt.Errorf("invalid module path %q: %w", pkg, err)
	}
	return settings.proxy + "/" + escaped, nil
}

func parseVersionList(data []byte) []string {
	seen := make(map[string]struct{})
	var versions []string
	for _, line := range strings.Split(string(data), "\n") {
		version := strings.TrimSpace(line)
		if _, ok := seen[version]; ok || !semver.IsValid(version) {
			continue
		}
		seen[version] = struct{}{}
		versions = append(versions, version)
	}
	return versions
}

func newestVersion(versions []string) string {
	newest := ""
	for _, version := range versions {
		if newest == "" || semver.Compare(version, newest) > 0 {
			newest = version
		}
	}
	return newest
}

func isRetracted(retracts []*modfile.Retract, version string) bool {
	for _, retract := range retracts {
		low, high := retract.Low, retract.High
		if high == "" {
			high = low
		}
		if semver.Compare(version, low) >= 0 && semver.Compare(version, high) <= 0 {
			return true
		}
	}
	return false
}

func majorFromPathMajor(pathMajor string) (int, bool) {
	digits := strings.TrimPrefix(strings.TrimPrefix(pathMajor, "/v"), ".v")
	if digits == "" || strings.HasPrefix(digits, "0") {
		return 0, false
	}
	major := 0
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
		major = major*10 + int(r-'0')
	}
	if major < 1 {
		return 0, false
	}
	return major, true
}

func nextModulePath(prefix, pathMajor, modulePath string, major int) string {
	if pathMajor == "" {
		return fmt.Sprintf("%s/v%d", modulePath, major)
	}
	separator := pathMajor[:1]
	return fmt.Sprintf("%s%sv%d", prefix, separator, major)
}

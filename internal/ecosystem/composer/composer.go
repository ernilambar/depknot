// Package composer implements Composer manifest, lockfile, and Packagist
// metadata handling.
package composer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
)

const packagistBaseURL = "https://repo.packagist.org/p2/"

var packageNamePattern = regexp.MustCompile(`^[a-z0-9_.-]+/[a-z0-9_.-]+$`)

// Composer reads Composer projects. A Composer value is bound to the project
// most recently passed to Parse.
type Composer struct {
	client          *registry.Client
	includeDev      atomic.Bool
	allowAuthorTime atomic.Bool

	runtimeOnce sync.Once
	runtimeInfo runtimeInfo
	runtimeFn   func() runtimeInfo

	versionOnce  sync.Once
	versionMajor int
	versionMinor int
	versionOK    bool
	versionFn    func() (int, int, bool)
}

// New returns a Composer metadata source.
func New(client *registry.Client) *Composer {
	return &Composer{client: client, runtimeFn: detectRuntime, versionFn: detectComposerVersion}
}

// Name returns the ecosystem name.
func (c *Composer) Name() string { return "composer" }

// Detect finds composer.json at dir and pairs it with composer.lock.
func (c *Composer) Detect(dir string) ([]ecosystem.Project, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", dir, err)
	}
	manifestPath := dir
	if info.IsDir() {
		manifestPath = filepath.Join(dir, "composer.json")
	}
	if filepath.Base(manifestPath) != "composer.json" {
		return nil, fmt.Errorf("%s is not composer.json", manifestPath)
	}
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat %s: %w", manifestPath, err)
	}
	projectDir := filepath.Dir(manifestPath)
	return []ecosystem.Project{{
		Dir:          projectDir,
		ManifestPath: manifestPath,
		LockfilePath: filepath.Join(projectDir, "composer.lock"),
		Manager:      "composer",
	}}, nil
}

// Parse reads the root manifest and lockfile.
func (c *Composer) Parse(p ecosystem.Project) (ecosystem.Graph, error) {
	manifest, err := readManifest(p.ManifestPath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	lock, err := readLock(p.LockfilePath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	minimumStability := constraint.StabilityStable
	if manifest.MinimumStability != "" {
		minimumStability, err = constraint.ParseStability(manifest.MinimumStability)
		if err != nil {
			return ecosystem.Graph{}, fmt.Errorf("composer.json: %w", err)
		}
	}
	c.allowAuthorTime.Store(allowsAuthorTime(manifest.Repositories))

	locked := make(map[string]ecosystem.Locked, len(lock.Packages)+len(lock.PackagesDev))
	platform, platformKnown := c.platform(manifest)
	graph := ecosystem.Graph{
		MinimumStability: minimumStability,
		PreferStable:     manifest.PreferStable,
		Platform:         platform,
		PlatformKnown:    platformKnown,
	}
	for _, group := range []struct {
		packages []lockPackage
		kind     ecosystem.DependencyType
	}{
		{lock.Packages, ecosystem.DependencyProd},
		{lock.PackagesDev, ecosystem.DependencyDev},
	} {
		for _, pkg := range group.packages {
			locked[pkg.Name] = ecosystem.Locked{
				Name:        pkg.Name,
				Version:     pkg.Version,
				BranchAlias: branchAlias(pkg, lock.Aliases),
				Type:        group.kind,
				PackageType: pkg.Type,
				Requires:    pkg.Require,
				Conflicts:   pkg.Conflict,
				Replaces:    pkg.Replace,
				Provides:    pkg.Provide,
			}
			graph.Packages = append(graph.Packages, locked[pkg.Name])
		}
	}

	direct := make(map[string]ecosystem.DirectDependency)
	for name, raw := range manifest.Require {
		if !isPlatformRequirement(name) {
			direct[name] = ecosystem.DirectDependency{Name: name, Constraint: raw, Type: ecosystem.DependencyProd}
		}
	}
	for name, raw := range manifest.RequireDev {
		if !isPlatformRequirement(name) {
			direct[name] = ecosystem.DirectDependency{Name: name, Constraint: raw, Type: ecosystem.DependencyDev}
		}
	}
	for name := range direct {
		if _, ok := locked[name]; !ok {
			return ecosystem.Graph{}, fmt.Errorf("direct dependency %s is missing from composer.lock", name)
		}
		graph.Direct = append(graph.Direct, direct[name])
	}
	sort.Slice(graph.Direct, func(i, j int) bool { return graph.Direct[i].Name < graph.Direct[j].Name })
	sort.Slice(graph.Packages, func(i, j int) bool { return graph.Packages[i].Name < graph.Packages[j].Name })

	includeDev := minimumStability != constraint.StabilityStable
	for _, dep := range graph.Direct {
		parsed, parseErr := constraint.ParseComposer(dep.Constraint)
		if parseErr == nil && (parsed.IsBranch() || parsed.Stability() != constraint.StabilityStable) {
			includeDev = true
		}
	}
	c.includeDev.Store(includeDev)
	return graph, nil
}

// Versions fetches Packagist p2 metadata. The ~dev document is requested only
// when the parsed project allows development versions.
func (c *Composer) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	if !packageNamePattern.MatchString(pkg) {
		return nil, fmt.Errorf("invalid Composer package name %q", pkg)
	}
	releases, err := c.fetchDocument(ctx, pkg, false)
	if err != nil {
		return nil, err
	}
	if c.includeDev.Load() {
		devReleases, devErr := c.fetchDocument(ctx, pkg, true)
		if devErr != nil && !registry.IsNotFound(devErr) {
			return nil, devErr
		}
		releases = mergeReleases(releases, devReleases)
	}
	return releases, nil
}

func (c *Composer) fetchDocument(ctx context.Context, pkg string, dev bool) ([]ecosystem.Release, error) {
	vendor, name, _ := strings.Cut(pkg, "/")
	endpoint := packagistBaseURL + vendor + "/" + name
	if dev {
		endpoint += "~dev"
	}
	endpoint += ".json"
	data, err := c.client.Get(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", pkg, err)
	}
	var document p2Document
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("decode %s: %w", pkg, err)
	}
	items, ok := document.Packages[pkg]
	if !ok || len(items) == 0 {
		return nil, fmt.Errorf("no metadata for %s", pkg)
	}
	packages, err := expandPackages(items)
	if err != nil {
		return nil, fmt.Errorf("expand %s metadata: %w", pkg, err)
	}
	releases := make([]ecosystem.Release, 0, len(packages))
	for _, pkg := range packages {
		publishedAt, timeSource := c.releaseTime(pkg)
		release := ecosystem.Release{
			Version:           pkg.Version,
			PublishedAt:       publishedAt,
			PublishedAtSource: timeSource,
			Requires:          pkg.Require,
			Conflicts:         pkg.Conflict,
			Replaces:          pkg.Replace,
			Provides:          pkg.Provide,
			Type:              pkg.Type,
			Abandoned:         pkg.Abandoned.Abandoned,
			Replacement:       pkg.Abandoned.Replacement,
		}
		releases = append(releases, release)
	}
	return releases, nil
}

func mergeReleases(base, dev []ecosystem.Release) []ecosystem.Release {
	seen := make(map[string]struct{}, len(base)+len(dev))
	merged := make([]ecosystem.Release, 0, len(base)+len(dev))
	for _, group := range [][]ecosystem.Release{base, dev} {
		for _, release := range group {
			if _, ok := seen[release.Version]; ok {
				continue
			}
			seen[release.Version] = struct{}{}
			merged = append(merged, release)
		}
	}
	return merged
}

func isPlatformRequirement(name string) bool {
	if strings.Contains(name, "/") {
		return false
	}
	return name == "php" || name == "hhvm" || strings.HasPrefix(name, "php-") ||
		strings.HasPrefix(name, "ext-") || strings.HasPrefix(name, "lib-") ||
		name == "composer-plugin-api" || name == "composer-runtime-api"
}

type manifestFile struct {
	Require          map[string]string `json:"require"`
	RequireDev       map[string]string `json:"require-dev"`
	MinimumStability string            `json:"minimum-stability"`
	PreferStable     bool              `json:"prefer-stable"`
	Config           json.RawMessage   `json:"config"`
	Repositories     json.RawMessage   `json:"repositories"`
}

func readManifest(path string) (manifestFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifestFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	var manifest manifestFile
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifestFile{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return manifest, nil
}

type lockPackage struct {
	Name     string            `json:"name"`
	Version  string            `json:"version"`
	Type     string            `json:"type"`
	Require  map[string]string `json:"require"`
	Conflict map[string]string `json:"conflict"`
	Replace  map[string]string `json:"replace"`
	Provide  map[string]string `json:"provide"`
	Extra    json.RawMessage   `json:"extra"`
}

type lockFile struct {
	Packages    []lockPackage `json:"packages"`
	PackagesDev []lockPackage `json:"packages-dev"`
	Aliases     []lockAlias   `json:"aliases"`
}

// lockAlias is an inline root alias such as "dev-main as 1.2.x-dev".
type lockAlias struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Alias   string `json:"alias"`
}

// branchAlias returns the alias Composer resolves a branch install as. An
// inline root alias wins over the package's extra.branch-alias. Malformed
// extra data is ignored rather than failing the whole lock.
func branchAlias(pkg lockPackage, aliases []lockAlias) string {
	for _, alias := range aliases {
		if alias.Package == pkg.Name && alias.Version == pkg.Version {
			return alias.Alias
		}
	}
	var extra struct {
		BranchAlias map[string]string `json:"branch-alias"`
	}
	if len(pkg.Extra) == 0 || json.Unmarshal(pkg.Extra, &extra) != nil {
		return ""
	}
	return extra.BranchAlias[pkg.Version]
}

func readLock(path string) (lockFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return lockFile{}, fmt.Errorf("read %s: %w", path, err)
	}
	var lock lockFile
	if err := json.Unmarshal(data, &lock); err != nil {
		return lockFile{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return lock, nil
}

type p2Document struct {
	Packages map[string][]map[string]json.RawMessage `json:"packages"`
}

type p2Package struct {
	Name      string            `json:"name"`
	Version   string            `json:"version"`
	Type      string            `json:"type"`
	Require   map[string]string `json:"require"`
	Conflict  map[string]string `json:"conflict"`
	Replace   map[string]string `json:"replace"`
	Provide   map[string]string `json:"provide"`
	Time      string            `json:"time"`
	Published string            `json:"published-time"`
	Abandoned abandonedField    `json:"abandoned"`
}

// releaseTime prefers Packagist's published-time. The author-set time field is
// used only when the project configured require-published-time: false.
func (c *Composer) releaseTime(p p2Package) (time.Time, ecosystem.PublishTimeSource) {
	if p.Published != "" {
		if parsed, err := time.Parse(time.RFC3339, p.Published); err == nil {
			return parsed, ecosystem.PublishTimePublished
		}
	}
	if c.allowAuthorTime.Load() && p.Time != "" {
		if parsed, err := time.Parse(time.RFC3339, p.Time); err == nil {
			return parsed, ecosystem.PublishTimeAuthor
		}
	}
	return time.Time{}, ecosystem.PublishTimeNone
}

type abandonedField struct {
	Abandoned   bool
	Replacement string
}

func (a *abandonedField) UnmarshalJSON(data []byte) error {
	if string(data) == "true" {
		a.Abandoned = true
		return nil
	}
	if string(data) == "false" || string(data) == "null" {
		return nil
	}
	var replacement string
	if err := json.Unmarshal(data, &replacement); err != nil {
		return err
	}
	a.Abandoned = true
	a.Replacement = replacement
	return nil
}

// expandPackages expands Packagist's composer/2.0 minified metadata. Entries
// are newest first; a missing field inherits the previous entry's value, and
// the "__unset" marker removes it.
func expandPackages(items []map[string]json.RawMessage) ([]p2Package, error) {
	packages := make([]p2Package, 0, len(items))
	var previous map[string]json.RawMessage
	for _, item := range items {
		merged := make(map[string]json.RawMessage, len(previous)+len(item))
		for key, value := range previous {
			merged[key] = value
		}
		for key, value := range item {
			if string(value) == `"__unset"` {
				delete(merged, key)
				continue
			}
			merged[key] = value
		}
		encoded, err := json.Marshal(merged)
		if err != nil {
			return nil, err
		}
		var pkg p2Package
		if err := json.Unmarshal(encoded, &pkg); err != nil {
			return nil, err
		}
		if pkg.Version == "" {
			return nil, fmt.Errorf("metadata entry has no version")
		}
		packages = append(packages, pkg)
		previous = merged
	}
	return packages, nil
}

// Package pnpm implements pnpm lockfiles, workspace settings, and registry
// metadata handling.
package pnpm

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/detect"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/npmrc"
	"github.com/ernilambar/depknot/internal/policy"
	"github.com/ernilambar/depknot/internal/registry"
)

// PNPM reads pnpm projects.
type PNPM struct {
	fetcher   *npm.Fetcher
	nodeFn    func() (string, bool)
	versionFn func() (string, bool)
}

// New returns a pnpm metadata source.
func New(client *registry.Client) *PNPM {
	return &PNPM{
		fetcher:   npm.NewFetcher(client),
		nodeFn:    npm.DetectNodeVersion,
		versionFn: detectPnpmVersion,
	}
}

// Name returns the ecosystem name.
func (p *PNPM) Name() string { return "pnpm" }

// Detect finds a package.json and pnpm-lock.yaml pair.
func (p *PNPM) Detect(dir string) ([]ecosystem.Project, error) {
	result, ok, err := detect.Node(dir)
	if err != nil || !ok || result.Manager != "pnpm" {
		return nil, err
	}
	return []ecosystem.Project{{
		Dir:          result.Dir,
		ManifestPath: result.ManifestPath,
		LockfilePath: result.LockfilePath,
		Manager:      "pnpm",
		Warning:      result.Warning,
	}}, nil
}

// Parse reads pnpm-lock.yaml, the root manifest, and workspace settings.
func (p *PNPM) Parse(project ecosystem.Project) (ecosystem.Graph, error) {
	manifest, err := npm.ReadManifest(project.ManifestPath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	workspace, err := readWorkspace(project.Dir)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	lock, err := parseLockfile(project.LockfilePath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	config := npmrc.Load(project.Dir)
	p.fetcher.Configure(config)

	graph := ecosystem.Graph{
		Packages:     lock.Packages,
		Manager:      "pnpm",
		EngineStrict: workspace.settings().EngineStrict || config.Bool("engine-strict") || config.Bool("engineStrict"),
		PeerBlocking: workspace.settings().StrictPeers || config.Bool("strict-peer-dependencies") || config.Bool("strictPeerDependencies"),
	}
	if version, ok := p.nodeFn(); ok {
		graph.Platform = map[string]ecosystem.Platform{
			"node": {Version: version, Source: "node binary"},
		}
		graph.PlatformKnown = true
	} else if raw, ok := manifest.Engines["node"]; ok {
		if lower, ok := constraint.NPMLowerBound(raw); ok {
			graph.Platform = map[string]ecosystem.Platform{
				"node": {Version: lower.String(), Source: "package.json engines.node", Assumed: true},
			}
		}
	}

	importers := make([]string, 0, len(lock.Importers))
	for name := range lock.Importers {
		importers = append(importers, name)
	}
	sort.Strings(importers)
	for _, importerPath := range importers {
		importer := lock.Importers[importerPath]
		if importerPath != "." {
			if _, err := os.Stat(filepath.Join(project.Dir, importerPath, "package.json")); err != nil {
				graph.Warnings = append(graph.Warnings, fmt.Sprintf("Workspace %s is in pnpm-lock.yaml but has no package.json.", importerPath))
				continue
			}
		}
		resolved := lock.ImporterVersions[importerPath]
		for _, group := range []struct {
			deps map[string]importerDependency
			kind ecosystem.DependencyType
		}{
			{importer.Dependencies, ecosystem.DependencyProd},
			{importer.DevDependencies, ecosystem.DependencyDev},
			{importer.OptionalDependencies, ecosystem.DependencyProd},
		} {
			for name, dep := range group.deps {
				registryName, effective, ok := pnpmConstraint(name, dep.Specifier)
				if !ok {
					graph.Warnings = append(graph.Warnings, fmt.Sprintf("Skipped %s: %q is not a registry dependency.", name, dep.Specifier))
					continue
				}
				installed, ok := resolved[name]
				if !ok || installed.Version == "" {
					continue
				}
				if installed.RegistryName != "" {
					registryName = installed.RegistryName
				}
				graph.Direct = append(graph.Direct, ecosystem.DirectDependency{
					Name:         name,
					Constraint:   effective,
					Type:         group.kind,
					Manifest:     manifestDisplay(importerPath),
					RegistryName: registryName,
				})
			}
		}
	}
	sort.Slice(graph.Direct, func(i, j int) bool {
		if graph.Direct[i].Manifest != graph.Direct[j].Manifest {
			return graph.Direct[i].Manifest < graph.Direct[j].Manifest
		}
		return graph.Direct[i].Name < graph.Direct[j].Name
	})
	return graph, nil
}

// Versions fetches full npm packuments through the configured registry.
func (p *PNPM) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	return p.fetcher.Versions(ctx, pkg)
}

// Policy reads release-age settings from pnpm-workspace.yaml and .npmrc.
func (p *PNPM) Policy(project ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	manifest, err := npm.ReadManifest(project.ManifestPath)
	if err != nil {
		return ecosystem.ReleaseAgePolicy{}, err
	}
	workspace, err := readWorkspace(project.Dir)
	if err != nil {
		return ecosystem.ReleaseAgePolicy{}, err
	}
	config := npmrc.Load(project.Dir)
	version := declaredManagerVersion(manifest.PackageManager)
	if version == "" && workspace.MinimumReleaseAge == nil && !hasPolicyConfig(config) {
		if detected, ok := p.versionFn(); ok {
			version = detected
		}
	}
	return npm.PolicyFromNode(policy.ParsePnpm(workspace.settings(), config, version)), nil
}

func hasPolicyConfig(config npmrc.Config) bool {
	for _, key := range []string{"minimumReleaseAge", "minimum-release-age"} {
		if _, _, ok := config.Get(key); ok {
			return true
		}
	}
	return false
}

func declaredManagerVersion(packageManager string) string {
	name, version, found := strings.Cut(packageManager, "@")
	if !found || strings.ToLower(strings.TrimSpace(name)) != "pnpm" {
		return ""
	}
	return strings.TrimSpace(version)
}

func detectPnpmVersion() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pnpm", "--version").Output()
	if err != nil {
		return "", false
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return "", false
	}
	return version, true
}

func pnpmConstraint(name, specifier string) (registryName, effective string, ok bool) {
	specifier = strings.TrimSpace(specifier)
	lower := strings.ToLower(specifier)
	if strings.HasPrefix(lower, "workspace:") || strings.HasPrefix(lower, "link:") ||
		strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "portal:") ||
		strings.HasPrefix(lower, "catalog:") || strings.HasPrefix(lower, "git+") ||
		strings.HasPrefix(lower, "git:") || strings.HasPrefix(lower, "github:") ||
		strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return "", "", false
	}
	if rest, found := strings.CutPrefix(specifier, "npm:"); found {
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
	return name, specifier, true
}

func manifestDisplay(importerPath string) string {
	if importerPath == "." || importerPath == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Join(importerPath, "package.json"))
}

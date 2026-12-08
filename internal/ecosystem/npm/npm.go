// Package npm implements npm manifests, package-lock.json, and registry
// metadata handling.
package npm

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/detect"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/npmrc"
	"github.com/ernilambar/depknot/internal/policy"
	"github.com/ernilambar/depknot/internal/registry"
)

// NPM reads npm projects.
type NPM struct {
	fetcher *Fetcher
	nodeFn  func() (string, bool)
}

// New returns an npm metadata source.
func New(client *registry.Client) *NPM {
	return &NPM{fetcher: NewFetcher(client), nodeFn: DetectNodeVersion}
}

// Name returns the ecosystem name.
func (n *NPM) Name() string { return "npm" }

// Fetcher exposes the registry fetcher for the pnpm ecosystem.
func (n *NPM) Fetcher() *Fetcher { return n.fetcher }

// Detect finds a package.json and package-lock.json pair.
func (n *NPM) Detect(dir string) ([]ecosystem.Project, error) {
	result, ok, err := detect.Node(dir)
	if err != nil || !ok || result.Manager != "npm" {
		return nil, err
	}
	return []ecosystem.Project{{
		Dir:          result.Dir,
		ManifestPath: result.ManifestPath,
		LockfilePath: result.LockfilePath,
		Manager:      "npm",
		Warning:      result.Warning,
	}}, nil
}

// Parse reads the root and workspace manifests and package-lock.json.
func (n *NPM) Parse(p ecosystem.Project) (ecosystem.Graph, error) {
	manifest, err := ReadManifest(p.ManifestPath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	packages, err := parseLockfile(p.LockfilePath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	byName := make(map[string]ecosystem.Locked, len(packages))
	for _, pkg := range packages {
		byName[pkg.Name] = pkg
	}
	config := npmrc.Load(p.Dir)
	n.fetcher.Configure(config)

	graph := ecosystem.Graph{
		Packages:     packages,
		Manager:      "npm",
		EngineStrict: config.Bool("engine-strict"),
		PeerBlocking: !config.Bool("legacy-peer-deps"),
	}
	if version, ok := n.nodeFn(); ok {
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

	type manifestDeps struct {
		dir   string
		deps  map[string]string
		kind  ecosystem.DependencyType
		order int
	}
	groups := []manifestDeps{
		{dir: "", deps: manifest.Dependencies, kind: ecosystem.DependencyProd, order: 0},
		{dir: "", deps: manifest.DevDependencies, kind: ecosystem.DependencyDev, order: 1},
		{dir: "", deps: manifest.OptionalDependencies, kind: ecosystem.DependencyProd, order: 2},
	}
	for _, workspace := range workspaceDirs(p.Dir, workspacePatterns(manifest.Workspaces)) {
		workspaceManifest, readErr := ReadManifest(filepath.Join(p.Dir, workspace, "package.json"))
		if readErr != nil {
			graph.Warnings = append(graph.Warnings, readErr.Error())
			continue
		}
		groups = append(groups,
			manifestDeps{dir: workspace, deps: workspaceManifest.Dependencies, kind: ecosystem.DependencyProd, order: 0},
			manifestDeps{dir: workspace, deps: workspaceManifest.DevDependencies, kind: ecosystem.DependencyDev, order: 1},
			manifestDeps{dir: workspace, deps: workspaceManifest.OptionalDependencies, kind: ecosystem.DependencyProd, order: 2},
		)
	}

	direct := make(map[string]ecosystem.DirectDependency)
	for _, group := range groups {
		for name, raw := range group.deps {
			registryName, effective, ok := directConstraint(name, raw)
			if !ok {
				graph.Warnings = append(graph.Warnings, fmt.Sprintf("Skipped %s: %q is not a registry dependency.", name, raw))
				continue
			}
			if _, found := byName[name]; !found {
				graph.Warnings = append(graph.Warnings, fmt.Sprintf("%s is declared but missing from package-lock.json.", name))
				continue
			}
			key := name + "\x00" + group.dir
			if existing, ok := direct[key]; ok && existing.Type == ecosystem.DependencyProd {
				continue
			}
			direct[key] = ecosystem.DirectDependency{
				Name:         name,
				Constraint:   effective,
				Type:         group.kind,
				Manifest:     manifestDisplay(group.dir),
				RegistryName: registryName,
			}
		}
	}
	for _, dep := range direct {
		graph.Direct = append(graph.Direct, dep)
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
func (n *NPM) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	return n.fetcher.Versions(ctx, pkg)
}

// Policy reads npm release-age settings from .npmrc.
func (n *NPM) Policy(p ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	return PolicyFromNode(policy.ParseNpm(npmrc.Load(p.Dir))), nil
}

// PolicyFromNode converts a parsed npm-family policy into the ecosystem
// contract. Shared with pnpm.
func PolicyFromNode(parsed policy.NodeReleaseAge) ecosystem.ReleaseAgePolicy {
	result := ecosystem.ReleaseAgePolicy{
		Duration: parsed.Duration,
		Cutoff:   parsed.Cutoff,
		Block:    true,
		Source:   parsed.Source,
		Err:      parsed.Err,
		Excludes: []string{},
	}
	result.Enforced = result.Duration > 0 || !result.Cutoff.IsZero()
	for _, rule := range parsed.Ignore {
		result.Ignore = append(result.Ignore, ecosystem.IgnoreRule{
			Pattern:    rule.Pattern,
			Constraint: rule.Constraint,
			Reason:     rule.Reason,
		})
		result.Excludes = append(result.Excludes, rule.Pattern)
	}
	for _, note := range parsed.Notes {
		result.Notes = append(result.Notes, ecosystem.PolicyNote{Code: note.Code, Message: note.Message})
	}
	return result
}

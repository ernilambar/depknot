// Package bun implements Bun manifests, bun.lock, and registry metadata
// handling.
package bun

import (
	"context"
	"fmt"
	"strings"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/detect"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/npmrc"
	"github.com/ernilambar/depknot/internal/policy"
	"github.com/ernilambar/depknot/internal/registry"
)

// Bun reads Bun projects.
type Bun struct {
	fetcher *npm.Fetcher
	nodeFn  func() (string, bool)
}

// New returns a Bun metadata source.
func New(client *registry.Client) *Bun {
	return &Bun{fetcher: npm.NewFetcher(client), nodeFn: npm.DetectNodeVersion}
}

// Name returns the ecosystem name.
func (b *Bun) Name() string { return "bun" }

// Detect finds a package.json and bun.lock pair.
func (b *Bun) Detect(dir string) ([]ecosystem.Project, error) {
	result, ok, err := detect.Node(dir)
	if err != nil || !ok || result.Manager != "bun" {
		return nil, err
	}
	return []ecosystem.Project{{
		Dir:          result.Dir,
		ManifestPath: result.ManifestPath,
		LockfilePath: result.LockfilePath,
		Manager:      "bun",
		Warning:      result.Warning,
	}}, nil
}

// Parse reads bun.lock, the root manifest, and workspace dependencies.
func (b *Bun) Parse(project ecosystem.Project) (ecosystem.Graph, error) {
	if strings.HasSuffix(project.LockfilePath, ".lockb") {
		return ecosystem.Graph{}, fmt.Errorf("%s is a legacy binary Bun lockfile; migrate with `bun install --save-text-lockfile --frozen-lockfile --lockfile-only`", project.LockfilePath)
	}
	manifest, err := npm.ReadManifest(project.ManifestPath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	lock, err := parseLockfile(project.LockfilePath)
	if err != nil {
		return ecosystem.Graph{}, err
	}
	config := npmrc.Load(project.Dir)
	b.fetcher.Configure(config)

	graph := ecosystem.Graph{
		Packages:     lock.Packages,
		Direct:       lock.Direct,
		Manager:      "bun",
		Warnings:     lock.Warnings,
		EngineStrict: false,
		PeerBlocking: false,
	}
	if version, ok := b.nodeFn(); ok {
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
	return graph, nil
}

// Versions fetches full npm packuments through the configured registry.
func (b *Bun) Versions(ctx context.Context, pkg string) ([]ecosystem.Release, error) {
	return b.fetcher.Versions(ctx, pkg)
}

// Policy reads Bun release-age settings from bunfig.toml.
func (b *Bun) Policy(project ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	settings := loadBunfig(project.Dir)
	return npm.PolicyFromNode(policy.ParseBun(policy.BunSettings{
		MinimumReleaseAge:       settings.MinimumReleaseAge,
		MinimumReleaseAgeSet:    settings.MinimumReleaseAgeSet,
		MinimumReleaseAgeSource: settings.MinimumReleaseAgeSource,
		Excludes:                settings.Excludes,
		ExcludesSet:             settings.ExcludesSet,
		ExcludesSource:          settings.ExcludesSource,
		Err:                     settings.Err,
	})), nil
}

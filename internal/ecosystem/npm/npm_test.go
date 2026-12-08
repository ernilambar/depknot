package npm

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
)

func writeNodeProject(t *testing.T, manifest, lock string) ecosystem.Project {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "package.json")
	lockPath := filepath.Join(dir, "package-lock.json")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if err := os.WriteFile(lockPath, []byte(lock), 0o600); err != nil {
		t.Fatalf("write package-lock.json: %v", err)
	}
	return ecosystem.Project{Dir: dir, ManifestPath: manifestPath, LockfilePath: lockPath, Manager: "npm"}
}

func TestParseFixture(t *testing.T) {
	n := New(nil)
	project, err := n.Detect("../../../testdata/npm/wxbot")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(project) != 1 || project[0].Manager != "npm" {
		t.Fatalf("projects = %+v", project)
	}
	n.nodeFn = func() (string, bool) { return "24.10.0", true }
	graph, err := n.Parse(project[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 5 {
		t.Errorf("direct dependencies = %d, want 5", len(graph.Direct))
	}
	if len(graph.Packages) != 27 {
		t.Errorf("locked packages = %d, want 27", len(graph.Packages))
	}
	if !graph.PlatformKnown || graph.Platform["node"].Version != "24.10.0" {
		t.Errorf("platform = %+v known = %v", graph.Platform, graph.PlatformKnown)
	}
	if !graph.PeerBlocking {
		t.Error("PeerBlocking = false, want npm default")
	}
	if graph.Manager != "npm" {
		t.Errorf("manager = %q", graph.Manager)
	}
	typescript := findLocked(graph, "typescript")
	if typescript.Version != "5.9.3" || typescript.Type != ecosystem.DependencyDev {
		t.Errorf("typescript = %+v", typescript)
	}
	tui := findLocked(graph, "tui")
	if tui.Type != ecosystem.DependencyProd {
		t.Errorf("tui type = %q", tui.Type)
	}
	if tui.Version != "0.2.0" {
		t.Errorf("tui version = %q", tui.Version)
	}
}

func TestParseRejectsV1Lockfile(t *testing.T) {
	project := writeNodeProject(t,
		`{"dependencies":{"left-pad":"^1.3.0"}}`,
		`{"lockfileVersion":1}`)
	if _, err := New(nil).Parse(project); err == nil {
		t.Fatal("Parse accepted a v1 lockfile")
	}
}

func TestParseAlias(t *testing.T) {
	project := writeNodeProject(t,
		`{"dependencies":{"prettier":"npm:wp-prettier@3.9.6"}}`,
		`{"lockfileVersion":3,"packages":{
			"":{},
			"node_modules/prettier":{"version":"3.9.6"}
		}}`)
	n := New(nil)
	n.nodeFn = func() (string, bool) { return "", false }
	graph, err := n.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 1 {
		t.Fatalf("direct = %+v", graph.Direct)
	}
	dep := graph.Direct[0]
	if dep.Name != "prettier" || dep.RegistryName != "wp-prettier" || dep.Constraint != "3.9.6" {
		t.Errorf("direct = %+v", dep)
	}
}

func TestParseWorkspaces(t *testing.T) {
	project := writeNodeProject(t,
		`{"name":"root","workspaces":["packages/*"],"dependencies":{"left-pad":"^1.3.0"}}`,
		`{"lockfileVersion":3,"packages":{
			"":{},
			"node_modules/left-pad":{"version":"1.3.0"},
			"node_modules/pkg-a":{"version":"2.0.0"}
		}}`)
	workspaceDir := filepath.Join(project.Dir, "packages", "one")
	if err := os.MkdirAll(workspaceDir, 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspaceDir, "package.json"), []byte(`{"name":"one","dependencies":{"pkg-a":"^2.0.0"}}`), 0o600); err != nil {
		t.Fatalf("write workspace manifest: %v", err)
	}
	n := New(nil)
	n.nodeFn = func() (string, bool) { return "", false }
	graph, err := n.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 2 {
		t.Fatalf("direct = %+v", graph.Direct)
	}
	var workspaceDep *ecosystem.DirectDependency
	for i := range graph.Direct {
		if graph.Direct[i].Name == "pkg-a" {
			workspaceDep = &graph.Direct[i]
		}
	}
	if workspaceDep == nil {
		t.Fatal("workspace dependency missing")
	}
	if workspaceDep.Manifest != "packages/one/package.json" {
		t.Errorf("manifest = %q", workspaceDep.Manifest)
	}
	if workspaceDep.Type != ecosystem.DependencyProd {
		t.Errorf("type = %q", workspaceDep.Type)
	}
}

func TestFetcherReadsFullPackument(t *testing.T) {
	transport, err := registry.NewRecordedTransport("../../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	fetcher := NewFetcher(registry.New(registry.Options{Transport: transport}))
	releases, err := fetcher.Versions(context.Background(), "vendor-pkg")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(releases) != 3 {
		t.Fatalf("releases = %d, want 3", len(releases))
	}
	release := findRelease(releases, "1.1.0")
	if release.PublishedAt.IsZero() || release.PublishedAtSource != ecosystem.PublishTimePublished {
		t.Errorf("published = %s source = %q", release.PublishedAt, release.PublishedAtSource)
	}
	if release.Peers["react"] != "^18.0.0" || !release.PeerOptional["react"] {
		t.Errorf("peers = %+v optional = %+v", release.Peers, release.PeerOptional)
	}
	if release.Engines["node"] != ">=20" {
		t.Errorf("engines = %+v", release.Engines)
	}
	if _, ok := release.Requires["dep-a"]; ok {
		t.Errorf("1.1.0 unexpectedly requires dep-a: %+v", release.Requires)
	}
	old := findRelease(releases, "1.0.0")
	if old.Requires["dep-a"] != "^1.0.0" {
		t.Errorf("1.0.0 requires = %+v", old.Requires)
	}
	if !old.PublishedAt.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("1.0.0 published = %s", old.PublishedAt)
	}
}

func TestPolicyUsesNpmrc(t *testing.T) {
	project := writeNodeProject(t, `{}`, `{"lockfileVersion":3,"packages":{"":{}}}`)
	npmrcPath := filepath.Join(project.Dir, ".npmrc")
	if err := os.WriteFile(npmrcPath, []byte("min-release-age=3\nmin-release-age-exclude=vendor/*\n"), 0o600); err != nil {
		t.Fatalf("write .npmrc: %v", err)
	}
	policy, err := New(nil).Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !policy.Enforced || policy.Duration != 72*time.Hour {
		t.Errorf("policy = %+v", policy)
	}
	if len(policy.Excludes) != 1 || policy.Excludes[0] != "vendor/*" {
		t.Errorf("excludes = %+v", policy.Excludes)
	}
}

func TestEngineStrictFromNpmrc(t *testing.T) {
	project := writeNodeProject(t,
		`{"dependencies":{"left-pad":"^1.3.0"}}`,
		`{"lockfileVersion":3,"packages":{"":{},"node_modules/left-pad":{"version":"1.3.0"}}}`)
	if err := os.WriteFile(filepath.Join(project.Dir, ".npmrc"), []byte("engine-strict=true\nlegacy-peer-deps=true\n"), 0o600); err != nil {
		t.Fatalf("write .npmrc: %v", err)
	}
	n := New(nil)
	n.nodeFn = func() (string, bool) { return "", false }
	graph, err := n.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !graph.EngineStrict {
		t.Error("EngineStrict = false")
	}
	if graph.PeerBlocking {
		t.Error("PeerBlocking = true with legacy-peer-deps")
	}
}

func findLocked(graph ecosystem.Graph, name string) ecosystem.Locked {
	for _, pkg := range graph.Packages {
		if pkg.Name == name {
			return pkg
		}
	}
	return ecosystem.Locked{}
}

func findRelease(releases []ecosystem.Release, version string) ecosystem.Release {
	for _, release := range releases {
		if release.Version == version {
			return release
		}
	}
	return ecosystem.Release{}
}

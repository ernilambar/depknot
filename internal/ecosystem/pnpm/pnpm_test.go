package pnpm

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
)

func writePnpmProject(t *testing.T, manifest, lock string) ecosystem.Project {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "package.json")
	lockPath := filepath.Join(dir, "pnpm-lock.yaml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if err := os.WriteFile(lockPath, []byte(lock), 0o600); err != nil {
		t.Fatalf("write pnpm-lock.yaml: %v", err)
	}
	return ecosystem.Project{Dir: dir, ManifestPath: manifestPath, LockfilePath: lockPath, Manager: "pnpm"}
}

const minimalLock = `lockfileVersion: '9.0'
importers:
  .: {}
`

func TestParseFixture(t *testing.T) {
	p := New(nil)
	p.nodeFn = func() (string, bool) { return "24.10.0", true }
	projects, err := p.Detect("../../../testdata/pnpm/dashkit")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(projects) != 1 || projects[0].Manager != "pnpm" {
		t.Fatalf("projects = %+v", projects)
	}
	graph, err := p.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 10 {
		t.Errorf("direct dependencies = %d, want 10", len(graph.Direct))
	}
	if graph.Manager != "pnpm" {
		t.Errorf("manager = %q", graph.Manager)
	}
	if graph.PeerBlocking {
		t.Error("PeerBlocking = true, want pnpm warn default")
	}
	if !graph.PlatformKnown || graph.Platform["node"].Version != "24.10.0" {
		t.Errorf("platform = %+v", graph.Platform)
	}
	vite := findLocked(graph, "vite")
	if vite.Version != "8.3.5" {
		t.Errorf("vite = %+v", vite)
	}
	prettier := findDirect(graph, "prettier")
	if prettier.RegistryName != "wp-prettier" {
		t.Errorf("prettier = %+v", prettier)
	}
	chart := findDirect(graph, "chart.js")
	if chart.Constraint != "^4.6.1" {
		t.Errorf("chart.js = %+v", chart)
	}
}

func TestParseSelectsProjectDocument(t *testing.T) {
	lock, err := parseLockfile("../../../testdata/pnpm/dashkit/pnpm-lock.yaml")
	if err != nil {
		t.Fatalf("parseLockfile: %v", err)
	}
	if len(lock.Importers) != 1 {
		t.Errorf("importers = %d, want 1", len(lock.Importers))
	}
	root, ok := lock.Importers["."]
	if !ok {
		t.Fatal("root importer missing")
	}
	if _, ok := root.Dependencies["chart.js"]; !ok {
		t.Errorf("root dependencies = %+v, want chart.js from the project document", root.Dependencies)
	}
	prettier := lock.ImporterVersions["."]["prettier"]
	if prettier.RegistryName != "wp-prettier" || prettier.Version != "3.9.6" {
		t.Errorf("prettier resolved = %+v", prettier)
	}
}

func TestPolicyFromWorkspace(t *testing.T) {
	p := New(nil)
	project := writePnpmProject(t, `{"name":"x"}`, minimalLock)
	if err := os.WriteFile(filepath.Join(project.Dir, "pnpm-workspace.yaml"), []byte(`minimumReleaseAge: 10080
minimumReleaseAgeExclude:
  - "@wordpress/prettier-config"
  - wp-prettier
`), 0o600); err != nil {
		t.Fatalf("write workspace: %v", err)
	}
	policy, err := p.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !policy.Enforced || policy.Duration != 7*24*time.Hour {
		t.Errorf("policy = %+v", policy)
	}
	if policy.Source != "pnpm-workspace.yaml: minimumReleaseAge 10080" {
		t.Errorf("source = %q", policy.Source)
	}
	if len(policy.Excludes) != 2 {
		t.Errorf("excludes = %+v", policy.Excludes)
	}
}

func TestPolicyDefaultGate(t *testing.T) {
	for _, tc := range []struct {
		packageManager string
		version        string
		want           time.Duration
	}{
		{"pnpm@11.0.0", "", 24 * time.Hour},
		{"pnpm@12.4.1", "", 24 * time.Hour},
		{"pnpm@10.16.0", "", 0},
		{"", "11.2.0", 24 * time.Hour},
		{"", "", 0},
	} {
		p := New(nil)
		p.versionFn = func() (string, bool) {
			if tc.version == "" {
				return "", false
			}
			return tc.version, true
		}
		project := writePnpmProject(t, `{"name":"x","packageManager":"`+tc.packageManager+`"}`, minimalLock)
		policy, err := p.Policy(project)
		if err != nil {
			t.Fatalf("Policy: %v", err)
		}
		if policy.Duration != tc.want {
			t.Errorf("packageManager %q version %q: duration = %s, want %s", tc.packageManager, tc.version, policy.Duration, tc.want)
		}
		if tc.packageManager == "" && tc.version == "" {
			if len(policy.Notes) == 0 {
				t.Error("unknown pnpm version should add a note")
			}
		}
	}
}

func TestStrictPeersFromWorkspace(t *testing.T) {
	p := New(nil)
	p.nodeFn = func() (string, bool) { return "", false }
	project := writePnpmProject(t,
		`{"name":"x","dependencies":{"left-pad":"^1.3.0"}}`,
		`lockfileVersion: '9.0'
importers:
  .:
    dependencies:
      left-pad:
        specifier: ^1.3.0
        version: 1.3.0
packages:
  left-pad@1.3.0: {}
`)
	if err := os.WriteFile(filepath.Join(project.Dir, "pnpm-workspace.yaml"), []byte("strictPeerDependencies: true\nengineStrict: true\n"), 0o600); err != nil {
		t.Fatalf("write workspace: %v", err)
	}
	graph, err := p.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !graph.PeerBlocking {
		t.Error("PeerBlocking = false, want strictPeerDependencies")
	}
	if !graph.EngineStrict {
		t.Error("EngineStrict = false")
	}
}

func TestParseWorkspaceImporter(t *testing.T) {
	p := New(nil)
	p.nodeFn = func() (string, bool) { return "", false }
	project := writePnpmProject(t,
		`{"name":"root","dependencies":{"left-pad":"^1.3.0"}}`,
		`lockfileVersion: '9.0'
importers:
  .:
    dependencies:
      left-pad:
        specifier: ^1.3.0
        version: 1.3.0
  packages/a:
    dependencies:
      pkg-a:
        specifier: ^2.0.0
        version: 2.0.0
packages:
  left-pad@1.3.0: {}
  pkg-a@2.0.0: {}
`)
	dir := filepath.Join(project.Dir, "packages", "a")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"a"}`), 0o600); err != nil {
		t.Fatalf("write workspace manifest: %v", err)
	}
	graph, err := p.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	dep := findDirect(graph, "pkg-a")
	if dep.Manifest != "packages/a/package.json" {
		t.Errorf("manifest = %q", dep.Manifest)
	}
}

func TestRejectsUnsupportedLockfileVersion(t *testing.T) {
	project := writePnpmProject(t, `{"name":"x"}`, "lockfileVersion: '5.4'\nimporters:\n  .: {}\n")
	if _, err := New(nil).Parse(project); err == nil {
		t.Fatal("Parse accepted lockfileVersion 5.4")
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

func findDirect(graph ecosystem.Graph, name string) ecosystem.DirectDependency {
	for _, dep := range graph.Direct {
		if dep.Name == name {
			return dep
		}
	}
	return ecosystem.DirectDependency{}
}

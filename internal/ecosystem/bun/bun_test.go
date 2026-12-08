package bun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
)

func writeBunProject(t *testing.T, manifest, lock string) ecosystem.Project {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "package.json")
	lockPath := filepath.Join(dir, "bun.lock")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	if err := os.WriteFile(lockPath, []byte(lock), 0o600); err != nil {
		t.Fatalf("write bun.lock: %v", err)
	}
	return ecosystem.Project{Dir: dir, ManifestPath: manifestPath, LockfilePath: lockPath, Manager: "bun"}
}

func TestParseFixture(t *testing.T) {
	b := New(nil)
	b.nodeFn = func() (string, bool) { return "", false }
	projects, err := b.Detect("../../../testdata/scan/bun")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(projects) != 1 || projects[0].Manager != "bun" {
		t.Fatalf("projects = %+v", projects)
	}
	graph, err := b.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if graph.Manager != "bun" {
		t.Errorf("manager = %q", graph.Manager)
	}
	if graph.PeerBlocking || graph.EngineStrict {
		t.Errorf("Bun install defaults should not block: peer=%v engine=%v", graph.PeerBlocking, graph.EngineStrict)
	}
	if len(graph.Direct) != 1 {
		t.Fatalf("direct dependencies = %+v", graph.Direct)
	}
	direct := graph.Direct[0]
	if direct.Name != "vendor-pkg" || direct.Constraint != "^1.0.0" || direct.Manifest != "" {
		t.Errorf("direct = %+v", direct)
	}
	if len(graph.Packages) != 1 {
		t.Fatalf("packages = %+v", graph.Packages)
	}
	locked := graph.Packages[0]
	if locked.Name != "vendor-pkg" || locked.Version != "1.0.0" {
		t.Errorf("locked = %+v", locked)
	}
}

func TestParseAliasAndWorkspace(t *testing.T) {
	project := writeBunProject(t, `{
		"name": "root",
		"workspaces": ["packages/*"],
		"dependencies": {"prettier": "npm:wp-prettier@3.9.6"},
		"devDependencies": {"is-number": "^7.0.0"}
	}`, `{
		"lockfileVersion": 2,
		"configVersion": 1,
		"workspaces": {
			"": {
				"name": "root",
				"dependencies": {"prettier": "npm:wp-prettier@3.9.6"},
				"devDependencies": {"is-number": "^7.0.0"},
			},
			"packages/app": {
				"name": "app",
				"dependencies": {"is-odd": "^3.0.1"},
			},
		},
		"packages": {
			"prettier": ["wp-prettier@3.9.6", "", {}, "sha512-prettier"],
			"is-number": ["is-number@7.0.0", "", {}, "sha512-number"],
			"is-odd": ["is-odd@3.0.1", "", {"dependencies": {"is-number": "^6.0.0"}}, "sha512-odd"],
			"is-odd/is-number": ["is-number@6.0.0", "", {}, "sha512-nested"],
		},
	}`)
	b := New(nil)
	b.nodeFn = func() (string, bool) { return "", false }
	graph, err := b.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	prettier := findDirect(graph, "prettier")
	if prettier.RegistryName != "wp-prettier" || prettier.Constraint != "3.9.6" || prettier.Type != ecosystem.DependencyProd {
		t.Errorf("prettier direct = %+v", prettier)
	}
	isNumber := findDirect(graph, "is-number")
	if isNumber.Type != ecosystem.DependencyDev {
		t.Errorf("is-number type = %q", isNumber.Type)
	}
	isOdd := findDirect(graph, "is-odd")
	if isOdd.Manifest != "packages/app/package.json" {
		t.Errorf("is-odd manifest = %q", isOdd.Manifest)
	}
	if got := findLocked(graph, "is-number").Version; got != "7.0.0" {
		t.Errorf("top-level is-number = %q, want 7.0.0", got)
	}
	if got := findLocked(graph, "is-odd").Requires["is-number"]; got != "^6.0.0" {
		t.Errorf("is-odd requires = %q", got)
	}
}

func TestParsePeerMetadata(t *testing.T) {
	project := writeBunProject(t, `{"dependencies":{"vendor-pkg":"^1.0.0"}}`, `{
		"lockfileVersion": 2,
		"workspaces": {"": {"dependencies": {"vendor-pkg": "^1.0.0"}}},
		"packages": {
			"vendor-pkg": ["vendor-pkg@1.1.0", "", {
				"peerDependencies": {"react": "^18.0.0", "vue": "^3.0.0"},
				"optionalPeers": ["vue"],
			}, "sha512-fixture"],
		},
	}`)
	b := New(nil)
	b.nodeFn = func() (string, bool) { return "", false }
	graph, err := b.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	locked := findLocked(graph, "vendor-pkg")
	if locked.Peers["react"] != "^18.0.0" || locked.Peers["vue"] != "^3.0.0" {
		t.Errorf("peers = %+v", locked.Peers)
	}
	if !locked.PeerOptional["vue"] || locked.PeerOptional["react"] {
		t.Errorf("peer optional = %+v", locked.PeerOptional)
	}
}

func TestParseRejectsLegacyBinaryLockfile(t *testing.T) {
	project := ecosystem.Project{LockfilePath: filepath.Join(t.TempDir(), "bun.lockb")}
	_, err := New(nil).Parse(project)
	if err == nil || !strings.Contains(err.Error(), "legacy binary") {
		t.Fatalf("Parse error = %v, want a migration error", err)
	}
}

func TestParseRejectsUnsupportedLockfileVersion(t *testing.T) {
	project := writeBunProject(t, `{}`, `{"lockfileVersion": 99, "workspaces": {}, "packages": {}}`)
	_, err := New(nil).Parse(project)
	if err == nil || !strings.Contains(err.Error(), "unsupported lockfileVersion 99") {
		t.Fatalf("Parse error = %v", err)
	}
}

func TestParseAcceptsJSONCComments(t *testing.T) {
	project := writeBunProject(t, `{"dependencies":{"vendor-pkg":"^1.0.0"}}`, `{
		// Bun writes trailing commas today, but comments are valid JSONC too.
		"lockfileVersion": 2,
		"workspaces": {
			"": {
				"dependencies": {"vendor-pkg": "^1.0.0"},
			},
		},
		"packages": {
			"vendor-pkg": ["vendor-pkg@1.0.0", "", {}, "sha512-fixture"],
		},
	}`)
	b := New(nil)
	b.nodeFn = func() (string, bool) { return "", false }
	graph, err := b.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 1 || len(graph.Packages) != 1 {
		t.Fatalf("graph = %+v", graph)
	}
}

func TestPolicyFromBunfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	project := writeBunProject(t, `{"name":"x"}`, `{"lockfileVersion":2,"workspaces":{},"packages":{}}`)
	bunfig := `[install]
minimumReleaseAge = "3d"
minimumReleaseAgeExcludes = ["left-pad", "typescript@5.4.5", "esbuild@^0.21"]
`
	if err := os.WriteFile(filepath.Join(project.Dir, "bunfig.toml"), []byte(bunfig), 0o600); err != nil {
		t.Fatalf("write bunfig.toml: %v", err)
	}
	releasePolicy, err := New(nil).Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !releasePolicy.Enforced || releasePolicy.Duration != 72*time.Hour {
		t.Errorf("policy = %+v", releasePolicy)
	}
	if releasePolicy.Source != "bunfig.toml: minimumReleaseAge 3d" {
		t.Errorf("source = %q", releasePolicy.Source)
	}
	if len(releasePolicy.Excludes) != 2 {
		t.Errorf("excludes = %+v", releasePolicy.Excludes)
	}
	foundNote := false
	for _, note := range releasePolicy.Notes {
		if note.Code == "invalid_release_age_exclude" {
			foundNote = true
		}
	}
	if !foundNote {
		t.Errorf("notes = %+v, want a range-exclusion note", releasePolicy.Notes)
	}
}

func TestPolicyReadsGlobalBunfigAndLocalOverride(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	global := `[install]
minimumReleaseAge = 259200
`
	if err := os.WriteFile(filepath.Join(home, ".bunfig.toml"), []byte(global), 0o600); err != nil {
		t.Fatalf("write global bunfig: %v", err)
	}
	project := writeBunProject(t, `{"name":"x"}`, `{"lockfileVersion":2,"workspaces":{},"packages":{}}`)
	releasePolicy, err := New(nil).Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if releasePolicy.Duration != 72*time.Hour || releasePolicy.Source != "~/.bunfig.toml: minimumReleaseAge 259200" {
		t.Errorf("global policy = %+v", releasePolicy)
	}
	local := `[install]
minimumReleaseAge = "1 week"
`
	if err := os.WriteFile(filepath.Join(project.Dir, "bunfig.toml"), []byte(local), 0o600); err != nil {
		t.Fatalf("write local bunfig: %v", err)
	}
	releasePolicy, err = New(nil).Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if releasePolicy.Duration != 7*24*time.Hour || releasePolicy.Source != "bunfig.toml: minimumReleaseAge 1 week" {
		t.Errorf("local policy = %+v", releasePolicy)
	}
}

func findDirect(graph ecosystem.Graph, name string) ecosystem.DirectDependency {
	for _, dep := range graph.Direct {
		if dep.Name == name {
			return dep
		}
	}
	return ecosystem.DirectDependency{}
}

func findLocked(graph ecosystem.Graph, name string) ecosystem.Locked {
	for _, pkg := range graph.Packages {
		if pkg.Name == name {
			return pkg
		}
	}
	return ecosystem.Locked{}
}

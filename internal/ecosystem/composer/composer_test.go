package composer

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
)

func TestParseRealFixture(t *testing.T) {
	c := New(nil)
	projects, err := c.Detect("../../../testdata/composer/dashkit")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(projects) != 1 {
		t.Fatalf("Detect returned %d projects, want 1", len(projects))
	}
	graph, err := c.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 6 {
		t.Errorf("direct dependencies = %d, want 6", len(graph.Direct))
	}
	if len(graph.Packages) != 14 {
		t.Errorf("locked packages = %d, want 14", len(graph.Packages))
	}
	if graph.MinimumStability != 0 || !graph.PreferStable {
		t.Errorf("stability = %v, prefer-stable = %v", graph.MinimumStability, graph.PreferStable)
	}
	locked := findLocked(graph, "slevomat/coding-standard")
	if locked.Version != "8.22.1" {
		t.Errorf("slevomat version = %q, want 8.22.1", locked.Version)
	}
	if locked.Requires["squizlabs/php_codesniffer"] != "^3.13.4" {
		t.Errorf("slevomat phpcs requirement = %q", locked.Requires["squizlabs/php_codesniffer"])
	}
}

func TestVersionsExpandMinifiedMetadata(t *testing.T) {
	transport, err := registry.NewRecordedTransport("../../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	c := New(registry.New(registry.Options{Transport: transport}))
	releases, err := c.Versions(context.Background(), "slevomat/coding-standard")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	inherited := findRelease(releases, "8.31.2")
	if got := inherited.Requires["squizlabs/php_codesniffer"]; got != "^4.0.4" {
		t.Errorf("8.31.2 inherited phpcs requirement = %q, want ^4.0.4", got)
	}
	installed := findRelease(releases, "8.22.1")
	if got := installed.Requires["squizlabs/php_codesniffer"]; got != "^3.13.4" {
		t.Errorf("8.22.1 phpcs requirement = %q, want ^3.13.4", got)
	}
}

func TestVersionsIncludeDevOnlyWhenNeeded(t *testing.T) {
	transport, err := registry.NewRecordedTransport("../../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	c := New(registry.New(registry.Options{Transport: transport}))
	stable, err := c.Versions(context.Background(), "slevomat/coding-standard")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if hasRelease(stable, "dev-master") {
		t.Fatal("stable fetch included dev-master")
	}
	c.includeDev.Store(true)
	withDev, err := c.Versions(context.Background(), "slevomat/coding-standard")
	if err != nil {
		t.Fatalf("Versions with dev: %v", err)
	}
	if !hasRelease(withDev, "dev-master") {
		t.Fatal("dev fetch did not include dev-master")
	}
}

func TestVersionsRejectInvalidPackageName(t *testing.T) {
	c := New(registry.New(registry.Options{}))
	if _, err := c.Versions(context.Background(), "../secret"); err == nil {
		t.Fatal("Versions accepted an invalid package name")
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

func hasRelease(releases []ecosystem.Release, version string) bool {
	return findRelease(releases, version).Version != ""
}

func TestExpandPackagesHonorsUnset(t *testing.T) {
	items := []map[string]json.RawMessage{
		{"version": json.RawMessage(`"2.0.0"`), "require": json.RawMessage(`{"php":">=8.1"}`), "conflict": json.RawMessage(`{"vendor/old":"<1.0"}`)},
		{"version": json.RawMessage(`"1.1.0"`), "require": json.RawMessage(`"__unset"`), "conflict": json.RawMessage(`"__unset"`)},
		{"version": json.RawMessage(`"1.0.0"`)},
	}
	packages, err := expandPackages(items)
	if err != nil {
		t.Fatalf("expandPackages: %v", err)
	}
	if got := packages[0].Require["php"]; got != ">=8.1" {
		t.Errorf("2.0.0 php requirement = %q, want >=8.1", got)
	}
	for _, pkg := range packages[1:] {
		if len(pkg.Require) != 0 || len(pkg.Conflict) != 0 {
			t.Errorf("%s kept unset links: require=%v conflict=%v", pkg.Version, pkg.Require, pkg.Conflict)
		}
	}
}

func TestParseReadsBranchAliases(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"require": {"vendor/app": "^1.0"}}`
	lock := `{
  "packages": [
    {"name": "vendor/app", "version": "1.0.0"},
    {"name": "vendor/extra-alias", "version": "dev-develop", "extra": {"branch-alias": {"dev-develop": "10.x-dev"}}},
    {"name": "vendor/inline-alias", "version": "dev-main", "extra": {"branch-alias": {"dev-main": "1.x-dev"}}},
    {"name": "vendor/bad-extra", "version": "dev-main", "extra": {"branch-alias": "oops"}},
    {"name": "vendor/no-alias", "version": "dev-feature"}
  ],
  "packages-dev": [],
  "aliases": [{"package": "vendor/inline-alias", "version": "dev-main", "alias": "2.3.x-dev", "alias_normalized": "2.3.9999999.9999999-dev"}]
}`
	for name, body := range map[string]string{"composer.json": manifest, "composer.lock": lock} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := New(nil)
	projects, err := c.Detect(dir)
	if err != nil || len(projects) != 1 {
		t.Fatalf("Detect = %v, %v", projects, err)
	}
	graph, err := c.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for name, want := range map[string]string{
		"vendor/app":          "",
		"vendor/extra-alias":  "10.x-dev",
		"vendor/inline-alias": "2.3.x-dev",
		"vendor/bad-extra":    "",
		"vendor/no-alias":     "",
	} {
		if got := findLocked(graph, name).BranchAlias; got != want {
			t.Errorf("%s branch alias = %q, want %q", name, got, want)
		}
	}
}

package composer

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
)

func writeProject(t *testing.T, manifest string) ecosystem.Project {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "composer.json")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write composer.json: %v", err)
	}
	lockPath := filepath.Join(dir, "composer.lock")
	if err := os.WriteFile(lockPath, []byte(emptyLock), 0o600); err != nil {
		t.Fatalf("write composer.lock: %v", err)
	}
	return ecosystem.Project{Dir: dir, ManifestPath: manifestPath, LockfilePath: lockPath}
}

const emptyLock = `{"packages":[],"packages-dev":[]}`

func TestParsePlatformSources(t *testing.T) {
	c := New(nil)
	c.runtimeFn = func() runtimeInfo {
		return runtimeInfo{
			php:        "8.3.1",
			extensions: map[string]string{"baz": "1.4.0"},
			ok:         true,
		}
	}
	project := writeProject(t, `{
		"require": {"php": ">=7.4", "ext-bar": "^2.0"},
		"config": {"platform": {"php": "8.0", "ext-foo": "1.2.3"}}
	}`)
	graph, err := c.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !graph.PlatformKnown {
		t.Error("PlatformKnown = false")
	}
	assertPlatform(t, graph, "php", "8.0", "config.platform.php", false)
	assertPlatform(t, graph, "ext-foo", "1.2.3", "config.platform.ext-foo", false)
	assertPlatform(t, graph, "ext-baz", "1.4.0", "php binary", false)
	assertPlatform(t, graph, "ext-bar", "2.0.0", "composer.json require.ext-bar", true)
}

func TestParsePlatformAssumedFromRequirement(t *testing.T) {
	c := New(nil)
	c.runtimeFn = func() runtimeInfo { return runtimeInfo{} }
	project := writeProject(t, `{"require": {"php": ">=8.1"}}`)
	graph, err := c.Parse(project)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if graph.PlatformKnown {
		t.Error("PlatformKnown = true without a runtime probe")
	}
	assertPlatform(t, graph, "php", "8.1.0", "composer.json require.php", true)
}

func TestParseRepositoriesAllowAuthorTime(t *testing.T) {
	c := New(nil)
	c.runtimeFn = func() runtimeInfo { return runtimeInfo{} }
	project := writeProject(t, `{
		"repositories": [
			{"type": "composer", "url": "https://example.test", "require-published-time": false}
		]
	}`)
	if _, err := c.Parse(project); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !c.allowAuthorTime.Load() {
		t.Error("allowAuthorTime = false")
	}
}

func TestAllowsAuthorTime(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{``, false},
		{`[]`, false},
		{`[{"type":"composer","require-published-time":false}]`, true},
		{`[{"type":"composer","require-published-time":true}]`, false},
		{`{"packagist":{"type":"composer","require-published-time":false}}`, true},
		{`{"type":"composer","require-published-time":false}`, true},
	}
	for _, tc := range tests {
		if got := allowsAuthorTime([]byte(tc.raw)); got != tc.want {
			t.Errorf("allowsAuthorTime(%s) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestReleaseTimeSource(t *testing.T) {
	c := New(nil)
	pkg := p2Package{Version: "1.0.0", Time: "2026-01-01T00:00:00+00:00"}
	if _, source := c.releaseTime(pkg); source != ecosystem.PublishTimeNone {
		t.Errorf("source = %q, want none", source)
	}
	c.allowAuthorTime.Store(true)
	at, source := c.releaseTime(pkg)
	if source != ecosystem.PublishTimeAuthor || at.IsZero() {
		t.Errorf("source = %q at = %s, want author time", source, at)
	}
	pkg.Published = "2026-02-02T00:00:00+00:00"
	at, source = c.releaseTime(pkg)
	if source != ecosystem.PublishTimePublished {
		t.Errorf("source = %q, want published-time", source)
	}
	if at.Day() != 2 {
		t.Errorf("published at = %s", at)
	}
}

func TestPolicyFromManifest(t *testing.T) {
	c := New(nil)
	c.versionFn = func() (int, int, bool) { return 2, 11, true }
	project := writeProject(t, `{
		"config": {"policy": {
			"cooldown": {
				"period": "7 days",
				"ignore": {"vendor/*": "trusted"}
			},
			"abandoned": {"block": true}
		}}
	}`)
	got, err := c.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !got.Enforced || got.Duration != 7*24*time.Hour {
		t.Errorf("policy = %+v", got)
	}
	if !got.Abandoned {
		t.Error("Abandoned = false")
	}
	if len(got.Excludes) != 1 || got.Excludes[0] != "vendor/*" {
		t.Errorf("excludes = %+v", got.Excludes)
	}
	if got.Source != "composer.json: config.policy.cooldown.period" {
		t.Errorf("source = %q", got.Source)
	}
}

func TestPolicyBlockFalseIsNotEnforced(t *testing.T) {
	c := New(nil)
	c.versionFn = func() (int, int, bool) { return 2, 11, true }
	project := writeProject(t, `{"config":{"policy":{"cooldown":{"period":"1 day","block":false}}}}`)
	got, err := c.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if got.Enforced {
		t.Error("Enforced = true for block:false")
	}
	if got.Duration == 0 || got.Block {
		t.Errorf("policy = %+v", got)
	}
}

func TestPolicyIgnoresUnsupportedComposer(t *testing.T) {
	c := New(nil)
	c.versionFn = func() (int, int, bool) { return 2, 10, true }
	project := writeProject(t, `{"config":{"policy":{"cooldown":{"period":"1 day"}}}}`)
	got, err := c.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if got.Duration != 0 || got.Enforced {
		t.Errorf("policy = %+v, want disabled", got)
	}
	if !hasPolicyNote(got, "unsupported_composer_version") {
		t.Errorf("notes = %+v", got.Notes)
	}
}

func TestPolicyUnknownComposerVersionKeepsGate(t *testing.T) {
	c := New(nil)
	c.versionFn = func() (int, int, bool) { return 0, 0, false }
	project := writeProject(t, `{"config":{"policy":{"cooldown":{"period":"1 day"}}}}`)
	got, err := c.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !got.Enforced {
		t.Error("Enforced = false, want the configured gate applied")
	}
	if !hasPolicyNote(got, "composer_version_unknown") {
		t.Errorf("notes = %+v", got.Notes)
	}
}

func TestPolicyParseErrorIsReported(t *testing.T) {
	c := New(nil)
	project := writeProject(t, `{"config":{"policy":{"cooldown":{"period":"7d"}}}}`)
	got, err := c.Policy(project)
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if got.Err == "" {
		t.Fatal("Err = empty, want unparsable period")
	}
}

func TestParseComposerVersion(t *testing.T) {
	tests := []struct {
		output     string
		major, min int
		ok         bool
	}{
		{"Composer version 2.11.0 2025-10-01 12:00:00", 2, 11, true},
		{"Composer version 2.10.1", 2, 10, true},
		{"Composer version 1.10.27", 1, 10, true},
		{"not a version", 0, 0, false},
	}
	for _, tc := range tests {
		major, minor, ok := parseComposerVersion(tc.output)
		if ok != tc.ok || major != tc.major || minor != tc.min {
			t.Errorf("parseComposerVersion(%q) = %d.%d,%v want %d.%d,%v", tc.output, major, minor, ok, tc.major, tc.min, tc.ok)
		}
	}
}

func assertPlatform(t *testing.T, graph ecosystem.Graph, name, version, source string, assumed bool) {
	t.Helper()
	platform, ok := graph.Platform[name]
	if !ok {
		t.Errorf("platform %s missing", name)
		return
	}
	if platform.Version != version || platform.Source != source || platform.Assumed != assumed {
		t.Errorf("platform %s = %+v, want version %s source %s assumed %v", name, platform, version, source, assumed)
	}
}

func hasPolicyNote(policy ecosystem.ReleaseAgePolicy, code string) bool {
	for _, note := range policy.Notes {
		if note.Code == code {
			return true
		}
	}
	return false
}

func TestCooldownFixture(t *testing.T) {
	transport, err := registry.NewRecordedTransport("../../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	c := New(registry.New(registry.Options{Transport: transport}))
	c.runtimeFn = func() runtimeInfo { return runtimeInfo{} }
	c.versionFn = func() (int, int, bool) { return 2, 11, true }

	projects, err := c.Detect("../../../testdata/composer/cooldown")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(projects) != 1 {
		t.Fatalf("Detect returned %d projects", len(projects))
	}
	graph, err := c.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	assertPlatform(t, graph, "php", "8.0", "config.platform.php", false)

	releasePolicy, err := c.Policy(projects[0])
	if err != nil {
		t.Fatalf("Policy: %v", err)
	}
	if !releasePolicy.Enforced || releasePolicy.Duration != 7*24*time.Hour {
		t.Errorf("policy = %+v", releasePolicy)
	}

	releases, err := c.Versions(context.Background(), "vendor/pkg")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	latest := findRelease(releases, "1.2.0")
	if latest.PublishedAtSource != ecosystem.PublishTimePublished {
		t.Errorf("publish source = %q", latest.PublishedAtSource)
	}
	if !latest.PublishedAt.Equal(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("published at = %s", latest.PublishedAt)
	}
}

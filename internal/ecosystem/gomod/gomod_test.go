package gomod

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// stubClient serves canned bodies and 404s for anything else.
func stubClient(responses map[string]string) *registry.Client {
	return registry.New(registry.Options{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		url := req.URL.String()
		body, ok := responses[url]
		if !ok {
			return &http.Response{
				Status:     "404 Not Found",
				StatusCode: http.StatusNotFound,
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		}
		return &http.Response{
			Status:     "200 OK",
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    req,
		}, nil
	})})
}

func testGo(client *registry.Client) *Go {
	g := New(client)
	g.settingsFn = func() settings {
		return settings{proxy: "https://proxy.test", toolchain: "auto"}
	}
	g.versionFn = func() (string, bool) { return "1.24.0", true }
	return g
}

func TestParseBuildsGraphAndState(t *testing.T) {
	dir := t.TempDir()
	manifest := `module example.com/fixture

go 1.16

require (
	example.com/z v1.2.0
	example.com/a v0.1.0 // indirect
)

replace example.com/z => ../z

exclude example.com/a v0.2.0
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.16\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	g := testGo(nil)
	projects, err := g.Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(projects) != 1 {
		t.Fatalf("projects = %d, want 1", len(projects))
	}
	if projects[0].ManifestPath != filepath.Join(dir, "go.mod") || projects[0].LockfilePath != projects[0].ManifestPath {
		t.Errorf("project = %+v", projects[0])
	}
	graph, err := g.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(graph.Direct) != 1 || graph.Direct[0].Name != "example.com/z" || graph.Direct[0].Constraint != "v1.2.0" {
		t.Errorf("direct = %+v", graph.Direct)
	}
	if len(graph.Packages) != 2 || graph.Packages[0].Name != "example.com/a" || graph.Packages[1].Name != "example.com/z" {
		t.Errorf("packages = %+v", graph.Packages)
	}
	if graph.Manager != "go" {
		t.Errorf("manager = %q", graph.Manager)
	}
	platform := graph.Platform["go"]
	if platform.Version != "1.24.0" || !graph.PlatformKnown || platform.Source != "go binary" {
		t.Errorf("platform = %+v known = %v", platform, graph.PlatformKnown)
	}
	if target, ok := g.Replaced("example.com/z", "v1.2.0"); !ok || target != "../z" {
		t.Errorf("Replaced = %q, %v", target, ok)
	}
	if !g.Excluded("example.com/a", "v0.2.0") {
		t.Error("exclude not recorded")
	}
	if got := g.GoDirective(); got != "1.16" {
		t.Errorf("GoDirective = %q", got)
	}
	joined := strings.Join(graph.Warnings, "\n")
	for _, want := range []string{"predates graph pruning", "go.work found"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %v", want, graph.Warnings)
		}
	}
}

func TestParseFallsBackToGoDirective(t *testing.T) {
	dir := t.TempDir()
	manifest := "module example.com/fixture\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	g := testGo(nil)
	g.versionFn = func() (string, bool) { return "", false }
	projects, err := g.Detect(dir)
	if err != nil || len(projects) != 1 {
		t.Fatalf("Detect: %v, %v", projects, err)
	}
	graph, err := g.Parse(projects[0])
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	platform := graph.Platform["go"]
	if platform.Version != "1.22" || !platform.Assumed || graph.PlatformKnown {
		t.Errorf("platform = %+v known = %v", platform, graph.PlatformKnown)
	}
}

func TestDetectIgnoresOtherManifests(t *testing.T) {
	dir := t.TempDir()
	projects, err := testGo(nil).Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if projects != nil {
		t.Errorf("projects = %v, want nil", projects)
	}
}

func TestVersionsMarksRetractedAndDeprecated(t *testing.T) {
	g := testGo(stubClient(map[string]string{
		"https://proxy.test/example.com/mod/@v/list":       "v1.0.0\nv1.1.0\nv1.2.0\n",
		"https://proxy.test/example.com/mod/@v/v1.2.0.mod": "module example.com/mod // Deprecated: use example.com/new instead.\n\ngo 1.21\n\nretract v1.1.0\n",
	}))
	releases, err := g.Versions(context.Background(), "example.com/mod")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(releases) != 3 {
		t.Fatalf("releases = %+v", releases)
	}
	if !releases[1].Retracted {
		t.Errorf("v1.1.0 not retracted: %+v", releases[1])
	}
	if releases[2].Retracted {
		t.Errorf("v1.2.0 retracted: %+v", releases[2])
	}
	if releases[0].Deprecated == "" {
		t.Error("deprecation not propagated")
	}
}

func TestVersionsFallsBackToLatest(t *testing.T) {
	g := testGo(stubClient(map[string]string{
		"https://proxy.test/example.com/pseudo/@v/list":                                   "",
		"https://proxy.test/example.com/pseudo/@latest":                                   `{"Version":"v0.0.0-20240101000000-abcdefabcdef","Time":"2024-01-01T00:00:00Z"}`,
		"https://proxy.test/example.com/pseudo/@v/v0.0.0-20240101000000-abcdefabcdef.mod": "module example.com/pseudo\n",
	}))
	releases, err := g.Versions(context.Background(), "example.com/pseudo")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(releases) != 1 || releases[0].Version != "v0.0.0-20240101000000-abcdefabcdef" {
		t.Fatalf("releases = %+v", releases)
	}
}

func TestDetailsReadsInfoAndModfile(t *testing.T) {
	g := testGo(stubClient(map[string]string{
		"https://proxy.test/example.com/mod/@v/v1.2.0.info": `{"Version":"v1.2.0","Time":"2024-01-02T03:04:05Z"}`,
		"https://proxy.test/example.com/mod/@v/v1.2.0.mod": "module example.com/mod\n\ngo 1.21\n\n" +
			"require (\n\texample.com/dep v1.4.0\n)\n",
	}))
	release, err := g.Details(context.Background(), "example.com/mod", "v1.2.0")
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	if release.PublishedAtSource != ecosystem.PublishTimeAuthor || release.PublishedAt.IsZero() {
		t.Errorf("publish time = %+v", release)
	}
	if release.Engines["go"] != "1.21" {
		t.Errorf("go directive = %q", release.Engines["go"])
	}
	if release.Requires["example.com/dep"] != "v1.4.0" {
		t.Errorf("requires = %v", release.Requires)
	}
}

func TestNewerMajorStopsAtFirstMissingPath(t *testing.T) {
	g := testGo(stubClient(map[string]string{
		"https://proxy.test/github.com/example/mod/v2/@v/list": "v2.1.0\nv2.2.0\n",
	}))
	path, version, ok := g.NewerMajor(context.Background(), "github.com/example/mod")
	if !ok || path != "github.com/example/mod/v2" || version != "v2.2.0" {
		t.Fatalf("NewerMajor = %q, %q, %v", path, version, ok)
	}
}

func TestNewerMajorHandlesGopkgIn(t *testing.T) {
	g := testGo(stubClient(map[string]string{
		"https://proxy.test/gopkg.in/yaml.v3/@v/list": "v3.0.1\n",
	}))
	path, version, ok := g.NewerMajor(context.Background(), "gopkg.in/yaml.v2")
	if !ok || path != "gopkg.in/yaml.v3" || version != "v3.0.1" {
		t.Fatalf("NewerMajor = %q, %q, %v", path, version, ok)
	}
}

func TestModuleBaseEscapesPath(t *testing.T) {
	g := testGo(nil)
	base, err := g.moduleBase("github.com/Masterminds/semver/v3")
	if err != nil {
		t.Fatalf("moduleBase: %v", err)
	}
	if want := "https://proxy.test/github.com/!masterminds/semver/v3"; base != want {
		t.Errorf("base = %q, want %q", base, want)
	}
}

func TestModuleBaseRejectsPrivateModule(t *testing.T) {
	g := testGo(nil)
	g.settingsFn = func() settings {
		return settings{proxy: "https://proxy.test", noProxy: []string{"example.com/*"}, toolchain: "auto"}
	}
	_, err := g.moduleBase("example.com/private/mod")
	if err == nil || !strings.Contains(err.Error(), "private module") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseProxy(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		proxy   string
		problem string
	}{
		{raw: "", proxy: "https://proxy.golang.org"},
		{raw: "off", problem: "disabled"},
		{raw: "direct", problem: "VCS lookups"},
		{raw: "https://proxy.example/", proxy: "https://proxy.example"},
		{raw: "https://proxy.example|https://fallback.example", proxy: "https://proxy.example"},
		{raw: "file:///cache", problem: "not an HTTP proxy"},
	} {
		proxy, problem := parseProxy(tc.raw)
		if proxy != tc.proxy || (tc.problem == "" && problem != "") || (tc.problem != "" && !strings.Contains(problem, tc.problem)) {
			t.Errorf("parseProxy(%q) = %q, %q", tc.raw, proxy, problem)
		}
	}
}

func TestPrivatePatternsFallsBackToGoprivate(t *testing.T) {
	if got := privatePatterns("", "example.com/*"); len(got) != 1 || got[0] != "example.com/*" {
		t.Errorf("patterns = %v", got)
	}
	if got := privatePatterns("other.com/*", "example.com/*"); len(got) != 1 || got[0] != "other.com/*" {
		t.Errorf("patterns = %v", got)
	}
}

func TestGoEnvValuesPrefersEnvironment(t *testing.T) {
	t.Setenv("GOPROXY", "https://from-env.example")
	values := goEnvValues("GOPROXY")
	if values["GOPROXY"] != "https://from-env.example" {
		t.Errorf("GOPROXY = %q", values["GOPROXY"])
	}
}

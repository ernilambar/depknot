package advisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/gomod"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
)

type fakeGoEcosystem struct {
	*fakeEcosystem
	directive    string
	toolchain    string
	known        bool
	mode         string
	replaced     map[string]string
	excluded     map[string]struct{}
	details      map[string]ecosystem.Release
	detailErr    error
	newerPath    string
	newerVersion string
}

func newFakeGo(graph ecosystem.Graph, releases map[string][]ecosystem.Release) *fakeGoEcosystem {
	return &fakeGoEcosystem{
		fakeEcosystem: &fakeEcosystem{name: "go", graph: graph, releases: releases},
		toolchain:     "1.24.0",
		known:         true,
		mode:          "auto",
	}
}

func (f *fakeGoEcosystem) Details(_ context.Context, module, version string) (ecosystem.Release, error) {
	if f.detailErr != nil {
		return ecosystem.Release{}, f.detailErr
	}
	release, ok := f.details[module+"@"+version]
	if !ok {
		return ecosystem.Release{}, fmt.Errorf("no details for %s@%s", module, version)
	}
	return release, nil
}

func (f *fakeGoEcosystem) GoDirective() string { return f.directive }

func (f *fakeGoEcosystem) GoRuntime() (string, bool, string) {
	return f.toolchain, f.known, f.mode
}

func (f *fakeGoEcosystem) Replaced(module, version string) (string, bool) {
	if target, ok := f.replaced[module+"@"+version]; ok {
		return target, true
	}
	target, ok := f.replaced[module]
	return target, ok
}

func (f *fakeGoEcosystem) Excluded(module, version string) bool {
	_, ok := f.excluded[module+"@"+version]
	return ok
}

func (f *fakeGoEcosystem) NewerMajor(context.Context, string) (string, string, bool) {
	if f.newerPath == "" {
		return "", "", false
	}
	return f.newerPath, f.newerVersion, true
}

func goGraph(version string, extra ...ecosystem.Locked) ecosystem.Graph {
	packages := append([]ecosystem.Locked{{Name: "example.com/mod", Version: version, Direct: true}}, extra...)
	return ecosystem.Graph{
		Direct: []ecosystem.DirectDependency{{
			Name:       "example.com/mod",
			Constraint: version,
			Type:       ecosystem.DependencyProd,
		}},
		Packages: packages,
		Manager:  "go",
	}
}

func scanGo(t *testing.T, eco ecosystem.Ecosystem) render.Document {
	t.Helper()
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{eco},
		Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
	}
	doc, err := scanner.Scan(context.Background(), ".", Options{IncludeDev: true, WarnNewerThan: time.Hour})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return doc
}

func TestScanGoAvailableWarnsRaisesDependency(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0", ecosystem.Locked{Name: "example.com/dep", Version: "v1.2.0"}),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.20"
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {
			Version:  "v1.3.0",
			Engines:  map[string]string{"go": "1.21"},
			Requires: map[string]string{"example.com/dep": "v1.4.0"},
		},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusAvailable || pkg.Ecosystem != render.EcosystemGo {
		t.Fatalf("pkg = %+v", pkg)
	}
	if pkg.Manifest != "go.mod" || pkg.Latest != "v1.3.0" || pkg.Bump != render.BumpMinor {
		t.Errorf("pkg = %+v", pkg)
	}
	if pkg.Target == nil || *pkg.Target != "v1.3.0" || pkg.NextAction.Command != "go get example.com/mod@v1.3.0" {
		t.Errorf("target = %v command = %q", pkg.Target, pkg.NextAction.Command)
	}
	found := false
	for _, warning := range pkg.Warnings {
		if warning.Code == "raises_dependency" && strings.Contains(warning.Message, "example.com/dep v1.2.0 → v1.4.0") {
			found = true
		}
	}
	if !found {
		t.Errorf("missing raises_dependency warning: %+v", pkg.Warnings)
	}
}

func TestScanGoRuntimeBlocks(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.25"
	eco.toolchain = "1.24.0"
	eco.mode = "local"
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {Version: "v1.3.0", Engines: map[string]string{"go": "1.26"}},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonRuntimeGo {
		t.Fatalf("pkg = %+v", pkg)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Package != "go" || pkg.Blockers[0].Type != render.BlockerRuntime {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
	if !strings.Contains(pkg.Reason, "GOTOOLCHAIN=local") {
		t.Errorf("reason = %q", pkg.Reason)
	}
}

func TestScanGoDirectiveRaiseWarns(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.24"
	eco.mode = "auto"
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {Version: "v1.3.0", Engines: map[string]string{"go": "1.25"}},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("pkg = %+v", pkg)
	}
	found := false
	for _, warning := range pkg.Warnings {
		if warning.Code == "go_directive_raise" && strings.Contains(warning.Message, "1.25") {
			found = true
		}
	}
	if !found {
		t.Errorf("missing go_directive_raise warning: %+v", pkg.Warnings)
	}
}

func TestScanGoRuntimeUnknownWarns(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.known = false
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {Version: "v1.3.0", Engines: map[string]string{"go": "1.25"}},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("pkg = %+v", pkg)
	}
	found := false
	for _, warning := range pkg.Warnings {
		if warning.Code == "runtime_unknown" {
			found = true
		}
	}
	if !found {
		t.Errorf("missing runtime_unknown warning: %+v", pkg.Warnings)
	}
}

func TestScanGoNewerMajorNeedsConstraintChange(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.24"
	eco.newerPath = "example.com/mod/v2"
	eco.newerVersion = "v2.1.0"
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {Version: "v1.3.0", Engines: map[string]string{"go": "1.20"}},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusNeedsConstraintChange || pkg.ReasonCode != render.ReasonOutsideConstraint {
		t.Fatalf("pkg = %+v", pkg)
	}
	if pkg.Latest != "v2.1.0" || pkg.Bump != render.BumpMajor {
		t.Errorf("latest = %q bump = %q", pkg.Latest, pkg.Bump)
	}
	if !strings.Contains(pkg.Reason, "example.com/mod/v2") || !strings.Contains(pkg.Reason, "update imports") {
		t.Errorf("reason = %q", pkg.Reason)
	}
	if pkg.Target == nil || *pkg.Target != "v1.3.0" {
		t.Errorf("target = %v", pkg.Target)
	}
}

func TestScanGoRetractedCandidatesSkipped(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.0.0"),
		map[string][]ecosystem.Release{"example.com/mod": {
			{Version: "v1.0.0", Retracted: true},
			{Version: "v1.2.0", Retracted: true},
			{Version: "v1.3.0", Retracted: true},
		}},
	)
	eco.directive = "1.24"
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusAvailable || pkg.Reason != "No newer eligible version." {
		t.Fatalf("pkg = %+v", pkg)
	}
	found := false
	for _, warning := range pkg.Warnings {
		if warning.Code == "retracted" {
			found = true
		}
	}
	if !found {
		t.Errorf("missing retracted warning: %+v", pkg.Warnings)
	}
}

func TestScanGoReplacedTransitiveUnknown(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0", ecosystem.Locked{Name: "example.com/dep", Version: "v1.0.0"}),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.24"
	eco.replaced = map[string]string{"example.com/dep": "example.com/fork"}
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {
			Version:  "v1.3.0",
			Requires: map[string]string{"example.com/dep": "v1.4.0"},
		},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusUnknown || pkg.ReasonCode != render.ReasonUnparsableConstraint {
		t.Fatalf("pkg = %+v", pkg)
	}
	if !strings.Contains(pkg.Reason, "replaced by example.com/fork") {
		t.Errorf("reason = %q", pkg.Reason)
	}
}

func TestScanGoExcludedTransitiveUnknown(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0", ecosystem.Locked{Name: "example.com/dep", Version: "v1.0.0"}),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.24"
	eco.excluded = map[string]struct{}{"example.com/dep@v1.4.0": {}}
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v1.3.0": {
			Version:  "v1.3.0",
			Requires: map[string]string{"example.com/dep": "v1.4.0"},
		},
	}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusUnknown {
		t.Fatalf("pkg = %+v", pkg)
	}
}

func TestScanGoPseudoVersionNote(t *testing.T) {
	eco := newFakeGo(
		goGraph("v0.0.0-20240101000000-abcdefabcdef"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v0.1.0"}}},
	)
	eco.directive = "1.24"
	eco.details = map[string]ecosystem.Release{
		"example.com/mod@v0.1.0": {Version: "v0.1.0", Engines: map[string]string{"go": "1.20"}},
	}
	doc := scanGo(t, eco)
	found := false
	for _, note := range doc.Notes {
		if note.Code == "pseudo_version" {
			found = true
		}
	}
	if !found {
		t.Errorf("missing pseudo_version note: %+v", doc.Notes)
	}
	if doc.Packages[0].Status != render.StatusAvailable {
		t.Errorf("pkg = %+v", doc.Packages[0])
	}
}

func TestScanGoUnparsableCandidateModfileUnknown(t *testing.T) {
	eco := newFakeGo(
		goGraph("v1.2.0"),
		map[string][]ecosystem.Release{"example.com/mod": {{Version: "v1.3.0"}}},
	)
	eco.directive = "1.24"
	eco.detailErr = &gomod.ParseError{Err: errors.New("bad go.mod")}
	pkg := scanGo(t, eco).Packages[0]
	if pkg.Status != render.StatusUnknown || pkg.ReasonCode != render.ReasonUnparsableConstraint {
		t.Fatalf("pkg = %+v", pkg)
	}
}

func TestScanGoReplacedDirectSkipped(t *testing.T) {
	eco := newFakeGo(goGraph("v1.2.0"), nil)
	eco.replaced = map[string]string{"example.com/mod": "../mod"}
	doc := scanGo(t, eco)
	if len(doc.Packages) != 0 {
		t.Fatalf("packages = %+v", doc.Packages)
	}
	if len(doc.Notes) != 1 || doc.Notes[0].Code != "replaced" || !strings.Contains(doc.Notes[0].Message, "../mod") {
		t.Errorf("notes = %+v", doc.Notes)
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected network request")
}

func writeGoModule(t *testing.T, modulePath string) string {
	t.Helper()
	dir := t.TempDir()
	manifest := "module example.com/fixture\n\ngo 1.24\n\nrequire " + modulePath + " v1.0.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestScanGoGoproxyDirectUnknown(t *testing.T) {
	t.Setenv("GOPROXY", "direct")
	dir := writeGoModule(t, "example.com/mod")
	eco := gomod.New(registry.New(registry.Options{Transport: failingTransport{}}))
	scanner := Scanner{Ecosystems: []ecosystem.Ecosystem{eco}, Now: time.Now}
	doc, err := scanner.Scan(context.Background(), dir, Options{IncludeDev: true})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusUnknown || pkg.ReasonCode != render.ReasonRegistryUnreachable {
		t.Fatalf("pkg = %+v", pkg)
	}
	if !strings.Contains(pkg.Reason, "GOPROXY=direct") {
		t.Errorf("reason = %q", pkg.Reason)
	}
}

func TestScanGoPrivateModuleUnknown(t *testing.T) {
	t.Setenv("GOPROXY", "https://proxy.golang.org")
	t.Setenv("GOPRIVATE", "example.com/private")
	dir := writeGoModule(t, "example.com/private/mod")
	eco := gomod.New(registry.New(registry.Options{Transport: failingTransport{}}))
	scanner := Scanner{Ecosystems: []ecosystem.Ecosystem{eco}, Now: time.Now}
	doc, err := scanner.Scan(context.Background(), dir, Options{IncludeDev: true})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusUnknown {
		t.Fatalf("pkg = %+v", pkg)
	}
	if !strings.Contains(pkg.Reason, "private module") {
		t.Errorf("reason = %q", pkg.Reason)
	}
}

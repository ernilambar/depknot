package advisor

import (
	"context"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/composer"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
)

func TestScanSlevomatChain(t *testing.T) {
	transport, err := registry.NewRecordedTransport("../../testdata/registry/index.json")
	if err != nil {
		t.Fatalf("NewRecordedTransport: %v", err)
	}
	client := registry.New(registry.Options{Transport: transport})
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{composer.New(client)},
		Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
	}
	doc, err := scanner.Scan(context.Background(), "../../testdata/composer/dashkit", Options{
		IncludeDev: true,
		Package:    "slevomat/coding-standard",
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(doc.Packages) != 1 {
		t.Fatalf("packages = %d, want 1", len(doc.Packages))
	}
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked {
		t.Errorf("status = %q, want blocked", pkg.Status)
	}
	if pkg.Latest != "8.32.0" {
		t.Errorf("latest = %q, want 8.32.0", pkg.Latest)
	}
	if pkg.Installed != "8.22.1" {
		t.Errorf("installed = %q, want 8.22.1", pkg.Installed)
	}
	if pkg.ReasonCode != render.ReasonSharedDependencyConflict {
		t.Errorf("reason_code = %q, want shared_dependency_conflict", pkg.ReasonCode)
	}
	found := false
	for _, blocker := range pkg.Blockers {
		if blocker.Package == "wp-coding-standards/wpcs" &&
			blocker.Via == "squizlabs/php_codesniffer" &&
			blocker.Constraint == "^3.13.5" {
			found = true
		}
	}
	if !found {
		t.Errorf("blockers = %+v, want wpcs via phpcs ^3.13.5", pkg.Blockers)
	}
	if doc.Summary.Blocked != 1 {
		t.Errorf("summary blocked = %d, want 1", doc.Summary.Blocked)
	}
}

func TestScanAvailableUpdate(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:           []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0", Type: ecosystem.DependencyProd}},
			MinimumStability: constraint.StabilityStable,
			Packages:         []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0", Type: ecosystem.DependencyProd}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0"}, {Version: "1.0.0"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Errorf("status = %q, want available", pkg.Status)
	}
	if pkg.Bump != render.BumpMinor {
		t.Errorf("bump = %q, want minor", pkg.Bump)
	}
	if pkg.Target == nil || *pkg.Target != "1.1.0" {
		t.Errorf("target = %v, want 1.1.0", pkg.Target)
	}
	if pkg.NextAction.Command != "composer update vendor/pkg" {
		t.Errorf("command = %q", pkg.NextAction.Command)
	}
}

func TestScanNeedsConstraintChange(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusNeedsConstraintChange {
		t.Errorf("status = %q, want needs_constraint_change", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonOutsideConstraint {
		t.Errorf("reason_code = %q", pkg.ReasonCode)
	}
	if pkg.Target != nil {
		t.Errorf("target = %v, want nil", *pkg.Target)
	}
}

func TestScanDirectConflict(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: ">=1.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "vendor/other", Version: "1.0.0", Requires: map[string]string{"vendor/pkg": "^1.0"}},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked {
		t.Errorf("status = %q, want blocked", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonDirectConflict {
		t.Errorf("reason_code = %q, want direct_conflict", pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Package != "vendor/other" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
}

func TestScanHonorsConflict(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: ">=1.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "vendor/other", Version: "1.0.0", Conflicts: map[string]string{"vendor/pkg": "^2.0"}},
			},
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "2.0.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	if doc.Packages[0].Status != render.StatusBlocked {
		t.Errorf("status = %q, want blocked", doc.Packages[0].Status)
	}
}

func TestScanHonorsLockedProvider(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: ">=1.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "vendor/other", Version: "1.0.0", Requires: map[string]string{"vendor/pkg": "^1.0"}},
				{Name: "vendor/provider", Version: "1.0.0", Provides: map[string]string{"vendor/pkg": "1.5.0"}},
			},
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "2.0.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	if doc.Packages[0].Status != render.StatusAvailable {
		t.Errorf("status = %q, want available", doc.Packages[0].Status)
	}
}

func TestScanEmitsNotes(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "1.*"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0", PackageType: "composer-plugin"},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Abandoned: true, Replacement: "vendor/new"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	codes := make(map[string]bool)
	for _, note := range doc.Notes {
		codes[note.Code] = true
	}
	for _, code := range []string{"wildcard_constraint", "composer_plugin", "abandoned"} {
		if !codes[code] {
			t.Errorf("missing note %q in %+v", code, doc.Notes)
		}
	}
}

func TestScanUnparsableConstraint(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^bad"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "1.1.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusUnknown {
		t.Errorf("status = %q, want unknown", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonUnparsableConstraint {
		t.Errorf("reason_code = %q", pkg.ReasonCode)
	}
}

func TestScanSkipsBranchInstall(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0", Type: ecosystem.DependencyProd}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "dev-main", Type: ecosystem.DependencyProd}},
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "1.1.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	if len(doc.Packages) != 0 {
		t.Fatalf("packages = %d, want 0", len(doc.Packages))
	}
	if len(doc.Notes) != 1 || doc.Notes[0].Code != "dev_branch" {
		t.Fatalf("notes = %+v, want one dev_branch note", doc.Notes)
	}
}

func TestClassifyBump(t *testing.T) {
	tests := []struct {
		installed, latest string
		want              render.Bump
	}{
		{"1.0.0", "1.0.0", render.BumpNone},
		{"1.0.0", "1.0.1", render.BumpPatch},
		{"1.0.0", "1.1.0", render.BumpMinor},
		{"1.0.0", "2.0.0", render.BumpMajor},
		{"0.1.0", "0.2.0", render.BumpMajor},
		{"0.0.1", "0.0.2", render.BumpMajor},
		{"0.0.1", "1.0.0", render.BumpMajor},
	}
	for _, tc := range tests {
		installed, err := constraint.ParseVersion(tc.installed)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.installed, err)
		}
		latest, err := constraint.ParseVersion(tc.latest)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.latest, err)
		}
		if got := ClassifyBump(installed, latest); got != tc.want {
			t.Errorf("ClassifyBump(%s, %s) = %q, want %q", tc.installed, tc.latest, got, tc.want)
		}
	}
}

func scanFake(t *testing.T, eco *fakeEcosystem, opts Options) render.Document {
	t.Helper()
	scanner := Scanner{
		Ecosystems: []ecosystem.Ecosystem{eco},
		Now:        func() time.Time { return time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC) },
	}
	doc, err := scanner.Scan(context.Background(), ".", opts)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return doc
}

type fakeEcosystem struct {
	name     string
	warning  string
	graph    ecosystem.Graph
	releases map[string][]ecosystem.Release
	policy   ecosystem.ReleaseAgePolicy
}

func (f *fakeEcosystem) Name() string {
	if f.name == "" {
		return "composer"
	}
	return f.name
}

func (f *fakeEcosystem) Detect(string) ([]ecosystem.Project, error) {
	return []ecosystem.Project{{Dir: ".", ManifestPath: "composer.json", LockfilePath: "composer.lock", Warning: f.warning}}, nil
}

func (f *fakeEcosystem) Parse(ecosystem.Project) (ecosystem.Graph, error) {
	return f.graph, nil
}

func (f *fakeEcosystem) Versions(_ context.Context, pkg string) ([]ecosystem.Release, error) {
	return f.releases[pkg], nil
}

func (f *fakeEcosystem) Policy(ecosystem.Project) (ecosystem.ReleaseAgePolicy, error) {
	return f.policy, nil
}

func TestSharedConflictMessageGroupsHolders(t *testing.T) {
	cand := candidate{release: ecosystem.Release{
		Version:  "8.32.0",
		Requires: map[string]string{"squizlabs/php_codesniffer": "^4.0.4"},
	}}
	blockers := []render.Blocker{
		{Type: render.BlockerSharedDependency, Package: "phpstan/phpdoc-parser", Version: "2.3.2", Via: "phpstan/phpdoc-parser", Constraint: "^2.4.1"},
		{Type: render.BlockerSharedDependency, Package: "automattic/vipwpcs", Version: "3.1.0", Via: "squizlabs/php_codesniffer", Constraint: "^3.13.5"},
		{Type: render.BlockerSharedDependency, Package: "wp-coding-standards/wpcs", Version: "3.4.1", Via: "squizlabs/php_codesniffer", Constraint: "^3.13.5"},
	}
	want := "8.32.0 needs phpstan/phpdoc-parser ^2.4.1; locked phpstan/phpdoc-parser is 2.3.2; " +
		"8.32.0 needs squizlabs/php_codesniffer ^4.0.4; held by automattic/vipwpcs 3.1.0 (^3.13.5), wp-coding-standards/wpcs 3.4.1 (^3.13.5)."
	if got := sharedConflictMessage(cand, blockers); got != want {
		t.Errorf("sharedConflictMessage =\n%q\nwant\n%q", got, want)
	}
}

func TestSharedBlockersUseBranchAlias(t *testing.T) {
	cand := candidate{release: ecosystem.Release{
		Version:  "v5.6.1",
		Requires: map[string]string{"phpcompatibility/php-compatibility": "^10.0"},
	}}
	for _, tc := range []struct {
		name        string
		alias       string
		wantProblem string
	}{
		{name: "aliased branch satisfies requirement", alias: "10.x-dev"},
		{name: "older alias is a conflict", alias: "9.x-dev"},
		{
			name:        "branch without alias stays unknown",
			wantProblem: "phpcompatibility/php-compatibility is locked to branch dev-develop with no alias; cannot check ^10.0.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dependency := ecosystem.Locked{Name: "phpcompatibility/php-compatibility", Version: "dev-develop", BranchAlias: tc.alias}
			task := scanTask{
				ecosystem: "composer",
				graph:     ecosystem.Graph{Packages: []ecosystem.Locked{dependency}},
				dep:       ecosystem.DirectDependency{Name: "wp-cli/wp-cli-tests"},
				byName:    map[string]ecosystem.Locked{dependency.Name: dependency},
			}
			blockers, _, problem := sharedBlockers(context.Background(), &fakeEcosystem{}, task, cand, time.Now())
			if problem != tc.wantProblem {
				t.Fatalf("problem = %q, want %q", problem, tc.wantProblem)
			}
			wantBlocked := tc.alias == "9.x-dev"
			if got := len(blockers) > 0; got != wantBlocked {
				t.Errorf("blocked = %v, want %v (blockers %+v)", got, wantBlocked, blockers)
			}
		})
	}
}

func TestLockedVersionFallsBackToAlias(t *testing.T) {
	for _, tc := range []struct {
		locked ecosystem.Locked
		want   string
		ok     bool
	}{
		{ecosystem.Locked{Version: "1.2.3"}, "1.2.3", true},
		{ecosystem.Locked{Version: "dev-main", BranchAlias: "2.x-dev"}, "2.x-dev", true},
		{ecosystem.Locked{Version: "dev-main", BranchAlias: "2.1.0"}, "2.1.0", true},
		{ecosystem.Locked{Version: "3.x-dev"}, "3.x-dev", true},
		{ecosystem.Locked{Version: "dev-main"}, "", false},
	} {
		got, ok := lockedVersion(tc.locked)
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("lockedVersion(%+v) = %q, %v; want %q, %v", tc.locked, got.String(), ok, tc.want, tc.ok)
		}
	}
}

func TestScanPrereleaseIgnoredWithoutPrereleaseConstraint(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^10.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "10.0.0-alpha2"},
			},
			MinimumStability: constraint.StabilityDev,
			PreferStable:     true,
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "10.0.0-alpha3"}, {Version: "10.0.0-alpha2"}},
		},
	}
	pkg := scanFake(t, eco, Options{IncludeDev: true}).Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q reason = %q, want available", pkg.Status, pkg.Reason)
	}
	if pkg.Latest != "10.0.0-alpha2" {
		t.Errorf("latest = %q, want installed 10.0.0-alpha2", pkg.Latest)
	}
	if pkg.Target != nil {
		t.Errorf("target = %q, want nil", *pkg.Target)
	}
}

func TestScanPrereleaseAllowedByConstraintChannel(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^10.0@dev"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "10.0.0-alpha2"},
			},
			MinimumStability: constraint.StabilityStable,
			PreferStable:     true,
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "10.0.0-alpha3"}, {Version: "10.0.0-alpha2"}},
		},
	}
	pkg := scanFake(t, eco, Options{IncludeDev: true}).Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q reason = %q, want available", pkg.Status, pkg.Reason)
	}
	if pkg.Latest != "10.0.0-alpha3" {
		t.Errorf("latest = %q, want 10.0.0-alpha3", pkg.Latest)
	}
	if pkg.Target == nil || *pkg.Target != "10.0.0-alpha3" {
		t.Errorf("target = %v, want 10.0.0-alpha3", pkg.Target)
	}
}

func TestScanSharedDependencyOnlyHeldByCandidate(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^3.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "3.0.1", Requires: map[string]string{"vendor/sub": "^4.8"}},
				{Name: "vendor/sub", Version: "4.8.12"},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "3.1.0", Requires: map[string]string{"vendor/sub": "^5.7.4"}},
				{Version: "3.0.2", Requires: map[string]string{"vendor/sub": "^4.8"}},
			},
			"vendor/sub": {{Version: "5.7.4"}, {Version: "4.8.12"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q reason = %q, want available", pkg.Status, pkg.Reason)
	}
	if pkg.Target == nil || *pkg.Target != "3.1.0" {
		t.Errorf("target = %v, want 3.1.0", pkg.Target)
	}
	if pkg.NextAction.Command != "composer update vendor/pkg -W" {
		t.Errorf("command = %q", pkg.NextAction.Command)
	}
}

func TestScanSharedDependencyHeldByRootManifest(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{
				{Name: "vendor/pkg", Constraint: "^3.0"},
				{Name: "vendor/sub", Constraint: "^4.8"},
			},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "3.0.1"},
				{Name: "vendor/sub", Version: "4.8.12"},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "3.1.0", Requires: map[string]string{"vendor/sub": "^5.7.4"}}},
			"vendor/sub": {{Version: "5.7.4"}, {Version: "4.8.12"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, Package: "vendor/pkg"})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonSharedDependencyConflict {
		t.Fatalf("status = %q reason = %q, want blocked shared dependency", pkg.Status, pkg.ReasonCode)
	}
	want := `3.1.0 needs vendor/sub ^5.7.4; held by composer.json (^4.8).`
	if pkg.Reason != want {
		t.Errorf("reason = %q, want %q", pkg.Reason, want)
	}
}

func TestScanNeedsConstraintChangeSuggestsInRangeTarget(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0"}, {Version: "1.1.0"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusNeedsConstraintChange {
		t.Fatalf("status = %q", pkg.Status)
	}
	if len(doc.Summary.SuggestedCommands) != 1 || doc.Summary.SuggestedCommands[0] != "composer update vendor/pkg" {
		t.Errorf("suggested = %v", doc.Summary.SuggestedCommands)
	}
}

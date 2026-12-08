package advisor

import (
	"strings"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/render"
)

const cooldownDays = 7 * 24 * time.Hour

func releaseAge(d time.Duration, block bool) ecosystem.ReleaseAgePolicy {
	return ecosystem.ReleaseAgePolicy{
		Duration: d,
		Block:    block,
		Enforced: d > 0 && block,
		Source:   "composer.json: config.policy.cooldown.period",
		Excludes: []string{},
	}
}

func TestScanCooldown(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0", Type: ecosystem.DependencyProd}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0", Type: ecosystem.DependencyProd}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "1.2.0", PublishedAt: time.Date(2026, 12, 7, 5, 30, 0, 0, time.UTC)},
				{Version: "1.1.0", PublishedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
			},
		},
		policy: releaseAge(cooldownDays, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown {
		t.Fatalf("status = %q, want cooldown", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonReleaseAgePolicy {
		t.Errorf("reason_code = %q", pkg.ReasonCode)
	}
	if pkg.Latest != "1.2.0" {
		t.Errorf("latest = %q", pkg.Latest)
	}
	if pkg.Target == nil || *pkg.Target != "1.1.0" {
		t.Errorf("target = %v, want 1.1.0", pkg.Target)
	}
	if pkg.NextAction.Type != render.NextActionWait {
		t.Errorf("next action = %q, want wait", pkg.NextAction.Type)
	}
	if pkg.NextAction.AvailableOn != "2026-12-14" {
		t.Errorf("available_on = %q", pkg.NextAction.AvailableOn)
	}
	if pkg.NextAction.Note != "Installable today: 1.1.0." {
		t.Errorf("note = %q", pkg.NextAction.Note)
	}
	if doc.Summary.Cooldown != 1 {
		t.Errorf("summary cooldown = %d", doc.Summary.Cooldown)
	}
	if len(doc.Policies) != 1 || doc.Policies[0].MinReleaseAge != "168h" {
		t.Errorf("policies = %+v", doc.Policies)
	}
}

func TestScanCooldownWithoutInstallableTarget(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}},
		},
		policy: releaseAge(cooldownDays, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown {
		t.Fatalf("status = %q, want cooldown", pkg.Status)
	}
	if pkg.Target != nil {
		t.Errorf("target = %v, want nil", *pkg.Target)
	}
	if pkg.NextAction.Note != "No newer version is installable yet." {
		t.Errorf("note = %q", pkg.NextAction.Note)
	}
}

func TestScanCooldownBlockDisabledIsAdvisory(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}},
		},
		policy: releaseAge(cooldownDays, false),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q, want available", pkg.Status)
	}
	if len(doc.Policies) != 0 {
		t.Errorf("policies = %+v, want none for a non-blocking gate", doc.Policies)
	}
	if !hasWarning(pkg, "cooldown_not_blocking") {
		t.Errorf("warnings = %+v, want cooldown_not_blocking", pkg.Warnings)
	}
}

func TestScanCooldownIgnorePattern(t *testing.T) {
	policy := releaseAge(cooldownDays, true)
	policy.Ignore = []ecosystem.IgnoreRule{{Pattern: "vendor/*"}}
	policy.Excludes = []string{"vendor/*"}
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}},
		},
		policy: policy,
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q, want available", pkg.Status)
	}
	if hasWarning(pkg, "cooldown_not_blocking") {
		t.Errorf("ignored package reported a cooldown warning: %+v", pkg.Warnings)
	}
}

func TestScanCooldownIgnoreConstraint(t *testing.T) {
	for _, tc := range []struct {
		constraint string
		want       render.Status
	}{
		{"^1.0", render.StatusAvailable},
		{"^2.0", render.StatusCooldown},
	} {
		policy := releaseAge(cooldownDays, true)
		policy.Ignore = []ecosystem.IgnoreRule{{Pattern: "vendor/pkg", Constraint: tc.constraint}}
		eco := &fakeEcosystem{
			graph: ecosystem.Graph{
				Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
				Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
			},
			releases: map[string][]ecosystem.Release{
				"vendor/pkg": {{Version: "1.1.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}},
			},
			policy: policy,
		}
		doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
		if got := doc.Packages[0].Status; got != tc.want {
			t.Errorf("ignore %s: status = %q, want %q", tc.constraint, got, tc.want)
		}
	}
}

func TestScanRuntimePHPBlocked(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:        []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages:      []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
			Platform:      map[string]ecosystem.Platform{"php": {Version: "8.0.0", Source: "config.platform.php"}},
			PlatformKnown: true,
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Requires: map[string]string{"php": "^8.1"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked {
		t.Fatalf("status = %q, want blocked", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonRuntimePHP {
		t.Errorf("reason_code = %q", pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Type != render.BlockerRuntime || pkg.Blockers[0].Package != "php" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
}

func TestScanRuntimeExtensionMissing(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:        []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages:      []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
			Platform:      map[string]ecosystem.Platform{"php": {Version: "8.3.0", Source: "php binary"}},
			PlatformKnown: true,
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Requires: map[string]string{"ext-gd": "*"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonRuntimePHP {
		t.Fatalf("status = %q reason = %q, want blocked runtime_php", pkg.Status, pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Package != "ext-gd" || pkg.Blockers[0].Version != "" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
}

func TestScanRuntimeAssumedPlatform(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
			},
			Platform: map[string]ecosystem.Platform{
				"php": {Version: "8.0.0", Source: "composer.json require.php", Assumed: true},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Requires: map[string]string{"php": ">=8.1"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked {
		t.Fatalf("status = %q, want blocked", pkg.Status)
	}
	if !strings.Contains(pkg.Reason, "assumed") {
		t.Errorf("reason = %q, want assumed marker", pkg.Reason)
	}
}

func TestScanTransitiveCooldown(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "vendor/sub", Version: "1.0.0"},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0", Requires: map[string]string{"vendor/sub": "^2.0"}}},
			"vendor/sub": {{Version: "2.1.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}},
		},
		policy: releaseAge(cooldownDays, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown {
		t.Fatalf("status = %q, want cooldown", pkg.Status)
	}
	if pkg.ReasonCode != render.ReasonReleaseAgePolicyTransitive {
		t.Errorf("reason_code = %q", pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Package != "vendor/sub" || pkg.Blockers[0].Version != "2.1.0" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
	if pkg.NextAction.AvailableOn != "2026-12-14" {
		t.Errorf("available_on = %q", pkg.NextAction.AvailableOn)
	}
}

func TestScanTransitiveDependencyCoUpdates(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "vendor/sub", Version: "1.0.0"},
			},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0", Requires: map[string]string{"vendor/sub": "^2.0"}}},
			"vendor/sub": {
				{Version: "2.1.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)},
				{Version: "2.0.0", PublishedAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)},
			},
		},
		policy: releaseAge(cooldownDays, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q reason = %q, want available", pkg.Status, pkg.ReasonCode)
	}
	if pkg.NextAction.Command != "composer update vendor/pkg -W" {
		t.Errorf("command = %q, want -W", pkg.NextAction.Command)
	}
}

func TestScanAbandonedBlocked(t *testing.T) {
	policy := releaseAge(0, false)
	policy.Abandoned = true
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Abandoned: true, Replacement: "vendor/next"}},
		},
		policy: policy,
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonAbandoned {
		t.Fatalf("status = %q reason = %q, want blocked abandoned", pkg.Status, pkg.ReasonCode)
	}
	if !strings.Contains(pkg.Reason, "vendor/next") {
		t.Errorf("reason = %q", pkg.Reason)
	}
}

func TestScanRecentReleaseWarning(t *testing.T) {
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", PublishedAt: time.Date(2026, 12, 6, 5, 30, 0, 0, time.UTC)}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q", pkg.Status)
	}
	if !hasWarning(pkg, "recent_release") {
		t.Errorf("warnings = %+v, want recent_release", pkg.Warnings)
	}
}

func TestScanPolicyParseErrorMakesUnknown(t *testing.T) {
	policy := releaseAge(cooldownDays, true)
	policy.Err = `config.policy.cooldown.period: unknown unit "d"`
	eco := &fakeEcosystem{
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "1.1.0"}}},
		policy:   policy,
	}
	doc := scanFake(t, eco, Options{IncludeDev: true})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusUnknown || pkg.ReasonCode != render.ReasonReleaseAgePolicy {
		t.Fatalf("status = %q reason = %q, want unknown release_age_policy", pkg.Status, pkg.ReasonCode)
	}
	found := false
	for _, note := range doc.Notes {
		if note.Code == "invalid_release_age_policy" {
			found = true
		}
	}
	if !found {
		t.Errorf("notes = %+v, want invalid_release_age_policy", doc.Notes)
	}
}

func TestWildcardMatch(t *testing.T) {
	tests := []struct {
		pattern, name string
		want          bool
	}{
		{"vendor/*", "vendor/pkg", true},
		{"vendor/*", "other/pkg", false},
		{"*", "vendor/pkg", true},
		{"vendor/?kg", "vendor/pkg", true},
		{"vendor/pkg", "vendor/pkg", true},
		{"vendor/pkg", "vendor/pkg-extra", false},
		{"acme/*/plugin", "acme/foo/plugin", true},
	}
	for _, tc := range tests {
		if got := wildcardMatch(tc.pattern, tc.name); got != tc.want {
			t.Errorf("wildcardMatch(%q, %q) = %v, want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{7 * 24 * time.Hour, "1 week"},
		{3 * 24 * time.Hour, "3 days"},
		{2 * time.Hour, "2 hours"},
		{90 * time.Minute, "90 minutes"},
		{time.Second, "1 second"},
	}
	for _, tc := range tests {
		if got := humanDuration(tc.d); got != tc.want {
			t.Errorf("humanDuration(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func hasWarning(pkg render.Package, code string) bool {
	for _, warning := range pkg.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

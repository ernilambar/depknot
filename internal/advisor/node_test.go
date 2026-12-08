package advisor

import (
	"strings"
	"testing"
	"time"

	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/render"
)

func nodeGraph(direct ecosystem.DirectDependency, packages ...ecosystem.Locked) ecosystem.Graph {
	return ecosystem.Graph{
		Direct:   []ecosystem.DirectDependency{direct},
		Packages: packages,
		Manager:  "npm",
	}
}

func TestScanNodeAvailable(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0", Type: ecosystem.DependencyProd},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable || pkg.Ecosystem != render.EcosystemNPM {
		t.Fatalf("pkg = %+v", pkg)
	}
	if pkg.Manifest != "package.json" {
		t.Errorf("manifest = %q", pkg.Manifest)
	}
	if pkg.Target == nil || *pkg.Target != "1.1.0" {
		t.Errorf("target = %v", pkg.Target)
	}
	if pkg.NextAction.Command != "npm update vendor/pkg" {
		t.Errorf("command = %q", pkg.NextAction.Command)
	}
}

func TestScanNodeNeedsConstraintChange(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "1.0.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "2.0.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	if doc.Packages[0].Status != render.StatusNeedsConstraintChange {
		t.Errorf("status = %q", doc.Packages[0].Status)
	}
}

func TestScanNodePrereleaseIgnored(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0-beta.1"}, {Version: "1.0.1"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	if doc.Packages[0].Latest != "1.0.1" {
		t.Errorf("latest = %q, want 1.0.1", doc.Packages[0].Latest)
	}
}

func TestScanNodePeerBlocked(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: ecosystem.Graph{
			Direct:       []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages:     []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}, {Name: "react", Version: "18.2.0"}},
			Manager:      "npm",
			PeerBlocking: true,
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0", Peers: map[string]string{"react": "^19.0.0"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonPeerConflict {
		t.Fatalf("status = %q reason = %q", pkg.Status, pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Type != render.BlockerPeer || pkg.Blockers[0].Package != "react" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
}

func TestScanNodePeerWarnsWhenNotStrict(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: ecosystem.Graph{
			Direct:   []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages: []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}, {Name: "react", Version: "18.2.0"}},
			Manager:  "pnpm",
		},
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "2.0.0", Peers: map[string]string{"react": "^19.0.0"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable {
		t.Fatalf("status = %q", pkg.Status)
	}
	if !hasWarning(pkg, "peer_conflict") {
		t.Errorf("warnings = %+v", pkg.Warnings)
	}
	if pkg.NextAction.Command != "pnpm update vendor/pkg" {
		t.Errorf("command = %q", pkg.NextAction.Command)
	}
}

func TestScanNodePeerFromLockedPackage(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: ecosystem.Graph{
			Direct: []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^2.0"}},
			Packages: []ecosystem.Locked{
				{Name: "vendor/pkg", Version: "1.0.0"},
				{Name: "plugin", Version: "1.0.0", Peers: map[string]string{"vendor/pkg": "^1.0"}},
			},
			Manager:      "npm",
			PeerBlocking: true,
		},
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "2.0.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonPeerConflict {
		t.Fatalf("status = %q reason = %q", pkg.Status, pkg.ReasonCode)
	}
	if len(pkg.Blockers) != 1 || pkg.Blockers[0].Package != "plugin" {
		t.Errorf("blockers = %+v", pkg.Blockers)
	}
}

func TestScanNodeEngineMismatch(t *testing.T) {
	base := ecosystem.Graph{
		Direct:        []ecosystem.DirectDependency{{Name: "vendor/pkg", Constraint: "^1.0"}},
		Packages:      []ecosystem.Locked{{Name: "vendor/pkg", Version: "1.0.0"}},
		Manager:       "npm",
		Platform:      map[string]ecosystem.Platform{"node": {Version: "18.0.0", Source: "node binary"}},
		PlatformKnown: true,
	}
	releases := map[string][]ecosystem.Release{
		"vendor/pkg": {{Version: "1.1.0", Engines: map[string]string{"node": ">=20"}}},
	}
	eco := &fakeEcosystem{name: "npm", graph: base, releases: releases}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable || !hasWarning(pkg, "engine_mismatch") {
		t.Fatalf("status = %q warnings = %+v", pkg.Status, pkg.Warnings)
	}

	base.EngineStrict = true
	eco = &fakeEcosystem{name: "npm", graph: base, releases: releases}
	doc = scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg = doc.Packages[0]
	if pkg.Status != render.StatusBlocked || pkg.ReasonCode != render.ReasonRuntimeNode {
		t.Fatalf("status = %q reason = %q", pkg.Status, pkg.ReasonCode)
	}
}

func TestScanNodeEngineUnknown(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {{Version: "1.1.0", Engines: map[string]string{"node": ">=20"}}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusAvailable || !hasWarning(pkg, "runtime_unknown") {
		t.Fatalf("status = %q warnings = %+v", pkg.Status, pkg.Warnings)
	}
}

func TestScanNodeCooldown(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "1.2.0", PublishedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)},
				{Version: "1.1.0", PublishedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
			},
		},
		policy: releaseAge(7*24*time.Hour, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown {
		t.Fatalf("status = %q", pkg.Status)
	}
	if pkg.Target == nil || *pkg.Target != "1.1.0" {
		t.Errorf("target = %v", pkg.Target)
	}
	if pkg.NextAction.AvailableOn != "2026-12-14" {
		t.Errorf("available_on = %q", pkg.NextAction.AvailableOn)
	}
}

func TestScanNodeAliasUsesRegistryName(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{
				Name:         "prettier",
				Constraint:   "^3.0.0",
				RegistryName: "wp-prettier",
			},
			ecosystem.Locked{Name: "wp-prettier", Version: "3.9.6"},
		),
		releases: map[string][]ecosystem.Release{
			"wp-prettier": {{Version: "3.9.7"}},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Name != "prettier" {
		t.Errorf("name = %q", pkg.Name)
	}
	if pkg.Installed != "3.9.6" || pkg.Latest != "3.9.7" {
		t.Errorf("installed = %q latest = %q", pkg.Installed, pkg.Latest)
	}
	if !strings.Contains(pkg.NextAction.Command, "npm update prettier") {
		t.Errorf("command = %q", pkg.NextAction.Command)
	}
}

func TestScanNodeCutoff(t *testing.T) {
	policy := releaseAge(0, true)
	policy.Cutoff = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	policy.Enforced = true
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "1.2.0", PublishedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)},
				{Version: "1.1.0", PublishedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
			},
		},
		policy: policy,
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown {
		t.Fatalf("status = %q", pkg.Status)
	}
	if pkg.Target == nil || *pkg.Target != "1.1.0" {
		t.Errorf("target = %v", pkg.Target)
	}
	if pkg.NextAction.Type != render.NextActionNone {
		t.Errorf("next action = %q, want none for a cutoff policy", pkg.NextAction.Type)
	}
}

func TestScanNodeSkipsDeprecatedVersions(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "1.1.0", Deprecated: "no longer maintained"},
				{Version: "1.0.1"},
				{Version: "1.0.0", Deprecated: "old"},
			},
		},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Latest != "1.0.1" {
		t.Errorf("latest = %q, want 1.0.1", pkg.Latest)
	}
	if !hasWarning(pkg, "deprecated") {
		t.Errorf("warnings = %+v, want installed deprecation", pkg.Warnings)
	}
}

func TestScanReportsManagerWarning(t *testing.T) {
	eco := &fakeEcosystem{
		name:    "npm",
		warning: "Both package-lock.json and pnpm-lock.yaml are present; using pnpm-lock.yaml.",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "1.0.0"},
		),
		releases: map[string][]ecosystem.Release{"vendor/pkg": {{Version: "1.0.0"}}},
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	found := false
	for _, note := range doc.Notes {
		if note.Code == "manager_selection" {
			found = true
		}
	}
	if !found {
		t.Errorf("notes = %+v, want manager_selection", doc.Notes)
	}
}

func TestScanNodeOutsideConstraintInsideCooldown(t *testing.T) {
	eco := &fakeEcosystem{
		name: "npm",
		graph: nodeGraph(
			ecosystem.DirectDependency{Name: "vendor/pkg", Constraint: "^2.1.0"},
			ecosystem.Locked{Name: "vendor/pkg", Version: "2.1.0"},
		),
		releases: map[string][]ecosystem.Release{
			"vendor/pkg": {
				{Version: "3.0.0", PublishedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)},
				{Version: "2.1.0", PublishedAt: time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC)},
			},
		},
		policy: releaseAge(7*24*time.Hour, true),
	}
	doc := scanFake(t, eco, Options{IncludeDev: true, WarnNewerThan: time.Hour})
	pkg := doc.Packages[0]
	if pkg.Status != render.StatusCooldown || pkg.ReasonCode != render.ReasonReleaseAgePolicy {
		t.Fatalf("status = %q reason = %q, want cooldown", pkg.Status, pkg.ReasonCode)
	}
	if !strings.Contains(pkg.Reason, "outside the current constraint") {
		t.Errorf("reason = %q", pkg.Reason)
	}
	if pkg.NextAction.AvailableOn != "2026-12-13" {
		t.Errorf("available_on = %q", pkg.NextAction.AvailableOn)
	}
	if len(doc.Summary.SuggestedCommands) != 0 {
		t.Errorf("suggested = %v", doc.Summary.SuggestedCommands)
	}
}

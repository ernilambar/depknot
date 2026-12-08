package render

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWriteTableCooldownRow(t *testing.T) {
	target := "1.1.0"
	pkg := NewPackage()
	pkg.Name = "vendor/pkg"
	pkg.Ecosystem = EcosystemComposer
	pkg.Manifest = "composer.json"
	pkg.Installed = "1.0.0"
	pkg.Latest = "1.2.0"
	pkg.Target = &target
	pkg.Bump = BumpMinor
	pkg.Status = StatusCooldown
	pkg.ReasonCode = ReasonReleaseAgePolicy
	pkg.Reason = "Released 1 day ago; the 1 week cooldown policy blocks it until 2026-12-14."
	pkg.NextAction = NextAction{
		Type:        NextActionWait,
		AvailableOn: "2026-12-14",
		Note:        "Installable today: 1.1.0.",
	}

	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	doc.Packages = []Package{pkg}
	doc.Summary.Cooldown = 1
	doc.Policies = []Policy{{
		Ecosystem:     "composer",
		Manager:       "composer",
		MinReleaseAge: "168h",
		Source:        "composer.json: config.policy.cooldown.period",
		Excludes:      []string{},
	}}

	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"(cooldown 168h, from composer.json: config.policy.cooldown.period)",
		"⏳",
		"available on 2026-12-14",
		"highest installable: 1.1.0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, pkg.Reason) {
		t.Errorf("cooldown row duplicated the JSON reason:\n%s", out)
	}
	if strings.Contains(out, "All up to date") {
		t.Error("cooldown reported as all up to date")
	}
}

func TestWriteTablePolicyNoteWithoutPackage(t *testing.T) {
	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	doc.Notes = []Note{{Code: "policy_blocking_disabled", Message: "COMPOSER_NO_BLOCKING is set."}}
	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	if !strings.Contains(buf.String(), "  - COMPOSER_NO_BLOCKING is set.\n") {
		t.Errorf("policy note rendered with an empty package prefix:\n%s", buf.String())
	}
}

func TestWriteTableNodePolicySuffix(t *testing.T) {
	pkg := NewPackage()
	pkg.Name = "vite"
	pkg.Ecosystem = EcosystemNPM
	pkg.Manifest = "package.json"
	pkg.Installed = "8.3.5"
	pkg.Latest = "8.4.1"
	pkg.Bump = BumpMinor
	pkg.Status = StatusCooldown
	pkg.ReasonCode = ReasonReleaseAgePolicy
	pkg.Reason = "Released 1 day ago; the cooldown policy (1 week) blocks it until 2026-12-09."
	pkg.NextAction = NextAction{Type: NextActionWait, AvailableOn: "2026-12-09"}

	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	doc.Packages = []Package{pkg}
	doc.Policies = []Policy{{
		Ecosystem:     "npm",
		Manager:       "pnpm",
		MinReleaseAge: "168h",
		Source:        "pnpm-workspace.yaml: minimumReleaseAge 10080",
		Excludes:      []string{},
	}}

	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "(cooldown 168h, from pnpm-workspace.yaml: minimumReleaseAge 10080)") {
		t.Errorf("missing npm policy suffix:\n%s", out)
	}
	if !strings.Contains(out, "available on 2026-12-09") {
		t.Errorf("missing available date:\n%s", out)
	}
}

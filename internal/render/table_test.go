package render

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWriteTableReportsBlockedPackage(t *testing.T) {
	target := "1.9.0"
	pkg := NewPackage()
	pkg.Name = "vendor/pkg"
	pkg.Ecosystem = EcosystemComposer
	pkg.Manifest = "composer.json"
	pkg.DependencyType = DependencyDev
	pkg.Installed = "1.5.0"
	pkg.Latest = "2.0.0"
	pkg.Target = &target
	pkg.Bump = BumpMajor
	pkg.Status = StatusBlocked
	pkg.ReasonCode = ReasonDirectConflict
	pkg.Reason = "vendor/other 1.0.0 requires vendor/pkg ^1.0."
	pkg.Blockers = []Blocker{{Type: BlockerDirect, Package: "vendor/other", Version: "1.0.0", Constraint: "^1.0"}}

	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	doc.Packages = []Package{pkg}
	doc.Summary.Blocked = 1
	doc.Lockfiles = []string{"composer.lock", "pnpm-lock.yaml"}
	doc.Elapsed = 2400 * time.Millisecond

	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"composer.lock, pnpm-lock.yaml", "2.4s", "composer.json", "⛔", "vendor/pkg", "1.5.0 → 2.0.0", "highest installable: 1.9.0", "vendor/other 1.0.0 requires"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "All up to date") {
		t.Error("blocked package reported as all up to date")
	}
}

func TestWriteTableCondensesByDefault(t *testing.T) {
	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	runtime := Warning{Code: "runtime_unknown", Message: "Local PHP runtime was not inspected; php requirements were not checked."}
	for _, name := range []string{"vendor/a", "vendor/b"} {
		pkg := NewPackage()
		pkg.Name = name
		pkg.Ecosystem = EcosystemComposer
		pkg.Manifest = "composer.json"
		pkg.Installed = "1.0.0"
		pkg.Latest = "1.1.0"
		pkg.Bump = BumpMinor
		pkg.Status = StatusAvailable
		pkg.Warnings = []Warning{runtime, {Code: "peer_dependencies", Message: "Peer dependencies of 1.1.0: react ^18.0.0."}}
		doc.Packages = append(doc.Packages, pkg)
	}
	current := NewPackage()
	current.Name = "vendor/current"
	current.Manifest = "composer.json"
	current.Installed = "2.0.0"
	current.Latest = "2.0.0"
	current.Bump = BumpNone
	current.Status = StatusAvailable
	current.Warnings = []Warning{runtime}
	doc.Packages = append(doc.Packages, current)
	doc.Notes = []Note{
		{Code: "dev_branch", Package: "vendor/x", Message: "Pinned to dev-main (untagged branch)."},
		{Code: "dev_branch", Package: "vendor/y", Message: "Pinned to dev-main (untagged branch)."},
		{Code: "composer_plugin", Package: "vendor/a", Message: "Composer plugin; review plugin compatibility before updating."},
		{Code: "composer_plugin", Package: "vendor/b", Message: "Composer plugin; review plugin compatibility before updating."},
	}
	doc.Summary.SuggestedCommands = []string{"composer update vendor/a", "composer update vendor/b"}

	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"2 updatable · 1 up to date · 2 skipped",
		"vendor/a  1.0.0 → 1.1.0  minor",
		"vendor/a, vendor/b: Composer plugin;",
		"2 packages on dev branches or commits",
		"composer update vendor/a vendor/b",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"vendor/current", "Peer dependencies", "vendor/x"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("default output contains %q:\n%s", unwanted, out)
		}
	}
	if n := strings.Count(out, runtime.Message); n != 1 {
		t.Errorf("runtime warning printed %d times, want 1:\n%s", n, out)
	}

	buf.Reset()
	if err := WriteTable(&buf, doc, true); err != nil {
		t.Fatalf("WriteTable all: %v", err)
	}
	out = buf.String()
	for _, want := range []string{"vendor/current", "Peer dependencies", "vendor/x: Pinned to dev-main"} {
		if !strings.Contains(out, want) {
			t.Errorf("--verbose output missing %q:\n%s", want, out)
		}
	}
}

func TestMergeCommandsKeepsGoVersions(t *testing.T) {
	got := mergeCommands([]string{
		"go get example.com/a@v1.2.0",
		"go get example.com/b@v2.0.0",
		"npm update vendor/pkg",
		"composer update vendor/a",
		"run something else",
	})
	want := "go get example.com/a@v1.2.0 example.com/b@v2.0.0|npm update vendor/pkg|composer update vendor/a|run something else"
	if joined := strings.Join(got, "|"); joined != want {
		t.Errorf("mergeCommands = %q, want %q", joined, want)
	}
}

func TestWriteTableAllUpToDate(t *testing.T) {
	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	pkg := NewPackage()
	pkg.Name = "vendor/pkg"
	pkg.Manifest = "composer.json"
	pkg.Installed = "1.0.0"
	pkg.Latest = "1.0.0"
	pkg.Status = StatusAvailable
	pkg.Bump = BumpNone
	pkg.ReasonCode = ReasonFitsConstraint
	doc.Packages = []Package{pkg}
	doc.Summary.Available = 1

	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	if !strings.Contains(buf.String(), "All up to date.") {
		t.Errorf("output missing all-up-to-date notice:\n%s", buf.String())
	}
}

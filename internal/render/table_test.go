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

func TestWriteTableCapsRows(t *testing.T) {
	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	for i := range 25 {
		pkg := NewPackage()
		pkg.Name = "vendor/pkg" + string(rune('a'+i))
		pkg.Manifest = "composer.json"
		pkg.Installed = "1.0.0"
		pkg.Latest = "1.0.0"
		pkg.Status = StatusAvailable
		pkg.ReasonCode = ReasonFitsConstraint
		doc.Packages = append(doc.Packages, pkg)
	}
	var buf bytes.Buffer
	if err := WriteTable(&buf, doc, false); err != nil {
		t.Fatalf("WriteTable: %v", err)
	}
	if !strings.Contains(buf.String(), "+5 more") {
		t.Errorf("output missing row cap notice:\n%s", buf.String())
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

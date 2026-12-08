package render

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestWriteJSONGolden(t *testing.T) {
	var got bytes.Buffer
	if err := WriteJSON(&got, exampleDocument()); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	want, err := os.ReadFile("../../testdata/render/document.json")
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("JSON output changed; update testdata/render/document.json deliberately.\n--- got ---\n%s\n--- want ---\n%s", got.Bytes(), want)
	}
}

func TestNewDocumentUsesEmptyArrays(t *testing.T) {
	data, err := json.Marshal(NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC)))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	for _, key := range []string{"policies", "packages", "notes", "errors"} {
		value, ok := doc[key].([]any)
		if !ok || len(value) != 0 {
			t.Errorf("%q = %v, want empty array", key, doc[key])
		}
	}
	summary, ok := doc["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary = %T, want object", doc["summary"])
	}
	commands, ok := summary["suggested_commands"].([]any)
	if !ok || len(commands) != 0 {
		t.Errorf("suggested_commands = %v, want empty array", summary["suggested_commands"])
	}
}

func TestSchemaHasNoSafeField(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteJSON(&buf, exampleDocument()); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if strings.Contains(buf.String(), `"safe"`) {
		t.Error("schema contains a safe field")
	}
}

func exampleDocument() Document {
	doc := NewDocument(time.Date(2026, 12, 8, 5, 30, 0, 0, time.UTC))
	doc.Summary = Summary{
		Available:             3,
		Cooldown:              1,
		NeedsConstraintChange: 1,
		Blocked:               1,
		Unknown:               0,
		SuggestedCommands:     []string{"composer update phpcompatibility/phpcompatibility-wp"},
	}
	doc.Policies = []Policy{{
		Ecosystem:     "npm",
		Manager:       "pnpm",
		MinReleaseAge: "72h",
		Source:        "pnpm-workspace.yaml",
		Excludes:      []string{},
	}}
	pkg := NewPackage()
	pkg.Name = "slevomat/coding-standard"
	pkg.Ecosystem = EcosystemComposer
	pkg.Manifest = "composer.json"
	pkg.DependencyType = DependencyDev
	pkg.Installed = "8.22.1"
	pkg.Latest = "8.32.0"
	pkg.Bump = BumpMinor
	pkg.Status = StatusBlocked
	pkg.ReasonCode = ReasonSharedDependencyConflict
	pkg.Reason = "8.23+ needs squizlabs/php_codesniffer ^4; wp-coding-standards/wpcs 3.4.0 requires ^3.13."
	pkg.Blockers = []Blocker{{
		Type:       BlockerSharedDependency,
		Package:    "wp-coding-standards/wpcs",
		Version:    "3.4.0",
		Via:        "squizlabs/php_codesniffer",
		Constraint: "^3.13",
	}}
	pkg.NextAction = NextAction{
		Type: NextActionNone,
		Note: "Unblocks when wpcs supports PHP_CodeSniffer 4.",
	}
	doc.Packages = []Package{pkg}
	doc.Notes = []Note{{
		Code:    "commit_pin",
		Package: "php-parallel-lint/php-parallel-lint",
		Message: "Pinned to dev-develop#186aee3 (untagged commit).",
	}}
	return doc
}

package constraint

import (
	"errors"
	"testing"
)

func TestNPMConstraintMatches(t *testing.T) {
	tests := []struct {
		expr, version string
		want          bool
	}{
		{"*", "1.2.3", true},
		{"*", "1.2.3-beta", false},
		{"1", "1.9.9", true},
		{"1", "2.0.0", false},
		{"1.2", "1.2.9", true},
		{"1.2", "1.3.0", false},
		{"=1.2", "1.2.9", true},
		{"1.2.3", "1.2.3", true},
		{"1.2.3", "1.2.4", false},
		{"1.2.x", "1.2.9", true},
		{"1.2.x", "1.3.0", false},
		{"1.x", "1.9.0", true},
		{"1.x", "2.0.0", false},
		{"^1.2.3", "1.9.0", true},
		{"^1.2.3", "2.0.0", false},
		{"^1.2.3", "1.2.2", false},
		{"^0.2.3", "0.2.9", true},
		{"^0.2.3", "0.3.0", false},
		{"^0.0.3", "0.0.3", true},
		{"^0.0.3", "0.0.4", false},
		{"^0.0", "0.0.9", true},
		{"^0.0", "0.1.0", false},
		{"^0", "0.9.0", true},
		{"^0", "1.0.0", false},
		{"~1.2.3", "1.2.9", true},
		{"~1.2.3", "1.3.0", false},
		{"~1.2", "1.2.9", true},
		{"~1", "1.9.9", true},
		{"~1", "2.0.0", false},
		{">=1.0.0 <2.0.0", "1.9.9", true},
		{">=1.0.0 <2.0.0", "2.0.0", false},
		{">=1.0.0, <2.0.0", "1.5.0", true},
		{">=1.0.0 <2.0.0 || >=3.0.0", "3.1.0", true},
		{"1.2.3 - 2.3.4", "2.3.4", true},
		{"1.2.3 - 2.3.4", "2.3.5", false},
		{"1.2.3 - 2.3", "2.3.9", true},
		{"1.2.3 - 2.3", "2.4.0", false},
		{"1.2 - 2", "2.9.9", true},
		{"^1.2.3-beta.1", "1.2.3-beta.2", true},
		{"^1.2.3-beta.1", "1.2.4-beta.1", false},
		{"^1.2.3-beta.1", "1.2.4", true},
	}
	for _, tc := range tests {
		c, err := ParseNPM(tc.expr)
		if err != nil {
			t.Errorf("ParseNPM(%q): %v", tc.expr, err)
			continue
		}
		v, err := ParseVersion(tc.version)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.version, err)
		}
		if got := c.Matches(v); got != tc.want {
			t.Errorf("ParseNPM(%q).Matches(%q) = %v, want %v", tc.expr, tc.version, got, tc.want)
		}
	}
}

func TestNPMConstraintRejects(t *testing.T) {
	invalid := []string{
		"latest",
		"^",
		">=",
		"1.2.3.",
		"1.2.3 ||",
		"1.*.3",
		"1.2.3@dev",
		"1.2.3 - ",
		">=1.2.x",
		"^1.2.x",
	}
	for _, input := range invalid {
		if _, err := ParseNPM(input); err == nil {
			t.Errorf("ParseNPM(%q) succeeded, want error", input)
		}
	}
}

func TestComposerConstraintMatches(t *testing.T) {
	tests := []struct {
		expr, version string
		want          bool
	}{
		{"*", "1.0.0", true},
		{"^8.22", "8.31.1", true},
		{"^8.22", "9.0.0", false},
		{"~1.2", "1.9.9", true},
		{"~1.2", "2.0.0", false},
		{"~1.2.3", "1.2.9", true},
		{"~1.2.3", "1.3.0", false},
		{"1.2", "1.2.0", true},
		{"1.2", "1.2.5", false},
		{"=1.2", "1.2.0", true},
		{"1.2.*", "1.2.5", true},
		{"1.2.*", "1.3.0", false},
		{"1.*", "1.9.0", true},
		{"1.*", "2.0.0", false},
		{">=8.0 <9.0", "8.9.0", true},
		{">=8.0 <9.0", "9.0.0", false},
		{"^1.0 | ^2.0", "2.5.0", true},
		{"^1.0 | ^2.0", "3.0.0", false},
		{"^1.0 || ^2.0", "1.5.0", true},
		{"1.0.0 - 2.0", "2.0.9", true},
		{"1.0.0 - 2.0", "2.1.0", false},
		{"1.0.0 - 2.1.0", "2.1.0", true},
		{"1.0.0 - 2.1.0", "2.1.1", false},
		{"!=1.2.3", "1.2.4", true},
		{"!=1.2.3", "1.2.3", false},
		{"v1.2.3", "1.2.3", true},
		{"1.0.0.4", "1.0.0.4", true},
		{"1.0.0.4", "1.0.0.5", false},
		{"^1.0@dev", "1.5.0-beta", true},
		{"^10.0", "10.0.0-alpha3", true},
		{"^10.0", "11.0.0-alpha1", false},
		{">=1.0", "1.0.0-beta", true},
		{"<2.0", "2.0.0-beta", false},
		{"1.2.*", "1.2.0-RC1", true},
		{"1.2.*", "1.3.0-alpha", false},
		{"1.0.0 - 2.1.0", "2.1.0-beta", true},
	}
	for _, tc := range tests {
		c, err := ParseComposer(tc.expr)
		if err != nil {
			t.Errorf("ParseComposer(%q): %v", tc.expr, err)
			continue
		}
		v, err := ParseVersion(tc.version)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.version, err)
		}
		if got := c.Matches(v); got != tc.want {
			t.Errorf("ParseComposer(%q).Matches(%q) = %v, want %v", tc.expr, tc.version, got, tc.want)
		}
	}
}

func TestComposerConstraintRejects(t *testing.T) {
	invalid := []string{
		"self.version",
		"dev-main as 1.0.0",
		"1.0@gamma",
		">=1.0#abc",
		"dev-main#",
		"~",
		"dev-main || ^1.0",
		"1.2.3.4.5!",
	}
	for _, input := range invalid {
		if _, err := ParseComposer(input); err == nil {
			t.Errorf("ParseComposer(%q) succeeded, want error", input)
		}
	}
}

func TestComposerBranch(t *testing.T) {
	c, err := ParseComposer("dev-develop#186aee3")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	if !c.IsBranch() {
		t.Fatal("IsBranch() = false, want true")
	}
	if got := c.BranchName(); got != "dev-develop" {
		t.Errorf("BranchName() = %q, want %q", got, "dev-develop")
	}
	if got := c.BranchCommit(); got != "186aee3" {
		t.Errorf("BranchCommit() = %q, want %q", got, "186aee3")
	}
	v, err := ParseVersion("1.0.0")
	if err != nil {
		t.Fatalf("ParseVersion: %v", err)
	}
	if c.Matches(v) {
		t.Error("branch constraint matched a tagged release")
	}

	for _, input := range []string{"1.x-dev", "dev-main", "v1.x-dev"} {
		c, err := ParseComposer(input)
		if err != nil {
			t.Errorf("ParseComposer(%q): %v", input, err)
			continue
		}
		if !c.IsBranch() {
			t.Errorf("ParseComposer(%q).IsBranch() = false, want true", input)
		}
	}
}

func TestComposerStability(t *testing.T) {
	c, err := ParseComposer("^1.0@beta")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	if got := c.Stability(); got != StabilityBeta {
		t.Errorf("Stability() = %v, want %v", got, StabilityBeta)
	}
	if !c.TargetsPrerelease() {
		t.Error("TargetsPrerelease() = false, want true for an @beta constraint")
	}
	c, err = ParseComposer("^1.2.3-beta.1")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	if !c.TargetsPrerelease() {
		t.Error("TargetsPrerelease() = false, want true for an explicit pre-release bound")
	}
	c, err = ParseComposer(">=1.0")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	if got := c.Stability(); got != StabilityStable {
		t.Errorf("default Stability() = %v, want stable", got)
	}
	if c.TargetsPrerelease() {
		t.Error("TargetsPrerelease() = true, want false for a stable constraint")
	}
}

func TestParseErrorType(t *testing.T) {
	_, err := ParseComposer("self.version")
	if err == nil {
		t.Fatal("ParseComposer succeeded, want error")
	}
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("error type = %T, want *ParseError", err)
	}
	if pe.Ecosystem != ecosystemComposer {
		t.Errorf("Ecosystem = %q, want %q", pe.Ecosystem, ecosystemComposer)
	}
}

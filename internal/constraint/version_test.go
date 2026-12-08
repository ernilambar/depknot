package constraint

import "testing"

func TestParseVersion(t *testing.T) {
	valid := []string{
		"1",
		"1.2",
		"1.2.3",
		"v1.2.3",
		"1.2.3-beta.1",
		"1.2.3-RC1",
		"1.2.3.4",
		"1.2.3+build.5",
		"1.2.3-stable",
	}
	for _, input := range valid {
		if _, err := ParseVersion(input); err != nil {
			t.Errorf("ParseVersion(%q) returned error: %v", input, err)
		}
	}

	invalid := []string{
		"",
		"1.",
		"1..2",
		"1.2.3-",
		"1.2.3+",
		"dev-main",
		"1.2.x",
		"latest",
	}
	for _, input := range invalid {
		if _, err := ParseVersion(input); err == nil {
			t.Errorf("ParseVersion(%q) succeeded, want error", input)
		}
	}
}

func TestVersionString(t *testing.T) {
	for _, input := range []string{"1.2.3", "v1.2.3", "1.2.3-beta.1"} {
		v, err := ParseVersion(input)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", input, err)
		}
		if got := v.String(); got != input {
			t.Errorf("String() = %q, want %q", got, input)
		}
	}
}

func TestCompare(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.1", -1},
		{"1.2", "1.2.0", 0},
		{"v1.2.3", "1.2.3", 0},
		{"1.2.3+build", "1.2.3", 0},
		{"1.2.3-stable", "1.2.3", 0},
		{"1.2.3.4", "1.2.3", 1},
		{"1.2.3-alpha", "1.2.3-beta", -1},
		{"1.2.3-rc.1", "1.2.3", -1},
		{"1.2.3-beta.2", "1.2.3-beta.10", -1},
		{"1.2.3-beta.2", "1.2.3-beta.2.1", -1},
		{"1.2.3-dev", "1.2.3-alpha", -1},
		{"1.2.3-p1", "1.2.3", 1},
		{"1.2.3-patch1", "1.2.3-p2", -1},
	}
	for _, tc := range tests {
		a, err := ParseVersion(tc.a)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.a, err)
		}
		b, err := ParseVersion(tc.b)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.b, err)
		}
		if got := Compare(a, b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestVersionStability(t *testing.T) {
	tests := map[string]Stability{
		"1.0.0":         StabilityStable,
		"1.0.0-p1":      StabilityStable,
		"1.0.0-dev":     StabilityDev,
		"1.0.0-alpha1":  StabilityAlpha,
		"1.0.0-a2":      StabilityAlpha,
		"1.0.0-beta2":   StabilityBeta,
		"1.0.0-b3":      StabilityBeta,
		"1.0.0-RC1":     StabilityRC,
		"1.0.0-preview": StabilityDev,
	}
	for input, want := range tests {
		version, err := ParseVersion(input)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", input, err)
		}
		if got := version.Stability(); got != want {
			t.Errorf("Stability(%q) = %v, want %v", input, got, want)
		}
	}
}

func TestParseStability(t *testing.T) {
	tests := map[string]Stability{
		"dev":    StabilityDev,
		"alpha":  StabilityAlpha,
		"a":      StabilityAlpha,
		"beta":   StabilityBeta,
		"b":      StabilityBeta,
		"RC":     StabilityRC,
		"stable": StabilityStable,
	}
	for input, want := range tests {
		got, err := ParseStability(input)
		if err != nil {
			t.Errorf("ParseStability(%q): %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("ParseStability(%q) = %v, want %v", input, got, want)
		}
	}
	if _, err := ParseStability("gamma"); err == nil {
		t.Error("ParseStability(\"gamma\") succeeded, want error")
	}
}

func TestParseBranchAlias(t *testing.T) {
	caret10, err := ParseComposer("^10.0")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	caret11, err := ParseComposer("^11.0")
	if err != nil {
		t.Fatalf("ParseComposer: %v", err)
	}
	for _, raw := range []string{"10.x-dev", "10.0.x-dev", "v10.2.x-dev", "10.3.1.x-dev"} {
		v, err := ParseBranchAlias(raw)
		if err != nil {
			t.Fatalf("ParseBranchAlias(%q): %v", raw, err)
		}
		if !caret10.Matches(v) {
			t.Errorf("^10.0 does not match %s", raw)
		}
		if caret11.Matches(v) {
			t.Errorf("^11.0 matches %s", raw)
		}
	}
	for _, raw := range []string{"dev-develop", "x-dev", "10.x", "10.x.1-dev", "1.2.3.4.x-dev", ""} {
		if _, err := ParseBranchAlias(raw); err == nil {
			t.Errorf("ParseBranchAlias(%q) succeeded, want error", raw)
		}
	}
}

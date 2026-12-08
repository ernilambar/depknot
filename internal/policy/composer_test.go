package policy

import (
	"encoding/json"
	"testing"
	"time"
)

func envFunc(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func parseConfig(t *testing.T, raw string, env map[string]string) Composer {
	t.Helper()
	if !json.Valid([]byte(raw)) {
		t.Fatalf("invalid test JSON: %s", raw)
	}
	return ParseComposer(json.RawMessage(raw), envFunc(env))
}

func TestParseComposerDefaults(t *testing.T) {
	got := parseConfig(t, `{}`, nil)
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if got.Cooldown.Duration != 0 || !got.Cooldown.Block || got.AbandonedBlock {
		t.Errorf("defaults = %+v", got)
	}
}

func TestParseComposerCooldown(t *testing.T) {
	got := parseConfig(t, `{
		"policy": {
			"cooldown": {
				"period": "7 days",
				"block": false,
				"ignore": ["vendor/one", "acme/*"]
			}
		}
	}`, nil)
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if got.Cooldown.Duration != 7*24*time.Hour {
		t.Errorf("duration = %s", got.Cooldown.Duration)
	}
	if got.Cooldown.Block {
		t.Error("block = true, want false")
	}
	if got.Cooldown.Source != "composer.json: config.policy.cooldown.period" {
		t.Errorf("source = %q", got.Cooldown.Source)
	}
	if len(got.Cooldown.Ignore) != 2 {
		t.Fatalf("ignore = %+v", got.Cooldown.Ignore)
	}
	if got.Cooldown.Ignore[0].Pattern != "acme/*" || got.Cooldown.Ignore[1].Pattern != "vendor/one" {
		t.Errorf("ignore order = %+v", got.Cooldown.Ignore)
	}
}

func TestParseComposerCooldownSeconds(t *testing.T) {
	got := parseConfig(t, `{"policy":{"cooldown":{"period":90}}}`, nil)
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if got.Cooldown.Duration != 90*time.Second {
		t.Errorf("duration = %s", got.Cooldown.Duration)
	}
}

func TestParseComposerIgnoreVariants(t *testing.T) {
	got := parseConfig(t, `{
		"policy": {
			"cooldown": {
				"period": "1 day",
				"ignore": {
					"vendor/reason": "Assessed.",
					"vendor/detail": {"constraint": "^2.0", "reason": "v2 patched."},
					"vendor/list": [
						{"constraint": "^1.0", "on-audit": false},
						{"constraint": "^2.0", "reason": "patched"}
					],
					"vendor/audit": {"on-block": false, "reason": "report only"}
				}
			}
		}
	}`, nil)
	if got.Err != "" {
		t.Fatalf("Err = %q", got.Err)
	}
	if len(got.Cooldown.Ignore) != 4 {
		t.Fatalf("ignore = %+v, want 4 rules", got.Cooldown.Ignore)
	}
	var listConstraints []string
	for _, rule := range got.Cooldown.Ignore {
		if rule.Pattern == "vendor/audit" {
			t.Errorf("on-block:false rule should not ignore blocking: %+v", rule)
		}
		if rule.Pattern == "vendor/list" {
			listConstraints = append(listConstraints, rule.Constraint)
		}
	}
	if len(listConstraints) != 2 || listConstraints[0] != "^1.0" || listConstraints[1] != "^2.0" {
		t.Errorf("vendor/list constraints = %v", listConstraints)
	}
	if got.Cooldown.Ignore[0].Pattern != "vendor/detail" || got.Cooldown.Ignore[0].Reason != "v2 patched." {
		t.Errorf("first rule = %+v", got.Cooldown.Ignore[0])
	}
}

func TestParseComposerInvalidIgnoreConstraint(t *testing.T) {
	got := parseConfig(t, `{"policy":{"cooldown":{"period":"1 day","ignore":{"vendor/pkg":{"constraint":"^nope"}}}}}`, nil)
	if got.Err == "" {
		t.Fatal("Err = empty, want invalid constraint error")
	}
}

func TestParseComposerInvalidPeriod(t *testing.T) {
	for _, raw := range []string{
		`{"policy":{"cooldown":{"period":"7d"}}}`,
		`{"policy":{"cooldown":{"period":"tomorrow"}}}`,
		`{"policy":{"cooldown":{"period":-1}}}`,
	} {
		got := parseConfig(t, raw, nil)
		if got.Err == "" {
			t.Errorf("config %s: Err = empty", raw)
		}
	}
}

func TestParseComposerPolicyKillSwitches(t *testing.T) {
	env := map[string]string{
		EnvCooldownPeriod: "24 hours",
		EnvCooldownBlock:  "1",
	}
	got := parseConfig(t, `{"policy":false}`, env)
	if got.Cooldown.Duration != 0 {
		t.Errorf("policy:false duration = %s", got.Cooldown.Duration)
	}
	if len(got.Notes) != 1 || got.Notes[0].Code != "policy_disabled" {
		t.Errorf("notes = %+v", got.Notes)
	}

	got = parseConfig(t, `{"policy":{"cooldown":false}}`, env)
	if got.Cooldown.Duration != 24*time.Hour {
		t.Errorf("cooldown:false duration = %s, want env override", got.Cooldown.Duration)
	}
	if got.Cooldown.Source != EnvCooldownPeriod {
		t.Errorf("source = %q", got.Cooldown.Source)
	}
}

func TestParseComposerEnvOverrides(t *testing.T) {
	got := parseConfig(t, `{"policy":{"cooldown":{"period":"7 days","block":true}}}`, map[string]string{
		EnvCooldownPeriod: "2 days",
		EnvCooldownBlock:  "0",
	})
	if got.Cooldown.Duration != 2*24*time.Hour {
		t.Errorf("duration = %s", got.Cooldown.Duration)
	}
	if got.Cooldown.Block {
		t.Error("block = true, want env override false")
	}

	got = parseConfig(t, `{"policy":{"cooldown":{"period":0}}}`, map[string]string{EnvCooldownPeriod: "0"})
	if got.Cooldown.Duration != 0 {
		t.Errorf("duration = %s, want disabled", got.Cooldown.Duration)
	}
}

func TestParseComposerEnvEnablesWithoutConfig(t *testing.T) {
	got := parseConfig(t, `{}`, map[string]string{EnvCooldownPeriod: "24 hours"})
	if got.Cooldown.Duration != 24*time.Hour {
		t.Errorf("duration = %s", got.Cooldown.Duration)
	}
	if got.Cooldown.Source != EnvCooldownPeriod {
		t.Errorf("source = %q", got.Cooldown.Source)
	}
}

func TestParseComposerNoBlocking(t *testing.T) {
	got := parseConfig(t, `{"policy":{"cooldown":{"period":"7 days"},"abandoned":{"block":true}}}`, map[string]string{
		EnvNoBlocking: "1",
	})
	if got.Cooldown.Duration != 7*24*time.Hour {
		t.Errorf("duration = %s", got.Cooldown.Duration)
	}
	if got.Cooldown.Block {
		t.Error("block = true, want COMPOSER_NO_BLOCKING to disable it")
	}
	if got.AbandonedBlock {
		t.Error("abandoned block = true, want disabled")
	}
	found := false
	for _, note := range got.Notes {
		if note.Code == "policy_blocking_disabled" {
			found = true
		}
	}
	if !found {
		t.Errorf("notes = %+v", got.Notes)
	}
}

func TestParseComposerAbandonedBlock(t *testing.T) {
	got := parseConfig(t, `{"policy":{"abandoned":{"block":true}}}`, nil)
	if !got.AbandonedBlock {
		t.Error("abandoned block = false, want true")
	}
	got = parseConfig(t, `{"policy":false}`, nil)
	if got.AbandonedBlock {
		t.Error("policy:false should reset abandoned blocking")
	}
}

func TestParseComposerInvalidEnvPeriod(t *testing.T) {
	got := parseConfig(t, `{"policy":{"cooldown":{"period":"7 days"}}}`, map[string]string{
		EnvCooldownPeriod: "soon",
	})
	if got.Err == "" {
		t.Fatal("Err = empty, want invalid env period")
	}
	if got.Cooldown.Duration != 0 {
		t.Errorf("duration = %s, want disabled on parse failure", got.Cooldown.Duration)
	}
}

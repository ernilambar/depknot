package policy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
)

// Environment variables that override Composer's cooldown policy.
const (
	EnvCooldownPeriod = "COMPOSER_POLICY_COOLDOWN_PERIOD"
	EnvCooldownBlock  = "COMPOSER_POLICY_COOLDOWN_BLOCK"
	EnvNoBlocking     = "COMPOSER_NO_BLOCKING"
)

// Note is a project-level observation produced while loading a policy.
type Note struct {
	Code    string
	Message string
}

// IgnoreRule exempts a package name or pattern from a policy.
type IgnoreRule struct {
	Pattern    string
	Constraint string
	Reason     string
}

// ReleaseAge is a normalized release-age gate.
type ReleaseAge struct {
	Duration time.Duration
	Block    bool
	Source   string
	Ignore   []IgnoreRule
	Notes    []Note
	Err      string
}

// Composer is the parsed config.policy section of a composer.json file.
type Composer struct {
	Cooldown       ReleaseAge
	AbandonedBlock bool
	Notes          []Note
	Err            string
}

type composerPolicyDoc struct {
	Cooldown  json.RawMessage `json:"cooldown"`
	Abandoned json.RawMessage `json:"abandoned"`
}

type composerCooldownDoc struct {
	Period json.RawMessage `json:"period"`
	Block  *bool           `json:"block"`
	Ignore json.RawMessage `json:"ignore"`
}

type composerAbandonedDoc struct {
	Block bool `json:"block"`
}

// ParseComposer parses a composer.json config object. getenv may be nil, in
// which case os.Getenv is used. All parse problems are reported through Err:
// callers must treat affected packages as unknown rather than available.
func ParseComposer(config json.RawMessage, getenv func(string) string) Composer {
	if getenv == nil {
		getenv = os.Getenv
	}
	result := Composer{Cooldown: ReleaseAge{Block: true}}
	fields := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(config)) > 0 {
		if err := json.Unmarshal(config, &fields); err != nil {
			result.Err = fmt.Sprintf("parse composer.json config: %v", err)
			return result
		}
	}

	policyRaw, hasPolicy := fields["policy"]
	policyDisabled := hasPolicy && isJSONFalse(policyRaw)
	if policyDisabled {
		if getenv(EnvCooldownPeriod) != "" {
			result.Notes = append(result.Notes, Note{
				Code:    "policy_disabled",
				Message: EnvCooldownPeriod + " is ignored because config.policy is false.",
			})
		}
		return result
	}

	doc := composerPolicyDoc{}
	if hasPolicy && len(bytes.TrimSpace(policyRaw)) > 0 && string(bytes.TrimSpace(policyRaw)) != "true" {
		if err := json.Unmarshal(policyRaw, &doc); err != nil {
			result.Err = fmt.Sprintf("parse config.policy: %v", err)
			return result
		}
	}

	cooldownDisabled := isJSONFalse(doc.Cooldown)
	cooldownDoc := composerCooldownDoc{}
	if hasPolicy && len(bytes.TrimSpace(doc.Cooldown)) > 0 && !cooldownDisabled {
		if err := json.Unmarshal(doc.Cooldown, &cooldownDoc); err != nil {
			result.Err = fmt.Sprintf("parse config.policy.cooldown: %v", err)
			return result
		}
	}

	if !cooldownDisabled {
		duration, err := periodFromJSON(cooldownDoc.Period)
		if err != nil {
			result.Err = fmt.Sprintf("config.policy.cooldown.period: %v", err)
			return result
		}
		if duration > 0 {
			result.Cooldown.Duration = duration
			result.Cooldown.Source = "composer.json: config.policy.cooldown.period"
		}
		ignore, err := parseIgnore(cooldownDoc.Ignore)
		if err != nil {
			result.Err = fmt.Sprintf("config.policy.cooldown.ignore: %v", err)
			return result
		}
		result.Cooldown.Ignore = ignore
	}
	if cooldownDoc.Block != nil {
		result.Cooldown.Block = *cooldownDoc.Block
	}

	abandoned := composerAbandonedDoc{}
	if len(bytes.TrimSpace(doc.Abandoned)) > 0 && !isJSONFalse(doc.Abandoned) {
		if err := json.Unmarshal(doc.Abandoned, &abandoned); err != nil {
			result.Err = fmt.Sprintf("parse config.policy.abandoned: %v", err)
			return result
		}
	}
	result.AbandonedBlock = abandoned.Block

	applyComposerEnv(&result, getenv)
	return result
}

func applyComposerEnv(result *Composer, getenv func(string) string) {
	if raw := strings.TrimSpace(getenv(EnvCooldownPeriod)); raw != "" {
		duration, err := ParsePeriod(raw)
		if err != nil {
			result.Cooldown.Duration = 0
			result.Err = fmt.Sprintf("%s: %v", EnvCooldownPeriod, err)
			return
		}
		result.Cooldown.Duration = duration
		result.Cooldown.Source = EnvCooldownPeriod
	}
	if raw := strings.TrimSpace(getenv(EnvCooldownBlock)); raw != "" {
		block, ok := parseEnvBool(raw)
		if !ok {
			result.Cooldown.Notes = append(result.Cooldown.Notes, Note{
				Code:    "invalid_env",
				Message: fmt.Sprintf("%s=%q is not a boolean; the configured value is kept.", EnvCooldownBlock, raw),
			})
		} else {
			result.Cooldown.Block = block
		}
	}
	if raw := strings.TrimSpace(getenv(EnvNoBlocking)); raw != "" {
		if block, ok := parseEnvBool(raw); ok && block {
			result.Cooldown.Block = false
			result.AbandonedBlock = false
			result.Notes = append(result.Notes, Note{
				Code:    "policy_blocking_disabled",
				Message: EnvNoBlocking + " is set; release-age and abandoned blocking are disabled.",
			})
		}
	}
}

func periodFromJSON(raw json.RawMessage) (time.Duration, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return 0, nil
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err != nil {
			return 0, err
		}
		return ParsePeriod(text)
	}
	var number float64
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, fmt.Errorf("want a duration string, seconds, or null")
	}
	if number < 0 || number != math.Trunc(number) || number > math.MaxInt64/float64(time.Second) {
		return 0, fmt.Errorf("want a non-negative integer number of seconds")
	}
	return time.Duration(number) * time.Second, nil
}

func parseIgnore(raw json.RawMessage) ([]IgnoreRule, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	switch trimmed[0] {
	case '[':
		var names []string
		if err := json.Unmarshal(trimmed, &names); err != nil {
			return nil, fmt.Errorf("want a list of package names")
		}
		rules := make([]IgnoreRule, 0, len(names))
		for _, name := range names {
			rules = append(rules, IgnoreRule{Pattern: name})
		}
		return sortAndValidateIgnore(rules)
	case '{':
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, err
		}
		rules := make([]IgnoreRule, 0, len(entries))
		for pattern, entry := range entries {
			parsed, err := parseIgnoreEntry(pattern, entry)
			if err != nil {
				return nil, err
			}
			rules = append(rules, parsed...)
		}
		return sortAndValidateIgnore(rules)
	default:
		return nil, fmt.Errorf("want a list or map of package names")
	}
}

func parseIgnoreEntry(pattern string, raw json.RawMessage) ([]IgnoreRule, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%s: empty ignore entry", pattern)
	}
	switch trimmed[0] {
	case '"':
		var reason string
		if err := json.Unmarshal(trimmed, &reason); err != nil {
			return nil, err
		}
		return []IgnoreRule{{Pattern: pattern, Reason: reason}}, nil
	case '[':
		var entries []json.RawMessage
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, fmt.Errorf("%s: %w", pattern, err)
		}
		rules := make([]IgnoreRule, 0, len(entries))
		for _, entry := range entries {
			parsed, err := parseIgnoreEntry(pattern, entry)
			if err != nil {
				return nil, err
			}
			rules = append(rules, parsed...)
		}
		return rules, nil
	case '{':
		var detail struct {
			Constraint string `json:"constraint"`
			Reason     string `json:"reason"`
			OnBlock    *bool  `json:"on-block"`
		}
		if err := json.Unmarshal(trimmed, &detail); err != nil {
			return nil, fmt.Errorf("%s: %w", pattern, err)
		}
		if detail.OnBlock != nil && !*detail.OnBlock {
			return nil, nil
		}
		return []IgnoreRule{{Pattern: pattern, Constraint: detail.Constraint, Reason: detail.Reason}}, nil
	default:
		return nil, fmt.Errorf("%s: want a reason, an object, or a list of objects", pattern)
	}
}

func sortAndValidateIgnore(rules []IgnoreRule) ([]IgnoreRule, error) {
	for _, rule := range rules {
		if strings.TrimSpace(rule.Pattern) == "" {
			return nil, fmt.Errorf("empty package name")
		}
		if rule.Constraint == "" {
			continue
		}
		if _, err := constraint.ParseComposer(rule.Constraint); err != nil {
			return nil, fmt.Errorf("%s: %w", rule.Pattern, err)
		}
	}
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].Pattern != rules[j].Pattern {
			return rules[i].Pattern < rules[j].Pattern
		}
		return rules[i].Constraint < rules[j].Constraint
	})
	return rules, nil
}

func isJSONFalse(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "false"
}

func parseEnvBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

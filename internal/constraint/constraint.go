// Package constraint parses and matches version constraints for npm semver
// ranges and Composer constraints.
//
// A parse failure returns a *ParseError. Callers must map that to the unknown
// verdict; a constraint that cannot be parsed must never match.
package constraint

import (
	"fmt"
	"strings"
)

const (
	ecosystemNPM      = "npm"
	ecosystemComposer = "composer"
)

// ParseNPM parses an npm semver range, including || alternatives, caret and
// tilde ranges, wildcards, and hyphen ranges.
func ParseNPM(raw string) (Constraint, error) {
	return parse(raw, modeNPM)
}

// ParseComposer parses a Composer constraint, including | alternatives,
// stability flags, and VCS branch constraints.
func ParseComposer(raw string) (Constraint, error) {
	return parse(raw, modeComposer)
}

type parseMode uint8

const (
	modeNPM parseMode = iota
	modeComposer
)

// Constraint is a parsed version constraint. The zero value matches nothing.
type Constraint struct {
	raw            string
	groups         [][]comparator
	branch         string
	commit         string
	stability      Stability
	prerelease     bool
	gatePrerelease bool
}

// String returns the constraint's source text.
func (c Constraint) String() string { return c.raw }

// IsBranch reports whether the constraint names a VCS branch instead of a
// release range.
func (c Constraint) IsBranch() bool { return c.branch != "" }

// BranchName returns the branch name for a branch constraint.
func (c Constraint) BranchName() string { return c.branch }

// BranchCommit returns the pinned commit for a branch constraint, if any.
func (c Constraint) BranchCommit() string { return c.commit }

// Stability returns the most permissive stability flag in the constraint.
func (c Constraint) Stability() Stability { return c.stability }

// TargetsPrerelease reports whether the constraint references a pre-release
// channel: a stability flag below stable, an explicit pre-release version, or a
// VCS branch.
func (c Constraint) TargetsPrerelease() bool {
	return c.prerelease || c.stability != StabilityStable
}

// Matches reports whether v satisfies the constraint. Branch constraints never
// match a tagged release.
func (c Constraint) Matches(v Version) bool {
	if c.branch != "" {
		return false
	}
	for _, group := range c.groups {
		if c.matchGroup(group, v) {
			return true
		}
	}
	return false
}

func (c Constraint) matchGroup(group []comparator, v Version) bool {
	if c.gatePrerelease && v.IsPrerelease() {
		allowed := false
		for _, comp := range group {
			if comp.version.IsPrerelease() && sameCore(comp.version, v) {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	for _, comp := range group {
		if !compareOp(comp, v) {
			return false
		}
	}
	return true
}

func compareOp(comp comparator, v Version) bool {
	cmp := Compare(v, comp.version)
	switch comp.op {
	case OpNotEqual:
		return cmp != 0
	case OpLess:
		return cmp < 0
	case OpLessEqual:
		return cmp <= 0
	case OpGreater:
		return cmp > 0
	case OpGreaterEqual:
		return cmp >= 0
	default:
		return cmp == 0
	}
}

func parse(raw string, mode parseMode) (Constraint, error) {
	ecosystem := ecosystemNPM
	if mode == modeComposer {
		ecosystem = ecosystemComposer
	}
	c := Constraint{
		raw:            strings.TrimSpace(raw),
		stability:      StabilityStable,
		gatePrerelease: mode == modeNPM,
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		s = "*"
	}
	for _, alternative := range strings.Split(strings.ReplaceAll(s, "||", "|"), "|") {
		alternative = strings.TrimSpace(alternative)
		if alternative == "" {
			return Constraint{}, newParseError(ecosystem, c.raw, "empty alternative")
		}
		fields := tokenize(alternative)
		if len(fields) == 0 {
			return Constraint{}, newParseError(ecosystem, c.raw, "empty alternative")
		}
		if mode == modeComposer {
			branch, commit, stability, ok, err := parseBranchAlternative(fields)
			if err != nil {
				return Constraint{}, newParseError(ecosystem, c.raw, "%v", err)
			}
			if ok {
				if c.branch != "" || len(c.groups) > 0 {
					return Constraint{}, newParseError(ecosystem, c.raw, "branch constraint must stand alone")
				}
				c.branch, c.commit = branch, commit
				c.prerelease = true
				if stability < c.stability {
					c.stability = stability
				}
				continue
			}
		}
		comps, stability, hasFlag, err := parseGroup(fields, mode)
		if err != nil {
			return Constraint{}, newParseError(ecosystem, c.raw, "%v", err)
		}
		if hasFlag && stability < c.stability {
			c.stability = stability
		}
		if hasPrereleaseComparator(comps) {
			c.prerelease = true
		}
		if mode == modeComposer {
			comps = composerDevBounds(comps)
		}
		c.groups = append(c.groups, comps)
	}
	if c.branch != "" && len(c.groups) > 0 {
		return Constraint{}, newParseError(ecosystem, c.raw, "branch constraint must stand alone")
	}
	return c, nil
}

// hasPrereleaseComparator reports whether any comparator names a pre-release
// version before Composer's -dev bounds are synthesized.
func hasPrereleaseComparator(comps []comparator) bool {
	for _, comp := range comps {
		if comp.version.IsPrerelease() {
			return true
		}
	}
	return false
}

// tokenize splits an AND group and joins an operator that stands alone with
// the version that follows it.
func tokenize(s string) []string {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ','
	})
	out := make([]string, 0, len(fields))
	i := 0
	for i < len(fields) {
		if isOperatorOnly(fields[i]) && i+1 < len(fields) {
			out = append(out, fields[i]+fields[i+1])
			i += 2
			continue
		}
		out = append(out, fields[i])
		i++
	}
	return out
}

func parseGroup(fields []string, mode parseMode) ([]comparator, Stability, bool, error) {
	comps := make([]comparator, 0, len(fields))
	stability, hasFlag := StabilityStable, false
	for i := 0; i < len(fields); {
		if i+2 < len(fields) && fields[i+1] == "-" {
			cs, err := hyphenRange(fields[i], fields[i+2])
			if err != nil {
				return nil, StabilityStable, false, err
			}
			comps = append(comps, cs...)
			i += 3
			continue
		}
		if fields[i] == "-" {
			return nil, StabilityStable, false, fmt.Errorf("misplaced hyphen range")
		}
		cs, st, has, err := expandToken(fields[i], mode)
		if err != nil {
			return nil, StabilityStable, false, err
		}
		if has && (!hasFlag || st < stability) {
			stability = st
			hasFlag = true
		}
		comps = append(comps, cs...)
		i++
	}
	return comps, stability, hasFlag, nil
}

func expandToken(tok string, mode parseMode) ([]comparator, Stability, bool, error) {
	base, stability, hasFlag, err := splitStability(tok, mode)
	if err != nil {
		return nil, StabilityStable, false, err
	}
	if strings.Contains(base, "#") {
		return nil, StabilityStable, false, fmt.Errorf("commit pin is only valid on a branch")
	}
	op, rest := splitOperator(base)
	if rest == "" {
		return nil, StabilityStable, false, fmt.Errorf("missing version after %q", base)
	}
	p, err := parsePartial(rest)
	if err != nil {
		return nil, StabilityStable, false, fmt.Errorf("invalid version %q: %w", rest, err)
	}
	var comps []comparator
	if mode == modeComposer {
		comps, err = expandComposer(op, p)
	} else {
		comps, err = expandNPM(op, p)
	}
	if err != nil {
		return nil, StabilityStable, false, err
	}
	return comps, stability, hasFlag, nil
}

type tokenOp uint8

const (
	tokenNone tokenOp = iota
	tokenEqual
	tokenNotEqual
	tokenLess
	tokenLessEqual
	tokenGreater
	tokenGreaterEqual
	tokenCaret
	tokenTilde
)

var operatorPrefixes = []struct {
	prefix string
	op     tokenOp
}{
	{">=", tokenGreaterEqual},
	{"<=", tokenLessEqual},
	{"!=", tokenNotEqual},
	{"==", tokenEqual},
	{">", tokenGreater},
	{"<", tokenLess},
	{"=", tokenEqual},
	{"^", tokenCaret},
	{"~", tokenTilde},
}

func splitOperator(tok string) (tokenOp, string) {
	for _, candidate := range operatorPrefixes {
		if rest, ok := strings.CutPrefix(tok, candidate.prefix); ok {
			return candidate.op, rest
		}
	}
	return tokenNone, tok
}

func isOperatorOnly(s string) bool {
	op, rest := splitOperator(s)
	return op != tokenNone && rest == ""
}

func comparisonOp(op tokenOp) Op {
	switch op {
	case tokenNotEqual:
		return OpNotEqual
	case tokenLess:
		return OpLess
	case tokenLessEqual:
		return OpLessEqual
	case tokenGreater:
		return OpGreater
	case tokenGreaterEqual:
		return OpGreaterEqual
	default:
		return OpEqual
	}
}

func splitStability(tok string, mode parseMode) (string, Stability, bool, error) {
	i := strings.LastIndexByte(tok, '@')
	if i < 0 {
		return tok, StabilityStable, false, nil
	}
	if mode == modeNPM {
		return "", StabilityStable, false, fmt.Errorf("stability flags are Composer-only")
	}
	base, flag := tok[:i], tok[i+1:]
	if base == "" {
		return "", StabilityStable, false, fmt.Errorf("stability flag without version")
	}
	stability, err := ParseStability(flag)
	if err != nil {
		return "", StabilityStable, false, err
	}
	return base, stability, true, nil
}

func hyphenRange(left, right string) ([]comparator, error) {
	l, err := parsePartial(left)
	if err != nil {
		return nil, fmt.Errorf("invalid hyphen lower bound %q: %w", left, err)
	}
	r, err := parsePartial(right)
	if err != nil {
		return nil, fmt.Errorf("invalid hyphen upper bound %q: %w", right, err)
	}
	if l.wildcard >= 0 || r.wildcard >= 0 {
		return nil, fmt.Errorf("wildcard in hyphen range")
	}
	if len(l.segments) == 0 || len(r.segments) == 0 {
		return nil, fmt.Errorf("empty hyphen range")
	}
	if len(r.segments) >= 3 {
		return []comparator{
			{op: OpGreaterEqual, version: l.lower()},
			{op: OpLessEqual, version: r.lower()},
		}, nil
	}
	return []comparator{
		{op: OpGreaterEqual, version: l.lower()},
		{op: OpLess, version: upperVersion(r.segments, len(r.segments)-1)},
	}, nil
}

func parseBranchAlternative(fields []string) (string, string, Stability, bool, error) {
	found := false
	for _, field := range fields {
		if isBranchToken(stripBranchDecorations(field)) {
			found = true
			break
		}
	}
	if !found {
		return "", "", StabilityStable, false, nil
	}
	if len(fields) != 1 {
		return "", "", StabilityStable, true, fmt.Errorf("branch constraints cannot be combined with other constraints")
	}
	base, stability, _, err := splitStability(fields[0], modeComposer)
	if err != nil {
		return "", "", StabilityStable, true, err
	}
	commit := ""
	if i := strings.IndexByte(base, '#'); i >= 0 {
		commit = base[i+1:]
		base = base[:i]
		if commit == "" {
			return "", "", StabilityStable, true, fmt.Errorf("empty branch commit")
		}
	}
	if !isBranchToken(base) {
		return "", "", StabilityStable, true, fmt.Errorf("invalid branch name %q", base)
	}
	return base, commit, stability, true, nil
}

func stripBranchDecorations(tok string) string {
	if i := strings.IndexByte(tok, '@'); i >= 0 {
		tok = tok[:i]
	}
	if i := strings.IndexByte(tok, '#'); i >= 0 {
		tok = tok[:i]
	}
	return tok
}

func isBranchToken(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "dev-") {
		return true
	}
	prefix, ok := strings.CutSuffix(lower, "-dev")
	if !ok || prefix == "" {
		return false
	}
	first := prefix[0]
	return isDigit(first) || first == 'v' || first == 'x'
}

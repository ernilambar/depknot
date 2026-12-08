package constraint

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a parsed package version.
//
// Numeric segments beyond the third are preserved because Composer accepts
// four-part versions such as 1.2.3.4. Comparison pads missing segments with
// zeroes.
type Version struct {
	segments []uint64
	pre      []string
	original string
}

// ParseVersion parses a concrete version. Range syntax, wildcards, and VCS
// branches are rejected.
func ParseVersion(raw string) (Version, error) {
	return parseVersion(raw)
}

func parseVersion(raw string) (Version, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Version{}, fmt.Errorf("empty version")
	}
	original := s
	s = trimVersionPrefix(s)
	if s == "" {
		return Version{}, fmt.Errorf("invalid version %q", raw)
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		if i == len(s)-1 {
			return Version{}, fmt.Errorf("invalid version %q: empty build metadata", raw)
		}
		s = s[:i]
	}
	var pre []string
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = strings.Split(s[i+1:], ".")
		s = s[:i]
		if len(pre) == 0 || pre[0] == "" {
			return Version{}, fmt.Errorf("invalid version %q", raw)
		}
		for _, id := range pre {
			if !validIdentifier(id) {
				return Version{}, fmt.Errorf("invalid prerelease in version %q", raw)
			}
		}
		if len(pre) == 1 && strings.EqualFold(pre[0], "stable") {
			pre = nil
		}
	}
	segments, err := parseSegments(s)
	if err != nil {
		return Version{}, fmt.Errorf("invalid version %q: %w", raw, err)
	}
	return Version{segments: segments, pre: pre, original: original}, nil
}

// branchAliasSegment is the value Composer substitutes for an "x" segment
// when it normalizes a numeric branch such as 10.x-dev.
const branchAliasSegment = 9999999

// ParseBranchAlias parses a numeric Composer branch such as 10.x-dev or
// 2.1.x-dev. Like Composer, it fills the "x" segment and every missing one up
// to four with 9999999, so 10.x-dev sorts above every 10.* release and below
// 11.0.0. The dev stability is dropped: the result is only for range checks.
func ParseBranchAlias(raw string) (Version, error) {
	s := strings.TrimSpace(raw)
	body, ok := strings.CutSuffix(trimVersionPrefix(s), "-dev")
	if !ok || body == "" {
		return Version{}, fmt.Errorf("invalid branch alias %q: want a form such as 1.x-dev", raw)
	}
	parts := strings.Split(body, ".")
	if len(parts) > 4 {
		return Version{}, fmt.Errorf("invalid branch alias %q: too many segments", raw)
	}
	segments := make([]uint64, 0, 4)
	for i, part := range parts {
		if part == "x" || part == "X" || part == "*" {
			if i != len(parts)-1 || i == 0 {
				return Version{}, fmt.Errorf("invalid branch alias %q: wildcard must be the last segment", raw)
			}
			break
		}
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return Version{}, fmt.Errorf("invalid branch alias %q: invalid segment %q", raw, part)
		}
		segments = append(segments, n)
	}
	for len(segments) < 4 {
		segments = append(segments, branchAliasSegment)
	}
	return Version{segments: segments, original: s}, nil
}

func trimVersionPrefix(s string) string {
	if len(s) > 1 && (s[0] == 'v' || s[0] == 'V') && isDigit(s[1]) {
		return s[1:]
	}
	return s
}

func parseSegments(s string) ([]uint64, error) {
	parts := strings.Split(s, ".")
	segments := make([]uint64, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("empty segment")
		}
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid segment %q", part)
		}
		segments = append(segments, n)
	}
	return segments, nil
}

// String returns the version as it was parsed, or a normalized rendering for
// versions built from range bounds.
func (v Version) String() string {
	return v.original
}

// Major returns the first numeric segment.
func (v Version) Major() uint64 { return v.segment(0) }

// Minor returns the second numeric segment, or zero.
func (v Version) Minor() uint64 { return v.segment(1) }

// Patch returns the third numeric segment, or zero.
func (v Version) Patch() uint64 { return v.segment(2) }

// Segments returns a copy of the numeric release segments.
func (v Version) Segments() []uint64 {
	return append([]uint64(nil), v.segments...)
}

// Prerelease returns a copy of the prerelease identifiers.
func (v Version) Prerelease() []string {
	return append([]string(nil), v.pre...)
}

// IsPrerelease reports whether the version carries a prerelease identifier.
// Composer post-release identifiers such as -p1 are not prereleases.
func (v Version) IsPrerelease() bool {
	return len(v.pre) > 0 && !isPostRelease(v.pre)
}

// Stability classifies the version using Composer's stability ordering.
func (v Version) Stability() Stability {
	if len(v.pre) == 0 || isPostRelease(v.pre) {
		return StabilityStable
	}
	prefix := strings.ToLower(v.pre[0])
	switch {
	case matchesStabilityToken(prefix, "dev"):
		return StabilityDev
	case matchesStabilityToken(prefix, "alpha"), matchesStabilityToken(prefix, "a"):
		return StabilityAlpha
	case matchesStabilityToken(prefix, "beta"), matchesStabilityToken(prefix, "b"):
		return StabilityBeta
	case matchesStabilityToken(prefix, "rc"):
		return StabilityRC
	default:
		return StabilityDev
	}
}

func matchesStabilityToken(token, name string) bool {
	if token == name {
		return true
	}
	rest, ok := strings.CutPrefix(token, name)
	return ok && isDigits(rest)
}

func (v Version) segment(i int) uint64 {
	if i < len(v.segments) {
		return v.segments[i]
	}
	return 0
}

// Stability is a Composer stability level.
type Stability int

// Stability levels, ordered from least to most stable.
const (
	StabilityDev Stability = iota
	StabilityAlpha
	StabilityBeta
	StabilityRC
	StabilityStable
)

// ParseStability parses a Composer stability flag.
func ParseStability(s string) (Stability, error) {
	switch strings.ToLower(s) {
	case "dev":
		return StabilityDev, nil
	case "alpha", "a":
		return StabilityAlpha, nil
	case "beta", "b":
		return StabilityBeta, nil
	case "rc":
		return StabilityRC, nil
	case "stable":
		return StabilityStable, nil
	default:
		return StabilityStable, fmt.Errorf("unknown stability %q", s)
	}
}

// String returns the canonical lowercase stability name.
func (s Stability) String() string {
	switch s {
	case StabilityDev:
		return "dev"
	case StabilityAlpha:
		return "alpha"
	case StabilityBeta:
		return "beta"
	case StabilityRC:
		return "rc"
	default:
		return "stable"
	}
}

// Compare orders two versions. It returns -1 when a is older, 0 when equal,
// and 1 when a is newer. Missing numeric segments and build metadata are
// ignored.
func Compare(a, b Version) int {
	n := max(len(a.segments), len(b.segments))
	for i := range n {
		x, y := a.segment(i), b.segment(i)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
	}
	return comparePrerelease(a.pre, b.pre)
}

func comparePrerelease(a, b []string) int {
	aPost, bPost := isPostRelease(a), isPostRelease(b)
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		if bPost {
			return -1
		}
		return 1
	case len(b) == 0:
		if aPost {
			return 1
		}
		return -1
	}
	if aPost != bPost {
		if aPost {
			return 1
		}
		return -1
	}
	for i := 0; i < len(a) && i < len(b); i++ {
		if c := compareIdentifier(a[i], b[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}

func compareIdentifier(a, b string) int {
	aNumeric, bNumeric := isDigits(a), isDigits(b)
	switch {
	case aNumeric && bNumeric:
		return compareNumericStrings(a, b)
	case aNumeric:
		return -1
	case bNumeric:
		return 1
	}
	aBase, aTail := splitTrailingDigits(a)
	bBase, bTail := splitTrailingDigits(b)
	aBase, bBase = strings.ToLower(aBase), strings.ToLower(bBase)
	aRank, aKnown := stabilityRank(aBase)
	bRank, bKnown := stabilityRank(bBase)
	if aKnown && bKnown {
		switch {
		case aRank < bRank:
			return -1
		case aRank > bRank:
			return 1
		}
		return compareNumericStrings(aTail, bTail)
	}
	if c := strings.Compare(aBase, bBase); c != 0 {
		return c
	}
	return compareNumericStrings(aTail, bTail)
}

func stabilityRank(base string) (int, bool) {
	switch base {
	case "dev":
		return 0, true
	case "alpha", "a":
		return 1, true
	case "beta", "b":
		return 2, true
	case "rc":
		return 3, true
	case "stable", "final":
		return 4, true
	case "patch", "pl", "p":
		return 5, true
	default:
		return 0, false
	}
}

func splitTrailingDigits(s string) (string, string) {
	i := len(s)
	for i > 0 && isDigit(s[i-1]) {
		i--
	}
	return s[:i], s[i:]
}

func compareNumericStrings(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return strings.Compare(a, b)
}

func isPostRelease(pre []string) bool {
	if len(pre) == 0 {
		return false
	}
	first := strings.ToLower(pre[0])
	for _, prefix := range []string{"patch", "pl", "p"} {
		if first == prefix {
			return true
		}
		if rest, ok := strings.CutPrefix(first, prefix); ok && isDigits(rest) {
			return true
		}
	}
	return false
}

func validIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := range s {
		if !isDigit(s[i]) && !isLetter(s[i]) && s[i] != '-' {
			return false
		}
	}
	return true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range s {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

func versionFromSegments(segments []uint64, pre []string) Version {
	segs := make([]uint64, max(3, len(segments)))
	copy(segs, segments)
	return Version{segments: segs, pre: pre, original: formatVersion(segs, pre)}
}

func formatVersion(segments []uint64, pre []string) string {
	var b strings.Builder
	for i, n := range segments {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.FormatUint(n, 10))
	}
	if len(pre) > 0 {
		b.WriteByte('-')
		b.WriteString(strings.Join(pre, "."))
	}
	return b.String()
}

package constraint

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseError reports a constraint that could not be parsed. Callers must map
// it to the unknown verdict rather than assuming a match.
type ParseError struct {
	Ecosystem string
	Input     string
	Reason    string
}

// Error implements error.
func (e *ParseError) Error() string {
	return fmt.Sprintf("%s constraint %q: %s", e.Ecosystem, e.Input, e.Reason)
}

func newParseError(ecosystem, input, format string, args ...any) *ParseError {
	return &ParseError{Ecosystem: ecosystem, Input: input, Reason: fmt.Sprintf(format, args...)}
}

// Op is a comparison operator.
type Op uint8

// Comparison operators.
const (
	OpEqual Op = iota
	OpNotEqual
	OpLess
	OpLessEqual
	OpGreater
	OpGreaterEqual
)

// String returns the operator's source form.
func (o Op) String() string {
	switch o {
	case OpNotEqual:
		return "!="
	case OpLess:
		return "<"
	case OpLessEqual:
		return "<="
	case OpGreater:
		return ">"
	case OpGreaterEqual:
		return ">="
	default:
		return "="
	}
}

type comparator struct {
	op      Op
	version Version
}

// partial is a version-like token from a constraint: numeric segments, an
// optional trailing wildcard, and an optional prerelease.
type partial struct {
	segments []uint64
	wildcard int // index of the first wildcard segment, -1 when absent
	pre      []string
}

func parsePartial(s string) (partial, error) {
	p := partial{wildcard: -1}
	s = trimVersionPrefix(strings.TrimSpace(s))
	if s == "" {
		return p, fmt.Errorf("empty version")
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		if i == len(s)-1 {
			return p, fmt.Errorf("empty build metadata")
		}
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		p.pre = strings.Split(s[i+1:], ".")
		s = s[:i]
		if len(p.pre) == 0 || p.pre[0] == "" {
			return p, fmt.Errorf("invalid prerelease")
		}
		for _, id := range p.pre {
			if !validIdentifier(id) {
				return p, fmt.Errorf("invalid prerelease %q", id)
			}
		}
		if len(p.pre) == 1 && strings.EqualFold(p.pre[0], "stable") {
			p.pre = nil
		}
	}
	for i, part := range strings.Split(s, ".") {
		switch {
		case part == "*" || strings.EqualFold(part, "x"):
			if p.wildcard >= 0 {
				return p, fmt.Errorf("repeated wildcard")
			}
			p.wildcard = i
		case part == "":
			return p, fmt.Errorf("empty segment")
		default:
			if p.wildcard >= 0 {
				return p, fmt.Errorf("wildcard must be the last segment")
			}
			n, err := strconv.ParseUint(part, 10, 64)
			if err != nil {
				return p, fmt.Errorf("invalid segment %q", part)
			}
			p.segments = append(p.segments, n)
		}
	}
	if p.wildcard < 0 && len(p.segments) == 0 {
		return p, fmt.Errorf("empty version")
	}
	if p.wildcard >= 0 && len(p.pre) > 0 {
		return p, fmt.Errorf("wildcard with prerelease")
	}
	return p, nil
}

// lower returns the smallest version described by the partial's numeric
// segments.
func (p partial) lower() Version {
	return versionFromSegments(p.segments, p.pre)
}

func increment(segments []uint64, idx int) []uint64 {
	out := make([]uint64, len(segments))
	copy(out, segments)
	if idx >= len(out) {
		out = append(out, make([]uint64, idx-len(out)+1)...)
	}
	out[idx]++
	return out[:idx+1]
}

func upperVersion(segments []uint64, idx int) Version {
	return versionFromSegments(increment(segments, idx), nil)
}

func rangeComparators(lower, upper Version) []comparator {
	return []comparator{
		{op: OpGreaterEqual, version: lower},
		{op: OpLess, version: upper},
	}
}

// caretIndex returns the segment that a caret range increments.
func caretIndex(segments []uint64) int {
	for i, n := range segments {
		if n != 0 {
			return i
		}
	}
	switch len(segments) {
	case 0, 1:
		return 0
	case 2:
		return 1
	default:
		return 2
	}
}

func sameCore(a, b Version) bool {
	for i := range 3 {
		if a.segment(i) != b.segment(i) {
			return false
		}
	}
	return true
}

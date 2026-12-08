package constraint

import "fmt"

func expandComposer(op tokenOp, p partial) ([]comparator, error) {
	switch op {
	case tokenNone, tokenEqual:
		if p.wildcard == 0 {
			return nil, nil
		}
		if p.wildcard > 0 {
			return wildcardRange(p), nil
		}
		return []comparator{{op: OpEqual, version: p.lower()}}, nil
	case tokenNotEqual, tokenLess, tokenLessEqual, tokenGreater, tokenGreaterEqual:
		if p.wildcard >= 0 {
			return nil, fmt.Errorf("wildcard with comparison operator")
		}
		cmpOp := comparisonOp(op)
		return []comparator{{op: cmpOp, version: p.lower()}}, nil
	case tokenCaret:
		if p.wildcard >= 0 {
			return nil, fmt.Errorf("wildcard with caret")
		}
		return rangeComparators(p.lower(), upperVersion(p.segments, caretIndex(p.segments))), nil
	case tokenTilde:
		if p.wildcard >= 0 {
			return nil, fmt.Errorf("wildcard with tilde")
		}
		idx := 0
		if len(p.segments) >= 2 {
			idx = len(p.segments) - 2
		}
		return rangeComparators(p.lower(), upperVersion(p.segments, idx)), nil
	default:
		return nil, fmt.Errorf("unsupported operator")
	}
}

// composerDevBounds lowers each >= and < bound without a stability suffix to
// its -dev form, as Composer's VersionParser does: ^10.0 means
// >=10.0.0-dev <11.0.0-dev, so 10.0.0-alpha3 matches and 11.0.0-alpha1 does
// not. Stability filtering happens separately, against the constraint's
// stability channel.
func composerDevBounds(comps []comparator) []comparator {
	for i, comp := range comps {
		if (comp.op == OpGreaterEqual || comp.op == OpLess) && !comp.version.IsPrerelease() {
			comps[i].version = versionFromSegments(comp.version.segments, []string{"dev"})
		}
	}
	return comps
}

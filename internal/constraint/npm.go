package constraint

import "fmt"

func expandNPM(op tokenOp, p partial) ([]comparator, error) {
	switch op {
	case tokenNone, tokenEqual:
		if p.wildcard == 0 {
			return nil, nil
		}
		if p.wildcard > 0 {
			return wildcardRange(p), nil
		}
		if len(p.segments) >= 3 {
			return []comparator{{op: OpEqual, version: p.lower()}}, nil
		}
		return bareRange(p), nil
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
		if len(p.segments) > 1 {
			idx = 1
		}
		return rangeComparators(p.lower(), upperVersion(p.segments, idx)), nil
	default:
		return nil, fmt.Errorf("unsupported operator")
	}
}

// wildcardRange handles a partial ending in a wildcard such as 1.2.x.
func wildcardRange(p partial) []comparator {
	return rangeComparators(p.lower(), upperVersion(p.segments, p.wildcard-1))
}

// bareRange handles a partial without a wildcard such as 1.2, which npm treats
// as a range up to the next segment.
func bareRange(p partial) []comparator {
	return rangeComparators(p.lower(), upperVersion(p.segments, len(p.segments)-1))
}

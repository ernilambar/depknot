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

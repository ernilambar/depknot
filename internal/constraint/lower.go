package constraint

// ComposerLowerBound returns the lowest version a Composer constraint allows.
//
// It is used only to approximate a platform version when neither the project
// configuration nor a local PHP binary provides one. A constraint with an
// alternative that has no lower bound, such as "*" or "<9", has no meaningful
// minimum and reports false.
func ComposerLowerBound(raw string) (Version, bool) {
	parsed, err := parse(raw, modeComposer)
	if err != nil || parsed.IsBranch() || len(parsed.groups) == 0 {
		return Version{}, false
	}
	var lowest Version
	found := false
	for _, group := range parsed.groups {
		bound, ok := groupLowerBound(group)
		if !ok {
			return Version{}, false
		}
		if !found || Compare(bound, lowest) < 0 {
			lowest = bound
			found = true
		}
	}
	return lowest, found
}

func groupLowerBound(group []comparator) (Version, bool) {
	var lowest Version
	found := false
	for _, comp := range group {
		switch comp.op {
		case OpEqual, OpGreater, OpGreaterEqual:
		default:
			continue
		}
		if !found || Compare(comp.version, lowest) < 0 {
			lowest = comp.version
			found = true
		}
	}
	return lowest, found
}

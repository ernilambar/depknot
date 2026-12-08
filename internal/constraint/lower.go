package constraint

// ComposerLowerBound returns the lowest version a Composer constraint allows.
//
// It is used only to approximate a platform version when neither the project
// configuration nor a local PHP binary provides one. A constraint with an
// alternative that has no lower bound, such as "*" or "<9", has no meaningful
// minimum and reports false.
func ComposerLowerBound(raw string) (Version, bool) {
	return lowerBound(raw, modeComposer)
}

// NPMLowerBound returns the lowest version an npm semver range allows. It is
// used only to approximate a runtime version when no local binary is available.
func NPMLowerBound(raw string) (Version, bool) {
	return lowerBound(raw, modeNPM)
}

func lowerBound(raw string, mode parseMode) (Version, bool) {
	parsed, err := parse(raw, mode)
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
	if mode == modeComposer && len(lowest.pre) == 1 && lowest.pre[0] == "dev" {
		// Drop the -dev floor composerDevBounds adds; callers want a release.
		lowest = versionFromSegments(lowest.segments, nil)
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

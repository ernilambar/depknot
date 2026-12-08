package advisor

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
)

const dateLayout = "2006-01-02"

type candidate struct {
	release ecosystem.Release
	version constraint.Version
}

type evaluation struct {
	status   render.Status
	reason   render.ReasonCode
	message  string
	blockers []render.Blocker
	warnings []render.Warning
	until    time.Time
	// coUpdates lists locked dependencies the candidate needs moved too;
	// the update command then needs -W.
	coUpdates []string
	// release is the evaluated version's metadata, when fetched.
	release ecosystem.Release
}

func analyzeComposer(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, now time.Time, warnNewerThan time.Duration) scanResult {
	pkg := render.NewPackage()
	pkg.Name = task.dep.Name
	pkg.Ecosystem = render.EcosystemComposer
	pkg.Manifest = "composer.json"
	pkg.DependencyType = render.DependencyType(task.dep.Type)
	pkg.Installed = task.locked.Version
	pkg.Latest = task.locked.Version
	pkg.Bump = render.BumpNone

	if task.policy.Err != "" {
		return unknownResult(task, render.ReasonReleaseAgePolicy, task.policy.Err)
	}
	root, err := constraint.ParseComposer(task.dep.Constraint)
	if err != nil {
		return unknownResult(task, render.ReasonUnparsableConstraint, err.Error())
	}
	installed, err := constraint.ParseVersion(task.locked.Version)
	if err != nil {
		return unknownResult(task, render.ReasonUnparsableConstraint, fmt.Sprintf("parse installed version %q: %v", task.locked.Version, err))
	}
	releases, err := eco.Versions(ctx, task.dep.Name)
	if err != nil {
		reason := render.ReasonRegistryUnreachable
		if registry.IsAuth(err) {
			reason = render.ReasonRegistryAuthFailed
		}
		return unknownResult(task, reason, err.Error())
	}
	notes := composerNotes(task, releases)
	candidates := selectComposerCandidates(releases, installed, root, task.graph.PreferStable)
	if len(candidates) == 0 {
		pkg.Status = render.StatusAvailable
		pkg.ReasonCode = render.ReasonFitsConstraint
		pkg.Reason = "No newer eligible version."
		return scanResult{pkg: pkg, notes: notes}
	}

	latest := candidates[0]
	pkg.Latest = latest.release.Version
	pkg.Bump = ClassifyBump(installed, latest.version)
	newest := evaluateComposerCandidate(ctx, eco, task, root, latest, now)
	pkg.Status = newest.status
	pkg.ReasonCode = newest.reason
	pkg.Reason = newest.message
	if newest.blockers != nil {
		pkg.Blockers = newest.blockers
	}
	if newest.warnings != nil {
		pkg.Warnings = newest.warnings
	}

	target := ""
	targetEval := newest
	if newest.status == render.StatusAvailable {
		target = latest.release.Version
	} else if newest.status != render.StatusUnknown {
		for _, older := range candidates[1:] {
			result := evaluateComposerCandidate(ctx, eco, task, root, older, now)
			if result.status == render.StatusAvailable {
				target = older.release.Version
				targetEval = result
				break
			}
		}
	}
	command := ""
	if target != "" {
		pkg.Target = &target
		command = "composer update " + pkg.Name
		if len(targetEval.coUpdates) > 0 {
			command += " -W"
		}
	}

	if !policyApplies(task.policy, task.ecosystem, task.dep.Name, latest.version) {
		if warning := recentReleaseWarning(latest.release, now, warnNewerThan); warning != nil {
			pkg.Warnings = append(pkg.Warnings, *warning)
		}
	}

	pkg.NextAction = nextAction(pkg, newest, target, command)
	return scanResult{pkg: pkg, notes: notes}
}

func unknownResult(task scanTask, reason render.ReasonCode, message string) scanResult {
	pkg := basePackage(task, taskEcosystem(task))
	pkg.Status = render.StatusUnknown
	pkg.ReasonCode = reason
	pkg.Reason = message
	return scanResult{pkg: pkg}
}

func selectComposerCandidates(releases []ecosystem.Release, installed constraint.Version, root constraint.Constraint, preferStable bool) []candidate {
	allowPrerelease := root.TargetsPrerelease()
	seen := make(map[string]struct{}, len(releases))
	candidates := make([]candidate, 0, len(releases))
	for _, release := range releases {
		if _, ok := seen[release.Version]; ok {
			continue
		}
		seen[release.Version] = struct{}{}
		version, err := constraint.ParseVersion(release.Version)
		if err != nil || constraint.Compare(version, installed) <= 0 {
			continue
		}
		if version.IsPrerelease() && !allowPrerelease {
			continue
		}
		candidates = append(candidates, candidate{release: release, version: version})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if preferStable {
			aStable := candidates[i].version.Stability() == constraint.StabilityStable
			bStable := candidates[j].version.Stability() == constraint.StabilityStable
			if aStable != bStable {
				return aStable
			}
		}
		return constraint.Compare(candidates[i].version, candidates[j].version) > 0
	})
	return candidates
}

func evaluateComposerCandidate(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, root constraint.Constraint, cand candidate, now time.Time) evaluation {
	if !root.Matches(cand.version) {
		return outsideConstraint(task, cand, now)
	}
	blockers, problem := directBlockers(task, cand)
	if problem != "" {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: problem}
	}
	if len(blockers) > 0 {
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonDirectConflict,
			message:  directConflictMessage(task.dep.Name, blockers),
			blockers: blockers,
		}
	}
	blockers, coUpdates, problem := sharedBlockers(ctx, eco, task, cand, now)
	if problem != "" {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: problem}
	}
	if len(blockers) > 0 {
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonSharedDependencyConflict,
			message:  sharedConflictMessage(cand, blockers),
			blockers: blockers,
		}
	}

	var warnings []render.Warning
	coolBlockers, coolUntil, coolMessage, problem := transitiveCooldown(ctx, eco, task, cand, now)
	if problem != "" {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: problem}
	}
	if len(coolBlockers) > 0 {
		if task.policy.Block {
			return evaluation{
				status:   render.StatusCooldown,
				reason:   render.ReasonReleaseAgePolicyTransitive,
				message:  coolMessage,
				blockers: coolBlockers,
				until:    coolUntil,
			}
		}
		warnings = append(warnings, render.Warning{Code: "cooldown_not_blocking", Message: coolMessage})
	}

	runtime := runtimeBlockers(task, cand)
	if runtime.unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "a platform requirement has an unparsable constraint"}
	}
	warnings = append(warnings, runtime.warnings...)
	if len(runtime.blockers) > 0 {
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonRuntimePHP,
			message:  runtimeMessage(cand, runtime.blockers, task),
			blockers: runtime.blockers,
			warnings: warnings,
		}
	}

	ageWarnings, blocked := releaseAgeCheck(task, cand, now)
	warnings = append(warnings, ageWarnings...)
	if blocked != nil {
		blocked.warnings = append(blocked.warnings, warnings...)
		return *blocked
	}

	if task.policy.Abandoned && cand.release.Abandoned {
		message := "Composer policy blocks abandoned packages."
		if cand.release.Replacement != "" {
			message = fmt.Sprintf("Composer policy blocks abandoned packages; use %s instead.", cand.release.Replacement)
		}
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonAbandoned,
			message:  message,
			warnings: warnings,
		}
	}

	message := "Fits the current constraint and locked graph."
	if len(coUpdates) > 0 {
		message = fmt.Sprintf("Fits the current constraint; also updates %s (needs -W).", strings.Join(coUpdates, ", "))
	}
	return evaluation{
		status:    render.StatusAvailable,
		reason:    render.ReasonFitsConstraint,
		message:   message,
		warnings:  warnings,
		coUpdates: coUpdates,
	}
}

// directBlockers lists locked packages whose requirements or conflicts rule
// out the candidate. A non-empty problem means the check could not be made.
func directBlockers(task scanTask, cand candidate) ([]render.Blocker, string) {
	var blockers []render.Blocker
	packages := append([]ecosystem.Locked(nil), task.graph.Packages...)
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	for _, locked := range packages {
		if locked.Name == task.dep.Name {
			continue
		}
		if raw, ok := locked.Requires[task.dep.Name]; ok {
			required, err := constraint.ParseComposer(raw)
			if err != nil {
				return nil, unparsableMessage(locked.Name+" "+locked.Version, "requires", task.dep.Name, raw)
			}
			if !lockedProviderSatisfies(task.graph, task.dep.Name, required) && !required.Matches(cand.version) {
				blockers = append(blockers, render.Blocker{
					Type:       render.BlockerDirect,
					Package:    locked.Name,
					Version:    locked.Version,
					Constraint: raw,
				})
			}
		}
		if raw, ok := locked.Conflicts[task.dep.Name]; ok {
			conflict, err := constraint.ParseComposer(raw)
			if err != nil {
				return nil, unparsableMessage(locked.Name+" "+locked.Version, "conflicts with", task.dep.Name, raw)
			}
			if conflict.Matches(cand.version) {
				blockers = append(blockers, render.Blocker{
					Type:       render.BlockerDirect,
					Package:    locked.Name,
					Version:    locked.Version,
					Constraint: raw,
				})
			}
		}
		if raw, ok := cand.release.Conflicts[locked.Name]; ok {
			conflict, err := constraint.ParseComposer(raw)
			if err != nil {
				return nil, unparsableMessage(cand.release.Version, "conflicts with", locked.Name, raw)
			}
			version, ok := lockedVersion(locked)
			if !ok {
				return nil, lockedVersionProblem(locked, raw)
			}
			if conflict.Matches(version) {
				blockers = append(blockers, render.Blocker{
					Type:       render.BlockerDirect,
					Package:    locked.Name,
					Version:    locked.Version,
					Via:        task.dep.Name,
					Constraint: raw,
				})
			}
		}
	}
	return blockers, ""
}

// sharedBlockers lists dependencies the candidate needs at versions the
// locked graph cannot provide. A dependency that no other locked package or
// the root manifest holds back is not a blocker: it is returned in coUpdates,
// as "name constraint", because Composer moves it along with -W. A non-empty
// problem means the check could not be made.
func sharedBlockers(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, cand candidate, now time.Time) (blockers []render.Blocker, coUpdates []string, problem string) {
	names := make([]string, 0, len(cand.release.Requires))
	for name := range cand.release.Requires {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == task.dep.Name || isPlatformName(name) {
			continue
		}
		raw := cand.release.Requires[name]
		required, err := constraint.ParseComposer(raw)
		if err != nil {
			return nil, nil, unparsableMessage(cand.release.Version, "requires", name, raw)
		}
		if candidateProvides(cand.release, name, required) {
			continue
		}
		lockedDependency, ok := task.byName[name]
		if !ok {
			continue
		}
		version, ok := lockedVersion(lockedDependency)
		if !ok {
			return nil, nil, lockedVersionProblem(lockedDependency, raw)
		}
		if required.Matches(version) {
			continue
		}

		var otherConstraints []struct {
			locked ecosystem.Locked
			raw    string
		}
		for _, other := range task.graph.Packages {
			if other.Name == task.dep.Name || other.Name == name {
				continue
			}
			if otherRaw, ok := other.Requires[name]; ok {
				otherConstraints = append(otherConstraints, struct {
					locked ecosystem.Locked
					raw    string
				}{locked: other, raw: otherRaw})
			}
		}
		for _, direct := range task.graph.Direct {
			if direct.Name == name {
				otherConstraints = append(otherConstraints, struct {
					locked ecosystem.Locked
					raw    string
				}{locked: ecosystem.Locked{Name: manifestFor(task)}, raw: direct.Constraint})
			}
		}
		if len(otherConstraints) == 0 {
			// A newer dependency version that only the cooldown withholds is
			// reported by transitiveCooldown, not as a conflict.
			if requiredVersionGated(ctx, eco, task, name, required, now) {
				continue
			}
			releases, fetchErr := eco.Versions(ctx, name)
			if fetchErr == nil && len(matchingCandidates(releases, required)) > 0 {
				coUpdates = append(coUpdates, name+" "+raw)
				continue
			}
			blockers = append(blockers, render.Blocker{
				Type:       render.BlockerSharedDependency,
				Package:    name,
				Version:    lockedDependency.Version,
				Via:        name,
				Constraint: raw,
			})
			continue
		}

		var releases []ecosystem.Release
		var fetchErr error
		fetched := false
		conflictFound := false
		for _, other := range otherConstraints {
			otherRequired, parseErr := constraint.ParseComposer(other.raw)
			if parseErr != nil {
				return nil, nil, unparsableMessage(other.locked.Name+" "+other.locked.Version, "requires", name, other.raw)
			}
			if candidateProvides(cand.release, name, otherRequired) {
				continue
			}
			if !fetched {
				releases, fetchErr = eco.Versions(ctx, name)
				fetched = true
			}
			if fetchErr == nil && !versionsAllowBoth(releases, required, otherRequired) {
				conflictFound = true
				blockers = append(blockers, render.Blocker{
					Type:       render.BlockerSharedDependency,
					Package:    other.locked.Name,
					Version:    other.locked.Version,
					Via:        name,
					Constraint: other.raw,
				})
			}
		}
		if !conflictFound {
			if fetchErr == nil && fetched {
				coUpdates = append(coUpdates, name+" "+raw)
				continue
			}
			blockers = append(blockers, render.Blocker{
				Type:       render.BlockerSharedDependency,
				Package:    name,
				Version:    lockedDependency.Version,
				Via:        name,
				Constraint: raw,
			})
		}
	}
	return blockers, coUpdates, ""
}

// lockedVersion returns the version a locked package is compared at. A branch
// install falls back to its alias, which is how Composer resolves it.
func lockedVersion(locked ecosystem.Locked) (constraint.Version, bool) {
	if version, err := constraint.ParseVersion(locked.Version); err == nil {
		return version, true
	}
	for _, raw := range []string{locked.BranchAlias, locked.Version} {
		if raw == "" {
			continue
		}
		if version, err := constraint.ParseVersion(raw); err == nil {
			return version, true
		}
		if version, err := constraint.ParseBranchAlias(raw); err == nil {
			return version, true
		}
	}
	return constraint.Version{}, false
}

// lockedVersionProblem explains why a locked package cannot be checked
// against a requirement.
func lockedVersionProblem(locked ecosystem.Locked, raw string) string {
	if strings.HasPrefix(locked.Version, "dev-") {
		return fmt.Sprintf("%s is locked to branch %s with no alias; cannot check %s.", locked.Name, locked.Version, raw)
	}
	return fmt.Sprintf("%s is locked to %q, which is not a comparable version; cannot check %s.", locked.Name, locked.Version, raw)
}

func unparsableMessage(owner, relation, name, raw string) string {
	return fmt.Sprintf("%s %s %s %q, which cannot be parsed.", owner, relation, name, raw)
}

func versionsAllowBoth(releases []ecosystem.Release, a, b constraint.Constraint) bool {
	for _, release := range releases {
		version, err := constraint.ParseVersion(release.Version)
		if err == nil && a.Matches(version) && b.Matches(version) {
			return true
		}
	}
	return false
}

func candidateProvides(candidate ecosystem.Release, name string, required constraint.Constraint) bool {
	for _, field := range []map[string]string{candidate.Provides, candidate.Replaces} {
		if raw, ok := field[name]; ok {
			version, err := constraint.ParseVersion(raw)
			if err == nil && required.Matches(version) {
				return true
			}
		}
	}
	return false
}

func lockedProviderSatisfies(graph ecosystem.Graph, name string, required constraint.Constraint) bool {
	for _, pkg := range graph.Packages {
		if pkg.Name == name {
			continue
		}
		for _, field := range []map[string]string{pkg.Provides, pkg.Replaces} {
			if raw, ok := field[name]; ok {
				version, err := constraint.ParseVersion(raw)
				if err == nil && required.Matches(version) {
					return true
				}
			}
		}
	}
	return false
}

func directConflictMessage(name string, blockers []render.Blocker) string {
	parts := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		if blocker.Via != "" {
			parts = append(parts, fmt.Sprintf("%s conflicts with %s %s", blocker.Via, blocker.Package, blocker.Constraint))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s requires %s %s", blocker.Package, blocker.Version, name, blocker.Constraint))
	}
	return strings.Join(parts, "; ") + "."
}

// sharedConflictMessage names each shared dependency once, followed by every
// locked package that holds it back.
func sharedConflictMessage(cand candidate, blockers []render.Blocker) string {
	parts := make([]string, 0, len(blockers))
	holders := make(map[string]int)
	for _, blocker := range blockers {
		if blocker.Package == blocker.Via {
			parts = append(parts, fmt.Sprintf("%s needs %s %s; locked %s is %s", cand.release.Version, blocker.Via, blocker.Constraint, blocker.Package, blocker.Version))
			continue
		}
		holder := strings.TrimSpace(blocker.Package+" "+blocker.Version) + " (" + blocker.Constraint + ")"
		if i, ok := holders[blocker.Via]; ok {
			parts[i] += ", " + holder
			continue
		}
		holders[blocker.Via] = len(parts)
		parts = append(parts, fmt.Sprintf("%s needs %s %s; held by %s", cand.release.Version, blocker.Via, cand.release.Requires[blocker.Via], holder))
	}
	return strings.Join(parts, "; ") + "."
}

func composerNotes(task scanTask, releases []ecosystem.Release) []render.Note {
	var notes []render.Note
	latest := latestReleaseVersion(releases)
	seen := make(map[string]struct{})
	for _, release := range releases {
		if !release.Abandoned {
			continue
		}
		if release.Version != task.locked.Version && release.Version != latest {
			continue
		}
		if _, ok := seen[release.Version]; ok {
			continue
		}
		seen[release.Version] = struct{}{}
		message := "Package is abandoned."
		if release.Replacement != "" {
			message = fmt.Sprintf("Package is abandoned; use %s instead.", release.Replacement)
		}
		notes = append(notes, render.Note{Code: "abandoned", Package: task.dep.Name, Message: message})
	}
	return notes
}

func latestReleaseVersion(releases []ecosystem.Release) string {
	latest := ""
	var latestVersion constraint.Version
	for _, release := range releases {
		version, err := constraint.ParseVersion(release.Version)
		if err != nil {
			continue
		}
		if latest == "" || constraint.Compare(version, latestVersion) > 0 {
			latest = release.Version
			latestVersion = version
		}
	}
	return latest
}

func isPlatformName(name string) bool {
	if strings.Contains(name, "/") {
		return false
	}
	return name == "php" || name == "hhvm" || strings.HasPrefix(name, "php-") ||
		strings.HasPrefix(name, "ext-") || strings.HasPrefix(name, "lib-") ||
		name == "composer-plugin-api" || name == "composer-runtime-api"
}

// ClassifyBump classifies the change from installed to latest.
func ClassifyBump(installed, latest constraint.Version) render.Bump {
	if constraint.Compare(installed, latest) == 0 {
		return render.BumpNone
	}
	if installed.Major() != latest.Major() ||
		(installed.Major() == 0 && installed.Minor() != latest.Minor()) ||
		(installed.Major() == 0 && installed.Minor() == 0 && installed.Patch() != latest.Patch()) {
		return render.BumpMajor
	}
	if installed.Minor() != latest.Minor() {
		return render.BumpMinor
	}
	return render.BumpPatch
}

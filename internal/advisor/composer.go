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
}

func analyzeComposer(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, now time.Time, advisoryAge time.Duration) scanResult {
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
	candidates := selectComposerCandidates(releases, installed, root, task.graph.MinimumStability, task.graph.PreferStable)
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
	if newest.status == render.StatusAvailable {
		target = latest.release.Version
	} else if newest.status != render.StatusUnknown {
		for _, older := range candidates[1:] {
			result := evaluateComposerCandidate(ctx, eco, task, root, older, now)
			if result.status == render.StatusAvailable {
				target = older.release.Version
				break
			}
		}
	}
	if target != "" {
		pkg.Target = &target
	}

	if !policyApplies(task.policy, task.dep.Name, latest.version) {
		if warning := advisoryWarning(latest.release, now, advisoryAge); warning != nil {
			pkg.Warnings = append(pkg.Warnings, *warning)
		}
	}

	switch pkg.Status {
	case render.StatusAvailable:
		if target != "" {
			pkg.NextAction = render.NextAction{Type: render.NextActionCommand, Command: "composer update " + pkg.Name}
		}
	case render.StatusNeedsConstraintChange:
		pkg.NextAction = render.NextAction{
			Type: render.NextActionNone,
			Note: fmt.Sprintf("Edit the constraint to allow %s, then run your tests.", pkg.Latest),
		}
	case render.StatusBlocked:
		if target != "" {
			pkg.NextAction = render.NextAction{Type: render.NextActionCommand, Command: "composer update " + pkg.Name}
		} else {
			pkg.NextAction = render.NextAction{Type: render.NextActionNone, Note: pkg.Reason}
		}
	case render.StatusCooldown:
		pkg.NextAction = render.NextAction{
			Type:        render.NextActionWait,
			AvailableOn: newest.until.Format(dateLayout),
			Note:        cooldownNote(target, pkg.Installed),
		}
	}
	return scanResult{pkg: pkg, notes: notes}
}

func unknownResult(task scanTask, reason render.ReasonCode, message string) scanResult {
	pkg := render.NewPackage()
	pkg.Name = task.dep.Name
	pkg.Ecosystem = render.EcosystemComposer
	pkg.Manifest = "composer.json"
	pkg.DependencyType = render.DependencyType(task.dep.Type)
	pkg.Installed = task.locked.Version
	pkg.Latest = task.locked.Version
	pkg.Bump = render.BumpNone
	pkg.Status = render.StatusUnknown
	pkg.ReasonCode = reason
	pkg.Reason = message
	return scanResult{pkg: pkg}
}

func selectComposerCandidates(releases []ecosystem.Release, installed constraint.Version, root constraint.Constraint, minimumStability constraint.Stability, preferStable bool) []candidate {
	effectiveMinimum := min(minimumStability, root.Stability())
	seen := make(map[string]struct{}, len(releases))
	candidates := make([]candidate, 0, len(releases))
	for _, release := range releases {
		if _, ok := seen[release.Version]; ok {
			continue
		}
		seen[release.Version] = struct{}{}
		version, err := constraint.ParseVersion(release.Version)
		if err != nil || version.Stability() < effectiveMinimum || constraint.Compare(version, installed) <= 0 {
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
		return evaluation{
			status:  render.StatusNeedsConstraintChange,
			reason:  render.ReasonOutsideConstraint,
			message: fmt.Sprintf("%s is outside the current constraint %q.", cand.release.Version, task.dep.Constraint),
		}
	}
	blockers, unknown := directBlockers(task, cand)
	if unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "a locked package has an unparsable constraint"}
	}
	if len(blockers) > 0 {
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonDirectConflict,
			message:  directConflictMessage(task.dep.Name, blockers),
			blockers: blockers,
		}
	}
	blockers, unknown = sharedBlockers(ctx, eco, task, cand, now)
	if unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "a locked package has an unparsable constraint"}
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
	coolBlockers, coolUntil, coolMessage, unknown := transitiveCooldown(ctx, eco, task, cand, now)
	if unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "a locked package has an unparsable constraint"}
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

	if task.policy.Duration > 0 && !policyIgnored(task.policy, task.dep.Name, cand.version) {
		if cand.release.PublishedAt.IsZero() {
			warnings = append(warnings, render.Warning{
				Code:    "release_time_unknown",
				Message: "No publication time is available; the cooldown policy cannot gate this version.",
			})
		} else {
			until := cand.release.PublishedAt.Add(task.policy.Duration)
			if now.Before(until) {
				message := cooldownMessage(cand.release, task.policy, until, now)
				if task.policy.Block {
					return evaluation{
						status:   render.StatusCooldown,
						reason:   render.ReasonReleaseAgePolicy,
						message:  message,
						warnings: warnings,
						until:    until,
					}
				}
				warnings = append(warnings, render.Warning{Code: "cooldown_not_blocking", Message: message})
			}
		}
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

	return evaluation{
		status:   render.StatusAvailable,
		reason:   render.ReasonFitsConstraint,
		message:  "Fits the current constraint and locked graph.",
		warnings: warnings,
	}
}

func directBlockers(task scanTask, cand candidate) ([]render.Blocker, bool) {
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
				return nil, true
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
				return nil, true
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
				return nil, true
			}
			lockedVersion, err := constraint.ParseVersion(locked.Version)
			if err != nil {
				return nil, true
			}
			if conflict.Matches(lockedVersion) {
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
	return blockers, false
}

func sharedBlockers(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, cand candidate, now time.Time) ([]render.Blocker, bool) {
	var blockers []render.Blocker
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
			return nil, true
		}
		if candidateProvides(cand.release, name, required) {
			continue
		}
		lockedDependency, ok := task.byName[name]
		if !ok {
			continue
		}
		lockedVersion, err := constraint.ParseVersion(lockedDependency.Version)
		if err != nil {
			return nil, true
		}
		if required.Matches(lockedVersion) {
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
		if len(otherConstraints) == 0 {
			// A newer dependency version that only the cooldown withholds is
			// reported by transitiveCooldown, not as a conflict.
			if requiredVersionGated(ctx, eco, task, name, required, now) {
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
				return nil, true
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
			blockers = append(blockers, render.Blocker{
				Type:       render.BlockerSharedDependency,
				Package:    name,
				Version:    lockedDependency.Version,
				Via:        name,
				Constraint: raw,
			})
		}
	}
	return blockers, false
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

func sharedConflictMessage(cand candidate, blockers []render.Blocker) string {
	parts := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		if blocker.Package == blocker.Via {
			parts = append(parts, fmt.Sprintf("%s needs %s %s; locked %s is %s", cand.release.Version, blocker.Via, blocker.Constraint, blocker.Package, blocker.Version))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s needs %s %s; %s %s requires %s", cand.release.Version, blocker.Via, cand.release.Requires[blocker.Via], blocker.Package, blocker.Version, blocker.Constraint))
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

package advisor

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/render"
)

type runtimeResult struct {
	blockers []render.Blocker
	warnings []render.Warning
	unknown  bool
}

// transitiveCooldown reports whether a candidate needs a dependency version
// that the release-age policy still withholds. A non-empty problem means the
// check could not be made.
func transitiveCooldown(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, cand candidate, now time.Time) ([]render.Blocker, time.Time, string, string) {
	if task.policy.Duration <= 0 {
		return nil, time.Time{}, "", ""
	}
	names := make([]string, 0, len(cand.release.Requires))
	for name := range cand.release.Requires {
		names = append(names, name)
	}
	sort.Strings(names)

	var blockers []render.Blocker
	var until time.Time
	parts := make([]string, 0, len(names))
	for _, name := range names {
		if name == task.dep.Name || isPlatformName(name) {
			continue
		}
		raw := cand.release.Requires[name]
		required, err := parseConstraint(task.ecosystem, raw)
		if err != nil {
			return nil, time.Time{}, "", unparsableMessage(cand.release.Version, "requires", name, raw)
		}
		if candidateProvides(cand.release, name, required) {
			continue
		}
		locked, ok := task.byName[name]
		if !ok {
			continue
		}
		version, ok := lockedVersion(locked)
		if !ok {
			return nil, time.Time{}, "", lockedVersionProblem(locked, raw)
		}
		if required.Matches(version) {
			continue
		}
		releases, fetchErr := eco.Versions(ctx, name)
		if fetchErr != nil {
			continue
		}
		matching := matchingCandidates(releases, required, task.graph.MinimumStability)
		if len(matching) == 0 {
			continue
		}
		var soonest candidate
		allGated := true
		for _, match := range matching {
			if policyIgnored(task.policy, task.ecosystem, name, match.version) || match.release.PublishedAt.IsZero() {
				allGated = false
				break
			}
			gatedUntil := match.release.PublishedAt.Add(task.policy.Duration)
			if !now.Before(gatedUntil) {
				allGated = false
				break
			}
			if until.IsZero() || gatedUntil.Before(until) {
				until = gatedUntil
				soonest = match
			}
		}
		if !allGated {
			continue
		}
		blockers = append(blockers, render.Blocker{
			Type:       render.BlockerSharedDependency,
			Package:    name,
			Version:    soonest.release.Version,
			Via:        name,
			Constraint: raw,
		})
		parts = append(parts, fmt.Sprintf("%s needs %s %s; %s %s is inside the cooldown policy until %s",
			cand.release.Version, name, raw, name, soonest.release.Version, until.Format(dateLayout)))
	}
	if len(blockers) == 0 {
		return nil, time.Time{}, "", ""
	}
	return blockers, until, strings.Join(parts, "; ") + ".", ""
}

func requiredVersionGated(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, name string, required constraint.Constraint, now time.Time) bool {
	if task.policy.Duration <= 0 {
		return false
	}
	releases, err := eco.Versions(ctx, name)
	if err != nil {
		return false
	}
	matching := matchingCandidates(releases, required, task.graph.MinimumStability)
	if len(matching) == 0 {
		return false
	}
	for _, match := range matching {
		if policyIgnored(task.policy, task.ecosystem, name, match.version) || match.release.PublishedAt.IsZero() {
			return false
		}
		if !now.Before(match.release.PublishedAt.Add(task.policy.Duration)) {
			return false
		}
	}
	return true
}

func matchingCandidates(releases []ecosystem.Release, required constraint.Constraint, minimumStability constraint.Stability) []candidate {
	matches := make([]candidate, 0, len(releases))
	for _, release := range releases {
		version, err := constraint.ParseVersion(release.Version)
		if err != nil || version.Stability() < minimumStability || !required.Matches(version) {
			continue
		}
		matches = append(matches, candidate{release: release, version: version})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return constraint.Compare(matches[i].version, matches[j].version) > 0
	})
	return matches
}

func runtimeBlockers(task scanTask, cand candidate) runtimeResult {
	var result runtimeResult
	names := make([]string, 0, len(cand.release.Requires))
	for name := range cand.release.Requires {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if name != "php" && !strings.HasPrefix(name, "ext-") {
			continue
		}
		raw := cand.release.Requires[name]
		required, err := parseConstraint(task.ecosystem, raw)
		if err != nil {
			return runtimeResult{unknown: true}
		}
		platform, ok := task.graph.Platform[name]
		if !ok {
			if name == "php" || !task.graph.PlatformKnown {
				warning := render.Warning{
					Code:    "runtime_unknown",
					Message: fmt.Sprintf("Local PHP runtime was not inspected; %s requirements were not checked.", name),
				}
				result.warnings = appendWarning(result.warnings, warning)
				continue
			}
			result.blockers = append(result.blockers, render.Blocker{
				Type:       render.BlockerRuntime,
				Package:    name,
				Via:        task.dep.Name,
				Constraint: raw,
			})
			continue
		}
		version, err := constraint.ParseVersion(platform.Version)
		if err != nil {
			result.warnings = appendWarning(result.warnings, render.Warning{
				Code:    "runtime_unknown",
				Message: fmt.Sprintf("Platform version %q for %s could not be parsed.", platform.Version, name),
			})
			continue
		}
		if required.Matches(version) {
			continue
		}
		result.blockers = append(result.blockers, render.Blocker{
			Type:       render.BlockerRuntime,
			Package:    name,
			Version:    platform.Version,
			Via:        task.dep.Name,
			Constraint: raw,
		})
	}
	return result
}

func appendWarning(warnings []render.Warning, warning render.Warning) []render.Warning {
	for _, existing := range warnings {
		if existing.Code == warning.Code && existing.Message == warning.Message {
			return warnings
		}
	}
	return append(warnings, warning)
}

func runtimeMessage(cand candidate, blockers []render.Blocker, task scanTask) string {
	parts := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		platform := task.graph.Platform[blocker.Package]
		if blocker.Version == "" {
			parts = append(parts, fmt.Sprintf("%s requires %s %s; %s is not installed locally",
				cand.release.Version, blocker.Package, blocker.Constraint, blocker.Package))
			continue
		}
		source := platform.Source
		if source == "" {
			source = "observed runtime"
		}
		if platform.Assumed {
			source += ", assumed"
		}
		parts = append(parts, fmt.Sprintf("%s requires %s %s; platform has %s (%s)",
			cand.release.Version, blocker.Package, blocker.Constraint, platform.Version, source))
	}
	return strings.Join(parts, "; ") + "."
}

func cooldownMessage(release ecosystem.Release, p ecosystem.ReleaseAgePolicy, until, now time.Time) string {
	message := fmt.Sprintf("Released %s; the cooldown policy (%s) blocks it until %s.",
		humanAge(now.Sub(release.PublishedAt)), humanDuration(p.Duration), until.Format(dateLayout))
	if release.PublishedAtSource == ecosystem.PublishTimeAuthor {
		message += " Publication time is author-set (require-published-time: false)."
	}
	return message
}

func cooldownNote(target, installed string) string {
	if target != "" && target != installed {
		return "Installable today: " + target + "."
	}
	return "No newer version is installable yet."
}

func recentReleaseWarning(release ecosystem.Release, now time.Time, threshold time.Duration) *render.Warning {
	if threshold <= 0 || release.PublishedAt.IsZero() {
		return nil
	}
	age := now.Sub(release.PublishedAt)
	if age >= threshold {
		return nil
	}
	message := "Released " + humanAge(age) + "."
	if release.PublishedAtSource == ecosystem.PublishTimeAuthor {
		message += " Publication time is author-set."
	}
	return &render.Warning{Code: "recent_release", Message: message}
}

func parseConstraint(ecosystemName, raw string) (constraint.Constraint, error) {
	if ecosystemName == "composer" {
		return constraint.ParseComposer(raw)
	}
	return constraint.ParseNPM(raw)
}

func policyApplies(p ecosystem.ReleaseAgePolicy, ecosystemName, name string, version constraint.Version) bool {
	return (p.Duration > 0 || !p.Cutoff.IsZero()) && !policyIgnored(p, ecosystemName, name, version)
}

func policyIgnored(p ecosystem.ReleaseAgePolicy, ecosystemName, name string, version constraint.Version) bool {
	for _, rule := range p.Ignore {
		if !wildcardMatch(rule.Pattern, name) {
			continue
		}
		if rule.Constraint == "" {
			return true
		}
		parsed, err := parseConstraint(ecosystemName, rule.Constraint)
		if err != nil {
			continue
		}
		if parsed.Matches(version) {
			return true
		}
	}
	return false
}

// outsideConstraint evaluates a candidate the manifest excludes. The
// release-age policy still applies: a release inside the cooldown is not
// installable even after the constraint is edited.
func outsideConstraint(task scanTask, cand candidate, now time.Time) evaluation {
	message := fmt.Sprintf("%s is outside the current constraint %q.", cand.release.Version, task.dep.Constraint)
	warnings, gated := releaseAgeCheck(task, cand, now)
	if gated != nil {
		gated.message = message + " " + gated.message
		return *gated
	}
	return evaluation{
		status:   render.StatusNeedsConstraintChange,
		reason:   render.ReasonOutsideConstraint,
		message:  message,
		warnings: warnings,
	}
}

// releaseAgeCheck applies the project's release-age policy to one candidate.
func releaseAgeCheck(task scanTask, cand candidate, now time.Time) ([]render.Warning, *evaluation) {
	policy := task.policy
	if policy.Duration <= 0 && policy.Cutoff.IsZero() {
		return nil, nil
	}
	if policyIgnored(policy, task.ecosystem, task.dep.Name, cand.version) {
		return nil, nil
	}
	if cand.release.PublishedAt.IsZero() {
		if policy.Cutoff.IsZero() {
			return []render.Warning{{
				Code:    "release_time_unknown",
				Message: "No publication time is available; the cooldown policy cannot gate this version.",
			}}, nil
		}
		return nil, nil
	}
	if !policy.Cutoff.IsZero() && cand.release.PublishedAt.After(policy.Cutoff) {
		message := fmt.Sprintf("Published after the policy cutoff %s.", policy.Cutoff.Format(dateLayout))
		if policy.Block {
			return nil, &evaluation{
				status:  render.StatusCooldown,
				reason:  render.ReasonReleaseAgePolicy,
				message: message,
			}
		}
		return []render.Warning{{Code: "cooldown_not_blocking", Message: message}}, nil
	}
	if policy.Duration > 0 {
		until := cand.release.PublishedAt.Add(policy.Duration)
		if now.Before(until) {
			message := cooldownMessage(cand.release, policy, until, now)
			if policy.Block {
				return nil, &evaluation{
					status:  render.StatusCooldown,
					reason:  render.ReasonReleaseAgePolicy,
					message: message,
					until:   until,
				}
			}
			return []render.Warning{{Code: "cooldown_not_blocking", Message: message}}, nil
		}
	}
	return nil, nil
}

// wildcardMatch supports Composer's "*" and "?" package name wildcards.
func wildcardMatch(pattern, name string) bool {
	p, n := 0, 0
	star, match := -1, 0
	for n < len(name) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == name[n]):
			p++
			n++
		case p < len(pattern) && pattern[p] == '*':
			star = p
			match = n
			p++
		case star >= 0:
			p = star + 1
			match++
			n = match
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func humanAge(age time.Duration) string {
	if age < 0 {
		age = 0
	}
	switch {
	case age >= 48*time.Hour:
		return fmt.Sprintf("%d days ago", int(age/(24*time.Hour)))
	case age >= 24*time.Hour:
		return "1 day ago"
	case age >= 2*time.Hour:
		return fmt.Sprintf("%d hours ago", int(age/time.Hour))
	case age >= time.Hour:
		return "1 hour ago"
	case age >= 2*time.Minute:
		return fmt.Sprintf("%d minutes ago", int(age/time.Minute))
	case age >= time.Minute:
		return "1 minute ago"
	default:
		return "less than a minute ago"
	}
}

func humanDuration(d time.Duration) string {
	units := []struct {
		duration time.Duration
		name     string
	}{
		{7 * 24 * time.Hour, "week"},
		{24 * time.Hour, "day"},
		{time.Hour, "hour"},
		{time.Minute, "minute"},
		{time.Second, "second"},
	}
	for _, unit := range units {
		if d < unit.duration || d%unit.duration != 0 {
			continue
		}
		count := d / unit.duration
		if count == 1 {
			return "1 " + unit.name
		}
		return fmt.Sprintf("%d %ss", count, unit.name)
	}
	return d.String()
}

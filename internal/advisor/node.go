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

func analyzeTask(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, now time.Time, warnNewerThan time.Duration) scanResult {
	switch task.ecosystem {
	case "composer":
		return analyzeComposer(ctx, eco, task, now, warnNewerThan)
	case "npm", "pnpm", "bun":
		return analyzeNode(ctx, eco, task, now, warnNewerThan)
	case "go":
		return analyzeGo(ctx, eco, task, now, warnNewerThan)
	default:
		return unknownResult(task, render.ReasonRegistryUnreachable, fmt.Sprintf("unsupported ecosystem %q", task.ecosystem))
	}
}

func renderEcosystem(name string) string {
	switch name {
	case "composer":
		return string(render.EcosystemComposer)
	case "go":
		return string(render.EcosystemGo)
	default:
		return string(render.EcosystemNPM)
	}
}

func analyzeNode(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, now time.Time, warnNewerThan time.Duration) scanResult {
	pkg := basePackage(task, taskEcosystem(task))

	if task.policy.Err != "" {
		return unknownResult(task, render.ReasonReleaseAgePolicy, task.policy.Err)
	}
	root, err := constraint.ParseNPM(task.dep.Constraint)
	if err != nil {
		return unknownResult(task, render.ReasonUnparsableConstraint, err.Error())
	}
	installed, err := constraint.ParseVersion(task.locked.Version)
	if err != nil {
		return unknownResult(task, render.ReasonUnparsableConstraint, fmt.Sprintf("parse installed version %q: %v", task.locked.Version, err))
	}
	releases, err := eco.Versions(ctx, registryPackageName(task))
	if err != nil {
		reason := render.ReasonRegistryUnreachable
		if registry.IsAuth(err) {
			reason = render.ReasonRegistryAuthFailed
		}
		return unknownResult(task, reason, err.Error())
	}
	for _, release := range releases {
		if release.Version == task.locked.Version && release.Deprecated != "" {
			pkg.Warnings = append(pkg.Warnings, render.Warning{
				Code:    "deprecated",
				Message: "Installed version is deprecated: " + release.Deprecated,
			})
		}
	}
	candidates := selectNodeCandidates(releases, installed, root)
	if len(candidates) == 0 {
		pkg.Status = render.StatusAvailable
		pkg.ReasonCode = render.ReasonFitsConstraint
		pkg.Reason = "No newer eligible version."
		return scanResult{pkg: pkg}
	}

	latest := candidates[0]
	pkg.Latest = latest.release.Version
	pkg.Bump = ClassifyBump(installed, latest.version)
	newest := evaluateNodeCandidate(ctx, eco, task, root, latest, now)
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
			result := evaluateNodeCandidate(ctx, eco, task, root, older, now)
			if result.status == render.StatusAvailable {
				target = older.release.Version
				break
			}
		}
	}
	command := ""
	if target != "" {
		pkg.Target = &target
		command = updateCommand(task)
	}

	if !policyApplies(task.policy, task.ecosystem, task.dep.Name, latest.version) {
		if warning := recentReleaseWarning(latest.release, now, warnNewerThan); warning != nil {
			pkg.Warnings = append(pkg.Warnings, *warning)
		}
	}

	pkg.NextAction = nextAction(pkg, newest, target, command)
	return scanResult{pkg: pkg}
}

// nextAction picks what the user should do for a package. command, when set,
// installs target, the highest version installable today; it is attached even
// when the newest release needs a constraint change or waits on a cooldown, so
// the in-range update still reaches the suggested commands.
func nextAction(pkg render.Package, newest evaluation, target, command string) render.NextAction {
	switch pkg.Status {
	case render.StatusAvailable:
		if command != "" {
			return render.NextAction{Type: render.NextActionCommand, Command: command}
		}
	case render.StatusNeedsConstraintChange:
		note := fmt.Sprintf("Edit the constraint to allow %s, then run your tests.", pkg.Latest)
		if command != "" {
			return render.NextAction{Type: render.NextActionCommand, Command: command, Note: note}
		}
		return render.NextAction{Type: render.NextActionNone, Note: note}
	case render.StatusBlocked:
		if command != "" {
			return render.NextAction{Type: render.NextActionCommand, Command: command}
		}
		return render.NextAction{Type: render.NextActionNone, Note: pkg.Reason}
	case render.StatusCooldown:
		if !newest.until.IsZero() {
			return render.NextAction{
				Type:        render.NextActionWait,
				Command:     command,
				AvailableOn: newest.until.Format(dateLayout),
				Note:        cooldownNote(target, pkg.Installed),
			}
		}
		return render.NextAction{Type: render.NextActionNone, Command: command, Note: pkg.Reason}
	}
	return render.NextAction{Type: render.NextActionNone}
}

func taskEcosystem(task scanTask) render.Ecosystem {
	switch task.ecosystem {
	case "composer":
		return render.EcosystemComposer
	case "go":
		return render.EcosystemGo
	default:
		return render.EcosystemNPM
	}
}

func basePackage(task scanTask, ecosystemName render.Ecosystem) render.Package {
	pkg := render.NewPackage()
	pkg.Name = task.dep.Name
	pkg.Ecosystem = ecosystemName
	pkg.Manifest = manifestFor(task)
	pkg.DependencyType = render.DependencyType(task.dep.Type)
	pkg.Installed = task.locked.Version
	pkg.Latest = task.locked.Version
	pkg.Bump = render.BumpNone
	return pkg
}

func manifestFor(task scanTask) string {
	if task.dep.Manifest != "" {
		return task.dep.Manifest
	}
	switch task.ecosystem {
	case "composer":
		return "composer.json"
	case "go":
		return "go.mod"
	default:
		return "package.json"
	}
}

func registryPackageName(task scanTask) string {
	if task.dep.RegistryName != "" {
		return task.dep.RegistryName
	}
	return task.dep.Name
}

func updateCommand(task scanTask) string {
	manager := task.graph.Manager
	if manager == "" {
		manager = task.ecosystem
	}
	return manager + " update " + task.dep.Name
}

func selectNodeCandidates(releases []ecosystem.Release, installed constraint.Version, root constraint.Constraint) []candidate {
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
		if release.Deprecated != "" {
			continue
		}
		if version.IsPrerelease() && !root.Matches(version) {
			continue
		}
		candidates = append(candidates, candidate{release: release, version: version})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return constraint.Compare(candidates[i].version, candidates[j].version) > 0
	})
	return candidates
}

func evaluateNodeCandidate(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, root constraint.Constraint, cand candidate, now time.Time) evaluation {
	if !root.Matches(cand.version) {
		return outsideConstraint(task, cand, now)
	}

	peers := nodePeerBlockers(task, cand)
	if peers.unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "a peer dependency has an unparsable constraint"}
	}
	var warnings []render.Warning
	if len(peers.blockers) > 0 {
		message := joinMessages(peers.messages)
		if task.graph.PeerBlocking {
			return evaluation{
				status:   render.StatusBlocked,
				reason:   render.ReasonPeerConflict,
				message:  message,
				blockers: peers.blockers,
			}
		}
		warnings = append(warnings, render.Warning{Code: "peer_conflict", Message: message})
	}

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

	engine := nodeEngineBlocks(task, cand)
	if engine.unknown {
		return evaluation{status: render.StatusUnknown, reason: render.ReasonUnparsableConstraint, message: "an engines range is unparsable"}
	}
	warnings = append(warnings, engine.warnings...)
	if len(engine.blockers) > 0 {
		return evaluation{
			status:   render.StatusBlocked,
			reason:   render.ReasonRuntimeNode,
			message:  engineMessage(cand, engine.blockers, task),
			blockers: engine.blockers,
			warnings: warnings,
		}
	}

	ageWarnings, blocked := releaseAgeCheck(task, cand, now)
	warnings = append(warnings, ageWarnings...)
	if blocked != nil {
		blocked.warnings = append(blocked.warnings, warnings...)
		return *blocked
	}

	if summary := peerSummary(cand); summary != "" {
		warnings = append(warnings, render.Warning{Code: "peer_dependencies", Message: summary})
	}
	return evaluation{
		status:   render.StatusAvailable,
		reason:   render.ReasonFitsConstraint,
		message:  "Fits the current constraint and locked graph.",
		warnings: warnings,
	}
}

func peerSummary(cand candidate) string {
	if len(cand.release.Peers) == 0 {
		return ""
	}
	names := make([]string, 0, len(cand.release.Peers))
	for name := range cand.release.Peers {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+" "+cand.release.Peers[name])
	}
	return fmt.Sprintf("Peer dependencies of %s: %s.", cand.release.Version, strings.Join(parts, ", "))
}

type peerResult struct {
	blockers []render.Blocker
	messages []string
	unknown  bool
}

func nodePeerBlockers(task scanTask, cand candidate) peerResult {
	var result peerResult
	peers := make([]string, 0, len(cand.release.Peers))
	for name := range cand.release.Peers {
		peers = append(peers, name)
	}
	sort.Strings(peers)
	for _, name := range peers {
		if cand.release.PeerOptional[name] {
			continue
		}
		raw := cand.release.Peers[name]
		required, err := constraint.ParseNPM(raw)
		if err != nil {
			return peerResult{unknown: true}
		}
		locked, ok := task.byName[name]
		if !ok || locked.Version == "" {
			continue
		}
		lockedVersion, err := constraint.ParseVersion(locked.Version)
		if err != nil {
			continue
		}
		if required.Matches(lockedVersion) {
			continue
		}
		result.blockers = append(result.blockers, render.Blocker{
			Type:       render.BlockerPeer,
			Package:    name,
			Version:    locked.Version,
			Via:        task.dep.Name,
			Constraint: raw,
		})
		result.messages = append(result.messages, fmt.Sprintf(
			"%s needs peer %s %s; locked %s is %s", cand.release.Version, name, raw, name, locked.Version))
	}

	packages := append([]ecosystem.Locked(nil), task.graph.Packages...)
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })
	for _, locked := range packages {
		if locked.Name == task.dep.Name {
			continue
		}
		raw, ok := locked.Peers[task.dep.Name]
		if !ok || locked.PeerOptional[task.dep.Name] {
			continue
		}
		required, err := constraint.ParseNPM(raw)
		if err != nil {
			return peerResult{unknown: true}
		}
		if required.Matches(cand.version) {
			continue
		}
		result.blockers = append(result.blockers, render.Blocker{
			Type:       render.BlockerPeer,
			Package:    locked.Name,
			Version:    locked.Version,
			Via:        task.dep.Name,
			Constraint: raw,
		})
		result.messages = append(result.messages, fmt.Sprintf(
			"%s %s requires peer %s %s; candidate is %s",
			locked.Name, locked.Version, task.dep.Name, raw, cand.release.Version))
	}
	return result
}

func nodeEngineBlocks(task scanTask, cand candidate) runtimeResult {
	var result runtimeResult
	raw, ok := cand.release.Engines["node"]
	if !ok || raw == "" {
		return result
	}
	required, err := constraint.ParseNPM(raw)
	if err != nil {
		return runtimeResult{unknown: true}
	}
	platform, known := task.graph.Platform["node"]
	if !known || !task.graph.PlatformKnown {
		result.warnings = appendWarning(result.warnings, render.Warning{
			Code:    "runtime_unknown",
			Message: "Local Node.js version was not inspected; engines requirements were not checked.",
		})
		return result
	}
	version, err := constraint.ParseVersion(platform.Version)
	if err != nil {
		result.warnings = appendWarning(result.warnings, render.Warning{
			Code:    "runtime_unknown",
			Message: fmt.Sprintf("Platform version %q for node could not be parsed.", platform.Version),
		})
		return result
	}
	if required.Matches(version) {
		return result
	}
	message := fmt.Sprintf("engines.node %s is not satisfied by Node.js %s", raw, platform.Version)
	if !task.graph.EngineStrict {
		result.warnings = append(result.warnings, render.Warning{Code: "engine_mismatch", Message: message})
		return result
	}
	result.blockers = append(result.blockers, render.Blocker{
		Type:       render.BlockerRuntime,
		Package:    "node",
		Version:    platform.Version,
		Via:        task.dep.Name,
		Constraint: raw,
	})
	return result
}

func engineMessage(cand candidate, blockers []render.Blocker, task scanTask) string {
	parts := make([]string, 0, len(blockers))
	for _, blocker := range blockers {
		platform := task.graph.Platform["node"]
		parts = append(parts, fmt.Sprintf("%s requires node %s; platform has %s and engine-strict is enabled",
			cand.release.Version, blocker.Constraint, platform.Version))
	}
	return joinMessages(parts)
}

func joinMessages(parts []string) string {
	if len(parts) == 0 {
		return "Dependency requirements could not be satisfied."
	}
	message := parts[0]
	for _, part := range parts[1:] {
		message += "; " + part
	}
	return message + "."
}

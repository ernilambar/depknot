package advisor

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// releaseDetailer fetches one version's metadata lazily, so listing a module
// with hundreds of releases stays cheap.
type releaseDetailer interface {
	Details(ctx context.Context, module, version string) (ecosystem.Release, error)
}

// goProject exposes the go.mod facts the advisor needs beyond the locked graph.
type goProject interface {
	GoDirective() string
	GoRuntime() (string, bool, string)
	Replaced(module, version string) (string, bool)
	Excluded(module, version string) bool
	NewerMajor(ctx context.Context, modulePath string) (string, string, bool)
}

// analyzeGo evaluates a Go module requirement. Minimum version selection never
// conflicts: a newer version inside the same module path always fits, while a
// newer major is a different module path that needs an import change.
func analyzeGo(ctx context.Context, eco ecosystem.Ecosystem, task scanTask, now time.Time, warnNewerThan time.Duration) scanResult {
	pkg := basePackage(task, render.EcosystemGo)
	detailer, ok := eco.(releaseDetailer)
	if !ok {
		return unknownResult(task, render.ReasonRegistryUnreachable, "the go ecosystem cannot fetch version details")
	}
	project, _ := eco.(goProject)
	installed := task.locked.Version
	if installed == "" || !semver.IsValid(installed) {
		return unknownResult(task, render.ReasonUnparsableConstraint, fmt.Sprintf("parse installed version %q: not a Go version", installed))
	}
	releases, err := eco.Versions(ctx, registryPackageName(task))
	if err != nil {
		return unknownResult(task, registryReason(err), err.Error())
	}
	for _, release := range releases {
		if release.Version != installed {
			continue
		}
		if release.Deprecated != "" {
			pkg.Warnings = append(pkg.Warnings, render.Warning{
				Code:    "deprecated",
				Message: "Installed version is deprecated: " + release.Deprecated,
			})
		}
		if release.Retracted {
			pkg.Warnings = append(pkg.Warnings, render.Warning{
				Code:    "retracted",
				Message: "Installed version is retracted.",
			})
		}
	}

	candidates := selectGoCandidates(releases, installed, task.dep.Name, project)
	cache := make(map[string]evaluation, len(candidates))
	evaluate := func(c candidate) evaluation {
		if result, ok := cache[c.release.Version]; ok {
			return result
		}
		result := evaluateGoCandidate(ctx, detailer, project, task, c)
		cache[c.release.Version] = result
		return result
	}
	installable := func() string {
		for _, c := range candidates {
			if evaluate(c).status == render.StatusAvailable {
				return c.release.Version
			}
		}
		return ""
	}

	if project != nil {
		if path, version, found := project.NewerMajor(ctx, task.dep.Name); found {
			pkg.Latest = version
			pkg.Bump = classifyGoBump(installed, version)
			pkg.Status = render.StatusNeedsConstraintChange
			pkg.ReasonCode = render.ReasonOutsideConstraint
			pkg.Reason = fmt.Sprintf("%s is a new module path %s; update imports.", goMajorLabel(path), path)
			target := installable()
			command := ""
			if target != "" {
				pkg.Target = &target
				command = goUpdateCommand(task, target)
			}
			pkg.NextAction = nextAction(pkg, evaluation{status: render.StatusNeedsConstraintChange, reason: pkg.ReasonCode}, target, command)
			return scanResult{pkg: pkg}
		}
	}
	if len(candidates) == 0 {
		pkg.Status = render.StatusAvailable
		pkg.ReasonCode = render.ReasonFitsConstraint
		pkg.Reason = "No newer eligible version."
		return scanResult{pkg: pkg}
	}

	latest := candidates[0]
	pkg.Latest = latest.release.Version
	pkg.Bump = classifyGoBump(installed, latest.release.Version)
	newest := evaluate(latest)
	pkg.Status = newest.status
	pkg.ReasonCode = newest.reason
	pkg.Reason = newest.message
	if newest.blockers != nil {
		pkg.Blockers = newest.blockers
	}
	pkg.Warnings = append(pkg.Warnings, newest.warnings...)

	target := ""
	if newest.status == render.StatusAvailable {
		target = latest.release.Version
	} else if newest.status != render.StatusUnknown {
		target = installable()
	}
	command := ""
	if target != "" {
		pkg.Target = &target
		command = goUpdateCommand(task, target)
	}
	if warning := recentReleaseWarning(newest.release, now, warnNewerThan); warning != nil {
		pkg.Warnings = append(pkg.Warnings, *warning)
	}
	pkg.NextAction = nextAction(pkg, newest, target, command)
	return scanResult{pkg: pkg}
}

func registryReason(err error) render.ReasonCode {
	if registry.IsAuth(err) {
		return render.ReasonRegistryAuthFailed
	}
	return render.ReasonRegistryUnreachable
}

// parseFailure marks an error caused by an unparsable manifest.
type parseFailure interface {
	ParseFailure() bool
}

func detailReason(err error) render.ReasonCode {
	var failure parseFailure
	if errors.As(err, &failure) && failure.ParseFailure() {
		return render.ReasonUnparsableConstraint
	}
	return registryReason(err)
}

func goUpdateCommand(task scanTask, target string) string {
	return "go get " + task.dep.Name + "@" + target
}

func selectGoCandidates(releases []ecosystem.Release, installed, modulePath string, project goProject) []candidate {
	installedPrerelease := semver.Prerelease(installed) != ""
	seen := make(map[string]struct{}, len(releases))
	candidates := make([]candidate, 0, len(releases))
	for _, release := range releases {
		if release.Retracted {
			continue
		}
		if _, ok := seen[release.Version]; ok {
			continue
		}
		seen[release.Version] = struct{}{}
		if !semver.IsValid(release.Version) || semver.Compare(release.Version, installed) <= 0 {
			continue
		}
		if semver.Prerelease(release.Version) != "" && !installedPrerelease {
			continue
		}
		if project != nil && project.Excluded(modulePath, release.Version) {
			continue
		}
		version, err := constraint.ParseVersion(release.Version)
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{release: release, version: version})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return semver.Compare(candidates[i].release.Version, candidates[j].release.Version) > 0
	})
	return candidates
}

func evaluateGoCandidate(ctx context.Context, detailer releaseDetailer, project goProject, task scanTask, cand candidate) evaluation {
	release, err := detailer.Details(ctx, registryPackageName(task), cand.release.Version)
	if err != nil {
		return evaluation{status: render.StatusUnknown, reason: detailReason(err), message: err.Error()}
	}
	result := evaluation{release: release}
	var warnings []render.Warning

	directive := release.Engines["go"]
	mainGo := ""
	toolchain, known, mode := "", false, "auto"
	if project != nil {
		mainGo = project.GoDirective()
		toolchain, known, mode = project.GoRuntime()
	}
	if directive != "" {
		switch {
		case !known:
			warnings = append(warnings, render.Warning{
				Code:    "runtime_unknown",
				Message: "Local Go toolchain was not inspected; go directives were not checked.",
			})
		case compareGoVersions(directive, toolchain) > 0 && mode == "local":
			result.status = render.StatusBlocked
			result.reason = render.ReasonRuntimeGo
			result.message = fmt.Sprintf("%s requires go %s; local toolchain is go%s and GOTOOLCHAIN=local.", release.Version, directive, toolchain)
			result.blockers = []render.Blocker{{
				Type:       render.BlockerRuntime,
				Package:    "go",
				Version:    toolchain,
				Via:        task.dep.Name,
				Constraint: directive,
			}}
			result.warnings = warnings
			return result
		}
		if mainGo != "" && compareGoVersions(directive, mainGo) > 0 {
			warnings = append(warnings, render.Warning{
				Code:    "go_directive_raise",
				Message: fmt.Sprintf("Raises the go directive to %s.", directive),
			})
		}
	}

	names := make([]string, 0, len(release.Requires))
	for name := range release.Requires {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		required := release.Requires[name]
		if name == task.dep.Name || !semver.IsValid(required) {
			continue
		}
		locked, ok := task.byName[name]
		if !ok || !semver.IsValid(locked.Version) {
			continue
		}
		if semver.Compare(required, locked.Version) <= 0 {
			continue
		}
		if project != nil {
			if target, ok := project.Replaced(name, required); ok {
				return evaluation{
					status:  render.StatusUnknown,
					reason:  render.ReasonUnparsableConstraint,
					message: fmt.Sprintf("%s requires %s %s, but the module is replaced by %s; the version cannot be determined.", release.Version, name, required, target),
				}
			}
			if project.Excluded(name, required) {
				return evaluation{
					status:  render.StatusUnknown,
					reason:  render.ReasonUnparsableConstraint,
					message: fmt.Sprintf("%s requires %s %s, which the main module excludes.", release.Version, name, required),
				}
			}
		}
		warnings = append(warnings, render.Warning{
			Code:    "raises_dependency",
			Message: fmt.Sprintf("Also upgrades %s %s → %s.", name, locked.Version, required),
		})
	}

	result.status = render.StatusAvailable
	result.reason = render.ReasonFitsConstraint
	result.message = "Fits the current requirement and locked graph."
	result.warnings = warnings
	return result
}

func compareGoVersions(a, b string) int {
	return semver.Compare(goSemver(a), goSemver(b))
}

func isPseudoVersion(version string) bool { return module.IsPseudoVersion(version) }

func goSemver(version string) string {
	if strings.HasPrefix(version, "v") {
		return version
	}
	return "v" + version
}

func classifyGoBump(installed, latest string) render.Bump {
	a, err := constraint.ParseVersion(installed)
	if err != nil {
		return render.BumpMajor
	}
	b, err := constraint.ParseVersion(latest)
	if err != nil {
		return render.BumpMajor
	}
	return ClassifyBump(a, b)
}

func goMajorLabel(modulePath string) string {
	_, pathMajor, ok := module.SplitPathVersion(modulePath)
	if !ok || pathMajor == "" {
		return "A newer major"
	}
	return "v" + strings.TrimPrefix(strings.TrimPrefix(pathMajor, "/v"), ".v")
}

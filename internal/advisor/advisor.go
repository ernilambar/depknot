// Package advisor computes verdicts, blocker chains, and bump
// classification.
package advisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/constraint"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/render"
	"golang.org/x/sync/errgroup"
)

// Options controls a scan.
type Options struct {
	IncludeDev    bool
	Package       string
	WarnNewerThan time.Duration
}

// Scanner scans projects using a set of ecosystems.
type Scanner struct {
	Ecosystems []ecosystem.Ecosystem
	Now        func() time.Time
}

type scanTask struct {
	project   ecosystem.Project
	ecosystem string
	graph     ecosystem.Graph
	policy    ecosystem.ReleaseAgePolicy
	dep       ecosystem.DirectDependency
	locked    ecosystem.Locked
	byName    map[string]ecosystem.Locked
}

type scanResult struct {
	pkg   render.Package
	notes []render.Note
}

// Scan detects and scans projects under dir.
func (s *Scanner) Scan(ctx context.Context, dir string, opts Options) (render.Document, error) {
	started := time.Now()
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	current := now()
	warnNewerThan := opts.WarnNewerThan
	if warnNewerThan <= 0 {
		warnNewerThan = 7 * 24 * time.Hour
	}
	doc := render.NewDocument(current)
	info, err := os.Stat(dir)
	if err != nil {
		return doc, err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}

	projectCount := 0
	packageMatched := opts.Package == ""
	lockfiles := make(map[string]struct{})
	var results []scanResult
	for _, eco := range s.Ecosystems {
		projects, detectErr := eco.Detect(dir)
		if detectErr != nil {
			return doc, detectErr
		}
		for _, project := range projects {
			projectCount++
			if project.LockfilePath != "" {
				lockfiles[filepath.Base(project.LockfilePath)] = struct{}{}
			}
			graph, parseErr := eco.Parse(project)
			if parseErr != nil {
				return doc, parseErr
			}
			if !packageMatched {
				for _, dep := range graph.Direct {
					if dep.Name == opts.Package {
						packageMatched = true
						break
					}
				}
			}
			projectPolicy, policyErr := eco.Policy(project)
			if policyErr != nil {
				return doc, policyErr
			}
			if project.Warning != "" {
				doc.Notes = append(doc.Notes, render.Note{Code: "manager_selection", Message: project.Warning})
			}
			for _, warning := range graph.Warnings {
				doc.Notes = append(doc.Notes, render.Note{Code: "scan_warning", Message: warning})
			}
			for _, note := range projectPolicy.Notes {
				doc.Notes = append(doc.Notes, render.Note{Code: note.Code, Message: note.Message})
			}
			if projectPolicy.Err != "" {
				doc.Notes = append(doc.Notes, render.Note{Code: "invalid_release_age_policy", Message: projectPolicy.Err})
			}
			if projectPolicy.Enforced && projectPolicy.Err == "" {
				excludes := projectPolicy.Excludes
				if excludes == nil {
					excludes = []string{}
				}
				minAge := formatReleaseAge(projectPolicy.Duration)
				if projectPolicy.Duration == 0 && !projectPolicy.Cutoff.IsZero() {
					minAge = "before " + projectPolicy.Cutoff.Format("2006-01-02")
				}
				doc.Policies = append(doc.Policies, render.Policy{
					Ecosystem:     renderEcosystem(eco.Name()),
					Manager:       eco.Name(),
					MinReleaseAge: minAge,
					Source:        projectPolicy.Source,
					Excludes:      excludes,
				})
			}
			tasks, notes := buildTasks(eco, project, graph, projectPolicy, opts)
			doc.Notes = append(doc.Notes, notes...)
			projectResults := make([]scanResult, len(tasks))
			group, groupCtx := errgroup.WithContext(ctx)
			group.SetLimit(8)
			for i := range tasks {
				group.Go(func() (err error) {
					defer func() {
						if r := recover(); r != nil {
							err = fmt.Errorf("internal failure analyzing %s: %v", tasks[i].dep.Name, r)
						}
					}()
					projectResults[i] = analyzeTask(groupCtx, eco, tasks[i], current, warnNewerThan)
					return nil
				})
			}
			if waitErr := group.Wait(); waitErr != nil {
				return doc, waitErr
			}
			results = append(results, projectResults...)
		}
	}
	if projectCount == 0 {
		return doc, fmt.Errorf("no supported manifest and lockfile found in %s", dir)
	}
	if !packageMatched {
		return doc, fmt.Errorf("package %q is not a direct dependency in %s", opts.Package, dir)
	}
	for _, result := range results {
		doc.Packages = append(doc.Packages, result.pkg)
		doc.Notes = append(doc.Notes, result.notes...)
	}
	sortPackages(doc.Packages)
	sort.Slice(doc.Notes, func(i, j int) bool {
		if doc.Notes[i].Package != doc.Notes[j].Package {
			return doc.Notes[i].Package < doc.Notes[j].Package
		}
		return doc.Notes[i].Code < doc.Notes[j].Code
	})
	summarize(&doc)
	doc.Lockfiles = sortedLockfiles(lockfiles)
	doc.Elapsed = time.Since(started)
	return doc, nil
}

func sortedLockfiles(seen map[string]struct{}) []string {
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func buildTasks(eco ecosystem.Ecosystem, project ecosystem.Project, graph ecosystem.Graph, projectPolicy ecosystem.ReleaseAgePolicy, opts Options) ([]scanTask, []render.Note) {
	ecosystemName := eco.Name()
	byName := make(map[string]ecosystem.Locked, len(graph.Packages))
	for _, pkg := range graph.Packages {
		byName[pkg.Name] = pkg
	}
	tasks := make([]scanTask, 0, len(graph.Direct))
	var notes []render.Note
	for _, dep := range graph.Direct {
		if opts.Package != "" && dep.Name != opts.Package {
			continue
		}
		if !opts.IncludeDev && dep.Type == ecosystem.DependencyDev {
			continue
		}
		locked, ok := byName[dep.Name]
		if !ok && dep.RegistryName != "" {
			locked = byName[dep.RegistryName]
		}
		switch ecosystemName {
		case "composer":
			parsed, err := constraint.ParseComposer(dep.Constraint)
			if err == nil && parsed.IsBranch() {
				code := "dev_branch"
				message := fmt.Sprintf("Pinned to %s (untagged branch).", dep.Constraint)
				if commit := parsed.BranchCommit(); commit != "" {
					code = "commit_pin"
					message = fmt.Sprintf("Pinned to %s#%s (untagged commit).", parsed.BranchName(), commit)
				}
				notes = append(notes, render.Note{Code: code, Package: dep.Name, Message: message})
				continue
			}
			if isBranchVersion(locked.Version) {
				notes = append(notes, render.Note{
					Code:    "dev_branch",
					Package: dep.Name,
					Message: fmt.Sprintf("Installed from branch %s; update analysis skipped.", locked.Version),
				})
				continue
			}
			if hasWildcard(dep.Constraint) {
				notes = append(notes, render.Note{
					Code:    "wildcard_constraint",
					Package: dep.Name,
					Message: fmt.Sprintf("Constraint %q contains a wildcard.", dep.Constraint),
				})
			}
			if locked.PackageType == "composer-plugin" {
				notes = append(notes, render.Note{
					Code:    "composer_plugin",
					Package: dep.Name,
					Message: "Composer plugin; review plugin compatibility before updating.",
				})
			}
		case "go":
			if goEco, ok := eco.(goProject); ok {
				if target, replaced := goEco.Replaced(dep.Name, dep.Constraint); replaced {
					notes = append(notes, render.Note{
						Code:    "replaced",
						Package: dep.Name,
						Message: fmt.Sprintf("Replaced by %s; update analysis skipped.", target),
					})
					continue
				}
			}
			if isPseudoVersion(dep.Constraint) {
				notes = append(notes, render.Note{
					Code:    "pseudo_version",
					Package: dep.Name,
					Message: "Installed from a pseudo-version; tagged releases are compared.",
				})
			}
		default:
			if hasWildcard(dep.Constraint) {
				notes = append(notes, render.Note{
					Code:    "wildcard_constraint",
					Package: dep.Name,
					Message: fmt.Sprintf("Constraint %q contains a wildcard.", dep.Constraint),
				})
			}
			if dep.RegistryName != "" && dep.RegistryName != dep.Name {
				notes = append(notes, render.Note{
					Code:    "alias",
					Package: dep.Name,
					Message: fmt.Sprintf("Aliased to %s; versions are checked for that package.", dep.RegistryName),
				})
			}
		}
		tasks = append(tasks, scanTask{
			project:   project,
			ecosystem: ecosystemName,
			graph:     graph,
			policy:    projectPolicy,
			dep:       dep,
			locked:    locked,
			byName:    byName,
		})
	}
	return tasks, notes
}

func hasWildcard(raw string) bool {
	return strings.Contains(raw, "*") || strings.Contains(strings.ToLower(raw), "x")
}

func isBranchVersion(version string) bool {
	if strings.Contains(version, "#") {
		return true
	}
	lower := strings.ToLower(version)
	if strings.HasPrefix(lower, "dev-") {
		return true
	}
	_, ok := strings.CutSuffix(lower, "-dev")
	return ok
}

func sortPackages(packages []render.Package) {
	statusRank := map[render.Status]int{
		render.StatusBlocked:               0,
		render.StatusCooldown:              1,
		render.StatusNeedsConstraintChange: 2,
		render.StatusAvailable:             3,
		render.StatusUnknown:               4,
	}
	bumpRank := map[render.Bump]int{
		render.BumpMajor: 0,
		render.BumpMinor: 1,
		render.BumpPatch: 2,
		render.BumpNone:  3,
	}
	sort.SliceStable(packages, func(i, j int) bool {
		a, b := packages[i], packages[j]
		if a.Manifest != b.Manifest {
			return a.Manifest < b.Manifest
		}
		if statusRank[a.Status] != statusRank[b.Status] {
			return statusRank[a.Status] < statusRank[b.Status]
		}
		if bumpRank[a.Bump] != bumpRank[b.Bump] {
			return bumpRank[a.Bump] < bumpRank[b.Bump]
		}
		return a.Name < b.Name
	})
}

func formatReleaseAge(d time.Duration) string {
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	default:
		return d.String()
	}
}

func summarize(doc *render.Document) {
	seenCommands := make(map[string]struct{})
	for _, pkg := range doc.Packages {
		switch pkg.Status {
		case render.StatusAvailable:
			doc.Summary.Available++
		case render.StatusCooldown:
			doc.Summary.Cooldown++
		case render.StatusNeedsConstraintChange:
			doc.Summary.NeedsConstraintChange++
		case render.StatusBlocked:
			doc.Summary.Blocked++
		case render.StatusUnknown:
			doc.Summary.Unknown++
		}
		if pkg.NextAction.Command != "" {
			if _, ok := seenCommands[pkg.NextAction.Command]; !ok {
				seenCommands[pkg.NextAction.Command] = struct{}{}
				doc.Summary.SuggestedCommands = append(doc.Summary.SuggestedCommands, pkg.NextAction.Command)
			}
		}
	}
}

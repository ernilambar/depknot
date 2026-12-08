package render

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/brand"
)

// WriteTable writes a terminal-friendly report. By default it lists only
// packages that need attention and condenses repeated warnings and notes.
// When all is true, every package row, warning, and note is shown.
func WriteTable(w io.Writer, doc Document, all bool) error {
	var b strings.Builder
	b.WriteString(tableHeader(doc) + "\n")
	upToDate := allUpToDate(doc)
	if len(doc.Packages) == 0 {
		b.WriteString("No direct dependencies matched.\n")
	} else if !upToDate {
		b.WriteString(totalsLine(doc) + "\n")
	}

	groups := make(map[string][]Package)
	var manifests []string
	for _, pkg := range doc.Packages {
		if _, ok := groups[pkg.Manifest]; !ok {
			manifests = append(manifests, pkg.Manifest)
		}
		groups[pkg.Manifest] = append(groups[pkg.Manifest], pkg)
	}
	for _, manifest := range manifests {
		var rows []Package
		for _, pkg := range groups[manifest] {
			if all || !isQuiet(pkg) {
				rows = append(rows, pkg)
			}
		}
		if len(rows) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(&b, "\n%s%s\n", manifest, policySuffix(doc, manifest, groups[manifest]))
		writeRows(&b, rows, all)
	}

	if notes := tableNotes(doc, all); len(notes) > 0 {
		b.WriteString("\nNotes\n")
		for _, note := range notes {
			_, _ = fmt.Fprintf(&b, "  - %s\n", note)
		}
	}
	if commands := mergeCommands(doc.Summary.SuggestedCommands); len(commands) > 0 {
		b.WriteString("\nSuggested\n")
		for _, command := range commands {
			_, _ = fmt.Fprintf(&b, "  %s\n", command)
		}
	}
	if upToDate {
		b.WriteString("\nAll up to date.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func tableHeader(doc Document) string {
	direct := make(map[string]struct{}, len(doc.Packages))
	for _, pkg := range doc.Packages {
		direct[pkg.Name] = struct{}{}
	}
	for _, note := range doc.Notes {
		if isSkipNote(note) {
			direct[note.Package] = struct{}{}
		}
	}
	header := brand.Name
	if len(doc.Lockfiles) > 0 {
		header += " · " + strings.Join(doc.Lockfiles, ", ")
	}
	header += " · " + plural(len(direct), "direct dep", "direct deps")
	if doc.Elapsed > 0 {
		header += " · " + formatElapsed(doc.Elapsed)
	}
	return header
}

// totalsLine counts verdicts from most to least urgent.
func totalsLine(doc Document) string {
	var blocked, constraint, unknown, cooldown, updatable, current int
	for _, pkg := range doc.Packages {
		switch pkg.Status {
		case StatusBlocked:
			blocked++
		case StatusNeedsConstraintChange:
			constraint++
		case StatusUnknown:
			unknown++
		case StatusCooldown:
			cooldown++
		default:
			if pkg.Bump == BumpNone {
				current++
			} else {
				updatable++
			}
		}
	}
	skipped := 0
	for _, note := range doc.Notes {
		if isSkipNote(note) {
			skipped++
		}
	}
	constraintLabel := "need constraint change"
	if constraint == 1 {
		constraintLabel = "needs constraint change"
	}
	var parts []string
	for _, count := range []struct {
		n     int
		label string
	}{
		{blocked, "blocked"},
		{constraint, constraintLabel},
		{unknown, "unknown"},
		{cooldown, "cooling down"},
		{updatable, "updatable"},
		{current, "up to date"},
		{skipped, "skipped"},
	} {
		if count.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count.n, count.label))
		}
	}
	return strings.Join(parts, " · ")
}

// isQuiet reports whether a package has nothing to act on or read.
func isQuiet(pkg Package) bool {
	if pkg.Status != StatusAvailable || pkg.Bump != BumpNone {
		return false
	}
	for _, warning := range pkg.Warnings {
		if !isProjectWideWarning(warning) {
			return false
		}
	}
	return true
}

// isProjectWideWarning marks warnings that repeat on every row. The default
// view prints runtime_unknown once and drops the informational peer list.
func isProjectWideWarning(warning Warning) bool {
	return warning.Code == "runtime_unknown" || warning.Code == "peer_dependencies"
}

func isSkipNote(note Note) bool {
	return note.Code == "dev_branch" || note.Code == "commit_pin"
}

// writeRows pads columns by hand: detail lines between rows would reset a
// tabwriter's column widths.
func writeRows(b *strings.Builder, rows []Package, all bool) {
	var nameWidth, installedWidth, latestWidth int
	for _, pkg := range rows {
		nameWidth = max(nameWidth, len(pkg.Name))
		installedWidth = max(installedWidth, len(pkg.Installed))
		if pkg.Latest != pkg.Installed {
			latestWidth = max(latestWidth, len(pkg.Latest))
		}
	}
	for _, pkg := range rows {
		line := fmt.Sprintf("  %s %-*s  %-*s", statusSymbol(pkg.Status), nameWidth, pkg.Name, installedWidth, pkg.Installed)
		if pkg.Latest != pkg.Installed {
			line += fmt.Sprintf(" → %-*s", latestWidth, pkg.Latest)
			if pkg.Bump != BumpNone {
				line += "  " + string(pkg.Bump)
			}
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
		writeDetails(b, pkg, all)
	}
}

func writeDetails(b *strings.Builder, pkg Package, all bool) {
	for _, warning := range pkg.Warnings {
		if !all && isProjectWideWarning(warning) {
			continue
		}
		_, _ = fmt.Fprintf(b, "     ⚠ %s\n", warning.Message)
	}
	if pkg.Status != StatusAvailable && (pkg.Status != StatusCooldown || pkg.NextAction.AvailableOn == "") {
		_, _ = fmt.Fprintf(b, "     %s\n", pkg.Reason)
	}
	if pkg.NextAction.Type == NextActionWait && pkg.NextAction.AvailableOn != "" {
		_, _ = fmt.Fprintf(b, "     available on %s\n", pkg.NextAction.AvailableOn)
	}
	if pkg.Target != nil && *pkg.Target != pkg.Latest && *pkg.Target != pkg.Installed {
		_, _ = fmt.Fprintf(b, "     highest installable: %s\n", *pkg.Target)
	}
}

// tableNotes returns note lines. The default view prints each project-wide
// warning once, joins packages that share a note, and counts skipped branch
// pins instead of listing them.
func tableNotes(doc Document, all bool) []string {
	var lines []string
	if all {
		for _, note := range doc.Notes {
			lines = append(lines, noteLine(note.Package, note.Message))
		}
		return lines
	}

	seenWarnings := make(map[string]struct{})
	for _, pkg := range doc.Packages {
		for _, warning := range pkg.Warnings {
			if warning.Code != "runtime_unknown" {
				continue
			}
			if _, ok := seenWarnings[warning.Message]; !ok {
				seenWarnings[warning.Message] = struct{}{}
				lines = append(lines, warning.Message)
			}
		}
	}

	type group struct {
		message  string
		packages []string
	}
	var groups []*group
	byKey := make(map[string]*group)
	skipped := 0
	for _, note := range doc.Notes {
		switch {
		case isSkipNote(note):
			skipped++
		case note.Package == "":
			lines = append(lines, note.Message)
		default:
			key := note.Code + "\x00" + note.Message
			g, ok := byKey[key]
			if !ok {
				g = &group{message: note.Message}
				byKey[key] = g
				groups = append(groups, g)
			}
			g.packages = append(g.packages, note.Package)
		}
	}
	for _, g := range groups {
		lines = append(lines, noteLine(strings.Join(g.packages, ", "), g.message))
	}
	if skipped > 0 {
		lines = append(lines, plural(skipped, "package", "packages")+" on dev branches or commits; analysis skipped (--verbose to list).")
	}
	return lines
}

func noteLine(packages, message string) string {
	if packages == "" {
		return message
	}
	return packages + ": " + message
}

// mergeCommands joins "<manager> update <name>" and "go get <module>@<version>"
// commands into one command per manager. Any other command is kept as is.
func mergeCommands(commands []string) []string {
	var out []string
	index := make(map[string]int)
	for _, command := range commands {
		manager, name, ok := mergeable(command)
		if !ok {
			out = append(out, command)
			continue
		}
		if i, ok := index[manager]; ok {
			out[i] += " " + name
			continue
		}
		index[manager] = len(out)
		out = append(out, command)
	}
	return out
}

// mergeable reports the manager prefix and argument list of a command that can
// be combined with another command from the same manager.
func mergeable(command string) (manager, name string, ok bool) {
	if manager, name, ok := strings.Cut(command, " update "); ok {
		if strings.ContainsAny(manager, " ") || strings.ContainsAny(name, " ") {
			return "", "", false
		}
		return manager, name, true
	}
	if name, ok := strings.CutPrefix(command, "go get "); ok && !strings.ContainsAny(name, " ") {
		return "go get", name, true
	}
	return "", "", false
}

func policySuffix(doc Document, manifest string, packages []Package) string {
	if len(packages) == 0 {
		return ""
	}
	ecosystem := string(packages[0].Ecosystem)
	for _, policy := range doc.Policies {
		if policy.Ecosystem != ecosystem {
			continue
		}
		if ecosystem == string(EcosystemComposer) &&
			policy.Source != "COMPOSER_POLICY_COOLDOWN_PERIOD" &&
			!strings.HasPrefix(policy.Source, manifest+":") {
			continue
		}
		return fmt.Sprintf("  (cooldown %s, from %s)", formatPolicyAge(policy.MinReleaseAge), policy.Source)
	}
	return ""
}

// formatPolicyAge shows whole-day durations in days, such as 7d for 168h.
func formatPolicyAge(age string) string {
	d, err := time.ParseDuration(age)
	if err != nil || d <= 0 || d%(24*time.Hour) != 0 {
		return age
	}
	return fmt.Sprintf("%dd", d/(24*time.Hour))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func statusSymbol(status Status) string {
	switch status {
	case StatusBlocked:
		return "⛔"
	case StatusCooldown:
		return "⏳"
	case StatusNeedsConstraintChange:
		return "✏️"
	case StatusUnknown:
		return "❔"
	default:
		return "✅"
	}
}

func formatElapsed(d time.Duration) string {
	if d < 100*time.Millisecond {
		return "<0.1s"
	}
	return d.Round(100 * time.Millisecond).String()
}

func allUpToDate(doc Document) bool {
	if len(doc.Packages) == 0 || doc.Summary.Unknown != 0 {
		return false
	}
	for _, note := range doc.Notes {
		if isSkipNote(note) {
			return false
		}
	}
	for _, pkg := range doc.Packages {
		if pkg.Status != StatusAvailable || pkg.Bump != BumpNone {
			return false
		}
		for _, warning := range pkg.Warnings {
			if warning.Code == "deprecated" {
				return false
			}
		}
	}
	return true
}

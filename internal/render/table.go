package render

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ernilambar/depknot/internal/brand"
)

// WriteTable writes a terminal-friendly report. When all is false, each
// manifest group is capped at 20 package rows.
func WriteTable(w io.Writer, doc Document, all bool) error {
	var b strings.Builder
	direct := make(map[string]struct{}, len(doc.Packages))
	for _, pkg := range doc.Packages {
		direct[pkg.Name] = struct{}{}
	}
	for _, note := range doc.Notes {
		if note.Code == "dev_branch" || note.Code == "commit_pin" {
			direct[note.Package] = struct{}{}
		}
	}
	header := brand.Name
	if len(doc.Lockfiles) > 0 {
		header += " · " + strings.Join(doc.Lockfiles, ", ")
	}
	header += fmt.Sprintf(" · %d direct deps", len(direct))
	if doc.Elapsed > 0 {
		header += " · " + formatElapsed(doc.Elapsed)
	}
	b.WriteString(header + "\n")
	if len(doc.Packages) == 0 {
		b.WriteString("No direct dependencies matched.\n")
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
		packages := groups[manifest]
		_, _ = fmt.Fprintf(&b, "\n%s%s\n", manifest, policySuffix(doc, manifest, packages))
		tw := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
		limit := len(packages)
		if !all && limit > 20 {
			limit = 20
		}
		for _, pkg := range packages[:limit] {
			writePackageRow(tw, pkg)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		if limit < len(packages) {
			_, _ = fmt.Fprintf(&b, "  +%d more\n", len(packages)-limit)
		}
	}

	if len(doc.Notes) > 0 {
		b.WriteString("\nNotes\n")
		for _, note := range doc.Notes {
			if note.Package == "" {
				_, _ = fmt.Fprintf(&b, "  - %s\n", note.Message)
				continue
			}
			_, _ = fmt.Fprintf(&b, "  - %s: %s\n", note.Package, note.Message)
		}
	}
	if len(doc.Summary.SuggestedCommands) > 0 {
		b.WriteString("\nSuggested\n")
		for _, command := range doc.Summary.SuggestedCommands {
			_, _ = fmt.Fprintf(&b, "  %s\n", command)
		}
	}
	if allUpToDate(doc) {
		b.WriteString("\nAll up to date.\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writePackageRow(w io.Writer, pkg Package) {
	symbol := statusSymbol(pkg.Status)
	bump := bumpSymbol(pkg.Bump)
	versions := pkg.Installed
	if pkg.Latest != pkg.Installed {
		versions += " → " + pkg.Latest
	}
	_, _ = fmt.Fprintf(w, "  %s %s\t%s\t%s\n", symbol, bump, pkg.Name, versions)
	for _, warning := range pkg.Warnings {
		_, _ = fmt.Fprintf(w, "      ⚠ %s\n", warning.Message)
	}
	if pkg.Status != StatusAvailable && (pkg.Status != StatusCooldown || pkg.NextAction.AvailableOn == "") {
		_, _ = fmt.Fprintf(w, "      %s\n", pkg.Reason)
	}
	if pkg.NextAction.Type == NextActionWait && pkg.NextAction.AvailableOn != "" {
		_, _ = fmt.Fprintf(w, "      available on %s\n", pkg.NextAction.AvailableOn)
	}
	if pkg.Target != nil && *pkg.Target != pkg.Latest {
		_, _ = fmt.Fprintf(w, "      highest installable: %s\n", *pkg.Target)
	} else if pkg.Status == StatusBlocked && pkg.Target == nil {
		_, _ = fmt.Fprintf(w, "      highest installable: %s\n", pkg.Installed)
	}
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
		return fmt.Sprintf("  (cooldown %s, from %s)", policy.MinReleaseAge, policy.Source)
	}
	return ""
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

func bumpSymbol(bump Bump) string {
	switch bump {
	case BumpMajor:
		return "🔴"
	case BumpMinor:
		return "🟡"
	case BumpPatch:
		return "🟢"
	default:
		return "⚪"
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
		if note.Code == "dev_branch" || note.Code == "commit_pin" {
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

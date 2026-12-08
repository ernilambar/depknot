// Package main implements the command-line interface.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/advisor"
	"github.com/ernilambar/depknot/internal/brand"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/composer"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/ecosystem/pnpm"
	"github.com/ernilambar/depknot/internal/host"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
	"github.com/spf13/cobra"
)

// version is injected at build time with -ldflags "-X main.version=...".
var version = "dev"

// errFindings reports that the scan succeeded but a displayed package matched
// --fail-on. It maps to exit code 1.
var errFindings = errors.New("findings matched --fail-on")

type scanOptions struct {
	format      string
	packageName string
	prodOnly    bool
	all         bool
	statuses    []string
	bumps       []string
	advisoryAge string
	failOn      []string
}

func main() { os.Exit(run()) }

// run executes the CLI and returns the process exit code: 1 when the scan
// matched --fail-on, 2 on any error.
func run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "error: internal failure: %v\n", r)
			code = 2
		}
	}()
	if err := host.Check(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	err := newRootCommand().Execute()
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errFindings):
		return 1
	default:
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
}

func newRootCommand() *cobra.Command {
	opts := &scanOptions{}
	cmd := &cobra.Command{
		Use:   brand.Name,
		Short: "Explain which dependency updates are installable",
		Long: "Reads lockfiles and registry metadata, then reports which updates are\n" +
			"installable, which wait on a release-age cooldown, which need a constraint\n" +
			"change, and which are blocked.",
		Version:       version,
		Args:          cobra.NoArgs,
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runScan(cmd, ".", opts)
		},
	}
	addScanFlags(cmd, opts)
	cmd.AddCommand(&cobra.Command{
		Use:   "scan [path]",
		Short: "Scan a directory for dependency updates",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			return runScan(cmd, path, opts)
		},
	})
	// The subcommand shares the root flags so both forms behave identically.
	scan := cmd.Commands()[0]
	addScanFlags(scan, opts)
	cmd.SetVersionTemplate(brand.Name + " {{.Version}}\n")
	return cmd
}

func addScanFlags(cmd *cobra.Command, opts *scanOptions) {
	cmd.Flags().StringVar(&opts.format, "format", "table", "output format: table|json")
	cmd.Flags().StringVar(&opts.packageName, "package", "", "scan only one direct package")
	cmd.Flags().BoolVar(&opts.prodOnly, "prod-only", false, "skip development dependencies")
	cmd.Flags().BoolVar(&opts.all, "all", false, "show every package, warning, and note")
	cmd.Flags().StringSliceVar(&opts.statuses, "status", nil, "show only these verdicts: available, cooldown, needs_constraint_change, blocked, unknown")
	cmd.Flags().StringSliceVar(&opts.bumps, "bump", nil, "show only these bump kinds: major, minor, patch")
	cmd.Flags().StringVar(&opts.advisoryAge, "advisory-age", "7d", "warn when a release is newer than this age")
	cmd.Flags().StringSliceVar(&opts.failOn, "fail-on", nil, "exit 1 when a displayed package has one of these verdicts")
}

func runScan(cmd *cobra.Command, path string, opts *scanOptions) error {
	if opts.format != "table" && opts.format != "json" {
		return fmt.Errorf("unsupported format %q: want table or json", opts.format)
	}
	statuses, err := parseStatuses(opts.statuses)
	if err != nil {
		return err
	}
	bumps, err := parseBumps(opts.bumps)
	if err != nil {
		return err
	}
	advisoryAge, err := parseAdvisoryAge(opts.advisoryAge)
	if err != nil {
		return err
	}
	failOn, err := parseStatuses(opts.failOn)
	if err != nil {
		return err
	}
	var cache registry.Cache
	if dir, err := brand.CacheDir(); err == nil {
		if diskCache, cacheErr := registry.NewDirCache(dir, 15*time.Minute); cacheErr == nil {
			cache = diskCache
		}
	}
	client := registry.New(registry.Options{UserAgent: brand.UserAgent(version), Cache: cache})
	scanner := advisor.Scanner{
		Ecosystems: []ecosystem.Ecosystem{composer.New(client), npm.New(client), pnpm.New(client)},
		Now:        time.Now,
	}
	doc, err := scanner.Scan(cmd.Context(), path, advisor.Options{
		IncludeDev:  !opts.prodOnly,
		Package:     opts.packageName,
		AdvisoryAge: advisoryAge,
		Statuses:    statuses,
		Bumps:       bumps,
	})
	if err != nil {
		return err
	}
	if opts.format == "json" {
		err = render.WriteJSON(cmd.OutOrStdout(), doc)
	} else {
		err = render.WriteTable(cmd.OutOrStdout(), doc, opts.all)
	}
	if err != nil {
		return err
	}
	if matchesFailOn(doc.Packages, failOn) {
		return errFindings
	}
	return nil
}

// parseStatuses accepts command-line verdict names, repeated or comma-separated.
func parseStatuses(raw []string) ([]render.Status, error) {
	var out []render.Status
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			status := render.Status(part)
			switch status {
			case render.StatusAvailable, render.StatusCooldown,
				render.StatusNeedsConstraintChange, render.StatusBlocked, render.StatusUnknown:
			default:
				return nil, fmt.Errorf("unknown status %q: want available, cooldown, needs_constraint_change, blocked, unknown", part)
			}
			out = append(out, status)
		}
	}
	return out, nil
}

// parseBumps accepts command-line bump kinds, repeated or comma-separated.
func parseBumps(raw []string) ([]render.Bump, error) {
	var out []render.Bump
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			bump := render.Bump(part)
			switch bump {
			case render.BumpMajor, render.BumpMinor, render.BumpPatch:
			default:
				return nil, fmt.Errorf("unknown bump %q: want major, minor, patch", part)
			}
			out = append(out, bump)
		}
	}
	return out, nil
}

// parseAdvisoryAge accepts a Go duration or a day/week shorthand such as 7d.
func parseAdvisoryAge(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty --advisory-age: want 7d, 168h, or 30m")
	}
	var unit time.Duration
	switch {
	case strings.HasSuffix(s, "d"):
		unit, s = 24*time.Hour, strings.TrimSuffix(s, "d")
	case strings.HasSuffix(s, "w"):
		unit, s = 7*24*time.Hour, strings.TrimSuffix(s, "w")
	}
	if unit != 0 {
		count, err := strconv.Atoi(s)
		if err != nil || count <= 0 {
			return 0, fmt.Errorf("invalid --advisory-age %q: want a positive number of days or weeks", raw)
		}
		return time.Duration(count) * unit, nil
	}
	age, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid --advisory-age %q: want 7d, 168h, or 30m", raw)
	}
	if age <= 0 {
		return 0, fmt.Errorf("invalid --advisory-age %q: must be positive", raw)
	}
	return age, nil
}

// matchesFailOn reports whether a displayed package has one of the verdicts
// requested with --fail-on.
func matchesFailOn(packages []render.Package, failOn []render.Status) bool {
	if len(failOn) == 0 {
		return false
	}
	for _, pkg := range packages {
		for _, status := range failOn {
			if pkg.Status == status {
				return true
			}
		}
	}
	return false
}

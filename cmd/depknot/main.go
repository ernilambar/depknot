// Package main implements the command-line interface.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ernilambar/depknot/internal/advisor"
	"github.com/ernilambar/depknot/internal/brand"
	"github.com/ernilambar/depknot/internal/ecosystem"
	"github.com/ernilambar/depknot/internal/ecosystem/bun"
	"github.com/ernilambar/depknot/internal/ecosystem/composer"
	"github.com/ernilambar/depknot/internal/ecosystem/gomod"
	"github.com/ernilambar/depknot/internal/ecosystem/npm"
	"github.com/ernilambar/depknot/internal/ecosystem/pnpm"
	"github.com/ernilambar/depknot/internal/registry"
	"github.com/ernilambar/depknot/internal/render"
	"github.com/spf13/cobra"
)

// version is injected at build time with -ldflags "-X main.version=...".
var version = "dev"

type scanOptions struct {
	json          bool
	packageName   string
	noDev         bool
	verbose       bool
	warnNewerThan string
}

func main() { os.Exit(run()) }

// run executes the CLI and returns the process exit code: 2 on any error.
func run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "error: internal failure: %v\n", r)
			code = 2
		}
	}()
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	return 0
}

func newRootCommand() *cobra.Command {
	opts := &scanOptions{}
	cmd := &cobra.Command{
		Use:   brand.Name + " [path]",
		Short: "Explain which dependency updates are installable",
		Long: "Reads lockfiles and registry metadata, then reports which updates are\n" +
			"installable, which wait on a release-age cooldown, which need a constraint\n" +
			"change, and which are blocked.",
		Version:       version,
		Args:          cobra.MaximumNArgs(1),
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) == 1 {
				path = args[0]
			}
			return runScan(cmd, path, opts)
		},
	}
	cmd.Flags().BoolVar(&opts.json, "json", false, "print JSON instead of a table")
	cmd.Flags().StringVar(&opts.packageName, "package", "", "scan only one direct package")
	cmd.Flags().BoolVar(&opts.noDev, "no-dev", false, "skip development dependencies")
	cmd.Flags().BoolVarP(&opts.verbose, "verbose", "v", false, "show every package, warning, and note")
	cmd.Flags().StringVar(&opts.warnNewerThan, "warn-newer-than", "7d", "warn when a release is newer than this age")
	// Cobra uses these instead of its defaults; -v is taken by --verbose.
	cmd.Flags().BoolP("version", "V", false, "print the version")
	cmd.Flags().BoolP("help", "h", false, "show this help")
	cmd.SetVersionTemplate(brand.Name + " {{.Version}}\n")
	return cmd
}

func runScan(cmd *cobra.Command, path string, opts *scanOptions) error {
	warnAge, err := parseWarnAge(opts.warnNewerThan)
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
		Ecosystems: []ecosystem.Ecosystem{composer.New(client), npm.New(client), pnpm.New(client), bun.New(client), gomod.New(client)},
		Now:        time.Now,
	}
	doc, err := scanner.Scan(cmd.Context(), path, advisor.Options{
		IncludeDev:    !opts.noDev,
		Package:       opts.packageName,
		WarnNewerThan: warnAge,
	})
	if err != nil {
		return err
	}
	if opts.json {
		return render.WriteJSON(cmd.OutOrStdout(), doc)
	}
	return render.WriteTable(cmd.OutOrStdout(), doc, opts.verbose)
}

// parseWarnAge accepts a Go duration or a day/week shorthand such as 7d.
func parseWarnAge(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty --warn-newer-than: want 7d, 168h, or 30m")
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
			return 0, fmt.Errorf("invalid --warn-newer-than %q: want a positive number of days or weeks", raw)
		}
		return time.Duration(count) * unit, nil
	}
	age, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid --warn-newer-than %q: want 7d, 168h, or 30m", raw)
	}
	if age <= 0 {
		return 0, fmt.Errorf("invalid --warn-newer-than %q: must be positive", raw)
	}
	return age, nil
}

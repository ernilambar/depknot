// Package main implements the command-line interface.
package main

import (
	"fmt"
	"os"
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

type scanOptions struct {
	format      string
	packageName string
	prodOnly    bool
	all         bool
}

func main() {
	if err := host.Check(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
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
	cmd.Flags().BoolVar(&opts.all, "all", false, "show every package row")
}

func runScan(cmd *cobra.Command, path string, opts *scanOptions) error {
	if opts.format != "table" && opts.format != "json" {
		return fmt.Errorf("unsupported format %q: want table or json", opts.format)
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
		IncludeDev: !opts.prodOnly,
		Package:    opts.packageName,
	})
	if err != nil {
		return err
	}
	if opts.format == "json" {
		return render.WriteJSON(cmd.OutOrStdout(), doc)
	}
	return render.WriteTable(cmd.OutOrStdout(), doc, opts.all)
}

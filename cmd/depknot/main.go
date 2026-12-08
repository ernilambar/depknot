// Package main implements the command-line interface.
package main

import (
	"fmt"
	"os"

	"github.com/ernilambar/depknot/internal/brand"
	"github.com/spf13/cobra"
)

// version is injected at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := newRootCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
}

func newRootCommand() *cobra.Command {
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
			return cmd.Help()
		},
	}
	cmd.SetVersionTemplate(brand.Name + " {{.Version}}\n")
	return cmd
}

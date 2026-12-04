// Command yugao reviews GitHub pull requests locally first: an agent and the user review
// together on this computer, and only what the user approves is sent to GitHub.
//
// This is the base: the root command and `version`. The entry points (TUI, CLI, MCP) come
// with the features, after their design is approved.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

// version, commit and date are set by the release build (-ldflags -X main.version=...).
var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	if err := newRoot(os.Stdout, os.Stderr).Execute(); err != nil {
		os.Exit(cli.ExitCode(err))
	}
}

// versionString is "<version> (commit <12 characters>, <date>)", with the parts the build
// did not set left out.
func versionString() string {
	s := version
	var extra []string
	if c := commit; c != "" {
		if len(c) > 12 {
			c = c[:12]
		}
		extra = append(extra, "commit "+c)
	}
	if date != "" {
		extra = append(extra, date)
	}
	if len(extra) > 0 {
		s += " (" + strings.Join(extra, ", ") + ")"
	}
	return s
}

// openServices opens the use cases of the repository of the current directory.
func openServices(ctx context.Context) (*cli.Services, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	s, err := wire.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	return &cli.Services{Review: s.Review, Query: s.Query, Close: s.Close}, nil
}

// newRoot is the root command, writing to out and errOut.
func newRoot(out, errOut io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:           "yugao",
		Short:         "GitHub の PR レビューを、まずローカルで行うツール",
		Version:       versionString(),
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	root.SetOut(out)
	root.SetErr(termsafe.Writer(errOut))
	root.AddCommand(cli.Commands(openServices)...)
	root.Args, root.RunE = cobra.NoArgs, runTUI // `yugao` alone opens the TUI
	root.AddCommand(tuiCommand())
	root.AddCommand(mcpCommand())
	root.SetVersionTemplate("yugao version {{.Version}}\n")
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "版を表示する",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "yugao version %s\n", versionString())
			return err
		},
	})
	return root
}

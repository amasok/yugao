// Command yugao reviews GitHub pull requests locally first: an agent and the user review
// together on this computer, and only what the user approves is sent to GitHub.
//
// This is the base: the root command and `version`. The entry points (TUI, CLI, MCP) come
// with the features, after their design is approved.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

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
		os.Exit(1)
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
	root.SetErr(errOut)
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

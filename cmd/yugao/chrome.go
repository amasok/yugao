package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/chromeinstall"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

// `yugao chrome` (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 3・4 章, ADR 0120): install and
// uninstall on the user's terminal, and host, which Chrome runs.

// chromeSetup is what install reads of the process (the tests give their own).
type chromeSetup struct {
	terminal   func() bool
	executable func() (string, error)
	goos       string
	temporary  func(path string) bool // nil: chromeinstall's rule
}

func processChrome() chromeSetup {
	return chromeSetup{terminal: stdioTerminal, executable: os.Executable, goos: runtime.GOOS}
}

func chromeCommand(e env.Env, s chromeSetup) *cobra.Command {
	cmd := hChrome.set(&cobra.Command{
		Use: "chrome",
		Example: `  yugao chrome install
  yugao chrome uninstall`,
		Args: cobra.NoArgs,
	})
	cmd.AddCommand(chromeInstallCommand(e, s), chromeUninstallCommand(e, s), chromeHostCommand(e))
	return cmd
}

// chromeHostCommand is hidden: Chrome runs it, with the extension's origin as its argument.
// Its standard output is Chrome's.
func chromeHostCommand(e env.Env) *cobra.Command {
	return hChromeHost.set(&cobra.Command{
		Use:                "host",
		Example:            `  yugao chrome host ` + chromehost.Origin,
		Hidden:             true,
		DisableFlagParsing: true, // nothing but the origin, not even --help
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := chromehost.CheckArgs(args); err != nil {
				return &cli.ExitError{Code: cli.ExitUsage, Err: err}
			}
			repos := wire.NewChromeRepos(wire.WithEnv(e))
			defer repos.Close()
			return chromehost.Run(cmd.Context(), chromehost.Options{
				In: cmd.InOrStdin(), Out: cmd.OutOrStdout(), Version: versionString(), Repos: repos, Writes: repos})
		},
	})
}

// options are chromeinstall's. The registration is read for install only: what is taken
// away need not be outside the repositories.
func (s chromeSetup) options(e env.Env, install bool) (chromeinstall.Options, error) {
	o := chromeinstall.Options{Env: e, GOOS: s.goos, Version: versionString(), Origin: chromehost.Origin, Temporary: s.temporary}
	if !install {
		return o, nil
	}
	var err error
	if o.Executable, err = s.executable(); err != nil {
		return o, err
	}
	o.Inside, err = wire.ChromeInside(wire.WithEnv(e))
	return o, err
}

// onTerminal refuses a command that changes what Chrome runs when the user is not there to
// say yes: there is no flag to leave the question out (design-bridge.md 4 章).
func (s chromeSetup) onTerminal() error {
	if s.terminal == nil || !s.terminal() {
		return &cli.ExitError{Code: cli.ExitUsage, Err: i18n.Errorf(tChromeNoTerminal)}
	}
	return nil
}

// yes asks q and reads a line: true for y only.
func yes(w io.Writer, in io.Reader, q string) bool {
	fmt.Fprint(w, q)
	line, _ := bufio.NewReader(in).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

func chromeInstallCommand(e env.Env, s chromeSetup) *cobra.Command {
	return hChromeInstall.set(&cobra.Command{
		Use:     "install",
		Example: `  yugao chrome install`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := s.onTerminal(); err != nil {
				return err
			}
			plan := func() (*chromeinstall.Plan, error) {
				o, err := s.options(e, true)
				if err != nil {
					return nil, err
				}
				return chromeinstall.NewPlan(o)
			}
			p, err := plan()
			if err != nil {
				return err
			}
			w, l := termsafe.Writer(cmd.OutOrStdout()), cli.Lang(cmd)
			group := func(p chromeinstall.Program) string {
				if p.Group {
					return tChromeGroup.In(l)
				}
				return ""
			}
			fmt.Fprintln(w, tChromeRuns.In(l))
			fmt.Fprintf(w, "  yugao  %s%s\n", termsafe.PathText(p.Yugao.Path), group(p.Yugao))
			fmt.Fprintf(w, "  git    %s%s\n", termsafe.PathText(p.Git.Path), group(p.Git))
			for _, v := range p.Env {
				fmt.Fprintf(w, "  %s=%s\n", v.Name, termsafe.PathText(v.Value))
			}
			if !yes(w, cmd.InOrStdin(), tChromeGoOn.In(l)) {
				fmt.Fprintln(w, tChromeCancelled.In(l))
				return nil
			}
			// What was shown is what is written: looked at again after the answer.
			again, err := plan()
			if err != nil {
				return err
			}
			if !p.Same(again) {
				return i18n.Errorf(tChromeChanged)
			}
			if err := again.Install(); err != nil {
				return err
			}
			fmt.Fprint(w, tChromeInstalled.F(l, termsafe.PathText(p.Extension), termsafe.PathText(p.JSON)))
			return nil
		},
	})
}

func chromeUninstallCommand(e env.Env, s chromeSetup) *cobra.Command {
	return hChromeUninstall.set(&cobra.Command{
		Use:     "uninstall",
		Example: `  yugao chrome uninstall`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := s.onTerminal(); err != nil {
				return err
			}
			o, err := s.options(e, false)
			if err != nil {
				return err
			}
			items, err := chromeinstall.Find(o)
			if err != nil {
				return err
			}
			w, l := termsafe.Writer(cmd.OutOrStdout()), cli.Lang(cmd)
			fmt.Fprintln(w, tChromeRemoves.In(l))
			any := false
			for _, it := range items {
				note := ""
				if it.There {
					any = true
				} else {
					note = tChromeNone.In(l)
				}
				fmt.Fprintf(w, "  %s%s\n", termsafe.PathText(it.Path), note)
			}
			if any {
				if !yes(w, cmd.InOrStdin(), tChromeGoOn.In(l)) {
					fmt.Fprintln(w, tChromeCancelled.In(l))
					return nil
				}
				if err := chromeinstall.Remove(o); err != nil {
					return err
				}
				fmt.Fprintln(w, tChromeRemoved.In(l))
			}
			fmt.Fprintln(w, tChromeTakeOut.In(l))
			return nil
		},
	})
}

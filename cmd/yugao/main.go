// Command yugao reviews GitHub pull requests locally first: an agent and the user review
// together on this computer, and only what the user approves is sent to GitHub.
//
// It holds the root command and `version`, and joins the entry points (the CLI, the TUI, the
// MCP server, the web, Chrome's host) to the use cases internal/wire builds. What only the
// process may do is here: env.OS() is made once in main, the display language decided once
// (decideLang) and handed down, and $EDITOR run with tea.ExecProcess (the entry points may
// not use os/exec).
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/wire"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
)

// version, commit and date are set by the release build (-ldflags -X main.version=...).
var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	// The process's environment, made here once and passed down: nothing below reads it
	// itself (openspec/changes/archive/2026-12-14-test-env design.md 2 章).
	e := env.OS()
	err := newRootEnv(os.Stdout, os.Stderr, e).Execute()
	// The checked copies of the objects kept for reuse (#179) are removed before the
	// process ends; one left by a killed process is swept by a later one.
	gitrepo.DropCheckedStores()
	if err != nil {
		os.Exit(cli.ExitCode(err))
	}
}

// readBuildInfo is debug.ReadBuildInfo; a test swaps it.
var readBuildInfo = debug.ReadBuildInfo

// buildVersion is version, commit and date. A build without -ldflags (`go install
// …@v1.2.3`, or `go build` in a checkout) leaves version "dev": then the version is the
// module's from the build info (without the leading "v", as a release names it), and the
// commit and date are the build info's vcs.revision and vcs.time when the -X flags did not
// set them.
func buildVersion() (v, c, d string) {
	v, c, d = version, commit, date
	if v != "dev" {
		return v, c, d
	}
	info, ok := readBuildInfo()
	if !ok || info == nil {
		return v, c, d
	}
	if mv := info.Main.Version; mv != "" && mv != "(devel)" {
		v = strings.TrimPrefix(mv, "v")
	}
	for _, s := range info.Settings {
		switch {
		case s.Key == "vcs.revision" && c == "":
			c = s.Value
		case s.Key == "vcs.time" && d == "":
			d = s.Value
		}
	}
	return termsafe.String(v), termsafe.String(c), termsafe.String(d)
}

// versionString is "<version> (commit <12 characters>, <date>)", with the parts the build
// did not set left out.
func versionString() string {
	version, commit, date := buildVersion()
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

// openServices opens the use cases of the repository of the current directory, with the
// environment e.
func openServices(e env.Env) func(ctx context.Context) (*cli.Services, error) {
	return func(ctx context.Context) (*cli.Services, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		s, err := wire.Open(ctx, dir, wire.WithEnv(e), sendModeSetting(e), artifactsSetting(e))
		if err != nil {
			return nil, err
		}
		a := s.Agent()
		return &cli.Services{Review: a.Review, Query: a.Query, Close: s.Close}, nil
	}
}

// sendModeSetting is the settings' [review] send for get_review's pr.send_mode
// (openspec/changes/archive/2026-12-06-review-others design-pending.md 1 章). The agents' entry points only
// show it: settings that cannot be read are the default (submit), not an error.
func sendModeSetting(e env.Env) wire.Option {
	cfg, err := config.Load(e)
	if err != nil {
		return wire.WithSendMode("")
	}
	return wire.WithSendMode(cfg.Review.Send)
}

// artifactsSetting is the settings' [github] artifacts for the agents' entry points
// (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2 章). Settings that cannot be read may have
// turned them off: nothing is read then, as with artifacts = false.
func artifactsSetting(e env.Env) wire.Option {
	cfg, err := config.Load(e)
	return wire.WithArtifacts(err == nil && cfg.GitHub.ReadsArtifacts())
}

// openStatus is the status of the current directory: nothing is opened to write, made or
// migrated (openspec/changes/archive/2026-12-05-status-jsondesign.md 1 章). With reviews (--reviews), it
// is given the reader of the reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 9 章);
// with planned (--planned), the reader of the planned branches
// (openspec/changes/cross-planned design.md 5 章).
func openStatus(e env.Env) func(ctx context.Context, ask app.StatusAsk) (*app.Status, error) {
	return func(ctx context.Context, ask app.StatusAsk) (*app.Status, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		opts := []wire.Option{wire.WithEnv(e)}
		if ask.Reviews {
			opts = append(opts, wire.WithStatusReviews())
		}
		if ask.Planned {
			opts = append(opts, wire.WithStatusPlanned())
		}
		return wire.OpenStatus(ctx, dir, opts...)
	}
}

// openApproval is the approval reader of the current directory's repository: nothing is
// opened to write, made or migrated (openspec/changes/archive/2026-12-07-approval-show design.md 2 章).
func openApproval(e env.Env) func(ctx context.Context) (*app.ApprovalShow, error) {
	return func(ctx context.Context) (*app.ApprovalShow, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		return wire.OpenApproval(ctx, dir, wire.WithEnv(e), artifactsSetting(e))
	}
}

// openRepos is `yugao repos`'s use cases on the global registration, with the settings'
// [ghq] (settings that cannot be read are no [ghq]: https, not bare).
func openRepos(e env.Env) cli.ReposOpener {
	return func(ctx context.Context) (cli.Repos, error) {
		opts := []wire.Option{wire.WithEnv(e)}
		if cfg, err := config.Load(e); err == nil {
			opts = append(opts, wire.WithGhq(cfg.Ghq.SSH(), cfg.Ghq.Bare))
		}
		return wire.OpenRepos(ctx, opts...)
	}
}

// stdioTerminal reports whether the process's standard input and output are a terminal
// (yugao repos changes the registration and fetches only then).
func stdioTerminal() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
}

// storeMigrateGate is what lets `yugao repos migrate` go ahead (#377,
// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章): the settings' [store] migrate =
// "auto" when it may be used (wire.StoreAutoMigrate, as `yugao tui` asks it: a release's
// build, a config.toml of the user's alone, outside every registered repository and the
// one yugao runs in), else a terminal to ask on. Settings that cannot be read allow
// nothing, and why is said.
func storeMigrateGate(e env.Env) cli.StoreMigrateGate {
	return cli.StoreMigrateGate{
		Auto: func(ctx context.Context) (bool, string) {
			cfg, err := config.Load(e)
			if err != nil {
				return false, noticeText(i18n.Default(), err)
			}
			dir, err := os.Getwd()
			if err != nil {
				return false, noticeText(i18n.Default(), err)
			}
			return wire.StoreAutoMigrate(ctx, dir, cfg, releaseBuild(), wire.WithEnv(e))
		},
		// The question is written to the standard error beside --json's output.
		Terminal: func(asJSON bool) bool {
			asked := os.Stdout
			if asJSON {
				asked = os.Stderr
			}
			return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(asked.Fd())
		},
	}
}

// openApprovalList is the list of approvals of the current directory: the registered
// repositories outside a repository, the one repository inside; their stores only read
// (openspec/changes/archive/2026-12-14-approval-list design.md 1・3 章).
func openApprovalList(e env.Env) func(ctx context.Context) (*app.ApprovalList, error) {
	return func(ctx context.Context) (*app.ApprovalList, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		return wire.OpenApprovalList(ctx, dir, wire.WithEnv(e), artifactsSetting(e))
	}
}

// openEvents is the events of the current directory: the registered repositories outside
// a repository, the one repository inside; their stores only read (#197,
// openspec/changes/archive/2026-12-17-external-tools design.md 3.1).
func openEvents(e env.Env) func(ctx context.Context) (*app.Events, error) {
	return func(ctx context.Context) (*app.Events, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		return wire.OpenEvents(ctx, dir, wire.WithEnv(e))
	}
}

// openEventsReviews is the watch of GitHub's news of the current directory, as status
// --reviews reads it (#197 design-reviews.md).
func openEventsReviews(e env.Env) func(ctx context.Context, interval time.Duration) (*app.ReviewsWatch, error) {
	return func(ctx context.Context, interval time.Duration) (*app.ReviewsWatch, error) {
		dir, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		return wire.OpenEventsReviews(ctx, dir, interval, wire.WithEnv(e))
	}
}

// decideLang decides the display language once, before the commands are made (cobra
// runs no PersistentPreRunE for --help and for wrong arguments, and the help's text is
// needed when the commands are made): YUGAO_LANG, then config.toml's [ui] language, then
// the locale (i18n.Detect, openspec/changes/archive/2026-12-20-i18n/design-mechanism.md 2 章). Settings that
// cannot be read are no settings here: the entry points that stop on them (the TUI, yugao
// web) still say why, and the agents' entry points go on. The language becomes the one of
// Error() (i18n.SetDefault: only here, archtest) and the root's (cli.SetLang), which the
// TUI, MCP, Web and the CLI read.
func decideLang(e env.Env) i18n.Lang {
	setting := ""
	if cfg, err := config.Load(e); err == nil {
		setting = cfg.UI.Language
	}
	l := i18n.Detect(env.Getter(e), setting)
	i18n.SetDefault(l)
	return l
}

// requireHome makes every command but version refuse to run, before anything else, when
// yugao's folders are not known in e (config.CheckHome: no absolute home folder, #230):
// they would otherwise be in the working directory, a repository an agent may write to.
func requireHome(root *cobra.Command, e env.Env) {
	next := root.PersistentPreRunE
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Name() != "version" {
			if err := config.CheckHome(e); err != nil {
				if cmd.SilenceErrors {
					fmt.Fprintln(cmd.ErrOrStderr(), termsafe.String(i18n.Message(cli.Lang(cmd), err)))
				}
				return &cli.ExitError{Code: 2, Err: err}
			}
		}
		if next != nil {
			return next(cmd, args)
		}
		return nil
	}
}

// newRootEnv is the root command, writing to out and errOut, every command reading the
// environment e (main gives the process's).
func newRootEnv(out, errOut io.Writer, e env.Env) *cobra.Command {
	lang := decideLang(e)
	root := &cobra.Command{
		Use: "yugao",
		Example: `  yugao
  yugao review start --title "Retry the upload" --json
  yugao review wait --json
  yugao thread list --needs-agent --json
  yugao status --json`,
		Version:       versionString(),
		SilenceUsage:  true,
		SilenceErrors: false,
	}
	hRoot.set(root)
	cli.SetLang(root, lang)
	cli.AddLaneFlag(root, e) // --lane: only the commands marked take it (#221)
	requireHome(root, e)
	root.SetOut(out)
	root.SetErr(termsafe.Writer(errOut))
	root.AddCommand(cli.Commands(openServices(e))...)
	root.AddCommand(cli.StatusCommand(openStatus(e)))
	root.AddCommand(cli.ApprovalCommand(openApproval(e)))
	root.AddCommand(cli.ReposCommand(openRepos(e), stdioTerminal, storeMigrateGate(e)))
	cli.AddApprovalList(root, openApprovalList(e))
	cli.AddApprovalGroup(root, openServices(e))
	root.AddCommand(cli.EventsCommandWithReviews(openEvents(e), openEventsReviews(e)))
	root.Args, root.RunE = cobra.NoArgs, runTUI(e) // `yugao` alone opens the TUI
	cli.MarkLane(root, cli.LaneFlag)               // `yugao --lane`: the TUI's lane (#221)
	root.AddCommand(tuiCommand(e))
	root.AddCommand(mcpCommand(e))
	root.AddCommand(webCommand(e))
	root.AddCommand(chromeCommand(e, processChrome()))
	root.SetVersionTemplate("yugao version {{.Version}}\n")
	root.AddCommand(hVersion.set(&cobra.Command{
		Use:     "version",
		Example: `  yugao version`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "yugao version %s\n", versionString())
			return err
		},
	}))
	localizeCobra(root, lang) // after every command: help and -h of each
	return root
}

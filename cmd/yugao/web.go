package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/browser"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// openLoopback opens the server's URL in the browser (the opener found from the
// environment given); a test swaps it, so that the tests that run with the process's
// environment open no real browser (openspec/changes/archive/2026-12-14-test-env design-tests.md 3 章).
var openLoopback func(env.Env, string) error = browser.OpenLoopback

// webStarted is called with the server once it listens (the tests).
var webStarted = func(*webui.Server) {}

// webCommand is `yugao web` (openspec/changes/archive/2026-12-07-web-approval design.md 1 章, and
// outside a repository the cross-repo one of openspec/changes/archive/2026-12-15-web-anywhere design.md 2 章):
// the approvals in the browser, each with the passkey's check.
func webCommand(e env.Env) *cobra.Command {
	var printURL, serve bool
	cmd := &cobra.Command{
		Use: "web [--print-url]",
		Example: `  yugao web
  yugao web --print-url
  yugao web open acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if serve {
				return runServe(cmd, e)
			}
			return runWeb(cmd, e, printURL)
		},
	}
	hWeb.set(cmd)
	cmd.Flags().BoolVar(&printURL, "print-url", false, hl(hWebPrintURL))
	// --serve is web open's (design-open.md 4 章): the cross-repo web wherever it runs, no
	// browser and no start's token, its start told on fd 3.
	cmd.Flags().BoolVar(&serve, "serve", false, hl(hWebServe))
	_ = cmd.Flags().MarkHidden("serve")
	cmd.AddCommand(webOpenCommand(e))
	return cmd
}

// refuseWeb is a start refused: nothing listened (exit code 2).
func refuseWeb(err error) error { return &cli.ExitError{Code: 2, Err: err} }

// webOptions are how every `yugao web` opens its repositories: the settings of the screens,
// and the cleanup after a merge (#258), which keeps a work tree a TUI has open and the one
// the web itself was started in. Made before anything changes the process's folder
// (localsock.HomeMark).
func webOptions(e env.Env, cfg config.Config) []wire.Option {
	dir, home := tuiopen.Dir(xdg.StateDir(e)), localsock.HomeMark(e)
	return []wire.Option{wire.WithEnv(e), wire.WithReviewers(cfg.Review.Reviewers), wire.WithSendMode(cfg.Review.Send),
		wire.WithArtifacts(cfg.GitHub.ReadsArtifacts()),
		wire.WithCleanup(wire.CleanupSetup{Steps: cfg.Merge.Cleanup, Stay: true, OpenAt: func(ctx context.Context, path string) bool {
			return tuiopen.OpenAt(ctx, dir, home, tuiopen.WorktreeMark(home, path))
		}})}
}

func runWeb(cmd *cobra.Command, e env.Env, printURL bool) error {
	cfg, err := config.Load(e)
	if err != nil {
		return refuseWeb(err)
	}
	if !cfg.WebApproval.Enabled {
		if cfg.WebApprovalRefused != "" {
			return refuseWeb(i18n.Errorf(tWebDisabledWhy, cfg.WebApprovalRefused))
		}
		return refuseWeb(i18n.Errorf(tWebDisabled))
	}
	dir, err := os.Getwd()
	if err != nil {
		return refuseWeb(err)
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := webOptions(e, cfg)
	ws, err := wire.OpenWeb(ctx, dir, opts...)
	if errors.Is(err, wire.ErrWebCross) {
		return runCrossWeb(ctx, cmd, e, printURL, opts)
	}
	if err != nil {
		return refuseWeb(err)
	}
	defer ws.Close()
	errOut := termsafe.Writer(cmd.ErrOrStderr())
	wopt := webui.Options{Lang: cli.Lang(cmd), Credentials: ws.Credentials, Prover: ws.Prover, Log: errOut,
		VersionChanged: ws.VersionChanged}
	if ws.Publish != nil { // (a nil *app.Publish in the interface would not be nil, #147)
		wopt.Publish = ws.Publish
	}
	if ws.Groups != nil {
		wopt.Groups = ws.Groups
	}
	if ws.Cleanup != nil {
		wopt.Cleanup = ws.Cleanup
	}
	srv, err := webui.Start(ctx, wopt)
	if err != nil {
		return refuseWeb(err)
	}
	defer srv.Close()
	webStarted(srv)
	l := cli.Lang(cmd)
	if printURL {
		fmt.Fprintln(cmd.OutOrStdout(), srv.URL())
		fmt.Fprintln(errOut, tWebPrintURL.In(l))
	} else if err := openLoopback(e, srv.URL()); err != nil {
		noBrowser(errOut, l, err)
		return err
	} else {
		fmt.Fprintln(errOut, tWebOpened.In(l))
	}
	<-srv.Done()
	fmt.Fprintln(errOut, tWebStopped.In(l))
	return nil
}

func noBrowser(w io.Writer, l i18n.Lang, err error) {
	fmt.Fprintln(w, tWebNoBrowser.F(l, i18n.Message(l, err)))
}

// runCrossWeb is `yugao web` outside a repository (openspec/changes/archive/2026-12-15-web-anywhere design.md 2
// 章): the registration's sections, a repository opened only when its section is.
func runCrossWeb(ctx context.Context, cmd *cobra.Command, e env.Env, printURL bool, opts []wire.Option) error {
	cw, err := wire.OpenCrossWeb(ctx, opts...)
	if errors.Is(err, wire.ErrCrossWebRunning) && webui.SocketsSupported {
		// One runs already: open it (決めること 2 の案 A). Its refusal is its one line.
		cmd.SilenceErrors = true
		return runWebOpen(ctx, cmd, e, "/", printURL)
	}
	if err != nil {
		return refuseWeb(err)
	}
	defer cw.Close()
	errOut := termsafe.Writer(cmd.ErrOrStderr())
	srv, err := webui.Start(ctx, webui.Options{Lang: cli.Lang(cmd), Repos: crossRepos{cw}, Prover: cw.Prover, Credentials: cw.Credentials,
		Log: errOut, OpenURL: func(u string) error { return openLoopback(e, u) }, HomeMark: webui.HomeMark(e)})
	if err != nil {
		return refuseWeb(err)
	}
	defer srv.Close()
	if webui.SocketsSupported {
		// The socket of web open (design-open.md 2 章): the web runs on without it.
		socks, err := webui.ServeSockets(ctx, cw.RunDirs(), srv)
		if err != nil {
			fmt.Fprintln(errOut, tWebNoSocket.F(cli.Lang(cmd), i18n.Message(cli.Lang(cmd), err)))
		} else {
			defer socks.Close()
		}
	}
	webStarted(srv)
	registered, waiting := crossCounts(ctx, cw)
	l := cli.Lang(cmd)
	if printURL {
		fmt.Fprintln(cmd.OutOrStdout(), srv.URL())
		fmt.Fprintln(errOut, tCrossPrintURL.F(l, registered, waiting))
		fmt.Fprintln(errOut, tCrossStops.In(l))
	} else if err := openLoopback(e, srv.URL()); err != nil {
		noBrowser(errOut, l, err)
		return err
	} else {
		fmt.Fprintln(errOut, tCrossOpened.F(l, registered, waiting))
		fmt.Fprintln(errOut, tCrossStops.In(l))
	}
	<-srv.Done()
	fmt.Fprintln(errOut, tWebStopped.In(l))
	return nil
}

// crossCounts are how many repositories are registered and how many of them have
// approvals waiting (stores read only).
func crossCounts(ctx context.Context, cw *wire.CrossWeb) (registered, waiting int) {
	list, err := cw.Repos(ctx)
	if err != nil {
		return 0, 0
	}
	for _, r := range list.Repos {
		if r.Approvals > 0 {
			waiting++
		}
	}
	return len(list.Repos) + list.Unscoped, waiting
}

// crossRepos are the cross-repo web's repositories as the server's sections.
type crossRepos struct{ cw *wire.CrossWeb }

func (c crossRepos) Sections(ctx context.Context) (webui.SectionList, error) {
	list, err := c.cw.Repos(ctx)
	if err != nil {
		return webui.SectionList{}, err
	}
	out := webui.SectionList{Unscoped: list.Unscoped, Note: list.Note.String()}
	for _, r := range list.Repos {
		out.Sections = append(out.Sections, webui.SectionIn{Scope: r.Scope, Status: r.Status, Reason: r.Reason.String(),
			Approvals: r.Approvals})
	}
	return out, nil
}

func (c crossRepos) Open(ctx context.Context, scope string) (webui.Repo, error) {
	r, err := c.cw.Open(ctx, scope)
	if err != nil {
		return nil, err
	}
	return crossRepo{r}, nil
}

// crossRepo is one opened repository as the server's.
type crossRepo struct{ *wire.WebRepo }

func (r crossRepo) Publisher() webui.Publisher { return r.Publish() }

// Groups are its agents' groups of approvals (nil in the interface for none, #147).
func (r crossRepo) Groups() webui.GroupKeeper {
	if g := r.WebRepo.Groups(); g != nil {
		return g
	}
	return nil
}

// Cleanup does what is cleaned up after its merges (nil in the interface for nothing).
func (r crossRepo) Cleanup() webui.Cleaner {
	if c := r.WebRepo.Cleanup(); c != nil {
		return c
	}
	return nil
}

var (
	_ webui.RepoSource = crossRepos{}
	_ webui.Repo       = crossRepo{}
)

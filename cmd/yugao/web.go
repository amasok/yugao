package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/browser"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
)

// openLoopback opens the server's URL in the browser (the opener found from the
// environment given); a test swaps it, so that the tests that run with the process's
// environment open no real browser (openspec/changes/archive/2026-12-14-test-env design-tests.md 3 章).
var openLoopback func(env.Env, string) error = browser.OpenLoopback

// webStarted is called with the server once it listens (the tests).
var webStarted = func(*webui.Server) {}

// webCommand is `yugao web` (openspec/changes/archive/2026-12-07-web-approval design.md 1 章): the
// approvals of this repository in the browser, each with the passkey's check.
func webCommand(e env.Env) *cobra.Command {
	var printURL bool
	cmd := &cobra.Command{
		Use:   "web [--print-url]",
		Short: "Approve this repository's confirmation screens in the browser, with Touch ID",
		Long: `Open the confirmation screens of the repository of the current directory in the
browser, on a server of this computer only (http://localhost:<port>). Choosing screens
and approving them asks for the passkey registered with the TUI's W (Touch ID); what
is approved is then sent to GitHub. It writes as user:web.

It starts only when config.toml has [web_approval] enabled = true, a passkey is
registered and the approval key passes its checks (exit code 2 otherwise). It stops on
ctrl+c, when nothing was done for 15 minutes, or when another yugao migrated the
repository's store. The URL holds a one-time token: it is
printed only with --print-url (then the browser is not opened).`,
		Example: `  yugao web
  yugao web --print-url`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runWeb(cmd, e, printURL)
		},
	}
	cmd.Flags().BoolVar(&printURL, "print-url", false, "print the URL (with its one-time token) instead of opening the browser")
	return cmd
}

// refuseWeb is a start refused: nothing listened (exit code 2).
func refuseWeb(err error) error { return &cli.ExitError{Code: 2, Err: err} }

func runWeb(cmd *cobra.Command, e env.Env, printURL bool) error {
	cfg, err := config.Load(e)
	if err != nil {
		return refuseWeb(err)
	}
	if !cfg.WebApproval.Enabled {
		msg := "ブラウザの承認は無効です。config.toml に [web_approval] enabled = true を書いてください"
		if cfg.WebApprovalRefused != "" {
			msg += " (" + cfg.WebApprovalRefused + ")"
		}
		return refuseWeb(errors.New(msg))
	}
	dir, err := os.Getwd()
	if err != nil {
		return refuseWeb(err)
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ws, err := wire.OpenWeb(ctx, dir, wire.WithEnv(e), wire.WithReviewers(cfg.Review.Reviewers), wire.WithSendMode(cfg.Review.Send))
	if err != nil {
		return refuseWeb(err)
	}
	defer ws.Close()
	errOut := termsafe.Writer(cmd.ErrOrStderr())
	wopt := webui.Options{Lang: cli.Lang(cmd), Credentials: ws.Credentials, Log: errOut,
		VersionChanged: ws.VersionChanged}
	if ws.Publish != nil { // (a nil *app.Publish in the interface would not be nil, #147)
		wopt.Publish = ws.Publish
	}
	srv, err := webui.Start(ctx, wopt)
	if err != nil {
		return refuseWeb(err)
	}
	defer srv.Close()
	webStarted(srv)
	if printURL {
		fmt.Fprintln(cmd.OutOrStdout(), srv.URL())
		fmt.Fprintln(errOut, "yugao web: この URL をブラウザで開いてください (15 分なにもしなければ止まります。ctrl+c で止める)")
	} else if err := openLoopback(e, srv.URL()); err != nil {
		fmt.Fprintln(errOut, "yugao web: ブラウザを開けません ("+err.Error()+")。yugao web --print-url で URL を出して開いてください")
		return err
	} else {
		fmt.Fprintln(errOut, "yugao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)")
	}
	<-srv.Done()
	fmt.Fprintln(errOut, "yugao web: 止まりました")
	return nil
}

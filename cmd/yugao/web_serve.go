package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// runServe is `yugao web --serve` (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 4 章 の 2):
// the cross-repo web, whatever the folder it runs in, with no browser and no start's
// token. Its start is told on fd 3 (ok, or one line "<code>: <words>") once its socket
// listens; its log is web.log. No URL or token is written anywhere.
func runServe(cmd *cobra.Command, e env.Env) error {
	ready := readyWriter(e)
	tell := func(line string) {
		if ready != nil {
			_, _ = io.WriteString(ready, line+"\n")
			_ = ready.Close()
			ready = nil
		}
	}
	refuse := func(code string, err error) error {
		tell(code + ": " + textfit.Clip(textfit.OneLine(termsafe.String(i18n.Message(i18n.Default(), err))), 300))
		return refuseWeb(err)
	}
	defer tell(codeRefused + ": yugao web が起動の前に止まりました")
	logFile, err := openWebLog(xdg.StateDir(e))
	if err != nil {
		return refuse(codeRefused, err)
	}
	defer logFile.Close()
	logw := termsafe.Writer(logFile)
	cfg, err := config.Load(e)
	if err != nil {
		return refuse(codeRefused, err)
	}
	if !cfg.WebApproval.Enabled {
		return refuse(codeDisabled, errors.New("ブラウザの承認は無効です。config.toml に [web_approval] enabled = true を書いてください"))
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := []wire.Option{wire.WithEnv(e), wire.WithReviewers(cfg.Review.Reviewers), wire.WithSendMode(cfg.Review.Send)}
	cw, err := wire.OpenCrossWeb(ctx, opts...)
	if err != nil {
		return refuse(startCode(err), err)
	}
	defer cw.Close()
	srv, err := webui.Start(ctx, webui.Options{Lang: cli.Lang(cmd), Repos: crossRepos{cw}, Prover: cw.Prover,
		Credentials: cw.Credentials, Log: logw, NoStartToken: true, OpenURL: func(u string) error { return openLoopback(e, u) },
		HomeMark: webui.HomeMark(e)})
	if err != nil {
		return refuse(codeRefused, err)
	}
	defer srv.Close()
	socks, err := webui.ServeSockets(ctx, cw.RunDirs(), srv)
	if err != nil {
		return refuse(startCode(err), err)
	}
	defer socks.Close()
	webStarted(srv)
	fmt.Fprintln(logw, "yugao web: 起動しました (yugao web open から。15 分なにもしなければ止まります)")
	tell("ok")
	<-srv.Done()
	fmt.Fprintln(logw, "yugao web: 止まりました")
	return nil
}

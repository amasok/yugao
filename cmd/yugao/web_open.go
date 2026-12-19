package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao web open` (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 1・4 章): a screen opened
// in the running cross-repo web, through its socket; the web started first when none runs.

// The codes of web open's own refusals (the socket's are webui's).
const (
	codeDisabled      = "disabled"
	codeRunning       = "running"
	codeNoPasskey     = "no_passkey"
	codeKeyInRepo     = "key_in_repository"
	codeRefused       = "refused"
	codeCannotStart   = "cannot_start"
	webStartWait      = 10 * time.Second
	webStartPoll      = 100 * time.Millisecond
	webOpenStartedMsg = "yugao web: 動いている yugao web で開きました"
)

// tWebOpenLaneWithArg refuses --lane beside a place to open (#221 design-ui.md 3.2).
var tWebOpenLaneWithArg = i18n.New("--lane は開く先の引数と一緒に使えません",
	"--lane cannot be given with a place to open")

// webOpener is how web open starts a web and how long it waits for its socket: the
// tests give their own (no process is started in the tests).
type webOpener struct {
	// spawn starts `yugao web --serve` and returns the line it reports on its start (ok,
	// or "<code>: <words>").
	spawn func(context.Context, env.Env) (string, error)
	// wait is how long the socket of a web started is waited for.
	wait time.Duration
}

// defaultWebOpener starts this executable and waits webStartWait.
func defaultWebOpener() webOpener { return webOpener{spawn: startWebProcess, wait: webStartWait} }

// runWebOpen is run with the default opener.
func runWebOpen(ctx context.Context, cmd *cobra.Command, e env.Env, path string, printURL bool) error {
	return defaultWebOpener().run(ctx, cmd, e, path, printURL)
}

func webOpenCommand(e env.Env) *cobra.Command {
	var printURL bool
	cmd := &cobra.Command{
		Use:   "open [--print-url] [--lane <lane> | <scope>:<change> | <web_path>]",
		Short: "Open a screen in the running cross-repo yugao web (started when none runs)",
		Long: `Open a confirmation screen in the cross-repo yugao web (the one started outside a
repository): <scope>:<change> (owner/name:change id) or a web_path of yugao approval
list (/c/...). No argument opens the list; --lane <lane> opens the list narrowed to that
lane (/l/<lane>), and is not given with an argument. When no such web runs, it is
started in the background (it stops after 15 minutes of no use).

The web's process opens the browser itself. With --print-url, the URL (with a one-time
token, good for 60 seconds) is printed as the only line of the standard output, and
the browser is not opened. On a refusal nothing is printed on the standard output and
one line "<code>: <words>" on the standard error.

Exit codes: 0 opened (printed), 2 refused (the settings, a repository not registered,
its section's state, Windows, the socket's checks), 1 otherwise.`,
		Example: `  yugao web open acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ
  yugao web open --print-url /c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ
  yugao web open --lane prj-security`,
		Args:          cobra.MaximumNArgs(1),
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) == 1 {
				arg = args[0]
			}
			lane := cli.LaneOf(cmd)
			if lane != "" && arg != "" {
				// One screen is not narrowed (#221 design-ui.md 3.2).
				return webOpenFail(cmd, 2, webui.CodeBadRequest, i18n.Message(i18n.Default(), i18n.Errorf(tWebOpenLaneWithArg)))
			}
			path, err := webOpenPath(arg)
			if err != nil {
				return webOpenFail(cmd, 2, webui.CodeBadPath, i18n.Message(i18n.Default(), err))
			}
			if lane != "" {
				path = readmodel.LanePath(string(lane)) // a lane checked by the root's --lane
			}
			return runWebOpen(cmd.Context(), cmd, e, path, printURL)
		},
	}
	cmd.Flags().BoolVar(&printURL, "print-url", false, "print the URL (with its one-time token) instead of opening the browser")
	cli.MarkLane(cmd, cli.LaneFlag) // --lane: the list narrowed to it (#221); YUGAO_LANE is not read
	return cmd
}

// webOpenPath is the web_path of web open's argument: a web_path as approval list gives
// it, or <scope>:<change>; / for none (design-open.md 1 章).
func webOpenPath(arg string) (string, error) {
	if arg == "" {
		return "/", nil
	}
	if strings.HasPrefix(arg, "/") {
		if _, _, err := readmodel.ParseWebPath(arg); err != nil {
			return "", err
		}
		return arg, nil
	}
	scope, change, ok := strings.Cut(arg, ":")
	if !ok {
		return "", readmodel.ErrBadWebPath
	}
	p := readmodel.WebPath(scope, change)
	if _, _, err := readmodel.ParseWebPath(p); err != nil {
		return "", readmodel.ErrBadWebPath
	}
	return p, nil
}

// webOpenFail writes the one line of a refusal on the standard error, nothing on the
// standard output, and ends with code.
func webOpenFail(cmd *cobra.Command, code int, what, words string) error {
	// The code too may come from the started web's line: cleaned and cut like the words.
	line := textfit.Clip(textfit.OneLine(termsafe.String(what)), 32) + ": " + textfit.Clip(textfit.OneLine(termsafe.String(words)), 300)
	fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), line)
	return &cli.ExitError{Code: code, Err: errors.New(line)}
}

// socketFailCode is the exit code of a socket's refusal: 1 for what may pass when tried
// again, 2 for a refusal.
func socketFailCode(code string) int {
	switch code {
	case webui.CodeBusy, webui.CodeNoBrowser, webui.CodeBadAnswer, webui.CodeNotRunning:
		return 1
	}
	return 2
}

// run asks the running cross-repo web, starting one when none runs (design-open.md 4 章).
func (o webOpener) run(ctx context.Context, cmd *cobra.Command, e env.Env, path string, printURL bool) error {
	if !webui.SocketsSupported {
		return webOpenFail(cmd, 2, webui.CodeUnsupported, "Windows では使えません。yugao web --print-url を使ってください")
	}
	ask := func() (string, error) {
		if printURL {
			return webui.RequestURL(ctx, e, path)
		}
		return "", webui.RequestOpen(ctx, e, path)
	}
	out, err := ask()
	if webui.ErrorCode(err) == webui.CodeNotRunning {
		started := false
		deadline := time.Now().Add(o.wait)
		for webui.ErrorCode(err) == webui.CodeNotRunning {
			// None starts nor runs (or the one running stopped meanwhile): start one, once.
			if !started && !wire.CrossWebStarting(e) {
				started = true
				if code, words, ok := webStartCheck(ctx, e); !ok {
					return webOpenFail(cmd, 2, code, words)
				}
				line, serr := o.spawn(ctx, e)
				if serr != nil {
					return webOpenFail(cmd, 1, codeCannotStart, "yugao web を起動できません (web.log を見てください): "+serr.Error())
				}
				// "running": another web open started one meanwhile; it is waited for.
				if code, words, _ := strings.Cut(line, ": "); line != "ok" && code != codeRunning {
					return webOpenFail(cmd, 2, code, words)
				}
			}
			if time.Now().After(deadline) {
				if !started {
					return webOpenFail(cmd, 1, codeCannotStart, "yugao web が動いていますが、頼む口 (ソケット) で待っていません。止めてから、もう一度試してください")
				}
				return webOpenFail(cmd, 1, codeCannotStart, "yugao web を起動できません (web.log を見てください)")
			}
			select {
			case <-ctx.Done():
				return webOpenFail(cmd, 1, codeCannotStart, "中止しました")
			case <-time.After(webStartPoll):
			}
			out, err = ask()
		}
	}
	if err != nil {
		var se *webui.SocketError
		if errors.As(err, &se) {
			return webOpenFail(cmd, socketFailCode(se.Code), se.Code, se.Message)
		}
		return webOpenFail(cmd, 1, codeRefused, err.Error())
	}
	if printURL {
		fmt.Fprintln(cmd.OutOrStdout(), out)
		return nil
	}
	fmt.Fprintln(termsafe.Writer(cmd.ErrOrStderr()), webOpenStartedMsg)
	return nil
}

// webStartCheck is the light checks before a web is started (design-open.md 4 章 の 2):
// the settings' enabled, the approval key and a passkey. ok when they pass.
func webStartCheck(ctx context.Context, e env.Env) (code, words string, ok bool) {
	cfg, err := config.Load(e)
	if err != nil {
		return codeRefused, err.Error(), false
	}
	if !cfg.WebApproval.Enabled {
		return codeDisabled, "ブラウザの承認は無効です。config.toml に [web_approval] enabled = true を書いてください", false
	}
	if err := wire.CheckCrossWeb(ctx, wire.WithEnv(e)); err != nil {
		return startCode(err), i18n.Message(i18n.Default(), err), false
	}
	return "", "", true
}

// startCode is the code of a refused start of the cross-repo web.
func startCode(err error) string {
	switch {
	case errors.Is(err, wire.ErrCrossWebRunning):
		return codeRunning
	case errors.Is(err, app.ErrNoWebCredentials):
		return codeNoPasskey
	case errors.Is(err, wire.ErrKeyInRegistered):
		return codeKeyInRepo
	}
	if c := webui.ErrorCode(err); c != "" {
		return c
	}
	return codeRefused
}

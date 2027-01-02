package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/browser"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// tuiCommand is `yugao tui`: the user's review of the repository of the current
// directory. `yugao` with no command runs it too.
func tuiCommand(e env.Env) *cobra.Command {
	var approvals bool
	cmd := &cobra.Command{
		Use: "tui [<change> | <owner/name>:<change> | <owner/name>#<number>]",
		Example: `  yugao tui
  cd ~/src && yugao
  yugao tui add-limiter
  yugao tui acme/api:add-limiter
  yugao tui acme/api#42
  yugao tui --approvals
  yugao tui --lane prj-security`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			start, err := parseTUITarget(arg, approvals)
			if err != nil {
				return &cli.ExitError{Code: 2, Err: err}
			}
			return runTUIEnv(cmd, e, start, cli.LaneOf(cmd))
		},
	}
	hTUI.set(cmd)
	cmd.Flags().BoolVar(&approvals, "approvals", false, hl(hTUIApprovals))
	cli.MarkLane(cmd, cli.LaneFlag) // the TUI's lane (#221): --lane only, YUGAO_LANE not read
	cmd.AddCommand(tuiOpenCommand(e), tuiQuitCommand(e))
	return cmd
}

var (
	tTUILaneTaken    = tuiopen.TextLaneTaken
	tTUILaneTakenNoP = tuiopen.TextLaneTakenNoPID
	tTUINoSocket     = tuiopen.TextNoSocket
	tTUILaneOneRepo  = tuiopen.TextLaneOneRepo
)

// runTUI runs the TUI with the environment e (`yugao` alone: no argument; --lane its
// lane).
func runTUI(e env.Env) func(cmd *cobra.Command, _ []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		return runTUIEnv(cmd, e, tui.StartAt{}, cli.LaneOf(cmd))
	}
}

// remoteDesk is the TUI's side of its socket as tuiopen calls it (tuiopen.Desk): tui and
// tuiopen import nothing of each other, so the place is handed over here.
type remoteDesk struct{ *tui.Remote }

// Deliver gives the place p to the view (tui.Remote.Deliver).
func (d remoteDesk) Deliver(p tuiopen.Place, from string, at time.Time) (state, why, refusal string) {
	return d.Remote.Deliver(tui.RemotePlace{Target: p.Target, Approval: p.Approval, Approvals: p.Approvals,
		ApprovalsLane: p.ApprovalsLane, Tab: p.Tab}, from, at)
}

// serveRemote makes the TUI's socket (tuiopen, openspec/changes/archive/2026-12-18-tui-open design.md 2.2)
// before the terminal is taken: its Desk, the server to close, and what to say on top of
// the view when a TUI with no lane runs without it. A TUI whose lane runs already ends
// with exit code 4, one with no socket made with 1.
func serveRemote(ctx context.Context, e env.Env, cfg settings.Config, lang i18n.Lang, lane review.Lane, folder string) (*tui.Remote, *tuiopen.Server, string, error) {
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real
	}
	remote := tui.NewRemote()
	v, _, _ := buildVersion()
	self := tuiopen.Self{PID: os.Getpid(), PPID: os.Getppid(), Lane: string(lane), Accepts: cfg.UI.RemoteOpens(),
		Home: localsock.HomeMark(e), Folder: folder, Started: time.Now(), Version: v}
	srv, err := tuiopen.Serve(ctx, tuiopen.Dir(xdg.StateDir(e)), self, remoteDesk{remote})
	if err == nil {
		return remote, srv, "", nil
	}
	var taken *tuiopen.LaneTakenError
	switch {
	case errors.As(err, &taken) && taken.PID > 0:
		return nil, nil, "", &cli.ExitError{Code: 4, Err: i18n.Errorf(tTUILaneTaken, string(lane), taken.PID)}
	case errors.As(err, &taken):
		return nil, nil, "", &cli.ExitError{Code: 4, Err: i18n.Errorf(tTUILaneTakenNoP, string(lane))}
	case lane != "":
		return nil, nil, "", &cli.ExitError{Code: 1, Err: i18n.Errorf(tTUINoSocket, string(lane), termsafe.Clip(err.Error(), 120))}
	case errors.Is(err, tuiopen.ErrUnsupported):
		return nil, nil, "", nil // (no socket on this system: nothing to say)
	}
	return nil, nil, tui.RemoteNoSocket(lang, termsafe.Clip(err.Error(), 120)), nil
}

// parseTUITarget is what `yugao tui <arg>` (and --approvals) points at, its form checked by
// readmodel.ParseTUITarget. Whether a bare <change> is inside a repository is checked
// once the place is known (tuiInside).
func parseTUITarget(arg string, approvals bool) (tui.StartAt, error) {
	t, err := readmodel.ParseTUITarget(arg, approvals)
	if err != nil {
		return tui.StartAt{}, err
	}
	return tui.StartAtOf(t), nil
}

// tuiInside checks that a bare <change> is pointed at inside a repository (or the bare
// repository the TUI started in): outside, the scope is needed.
func tuiInside(start tui.StartAt, place wire.Place) error {
	if start.Change != "" && start.Scope == "" && place.Cross && place.Bare == "" {
		return &cli.ExitError{Code: 2, Err: readmodel.ErrStartOutside}
	}
	return nil
}

func runTUIEnv(cmd *cobra.Command, e env.Env, start tui.StartAt, lane review.Lane) error {
	ctx := cmd.Context()
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	// Where it started decides the screen, before any store is opened (made); a <change>
	// with no scope outside a repository is refused before the terminal is taken.
	place, err := wire.LocateTUI(ctx, dir, wire.WithEnv(e))
	if err != nil {
		return err
	}
	if err := tuiInside(start, place); err != nil {
		return err
	}
	cfg, inputKeys, err := tuiSettings(e)
	if err != nil {
		return err
	}
	// Before opening (making) the store: without a terminal, say what to do instead.
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		return i18n.Errorf(tTUINoTerminal)
	}
	// before the TUI takes the terminal
	// [ui] editor is empty when config.toml can be written by someone else
	// (cfg.EditorRefused): $VISUAL and $EDITOR then.
	// The language the root decided (decideLang), the same on every screen.
	lang := cli.Lang(cmd)
	theme := screenOptions{env: e, lang: lang, theme: tui.ThemeFor(cfg.UI.Theme), editor: cfg.UI.Editor, editorRefused: cfg.EditorRefused}
	// [ghq] protocol and bare: the registration screen's ghq get (design-github.md 4 章).
	theme.ghq = wire.WithGhq(cfg.Ghq.SSH(), cfg.Ghq.Bare)
	// The key screen of the browser's approvals (W, openspec/changes/archive/2026-12-07-web-approval design.md
	// 3.1): the passkeys' file is each screen's (repoOptions, runCross). The registration's
	// server is internal/webui's (internal/wire cannot import it: webui's tests build on
	// wire); it logs nowhere, the TUI holds the terminal.
	theme.web = tui.WebKeys{Enabled: cfg.WebApproval.Enabled, Refused: cfg.WebApprovalRefused,
		Registrar: webui.Registrar{Lang: lang}, OpenURL: func(u string) error { return browser.OpenLoopback(e, u) }}
	theme.start, theme.lane = start, lane
	// [keys]: every screen's inputs; the notes only on the first screen (input-keys
	// design.md 3.1).
	theme.inputKeys = inputKeys
	notes := startNotes(lang, cfg, inputKeys)
	// [store] migrate = "auto" (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2 章):
	// the first view migrates the stores of an older yugao, only when the setting may be
	// used and this is a release's build. Why it is not is one of the notes.
	auto, refused := wire.StoreAutoMigrate(ctx, dir, cfg, releaseBuild(), wire.WithEnv(e))
	theme.autoMigrate = auto
	if refused != "" {
		notes = append(notes, refused)
	}
	// [open] command (#395, openspec/changes/archive/2026-12-25-open-command design.md 5.1・7 章): the user's
	// command the overview's O runs, one runner for every screen of this process. Why the
	// setting is not used is one of the notes, and what O says.
	openArgv, openRefused := wire.OpenCommand(ctx, dir, cfg, wire.WithEnv(e))
	theme.open = openCommand(e, openArgv, openRefused)
	if openRefused != "" {
		notes = append(notes, openRefused)
	}
	// [agent] notify (#433): a line in the terminal of the agent when none waits.
	nudge, stopNudge, nudgeRefused := newNudge(ctx, e, dir, cfg)
	defer stopNudge()
	theme.nudge = nudge
	if nudgeRefused != "" {
		notes = append(notes, nudgeRefused)
	}
	// The settings' reviewers are offered (not picked) on the confirmation screens
	// (openspec/changes/archive/2026-12-05-request-reviewers design.md 2.2).
	// The settings' send mode is the screen's at first (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 1 章).
	// The cleanup after a merge (#258): what [merge] cleanup chooses at first, and the work
	// trees open in this and the other TUIs.
	desk := newTreeDesk(e)
	theme.desk = desk
	// How the overview and the diff are laid out: one for every screen, read now.
	theme.layout = wire.TUILayout(wire.WithEnv(e))
	settings := []wire.Option{wire.WithEnv(e), wire.WithReviewers(cfg.Review.Reviewers), wire.WithSendMode(cfg.Review.Send),
		wire.WithArtifacts(cfg.GitHub.ReadsArtifacts()), wire.WithFollowBranch(cfg.GitHub.FollowsBranch()),
		wire.WithCleanup(wire.CleanupSetup{Steps: cfg.Merge.Cleanup, OpenAt: desk.openAt})}
	r := &tuiRun{theme: theme, settings: settings, noArtifacts: !cfg.GitHub.ReadsArtifacts()}
	defer r.close()
	// The socket of the places given from outside (tui-open design.md 2.2), made before
	// the terminal is taken by the cross-repo view only.
	r.serve = func() error {
		remote, srv, notice, err := serveRemote(ctx, e, cfg, lang, lane, place.Folder)
		if err != nil {
			return err
		}
		r.theme.remote, r.theme.remoteNotice, r.srv = remote, notice, srv
		if remote != nil {
			desk.trees = remote // (none is open yet)
		}
		return nil
	}
	at, err := r.open(ctx, dir, place)
	if err != nil {
		return err
	}
	err = r.run(ctx, at, notes)
	saveLayout(theme.layout, time.Second)
	return err
}

// saveLayout writes what the screens did not get to (their last tea.Cmd may not have run),
// waiting for it no longer than wait. The screens are closed: a failure is not said.
func saveLayout(l tui.Layout, wait time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		l.Save()
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

// tuiSettings reads config.toml for the TUI, with the keys [keys] sets for the inputs: a
// mistake in [keys] stops the TUI before it opens (openspec/changes/archive/2026-12-18-input-keys design.md
// 2 章), the other entry points not reading it.
func tuiSettings(e env.Env) (settings.Config, map[string][]string, error) {
	cfg, err := config.Load(e)
	if err != nil {
		return cfg, nil, err
	}
	keys, err := cfg.KeyBindings()
	if err != nil {
		return cfg, nil, fmt.Errorf("%s: %w", config.FilePath(e), err)
	}
	return cfg, keys, nil
}

// startNotes are the notes on the settings to say when the first screen opens: those of
// [keys] (keys, checked), then the lines of [agent] no longer used (#353).
func startNotes(l i18n.Lang, cfg settings.Config, keys map[string][]string) []string {
	notes := tui.InputKeyNotes(l, keys)
	if cfg.AgentKeysUnused != "" {
		notes = append(notes, cfg.AgentKeysUnused)
	}
	return notes
}

// repoOptions are the TUI's options on a repository's services.
func repoOptions(s *wire.Services, theme screenOptions) tui.Options {
	web := theme.web
	web.Credentials = s.WebCredentials()
	notice, mark := s.LocalBase(theme.lang)
	o := tui.Options{
		LocalBase:      notice,
		LocalBaseMark:  mark,
		Lang:           theme.lang,
		AmbiguousWidth: tui.AmbiguousWidth(theme.env),
		WebKeys:        web,
		DataVersion:    s.DataVersion,
		RunEditor:      editorRunner(theme.editor, theme.env),
		OpenURL:        func(u string) error { return browser.Open(theme.env, u) },
		EditorRefused:  theme.editorRefused,
		Theme:          theme.theme,
		Colors:         tui.ColorsFor(theme.theme, theme.env),
		InputKeys:      theme.inputKeys,
		Lane:           theme.lane,
		Layout:         theme.layout,
		OpenCommand:    theme.open,
		Nudge:          theme.nudge,
		NudgeRepo:      nudgeRepo(s, theme),
	}
	// The use cases go in only when there is one: a nil *app.X put in the field's
	// interface would not be nil, and the screen would offer what is not there (#147).
	if s.Review != nil {
		o.Review, o.Seen = s.Review, s.Review
	}
	if s.Query != nil {
		o.Query = s.Query
		o.Watchers = s.Query.ChangeWatchers // the agents watching (agent-watch design-status.md 10.4)
	}
	if s.Publish != nil {
		o.Publish = s.Publish
	}
	if s.Sync != nil {
		o.Sync = s.Sync
	}
	if s.Groups != nil {
		o.Groups = s.Groups
	}
	if s.FastForward != nil {
		o.FastForward = s.FastForward
	}
	return o
}

// screenOptions are the settings every repository's screen gets: the style.
type screenOptions struct {
	env           env.Env   // the environment (the editor, the browser)
	lang          i18n.Lang // the display language (the root's decideLang)
	theme         mdrender.Theme
	editor        string      // [ui] editor: tried before $VISUAL and $EDITOR
	editorRefused string      // why [ui] editor was not taken ("" none)
	web           tui.WebKeys // (without the passkeys' file: each screen gives its own)
	ghq           wire.Option // [ghq] (nil: the defaults)
	start         tui.StartAt // what `yugao tui` was pointed at (the view's, runCross)
	// inputKeys are the keys [keys] sets for the inputs (settings.KeyBindings; nil none).
	inputKeys map[string][]string
	// remote is the TUI's side of its socket (nil: none), remoteNotice why there is none
	// to say on top of the view ("" nothing).
	remote       *tui.Remote
	remoteNotice string
	// lane is the TUI's lane (--lane, #221; "" none): every screen's (tui.Options.Lane).
	lane review.Lane
	// desk knows the work trees the TUIs have open (nil: none is noted).
	desk *treeDesk
	// layout is every screen's (tui.Options.Layout; nil: each its own, not kept).
	layout tui.Layout
	// autoMigrate: the view migrates the stores of an older yugao when it opens ([store]
	// migrate = "auto", used; the first view only, tuiRun.show).
	autoMigrate bool
	// open is the user's command of [open] command (nil: not set): the same one for the
	// dashboard and every repository's screen (tui_usercmd.go).
	open *tui.OpenCommand
	// nudge puts a line in the agents' terminals ([agent] notify; nil: not set): as open, one
	// for all (tui_nudge.go).
	nudge *tui.Nudge
}

// runCross runs the cross-repo view cs of the folder (openspec/changes/archive/2026-12-05-cross-repo-view
// design.md 2 章), with the way into one of its repositories (8.4, 8.5); here is the
// repository the TUI started in (nil: none; cross-repo-first design-inrepo.md); notes are
// the notes on the settings to say when it opens (startNotes); moved is the cleanup it goes
// on with after leaving a work tree (nil: none, tui_move.go).
func runCross(ctx context.Context, cs *wire.CrossServices, place wire.Place, theme screenOptions, here *tui.HereRepo, notes []string, moved *tui.Moved, extra ...wire.Option) error {
	web := theme.web
	web.Credentials = cs.WebCredentials()
	opt := tui.CrossOptions{
		Lang:           theme.lang,
		AmbiguousWidth: tui.AmbiguousWidth(theme.env),
		Colors:         tui.ColorsFor(theme.theme, theme.env),
		WebKeys:        web,
		Folder:         cs.Folder,
		Home:           cs.Home,
		Upper:          place.Upper,
		ConfigFile:     homeShort(cs.ConfigFile(), cs.Home),
		Version:        wire.StoreVersion(),
		Enter:          enterFunc(cs, theme, extra...),
		Peek:           peekFunc(cs, theme, extra...),
		AutoLink:       autoLinkFunc(cs, extra...),
		StartPlanned:   plannedFunc(cs, theme, extra...),
		PlannedBases:   cs.PlannedBases,
		StartMine:      mineFunc(cs, theme, extra...),
		Stamp:          cs.Stamp,
		Start:          theme.start,
		InputKeys:      theme.inputKeys,
		StartNotes:     notes,
		Moved:          moved,
		Lane:           theme.lane,
		Watches:        cs.Watches,
		AutoRequest:    cs.AutoRequest,
		OpenCommand:    theme.open,
		Nudge:          theme.nudge,
	}
	if theme.autoMigrate {
		opt.AutoMigrate = autoMigrateFunc(cs, theme.lang)
	}
	if cs.Cross != nil { // (a nil *app.Cross in the interface would not be nil, #147)
		opt.Cross = cs.Cross
	}
	if here != nil && cs.Here != nil {
		opt.Cross, opt.Here = cs.Here, here
	}
	// The registration screen's GitHub tab and ghq get (openspec/changes/archive/2026-12-14-ghq-anywhere
	// design-tui.md 1・2 章).
	ropts := []wire.Option{wire.WithEnv(theme.env)}
	if theme.ghq != nil {
		ropts = append(ropts, theme.ghq)
	}
	if rs, err := cs.Repos(ctx, ropts...); err == nil && rs != nil {
		opt.Repos = rs
		opt.RunGet = getRunner(rs)
	}
	opt.Create = createFunc(cs, theme, extra...)
	// A bare repository's worktrees, and the one started in (openspec/changes/archive/2026-12-14-ghq-anywhere
	// design-tui.md 3 章).
	opt.Worktrees = cs.Worktrees
	opt.EnterWorktree = worktreeFunc(cs, theme, extra...)
	if place.Notice != nil {
		opt.StartNotice = noticeText(theme.lang, place.Notice)
	}
	if theme.remote != nil {
		opt.Remote = theme.remote
	}
	if theme.remoteNotice != "" {
		opt.StartNotice = strings.TrimSpace(opt.StartNotice + "  " + theme.remoteNotice)
	}
	if place.Bare != "" {
		key, err := cs.StartBare(place.Bare)
		if err != nil {
			opt.StartNotice = noticeText(theme.lang, err)
		} else {
			// Its screen 2 opens; the worktree is chosen on going in (cross-repo-first
			// design.md 2.2).
			opt.StartRepo = key
		}
	}
	return tui.RunCross(ctx, opt)
}

// releaseBuild reports whether this is a release's build: the one whose -ldflags set
// main.version. What buildVersion makes up from the build info is not looked at (a build
// of a branch under development has a version there too): [store] migrate = "auto" is
// used by a release's build only (store-auto-migrate design.md 2 章).
func releaseBuild() bool { return version != "dev" }

// autoMigrateFunc migrates a registered repository's store for the view's migration on
// opening (wire.CrossServices.MigrateStore: no git runs), in the view's words.
func autoMigrateFunc(cs *wire.CrossServices, l i18n.Lang) func(ctx context.Context, name string, from int) tui.AutoMigrated {
	return func(ctx context.Context, name string, from int) tui.AutoMigrated {
		m := cs.MigrateStore(ctx, name, from)
		out := tui.AutoMigrated{Done: m.Result == wire.StoreMigrated, Current: m.Result == wire.StoreCurrent}
		switch {
		case out.Done || out.Current:
		case m.Reason == wire.MigrateBare:
			out.Bare = true
		case m.Reason == wire.MigrateBackupExists && m.From > 0:
			out.Copied = m.From
		default:
			out.Why = m.Detail(l)
		}
		return out
	}
}

// noticeText is err in l, made safe and on one line, to show on top of the view.
func noticeText(l i18n.Lang, err error) string {
	return strings.Join(strings.Fields(termsafe.Visible(termsafe.String(i18n.Message(l, err)))), " ")
}

// worktreeFunc builds the screen of a bare repository in one of its worktrees, looked
// for again first, its store opened as how says (design-tui.md 3 章).
func worktreeFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name, wt string, how tui.WorktreeEnter) (tui.Options, func() error, error) {
	return func(ctx context.Context, name, wt string, how tui.WorktreeEnter) (tui.Options, func() error, error) {
		w := wire.WorktreeOpen{Migrate: how.Migrate, From: how.From, Create: how.Create, Mine: how.Mine, Head: how.Head, Base: how.Base}
		s, err := cs.OpenWorktree(ctx, name, wt, w, extra...)
		if err != nil {
			if how.Mine > 0 {
				return tui.Options{}, nil, errors.New(cs.MineError(name, err))
			}
			if how.Create {
				return tui.Options{}, nil, errors.New(cs.PlannedError(name, err))
			}
			return tui.Options{}, nil, errors.New(cs.EnterError(name, how.Migrate, err))
		}
		o, closing := treeOptions(s, theme)
		return o, closing, nil
	}
}

// getRunner hands the terminal to ghq get (tea.Exec: the TUI is suspended while it runs);
// what ghq writes goes through termsafe (wire.GetRun).
func getRunner(rs *wire.ReposServices) func(ctx context.Context, g app.RepoGet, done func(ran bool, err error) tea.Msg) tea.Cmd {
	return func(ctx context.Context, g app.RepoGet, done func(ran bool, err error) tea.Msg) tea.Cmd {
		// leave: what folders.toml cannot move was confirmed by the screen before.
		run, err := rs.GetRunner(ctx, g, true)
		if err != nil {
			return func() tea.Msg { return done(false, err) }
		}
		return tea.Exec(run, func(err error) tea.Msg {
			run.Cleanup() // (when the terminal could not be handed over, Run never ran)
			return done(true, err)
		})
	}
}

// createFunc builds the screen of a registered repository without a store, its store
// made after the user said yes (design-tui.md 2 章): git asked first.
func createFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name string) (tui.Options, func() error, error) {
	return func(ctx context.Context, name string) (tui.Options, func() error, error) {
		s, err := cs.OpenNew(ctx, name, extra...)
		if err != nil {
			return tui.Options{}, nil, errors.New(cs.PlannedError(name, err))
		}
		o, closing := treeOptions(s, theme)
		return o, closing, nil
	}
}

// plannedFunc builds the screen of a registered repository to start a planned branch's
// review in (openspec/changes/cross-planned design.md 4.2): the worktree and git checked
// again first, the store made only when the user was shown there was none.
func plannedFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name, dir, branch, base string, create bool) (tui.Options, func() error, error) {
	return func(ctx context.Context, name, dir, branch, base string, create bool) (tui.Options, func() error, error) {
		s, err := cs.OpenPlannedOn(ctx, name, dir, branch, base, create, extra...)
		if err != nil {
			return tui.Options{}, nil, errors.New(cs.PlannedError(name, err))
		}
		o, closing := treeOptions(s, theme)
		return o, closing, nil
	}
}

// mineFunc builds the screen of a registered repository with no store to start the review
// of the user's own pull request in (openspec/changes/archive/2026-12-10-cross-organize design-read.md 8
// 章): git asked first on the pull request's base, the store made only when the user was
// shown there was none.
func mineFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name string, number int, head, base string) (tui.Options, func() error, error) {
	return func(ctx context.Context, name string, number int, head, base string) (tui.Options, func() error, error) {
		s, err := cs.OpenMine(ctx, name, number, head, base, extra...)
		if err != nil {
			return tui.Options{}, nil, errors.New(cs.MineError(name, err))
		}
		o, closing := treeOptions(s, theme)
		return o, closing, nil
	}
}

// enterFunc builds the screen of a registered repository: checked again, its common
// directory the one the view read, its store opened without migrating it or, after the
// user said yes to it, migrated from the version shown only (design.md 8.4, 8.5).
func enterFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name string, migrate bool, from int) (tui.Options, func() error, error) {
	return func(ctx context.Context, name string, migrate bool, from int) (tui.Options, func() error, error) {
		fail := func(err error) (tui.Options, func() error, error) {
			return tui.Options{}, nil, errors.New(cs.EnterError(name, migrate, err))
		}
		dir, common, err := cs.Repo(name)
		if err != nil {
			return fail(err)
		}
		opts := []wire.Option{wire.WithCommonDir(common), wire.WithoutMigrate()}
		if migrate {
			opts = []wire.Option{wire.WithCommonDir(common), wire.WithMigrateFrom(from)}
		}
		s, err := wire.Open(ctx, dir, append(opts, extra...)...)
		if err != nil {
			return fail(err)
		}
		o, closing := treeOptions(s, theme)
		return o, closing, nil
	}
}

// autoLinkFunc links the changes ids of a registered repository to the user's own pull
// requests without asking (app.Sync.AutoLink), its store opened as enterFunc's without
// migrating it. What fails is passed over: it is looked at again later.
func autoLinkFunc(cs *wire.CrossServices, extra ...wire.Option) func(ctx context.Context, by actor.Actor, name string, ids []string) int {
	return func(ctx context.Context, by actor.Actor, name string, ids []string) int {
		dir, common, err := cs.Repo(name)
		if err != nil {
			return 0
		}
		s, err := wire.Open(ctx, dir, append([]wire.Option{wire.WithCommonDir(common), wire.WithoutMigrate()}, extra...)...)
		if err != nil {
			return 0
		}
		defer s.Close()
		if s.Sync == nil {
			return 0
		}
		n := 0
		for _, id := range ids {
			if r, err := s.Sync.AutoLink(ctx, by, id, false); err == nil && r.Linked {
				n++
			}
		}
		return n
	}
}

// peekFunc opens a registered repository for the dashboard's preview (wire.OpenPeek):
// its store only when it is there and of this version, the reads and the answers to the
// agents' proposals only.
func peekFunc(cs *wire.CrossServices, theme screenOptions, extra ...wire.Option) func(ctx context.Context, name string) (tui.Options, func() error, error) {
	return func(ctx context.Context, name string) (tui.Options, func() error, error) {
		fail := func(err error) (tui.Options, func() error, error) {
			return tui.Options{}, nil, errors.New(cs.EnterError(name, false, err))
		}
		dir, common, err := cs.Repo(name)
		if err != nil {
			return fail(err)
		}
		s, err := wire.OpenPeek(ctx, dir, append([]wire.Option{wire.WithCommonDir(common)}, extra...)...)
		if err != nil {
			return fail(err)
		}
		o := tui.Options{Lang: theme.lang, Theme: theme.theme, RunEditor: editorRunner(theme.editor, theme.env), EditorRefused: theme.editorRefused,
			InputKeys: theme.inputKeys}
		if s.Review != nil {
			o.Review = s.Review
		}
		if s.Query != nil {
			o.Query = s.Query
		}
		return o, s.Close, nil
	}
}

// homeShort is p with the home folder home written ~ (p itself when home is "").
func homeShort(p, home string) string {
	if home == "" {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return p
}

// editorCommand is the first of configured ([ui] editor), $VISUAL and $EDITOR that is
// not blank, split on spaces ("code --wait"), or vi. $VISUAL and $EDITOR are read from e.
func editorCommand(configured string, e env.Env) []string {
	if f := strings.Fields(configured); len(f) > 0 {
		return f
	}
	for _, v := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(env.Get(e, v)); len(f) > 0 {
			return f
		}
	}
	return []string{"vi"}
}

// editorRunner opens a path in the user's editor (editorCommand(configured, e), found in
// e's PATH and run with e's variables) while the TUI is suspended.
func editorRunner(configured string, e env.Env) func(path string, done func(error) tea.Msg) tea.Cmd {
	return func(path string, done func(error) tea.Msg) tea.Cmd {
		args := editorCommand(configured, e)
		// Not stopped by a context: the user closes the editor (as before).
		c, err := env.Command(context.Background(), e, args[0], append(args[1:], path)...)
		if err != nil {
			return func() tea.Msg { return done(i18n.Errorf(tEditorNotFound, args[0])) }
		}
		return tea.ExecProcess(c, done)
	}
}

package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"
)

// Repos are the use cases of `yugao repos` (openspec/changes/archive/2026-12-14-ghq-anywhere design-cli.md
// 1・2 章, wire.ReposServices).
type Repos interface {
	List(ctx context.Context) (readmodel.RegisteredRepos, error)
	SearchOwner(ctx context.Context, query string, withArchived bool) (readmodel.OwnerRepos, error)
	PlanAdd(ctx context.Context, ghs []string, path string) ([]app.RepoAdd, error)
	Unmovable() error
	RegisterRepos(ctx context.Context, adds []app.RepoAdd, leave bool) error
	Pick(ctx context.Context, arg string) (app.RepoPick, error)
	UnregisterRepo(ctx context.Context, p app.RepoPick, leave bool) error
	PlanPlace(ctx context.Context, p app.RepoPick, places []string, add bool) (app.PlacePlan, error)
	SetPlace(ctx context.Context, p *app.RepoPick, places []string, leave bool) error
	PlanGet(ctx context.Context, gh string) (app.RepoGet, error)
	Get(ctx context.Context, g app.RepoGet, in io.Reader, out, errOut io.Writer, leave bool) error
}

// ReposOpener opens the use cases of `yugao repos`.
type ReposOpener func(ctx context.Context) (Repos, error)

var (
	tReposNotTerminal = i18n.New("端末で動かしてください (登録を変える・取ってくるのは、利用者が端末で確かめてからです)",
		"run it on a terminal (the registration is changed, and a repository fetched, only after you confirm it there)")
	tReposConfirm     = i18n.New("よければ y を打ってください (y/n): ", "type y to go ahead (y/n): ")
	tReposCancelled   = i18n.New("やめました。何も変えていません", "cancelled; nothing was changed")
	tReposDone        = i18n.New("登録を変えました", "the registration was changed")
	tReposAddHead     = i18n.New("登録します:", "to register:")
	tReposAddHere     = i18n.New("手元にあります", "here")
	tReposAddBare     = i18n.New("手元にあります (bare)", "here (bare)")
	tReposAddMissing  = i18n.New("手元にありません (yugao repos get で取ってこられます)", "not on this computer (yugao repos get fetches it)")
	tReposAddHave     = i18n.New("登録済み", "registered already")
	tReposNothing     = i18n.New("登録済みです。何も変えません", "registered already; nothing to change")
	tReposRemoveHead  = i18n.New("登録から外します (フォルダはそのままです):", "to take out of the registration (its folder is left as it is):")
	tReposWTHead      = i18n.New("worktree の場所を %s にします:", "to set the place of the worktrees to %s:")
	tReposWTDefault   = i18n.New("登録の既定 ([planned] worktrees)", "the registration's default ([planned] worktrees)")
	tReposWTNone      = i18n.New("(なし)", "(none)")
	tReposWTRepoHead  = i18n.New("worktree の置き場所を変えます:", "to change the places of the worktrees:")
	tReposWTNow       = i18n.New("今: %s", "now:  %s")
	tReposWTNext      = i18n.New("次: %s", "next: %s")
	tReposWTOld       = i18n.New("2 か所以上を書くと、古い yugao では repos.toml を読めなくなります", "with 2 places or more, an older yugao cannot read repos.toml")
	tReposWTMCPOff    = i18n.New("この置き場所では MCP の [mcp] repos が使えなくなります (config.toml への道筋が置き場所の中にあります)", "with these places the MCP server's [mcp] repos can no longer be used (the way to config.toml is inside one)")
	tReposWTMany      = i18n.New("--repo が無いときは場所を 1 つだけ渡してください", "give one place only without --repo")
	tReposWTAdd       = i18n.New("--add は --repo と一緒に使ってください", "use --add with --repo")
	tReposGetHead     = i18n.New("登録して取ってきます:", "to register and fetch:")
	tReposGetDest     = i18n.New("取ってくる先:  %s", "fetched to:    %s")
	tReposGetCommand  = i18n.New("コマンド:      %s", "command:       %s")
	tReposGetSize     = i18n.New("大きさ:        %s (LFS のファイルは入っていません)", "size:          %s (not counting LFS files)")
	tReposGetNoSize   = i18n.New("大きさは分かりません", "the size is not known")
	tReposGetFork     = i18n.New("fork です", "a fork")
	tReposGetArchived = i18n.New("archived です", "archived")
	tReposGetTerminal = i18n.New("端末を ghq に渡します。やめるときは Ctrl-C", "the terminal is handed to ghq; Ctrl-C stops it")
	tReposGetBig      = i18n.New("%s は %s です。取ってきますか (y/n): ", "%s is %s. Fetch it? (y/n): ")
	tReposGetDone     = i18n.New("%s を取ってきて登録しました", "%s was fetched and registered")
	tReposListFolders = i18n.New("folders.toml の登録を使っています (まだ repos.toml はありません)", "the registration of folders.toml is used (there is no repos.toml yet)")
	tReposListNone    = i18n.New("登録はありません", "nothing is registered")
	tReposSkipped     = i18n.NewN("登録の %d 件を読めませんでした", "%d entry of the registration could not be read", "%d entries of the registration could not be read")
	tReposSearchHead  = i18n.New("%[1]s: %[2]d 件 (読んだのは %[3]d 件)", "%[1]s: %[2]d repositories (%[3]d read)")
	tReposSearchKept  = i18n.New("1 分以内に読んだものです", "read less than a minute ago")
	tReposMore        = i18n.NewN("ほか %d 件 (owner/name で読んでください)", "%d more (read one by owner/name)", "%d more (read them by owner/name)")
	tReposHidden      = i18n.NewN("archived %d 件を隠しています (--archived で出します)", "%d archived repository hidden (--archived shows it)", "%d archived repositories hidden (--archived shows them)")
	tReposRegistered  = i18n.New("登録済み", "registered")
)

// ReposCommand is `yugao repos` (list, search, add, remove, set-worktrees, get). The
// commands that change the registration or fetch run only when terminal says the standard
// input and output are a terminal, and only after the user types y (design-cli.md 1.1:
// not a boundary, but so that an agent's shell does not change them by mistake).
func ReposCommand(open ReposOpener, terminal func() bool) *cobra.Command {
	r := &reposCmd{open: open, terminal: terminal}
	cmd := &cobra.Command{
		Use:   "repos",
		Short: "Read and change the global registration of repositories (repos.toml)",
		Long: `Read and change the global registration of repositories that the cross-repo view
and yugao status (outside a repository) read ($XDG_CONFIG_HOME/yugao/repos.toml; while it
does not exist, folders.toml is read).

list and search only read and run anywhere. add, remove, set-worktrees and get change
the registration or fetch a repository: they run only on a terminal (standard input and
output), show what they would do and wait for y. Elsewhere they stop with exit code 2
and change nothing. No flag skips the confirmation.

Exit codes: 0 done (or cancelled), 1 failed (GitHub, ghq, the files), 2 a wrong
argument, an unknown or ambiguous repository, or not a terminal.`,
		Example: `  yugao repos list
  yugao repos search acme
  yugao repos add acme/api
  yugao repos get acme/web`,
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(r.list(), r.search(), r.add(), r.remove(), r.setWorktrees(), r.get())
	return cmd
}

type reposCmd struct {
	open     ReposOpener
	terminal func() bool
}

// usageCode makes a refused command line exit with ExitUsage.
func usageCode(err error) error {
	var ue *app.UsageError
	if errors.As(err, &ue) {
		return &ExitError{Code: ExitUsage, Err: err}
	}
	return err
}

// writing opens the use cases for a command that changes something: on a terminal only.
func (r *reposCmd) writing(cmd *cobra.Command) (Repos, error) {
	if r.terminal == nil || !r.terminal() {
		return nil, &ExitError{Code: ExitUsage, Err: i18n.Errorf(tReposNotTerminal)}
	}
	return r.open(cmd.Context())
}

// confirm asks q on the terminal and reads an answer: true for y.
func confirm(cmd *cobra.Command, in *bufio.Reader, q string) bool {
	fmt.Fprint(out(cmd), q)
	line, _ := in.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// unmovable prints what of folders.toml the first write would leave behind, when
// anything would.
func unmovable(cmd *cobra.Command, s Repos) {
	if err := s.Unmovable(); err != nil {
		fmt.Fprintln(out(cmd), i18n.Message(Lang(cmd), err))
	}
}

func (r *reposCmd) list() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Show the registered repositories (read only)",
		Long: `Show the registered repositories, one per line: name, owner/name, state and form.
It writes nothing and does not ask GitHub; each repository's store is only read, as
yugao status reads it. No path of this computer is printed (they are in repos.toml).

--json prints {"schema_version": 1, "source" (repos.toml or folders.toml), "repos":
[{key, github, name, status, bare, form, reason, worktrees, worktrees_absolute}],
"skipped", "refused", "unmovable", "unmovable_reason"}. status is the same as yugao
status --json's repos[].status (ok, nodata, older, newer, missing, unreadable); form is
normal, bare1, bare2, bare3 or "" (not on this computer); key is the owner/name (or the
name without one), which remove and set-worktrees take.`,
		Example: `  yugao repos list
  yugao repos list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := r.open(cmd.Context())
			if err != nil {
				return err
			}
			l, err := s.List(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd, l)
			}
			writeRepoList(cmd, l)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the registration as JSON")
	return cmd
}

func writeRepoList(cmd *cobra.Command, l readmodel.RegisteredRepos) {
	w, lang := out(cmd), Lang(cmd)
	if l.Refused != "" {
		fmt.Fprintln(w, oneLine(l.Refused))
		return
	}
	if l.Source == readmodel.FoldersToml {
		fmt.Fprintln(w, tReposListFolders.In(lang))
	}
	if len(l.Repos) == 0 {
		fmt.Fprintln(w, tReposListNone.In(lang))
	}
	nameW, ghW := 0, 0
	for _, x := range l.Repos {
		nameW, ghW = max(nameW, ansi.StringWidth(oneLine(x.Name))), max(ghW, ansi.StringWidth(oneLine(x.GitHub)))
	}
	for _, x := range l.Repos {
		line := "  " + pad(oneLine(x.Name), nameW) + "  " + pad(oneLine(x.GitHub), ghW) + "  " + x.Status
		if x.Form != "" && x.Form != readmodel.FormNormal {
			line += "  " + x.Form
		}
		if x.Reason != "" {
			line += "  " + oneLine(x.Reason)
		}
		fmt.Fprintln(w, line)
	}
	if l.Skipped > 0 {
		fmt.Fprintln(w, tReposSkipped.N(lang, l.Skipped, l.Skipped))
	}
}

func (r *reposCmd) search() *cobra.Command {
	var asJSON, archived bool
	cmd := &cobra.Command{
		Use:   "search <owner|owner/name>",
		Short: "Read an owner's repositories from GitHub (read only)",
		Long: `Read the repositories an owner (an organization or a user) owns from GitHub, the
most recently pushed first (up to 1,000, a hundred per query), or one owner/name. Each
is marked with whether it is on this computer (looked up under ghq's roots) and whether
it is registered. It only reads (gh auth token): the same owner at most once a minute
(the times are kept in $XDG_STATE_HOME/yugao/repos-read.json, owners' names and times
only), not while GitHub's limit is waited out, and each GraphQL query counts toward the
hourly agent read limit in $XDG_STATE_HOME/yugao/agent-sync.json. Archived repositories
are hidden (and counted) unless --archived; disabled and locked ones are not shown.

--json prints {"owner", "total", "read", "more", "hidden_archived", "read_at", "repos":
[{github, private, visibility, archived, fork, disk_kib, pushed_at, default_branch,
local (ok, bare, missing, unreadable), registered}]}. Names are GitHub's text.`,
		Example: `  yugao repos search acme
  yugao repos search acme/api --json
  yugao repos search acme --archived`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := r.open(cmd.Context())
			if err != nil {
				return err
			}
			got, err := s.SearchOwner(cmd.Context(), args[0], archived)
			if err != nil {
				return usageCode(err)
			}
			if asJSON {
				return writeJSON(cmd, got)
			}
			writeOwnerRepos(cmd, got)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the repositories as JSON")
	cmd.Flags().BoolVar(&archived, "archived", false, "also show the archived repositories")
	return cmd
}

func writeOwnerRepos(cmd *cobra.Command, o readmodel.OwnerRepos) {
	w, lang := out(cmd), Lang(cmd)
	head := tReposSearchHead.F(lang, oneLine(o.Owner), o.Total, o.Read)
	if o.Kept {
		head += "  " + tReposSearchKept.In(lang)
	}
	fmt.Fprintln(w, head)
	ghW := 0
	for _, x := range o.Repos {
		ghW = max(ghW, ansi.StringWidth(oneLine(x.GitHub)))
	}
	for _, x := range o.Repos {
		marks := []string{strings.ToLower(x.Visibility)}
		if x.Fork {
			marks = append(marks, "fork")
		}
		if x.Archived {
			marks = append(marks, "archived")
		}
		line := "  " + pad(oneLine(x.GitHub), ghW) + "  " + pad(sizeText(x.DiskKiB), 8) + "  " + pad(x.Local, 10) + "  " + strings.Join(marks, " ")
		if x.Registered {
			line += "  " + tReposRegistered.In(lang)
		}
		fmt.Fprintln(w, line)
	}
	if o.More > 0 {
		fmt.Fprintln(w, tReposMore.N(lang, o.More, o.More))
	}
	if o.HiddenArchived > 0 {
		fmt.Fprintln(w, tReposHidden.N(lang, o.HiddenArchived, o.HiddenArchived))
	}
}

// sizeText is a size in KiB as people read it.
func sizeText(kib int64) string {
	switch {
	case kib < 1024:
		return fmt.Sprintf("%d KB", kib)
	case kib < 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(kib)/1024)
	}
	return fmt.Sprintf("%.1f GB", float64(kib)/(1024*1024))
}

func (r *reposCmd) add() *cobra.Command {
	var path string
	cmd := &cobra.Command{
		Use:   "add <owner/name>...",
		Short: "Register repositories (on a terminal, after you confirm)",
		Long: `Register GitHub repositories by owner/name. Each is looked up under ghq's roots
(all of ghq root's roots, or GHQ_ROOT, git config ghq.root, ~/ghq): when it is there its folder
is registered, when not it is registered without a folder (yugao repos get fetches it).
When it is in two places, pick one with --path (with one owner/name only). GitHub is not
asked. It runs only on a terminal and shows what it would register first; type y.`,
		Example: `  yugao repos add acme/api acme/web
  yugao repos add acme/api --path ~/work/api`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := r.writing(cmd)
			if err != nil {
				return err
			}
			adds, err := s.PlanAdd(cmd.Context(), args, path)
			if err != nil {
				return usageCode(err)
			}
			w, lang := out(cmd), Lang(cmd)
			todo := false
			fmt.Fprintln(w, tReposAddHead.In(lang))
			for _, a := range adds {
				where := tReposAddMissing.In(lang)
				switch a.Local {
				case readmodel.LocalOK:
					where = tReposAddHere.In(lang) + "  " + a.Shown
				case readmodel.LocalBare:
					where = tReposAddBare.In(lang) + "  " + a.Shown
				}
				if a.Registered {
					where = tReposAddHave.In(lang)
				} else {
					todo = true
				}
				fmt.Fprintf(w, "  %s  %s\n", a.GitHub, where)
			}
			if !todo {
				fmt.Fprintln(w, tReposNothing.In(lang))
				return nil
			}
			return r.commit(cmd, s, func(leave bool) error { return s.RegisterRepos(cmd.Context(), adds, leave) })
		},
	}
	cmd.Flags().StringVar(&path, "path", "", "register this folder for the one owner/name (when it is in two places, or outside ghq)")
	return cmd
}

// commit shows what of folders.toml would be left, asks, and runs fn when the user says y.
func (r *reposCmd) commit(cmd *cobra.Command, s Repos, fn func(leave bool) error) error {
	unmovable(cmd, s)
	in := bufio.NewReader(cmd.InOrStdin())
	if !confirm(cmd, in, tReposConfirm.In(Lang(cmd))) {
		fmt.Fprintln(out(cmd), tReposCancelled.In(Lang(cmd)))
		return nil
	}
	if err := fn(true); err != nil {
		return err
	}
	fmt.Fprintln(out(cmd), tReposDone.In(Lang(cmd)))
	return nil
}

func (r *reposCmd) remove() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <owner/name|name|path>",
		Short: "Take a repository out of the registration (on a terminal, after you confirm)",
		Long: `Take a registered repository out of the registration. Its folder and its store are
left as they are. Name it by owner/name, by its name (one without an owner/name), or by
its folder's path when two clones share an owner/name. It runs only on a terminal and
shows what it would take out first; type y.`,
		Example: `  yugao repos remove acme/api`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := r.writing(cmd)
			if err != nil {
				return err
			}
			p, err := s.Pick(cmd.Context(), args[0])
			if err != nil {
				return usageCode(err)
			}
			fmt.Fprintln(out(cmd), tReposRemoveHead.In(Lang(cmd)))
			fmt.Fprintf(out(cmd), "  %s\n", p.Shown)
			return r.commit(cmd, s, func(leave bool) error { return s.UnregisterRepo(cmd.Context(), p, leave) })
		},
	}
}

func (r *reposCmd) setWorktrees() *cobra.Command {
	var repo string
	var add bool
	cmd := &cobra.Command{
		Use:   "set-worktrees <dir>...",
		Short: "Set where the planned worktrees are (on a terminal, after you confirm)",
		Long: `Set where the worktrees of planned pull requests are, as p and P of the cross-repo
view do: the registration's default ([planned] worktrees, one path relative to each
repository such as .worktrees), or with --repo that repository's own places. A normal
repository takes one relative path; a bare repository with .git or .bare takes up to 8
places (".", relative or absolute), looked in after the folder itself; a name.git bare
repository takes up to 8 absolute folders. --add puts the places after those set now
instead of replacing them. "" alone sets none. It runs only on a terminal and shows the
places now and after first; type y.`,
		Example: `  yugao repos set-worktrees .worktrees
  yugao repos set-worktrees --repo acme/infra .
  yugao repos set-worktrees --repo acme/infra --add /Users/u/ghq/github.com/acme`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lang := Lang(cmd)
			switch {
			case repo == "" && len(args) > 1:
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tReposWTMany)}
			case repo == "" && add:
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tReposWTAdd)}
			}
			s, err := r.writing(cmd)
			if err != nil {
				return err
			}
			if repo == "" {
				dir := oneLine(args[0])
				if dir == "" {
					dir = tReposWTNone.In(lang)
				}
				fmt.Fprintln(out(cmd), tReposWTHead.F(lang, dir))
				fmt.Fprintf(out(cmd), "  %s\n", tReposWTDefault.In(lang))
				return r.commit(cmd, s, func(leave bool) error { return s.SetPlace(cmd.Context(), nil, args[:1], leave) })
			}
			p, err := s.Pick(cmd.Context(), repo)
			if err != nil {
				return usageCode(err)
			}
			plan, err := s.PlanPlace(cmd.Context(), p, args, add)
			if err != nil {
				return usageCode(err)
			}
			w := out(cmd)
			fmt.Fprintln(w, tReposWTRepoHead.In(lang))
			fmt.Fprintf(w, "  %s\n", p.Shown)
			fmt.Fprintln(w, "  "+tReposWTNow.F(lang, placesText(lang, plan.Now)))
			fmt.Fprintln(w, "  "+tReposWTNext.F(lang, placesText(lang, plan.Next)))
			if len(plan.Next) > 1 {
				fmt.Fprintln(w, "  "+tReposWTOld.In(lang))
			}
			if plan.MCPOff {
				fmt.Fprintln(w, "  "+tReposWTMCPOff.In(lang))
			}
			return r.commit(cmd, s, func(leave bool) error { return s.SetPlace(cmd.Context(), &p, plan.Next, leave) })
		},
	}
	cmd.Flags().StringVar(&repo, "repo", "", "set the places of this registered repository (owner/name, name or path) instead of the default")
	cmd.Flags().BoolVar(&add, "add", false, "with --repo: put the places after those set now")
	return cmd
}

// placesText is places as the confirmation shows them, whole (absolute paths too) and
// made safe: joined with " , ", or (none).
func placesText(lang i18n.Lang, places []string) string {
	if len(places) == 0 {
		return tReposWTNone.In(lang)
	}
	shown := make([]string, len(places))
	for i, p := range places {
		shown[i] = oneLine(termsafe.Visible(p))
	}
	return strings.Join(shown, " , ")
}

func (r *reposCmd) get() *cobra.Command {
	return &cobra.Command{
		Use:   "get <owner/name>",
		Short: "Register a GitHub repository and fetch it with ghq get (on a terminal, after you confirm)",
		Long: `Register a GitHub repository and fetch it with ghq get, then register the folder it
was fetched to. It shows where it would go, the command (ghq get without submodules and
the URL yugao builds: https, or ssh with [ghq] protocol = "ssh"; a bare clone with [ghq]
bare = true) and the size GitHub gives (LFS files not counted), and waits for y; beyond 1 GiB it
asks again. ghq runs in an empty temporary folder, without the variables that point git
at another repository or settings; yugao gives it no token (your git's own credentials
are used). Something already where it would go is refused. When ghq get fails, the
registration is kept and nothing is removed. It runs only on a terminal.`,
		Example: `  yugao repos get acme/web`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := r.writing(cmd)
			if err != nil {
				return err
			}
			g, err := s.PlanGet(cmd.Context(), args[0])
			if err != nil {
				return usageCode(err)
			}
			w, lang := out(cmd), Lang(cmd)
			fmt.Fprintln(w, tReposGetHead.In(lang))
			fmt.Fprintf(w, "  %s\n", g.GitHub)
			fmt.Fprintln(w, "  "+tReposGetDest.F(lang, g.Shown))
			fmt.Fprintln(w, "  "+tReposGetCommand.F(lang, g.Command))
			if g.SizeKnown {
				fmt.Fprintln(w, "  "+tReposGetSize.F(lang, sizeText(g.DiskKiB)))
			} else {
				fmt.Fprintln(w, "  "+tReposGetNoSize.In(lang))
			}
			if g.Fork {
				fmt.Fprintln(w, "  "+tReposGetFork.In(lang))
			}
			if g.Archived {
				fmt.Fprintln(w, "  "+tReposGetArchived.In(lang))
			}
			fmt.Fprintln(w, tReposGetTerminal.In(lang))
			unmovable(cmd, s)
			in := bufio.NewReader(cmd.InOrStdin())
			if !confirm(cmd, in, tReposConfirm.In(lang)) ||
				(g.BigConfirmation && !confirm(cmd, in, tReposGetBig.F(lang, g.GitHub, sizeText(g.DiskKiB)))) {
				fmt.Fprintln(w, tReposCancelled.In(lang))
				return nil
			}
			// ghq is given the terminal itself (not the reader of the answers: exec would
			// copy from it until it ends, after ghq has). What ghq and git write goes
			// through termsafe, as in the TUI (wire.GetRun).
			if err := s.Get(cmd.Context(), g, cmd.InOrStdin(), termsafe.Writer(cmd.OutOrStdout()),
				termsafe.Writer(cmd.ErrOrStderr()), true); err != nil {
				return err
			}
			fmt.Fprintln(w, tReposGetDone.F(lang, g.GitHub))
			return nil
		},
	}
}

package wire

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/ghq"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The CLI's `yugao repos` (openspec/changes/archive/2026-12-14-ghq-anywhere design-cli.md 1・2 章,
// design-github.md 2・4 章): the global registration read and written (repos.toml, under
// its lock), an owner's repositories read from GitHub with a gap of a minute per owner
// kept in repos-read.json and each GraphQL query counted as one of the agents' hourly
// readings, and `ghq get` run on the user's terminal. ghq's roots are looked up only for
// add, search and get. No store is opened to write; no approval key is loaded.

var (
	tReposBadRepo    = i18n.New("owner/name の形ではありません: %q", "not of the form owner/name: %q")
	tReposNoRepo     = i18n.New("owner/name を 1 つ以上打ってください", "give one owner/name or more")
	tReposPathOne    = i18n.New("--path は owner/name 1 つと使ってください", "use --path with one owner/name")
	tReposPathBad    = i18n.New("--path のフォルダを使えません: %s", "cannot use the folder of --path: %s")
	tReposTwoPlaces  = i18n.New("%[1]s は手元の %[2]d か所にあります。--path で選んでください", "%[1]s is in %[2]d places on this computer; pick one with --path")
	tReposUnreadable = i18n.New("%s の手元の場所を使えません: %s", "cannot use the local folder of %s: %s")
	tReposUnknown    = i18n.New("登録にありません: %q", "not registered: %q")
	tReposAmbiguous  = i18n.New("%[2]q に合う登録が %[1]d 件あります。owner/name か、repos.toml の path で選んでください", "%[1]d registered repositories match %[2]q; name one by owner/name or by its path in repos.toml")
	tReposNoRoot     = i18n.New("ghq の root が見つかりません (ghq root で確かめてください)", "no root of ghq was found (check it with ghq root)")
	tReposAlready    = i18n.New("既に %s があります。登録だけなら yugao repos add を使ってください", "%s is there already; to register it only, use yugao repos add")
	tReposNoGhq      = i18n.New("ghq がありません。入れるか、自分で取ってきてください: git clone %s %s", "there is no ghq; install it, or fetch it yourself: git clone %s %s")
	tReposGetFailed  = i18n.New("ghq get が失敗しました (終了コード %d)。登録はそのままです。もう一度 yugao repos get で取ってこられます", "ghq get failed (exit code %d); the registration is kept, and yugao repos get fetches it again")
	tReposNotFound   = i18n.New("取ってきた場所が見つかりません (ghq list -p で確かめ、yugao repos add で登録してください)", "the place it was fetched to is not found (check it with ghq list -p, and register it with yugao repos add)")
)

// WithGhq gives OpenRepos the settings' [ghq] (settings.GhqConfig): the ssh URL, and
// ghq get --bare.
func WithGhq(ssh, bare bool) Option {
	return func(o *options) { o.ghq = ghq.GetOptions{SSH: ssh, Bare: bare} }
}

// ReposServices are the use cases of `yugao repos`.
type ReposServices struct {
	o      options
	reg    *workspace.Registry
	book   *workspace.CachedBook
	search *app.RepoSearch
	// sizes reads one repository's size for repos get: the user's own action at the
	// terminal, not counted as an agent's reading (design-github.md 4 章).
	sizes *ghsync.Importer
	clock app.Clock
	// roots are ghq's roots (ghq.Roots), run only when a command needs them.
	roots func(ctx context.Context) []string
}

// OpenRepos builds `yugao repos`'s use cases on the global registration of o's
// environment.
func OpenRepos(_ context.Context, opts ...Option) (*ReposServices, error) {
	o := newOptions(opts)
	reg, err := o.registry()
	if err != nil {
		return nil, err
	}
	book := workspace.NewBook(reg, nil)
	insideFn := func() ([]approvalkey.Inside, error) { return registryInside(book) }
	syncs := func() (*approvalkey.AgentSyncs, error) { return statusAgentSyncs(o, insideFn) }
	counted := ghsync.NewImporter(ghsync.ImportWith(o.newClient()), ghsync.ImportWithBeforeQuery(func(context.Context) error {
		a, err := syncs()
		if err != nil {
			return err
		}
		return agentLimitErr(a.Take())
	}))
	clock := app.SystemClock{}
	search := app.NewRepoSearch(counted, clock, nil).WithGapFile(reposGate{o: o, book: book}, func() error {
		a, err := syncs()
		if err != nil {
			return err
		}
		return agentLimitErr(a.CheckN(1))
	})
	e := o.env
	return &ReposServices{o: o, reg: reg, book: book, search: search, clock: clock,
		sizes: ghsync.NewImporter(ghsync.ImportWith(o.newClient())),
		roots: func(ctx context.Context) []string { return ghq.Roots(ctx, e) }}, nil
}

// reposGate is repos-read.json: it may be inside none of the registered repositories,
// read at every use.
type reposGate struct {
	o    options
	book workspace.Book
}

func (g reposGate) Update(ctx context.Context, fn func(r *app.OthersRecord) bool) error {
	inside, err := registryInside(g.book)
	if err != nil {
		return err
	}
	state, err := stateDirOf(g.o)
	if err != nil {
		return err
	}
	path := filepath.Join(state, approvalkey.ReposReadFile)
	return othersGate{g: approvalkey.NewOthersGate(path, inside)}.Update(ctx, fn)
}

// shown is p with the user's home folder as ~ (for the user's terminal only).
func (r *ReposServices) shown(p string) string {
	h := r.o.home
	if h != "" && (p == h || strings.HasPrefix(p, h+string(filepath.Separator))) {
		p = "~" + p[len(h):]
	}
	return termsafe.Visible(p)
}

func usage(t i18n.Text, args ...any) error {
	return &app.UsageError{Err: i18n.Errorf(t, args...)}
}

// formOf is how f's folder holds git, as the JSON names it.
func formOf(f workspace.Form) string {
	switch f {
	case workspace.FormDotGit:
		return readmodel.FormBare1
	case workspace.FormDotBare:
		return readmodel.FormBare2
	case workspace.FormNameGit:
		return readmodel.FormBare3
	}
	return readmodel.FormNormal
}

// List is the registration (design-cli.md 2 章), each repository read as `yugao status`
// reads it (its store only to read): no path of this computer is given.
func (r *ReposServices) List(ctx context.Context) (readmodel.RegisteredRepos, error) {
	es, err := r.book.Load()
	if err != nil {
		return readmodel.RegisteredRepos{}, err
	}
	out := readmodel.RegisteredRepos{SchemaVersion: readmodel.RegisteredReposVersion, Source: readmodel.ReposToml,
		Repos: []readmodel.RegisteredRepo{}, Skipped: es.Skipped, Refused: termsafe.TextOf(es.Refused)}
	if es.FromFolders {
		out.Source = readmodel.FoldersToml
		out.Unmovable, out.UnmovableReason = es.Unmovable.Count(), termsafe.TextOf(es.Unmovable.Unusable)
	}
	if es.Refused != "" {
		return out, nil
	}
	peek := registryPeeker{book: r.book, clock: r.clock}
	for _, e := range es.Repos {
		row := readmodel.RegisteredRepo{GitHub: termsafe.Visible(e.GitHub), Name: termsafe.Visible(entryName(e))}
		row.Key = row.GitHub
		if row.Key == "" {
			row.Key = row.Name
		}
		// The first relative place, and whether one is absolute (design.md 7 章): the keys
		// are as before, and no absolute path is given.
		for _, p := range e.Worktrees {
			switch {
			case filepath.IsAbs(p):
				row.WorktreesAbsolute = true
			case row.Worktrees == "":
				row.Worktrees = termsafe.Visible(p)
			}
		}
		c, err := peek.Peek(ctx, e.Key())
		if err != nil {
			row.Status, row.Reason = readmodel.CrossUnreadable, termsafe.ErrorText(err)
		} else {
			row.Status, row.Reason, row.Bare = c.Status, c.Reason, c.Bare
		}
		if e.Path != "" && !e.Duplicate {
			if f, err := workspace.FindRepo(e.Path); err == nil {
				row.Form = formOf(f.Form)
			}
		}
		out.Repos = append(out.Repos, row)
	}
	return out, nil
}

// SearchOwner reads query's repositories (an owner, or owner/name) from GitHub
// (app.RepoSearch: a minute between two readings of an owner, counted as the agents'
// readings), each marked with where it is on this computer and whether it is registered.
func (r *ReposServices) SearchOwner(ctx context.Context, query string, withArchived bool) (readmodel.OwnerRepos, error) {
	got, err := r.search.Search(ctx, query, withArchived)
	if err != nil {
		return got, err
	}
	es, _ := r.book.Load()
	roots := r.roots(ctx)
	for i := range got.Repos {
		gh := string(got.Repos[i].GitHub)
		got.Repos[i].Local = localOf(workspace.Locate(roots, gh))
		for _, e := range es.Repos {
			if strings.EqualFold(e.GitHub, gh) {
				got.Repos[i].Registered = true
			}
		}
	}
	return got, nil
}

// localOf is where a repository Locate found is.
func localOf(ls []workspace.Located) string {
	out := readmodel.LocalMissing
	for _, l := range ls {
		if l.Err != nil {
			out = readmodel.LocalUnreadable
			continue
		}
		if l.Found.Form.Bare() {
			return readmodel.LocalBare
		}
		return readmodel.LocalOK
	}
	return out
}

// checkGetArg: gh is an owner/name `ghq get` may be given (ghq.Args: no name beginning
// with "-" or ending with ".git"), a *app.UsageError when it is not.
func checkGetArg(gh string, o ghq.GetOptions) error {
	if err := checkRepoArg(gh); err != nil {
		return err
	}
	if _, ok := ghq.Args(gh, o); !ok {
		return usage(tReposBadRepo, termsafe.Visible(gh))
	}
	return nil
}

// checkRepoArg is gh as typed, checked as the registration's github.
func checkRepoArg(gh string) error {
	if !workspace.ValidRepoGitHub(gh) {
		return usage(tReposBadRepo, termsafe.Visible(gh))
	}
	return nil
}

// PlanAdd is what `yugao repos add` would register (design-cli.md 1.2): each owner/name
// with its folder looked up under ghq's roots (design.md 1.2), or the folder path.
// Nothing is written.
func (r *ReposServices) PlanAdd(ctx context.Context, ghs []string, path string) ([]app.RepoAdd, error) {
	if len(ghs) == 0 {
		return nil, usage(tReposNoRepo)
	}
	if path != "" && len(ghs) != 1 {
		return nil, usage(tReposPathOne)
	}
	seen := map[string]bool{}
	var list []string
	for _, gh := range ghs {
		if err := checkRepoArg(gh); err != nil {
			return nil, err
		}
		if !seen[strings.ToLower(gh)] {
			seen[strings.ToLower(gh)] = true
			list = append(list, gh)
		}
	}
	es, err := r.book.Load()
	if err != nil {
		return nil, err
	}
	var roots []string
	if path == "" {
		roots = r.roots(ctx)
	}
	var out []app.RepoAdd
	for _, gh := range list {
		a := app.RepoAdd{GitHub: gh, Local: readmodel.LocalMissing}
		if path != "" {
			p, err := realFolder(path)
			if err != nil {
				return nil, usage(tReposPathBad, termsafe.ErrorText(err))
			}
			f, err := workspace.FindRepo(p)
			if err != nil {
				return nil, usage(tReposPathBad, termsafe.ErrorText(err))
			}
			a.Path, a.Local = p, readmodel.LocalOK
			if f.Form.Bare() {
				a.Local = readmodel.LocalBare
			}
		} else {
			ls := workspace.Locate(roots, gh)
			switch {
			case len(ls) > 1:
				return nil, usage(tReposTwoPlaces, termsafe.Visible(gh), len(ls))
			case len(ls) == 1 && ls[0].Err != nil:
				return nil, i18n.Errorf(tReposUnreadable, termsafe.Visible(gh), termsafe.ErrorText(ls[0].Err))
			case len(ls) == 1:
				a.Path, a.Local = ls[0].Path, readmodel.LocalOK
				if ls[0].Found.Form.Bare() {
					a.Local = readmodel.LocalBare
				}
			}
		}
		a.Shown = r.shown(a.Path)
		for _, e := range es.Repos {
			// Not on this computer: any entry of gh will do (one without a path is not
			// added next to one with a path, which `repos remove` could not tell apart).
			if strings.EqualFold(e.GitHub, gh) && (a.Path == "" || e.Path == a.Path || (e.Path != "" && sameFolder(e.Path, a.Path))) {
				a.Registered = true
			}
		}
		out = append(out, a)
	}
	return out, nil
}

// realFolder is p as an absolute path with its links resolved.
func realFolder(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// sameFolder reports whether a and b are the same folder.
func sameFolder(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// Unmovable is why the first write would leave something of folders.toml behind (a
// *workspace.UnmovableError, to show before asking), nil when nothing would be.
func (r *ReposServices) Unmovable() error {
	es, err := r.book.Load()
	if err != nil || !es.FromFolders || !es.Unmovable.Any() {
		return nil
	}
	return &workspace.UnmovableError{Unmovable: es.Unmovable}
}

// RegisterRepos registers adds (those not registered already); leave: what of
// folders.toml cannot be moved may be left (the user said yes to Unmovable).
func (r *ReposServices) RegisterRepos(_ context.Context, adds []app.RepoAdd, leave bool) error {
	es, err := r.book.Load()
	if err != nil {
		return err
	}
	for _, a := range adds {
		if a.Registered {
			continue
		}
		// Found now, registered without a path before (fetched by hand since): that
		// entry is given the path, not kept next to it.
		if a.Path != "" && slices.ContainsFunc(es.Repos, func(e workspace.Entry) bool {
			return e.Path == "" && strings.EqualFold(e.GitHub, a.GitHub)
		}) {
			if err := r.reg.SetPath(a.GitHub, a.Path, leave); err != nil {
				return err
			}
			continue
		}
		if err := r.reg.Add(workspace.Entry{GitHub: a.GitHub, Path: a.Path}, leave); err != nil {
			return err
		}
	}
	return nil
}

// Pick is the registered repository arg names: its owner/name, its name (without an
// owner/name) or its folder's path; refused when none or more than one is.
func (r *ReposServices) Pick(_ context.Context, arg string) (app.RepoPick, error) {
	es, err := r.book.Load()
	if err != nil {
		return app.RepoPick{}, err
	}
	var found []workspace.Entry
	for _, e := range es.Repos {
		var ok bool
		switch {
		case filepath.IsAbs(arg):
			ok = e.Path != "" && (filepath.Clean(arg) == e.Path || sameFolder(arg, e.Path))
		case strings.Contains(arg, "/"):
			ok = strings.EqualFold(e.GitHub, arg)
		default:
			ok = entryName(e) == arg
		}
		if ok {
			found = append(found, e)
		}
	}
	switch len(found) {
	case 0:
		return app.RepoPick{}, usage(tReposUnknown, termsafe.Visible(arg))
	case 1:
	default:
		return app.RepoPick{}, usage(tReposAmbiguous, len(found), termsafe.Visible(arg))
	}
	e := found[0]
	shown := termsafe.Visible(e.GitHub)
	if e.Path != "" {
		if shown != "" {
			shown += "  "
		}
		shown += r.shown(e.Path)
	}
	return app.RepoPick{Key: e.Key(), Shown: shown, GitHub: e.GitHub}, nil
}

// UnregisterRepo takes p out of the registration (its folder is left as it is).
func (r *ReposServices) UnregisterRepo(_ context.Context, p app.RepoPick, leave bool) error {
	return r.reg.Remove(p.Key, leave)
}

// PlanPlace is what SetPlace would write for p's places of worktrees
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design-mcp.md 4.2): places in place of those now, or
// after them with add (those there already not added again), checked as they would be
// written (placeChecker). One "" alone is none (the default again); "" among others is of
// the wrong form.
func (r *ReposServices) PlanPlace(_ context.Context, p app.RepoPick, places []string, add bool) (app.PlacePlan, error) {
	e, ok := r.book.Lookup(p.Key)
	if !ok {
		return app.PlacePlan{}, app.ErrRepoPlaceGone
	}
	out := app.PlacePlan{Now: slices.Clone(e.Worktrees)}
	if len(places) > 1 && slices.Contains(places, "") || add && slices.Contains(places, "") {
		return app.PlacePlan{}, &app.UsageError{Err: app.ErrRepoPlaceMany}
	}
	if add {
		out.Next = slices.Clone(out.Now)
	}
	for _, pl := range places {
		if pl != "" && !slices.Contains(out.Next, pl) {
			out.Next = append(out.Next, pl)
		}
	}
	c, err := (&placeChecker{o: r.o}).check(e, out.Next)
	if err != nil {
		return app.PlacePlan{}, &app.UsageError{Err: err}
	}
	out.PlaceCheck = c
	return out, nil
}

// SetPlace sets where the worktrees are: of p (places, checked again; none for the
// default), or the default ([planned] worktrees, one relative place or "" for none) when
// p is nil.
func (r *ReposServices) SetPlace(_ context.Context, p *app.RepoPick, places []string, leave bool) error {
	if p == nil {
		if len(places) != 1 {
			return &app.UsageError{Err: app.ErrRepoPlaceForm}
		}
		return r.reg.SetPlanned(places[0], leave)
	}
	e, ok := r.book.Lookup(p.Key)
	if !ok {
		return app.ErrRepoPlaceGone
	}
	if _, err := (&placeChecker{o: r.o}).check(e, places); err != nil {
		return err
	}
	return r.reg.SetWorktrees(p.Key, places, leave)
}

// PlanGet is what `yugao repos get` would run for gh (design-github.md 3・4 章): where
// ghq is expected to put it, the command, and its size read once from GitHub (not counted
// as an agent's reading; "unknown" when it cannot be read). Something already where it
// would go is refused. Nothing is written or run.
func (r *ReposServices) PlanGet(ctx context.Context, gh string) (app.RepoGet, error) {
	if err := checkGetArg(gh, r.o.ghq); err != nil {
		return app.RepoGet{}, err
	}
	owner, name, _ := strings.Cut(gh, "/")
	out := app.RepoGet{GitHub: gh}
	if got, _, err := r.sizes.OneRepo(ctx, owner, name); err == nil && len(got.Repos) == 1 {
		o := got.Repos[0]
		out.GitHub, out.SizeKnown, out.DiskKiB, out.Fork, out.Archived = o.GitHub, true, o.DiskKiB, o.Fork, o.Archived
		out.BigConfirmation = o.DiskKiB > app.GiBKiB
	}
	roots := r.roots(ctx)
	if len(roots) == 0 {
		return app.RepoGet{}, i18n.Errorf(tReposNoRoot)
	}
	if ls := workspace.Locate(roots, out.GitHub); len(ls) > 0 {
		return app.RepoGet{}, i18n.Errorf(tReposAlready, r.shown(ls[0].Path))
	}
	owner, name, _ = strings.Cut(out.GitHub, "/")
	dest := filepath.Join(roots[0], "github.com", owner, name)
	if r.o.ghq.Bare {
		dest += ".git"
	}
	if _, err := os.Lstat(dest); err == nil {
		return app.RepoGet{}, i18n.Errorf(tReposAlready, r.shown(dest))
	}
	out.Dest, out.Shown = dest, r.shown(dest)
	args, ok := ghq.Args(out.GitHub, r.o.ghq)
	if !ok { // GitHub's own name, read back, is refused by ghq.URL
		return app.RepoGet{}, usage(tReposBadRepo, termsafe.Visible(out.GitHub))
	}
	out.Command = "ghq " + strings.Join(args, " ")
	if !ghq.Available(r.o.env) {
		u, _ := ghq.URL(out.GitHub, r.o.ghq.SSH)
		return app.RepoGet{}, i18n.Errorf(tReposNoGhq, u, out.Shown)
	}
	es, err := r.book.Load()
	if err != nil {
		return app.RepoGet{}, err
	}
	for _, e := range es.Repos {
		// With a path elsewhere (--path) too: Get then only adds where ghq puts it.
		if strings.EqualFold(e.GitHub, out.GitHub) {
			out.Registered = true
		}
	}
	return out, nil
}

// Get registers g (without a path, unless it is already), runs ghq get on in, out and
// errOut (the user's terminal), and gives the entry the place it was fetched to, looked
// up again under ghq's roots. A failed ghq get leaves the registration as it is.
func (r *ReposServices) Get(ctx context.Context, g app.RepoGet, in io.Reader, out, errOut io.Writer, leave bool) error {
	c, done, err := r.GetCommand(ctx, g, leave)
	if err != nil {
		return err
	}
	c.Stdin, c.Stdout, c.Stderr = in, out, errOut
	runErr := c.Run()
	done()
	_, err = r.Fetched(ctx, g, runErr)
	return err
}

// GetCommand registers g (without a path, unless it is already) and builds its ghq get,
// for the caller to run on the user's terminal (the TUI hands the terminal over with
// tea.ExecProcess): done removes its temporary folder once it has ended. Fetched is
// called with what running it gave.
func (r *ReposServices) GetCommand(ctx context.Context, g app.RepoGet, leave bool) (*exec.Cmd, func(), error) {
	// Refused before anything is registered: ghq get could not fetch it.
	if err := checkGetArg(g.GitHub, r.o.ghq); err != nil {
		return nil, nil, err
	}
	// Something put where it would go since it was planned: not run (design-github.md 3
	// 章).
	if g.Dest != "" {
		if _, err := os.Lstat(g.Dest); err == nil {
			return nil, nil, i18n.Errorf(tReposAlready, r.shown(g.Dest))
		}
	}
	if !g.Registered {
		if err := r.reg.Add(workspace.Entry{GitHub: g.GitHub}, leave); err != nil {
			return nil, nil, err
		}
	}
	c, done, err := ghq.Get(ctx, r.o.env, g.GitHub, r.o.ghq)
	if errors.Is(err, ghq.ErrNoGhq) {
		u, _ := ghq.URL(g.GitHub, r.o.ghq.SSH)
		return nil, nil, i18n.Errorf(tReposNoGhq, u, g.Shown)
	}
	if err != nil {
		return nil, nil, err
	}
	return c, done, nil
}

// GetRun is ghq get, built by GetRunner, to hand the user's terminal to (it is a
// Bubble Tea ExecCommand): what ghq and git write is put through termsafe on its way to
// the terminal, and its temporary folder is removed once it has ended.
type GetRun struct {
	c    *exec.Cmd
	done func()
}

// GetRunner registers g (without a path, unless it is already) and builds its ghq get
// as a GetRun.
func (r *ReposServices) GetRunner(ctx context.Context, g app.RepoGet, leave bool) (*GetRun, error) {
	c, done, err := r.GetCommand(ctx, g, leave)
	if err != nil {
		return nil, err
	}
	return &GetRun{c: c, done: sync.OnceFunc(done)}, nil
}

// Run runs ghq get to its end, once.
func (g *GetRun) Run() error {
	defer g.done()
	return g.c.Run()
}

// Cleanup removes the temporary folder when Run was never called (the terminal could not
// be handed over); after Run it does nothing.
func (g *GetRun) Cleanup() { g.done() }

// SetStdin gives ghq the terminal's input (git may ask for a password there).
func (g *GetRun) SetStdin(in io.Reader) { g.c.Stdin = in }

// SetStdout gives ghq the terminal's output, through termsafe.
func (g *GetRun) SetStdout(w io.Writer) { g.c.Stdout = termsafe.Writer(w) }

// SetStderr gives ghq the terminal's error output, through termsafe.
func (g *GetRun) SetStderr(w io.Writer) { g.c.Stderr = termsafe.Writer(w) }

// Fetched is what follows ghq get of g ending with runErr: a failure is an
// *app.GetFailedError (the registration kept as it is); else the place it was fetched to
// is looked up again under ghq's roots, and, found in one usable place, given to the
// entry. It returns that place (the entry's key from now on).
func (r *ReposServices) Fetched(ctx context.Context, g app.RepoGet, runErr error) (string, error) {
	if runErr != nil {
		code := -1
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			code = ee.ExitCode()
		}
		return "", &app.GetFailedError{Code: code, Err: i18n.Errorf(tReposGetFailed, code)}
	}
	var usable []workspace.Located
	for _, l := range workspace.Locate(r.roots(ctx), g.GitHub) {
		if l.Err == nil {
			usable = append(usable, l)
		}
	}
	if len(usable) != 1 {
		return "", i18n.Errorf(tReposNotFound)
	}
	if err := r.reg.SetPath(g.GitHub, usable[0].Path, true); err != nil {
		return "", err
	}
	return usable[0].Path, nil
}

// The TUI's registration screen (design-tui.md 1・2 章).

// Search reads query's repositories from GitHub with the searcher r was given (the TUI:
// the cross-repo view's, kept in memory for a minute and not counted as an agent's).
func (r *ReposServices) Search(ctx context.Context, query string, withArchived bool) (readmodel.OwnerRepos, error) {
	return r.search.Search(ctx, query, withArchived)
}

// Look is where each of ghs is on this computer (under ghq's roots, run once), and
// whether the registration has it so already. Nothing is written.
func (r *ReposServices) Look(ctx context.Context, ghs []string) ([]app.RepoLook, error) {
	es, err := r.book.Load()
	if err != nil {
		return nil, err
	}
	roots := r.roots(ctx)
	out := make([]app.RepoLook, 0, len(ghs))
	for _, gh := range ghs {
		lk := app.RepoLook{GitHub: gh, Local: readmodel.LocalMissing}
		if !workspace.ValidRepoGitHub(gh) {
			lk.Local, lk.Reason = readmodel.LocalUnreadable, i18n.Errorf(tReposBadRepo, termsafe.Visible(gh)).Error()
			out = append(out, lk)
			continue
		}
		for _, l := range workspace.Locate(roots, gh) {
			if l.Err != nil {
				lk.Reason = termsafe.ErrorText(l.Err).String()
				continue
			}
			lk.Places = append(lk.Places, app.RepoPlace{Path: l.Path, Shown: r.shown(l.Path), Bare: l.Found.Form.Bare()})
		}
		switch {
		case len(lk.Places) == 0 && lk.Reason != "":
			lk.Local = readmodel.LocalUnreadable
		case len(lk.Places) > 0 && lk.Places[0].Bare && len(lk.Places) == 1:
			lk.Local = readmodel.LocalBare
		case len(lk.Places) > 0:
			lk.Local = readmodel.LocalOK
		}
		for _, e := range es.Repos {
			if !strings.EqualFold(e.GitHub, gh) {
				continue
			}
			if len(lk.Places) == 0 {
				lk.Registered = true
			}
			for _, p := range lk.Places {
				if e.Path != "" && (e.Path == p.Path || sameFolder(e.Path, p.Path)) {
					lk.Registered = true
				}
			}
		}
		out = append(out, lk)
	}
	return out, nil
}

// SetFound gives gh, registered without a path, the folder path found for it (one Look
// gave), checked again first as a repository of a known form.
func (r *ReposServices) SetFound(_ context.Context, gh, path string, leave bool) error {
	if err := checkRepoArg(gh); err != nil {
		return err
	}
	if _, err := workspace.FindRepo(path); err != nil {
		return i18n.Errorf(tReposUnreadable, termsafe.Visible(gh), termsafe.ErrorText(err))
	}
	return r.reg.SetPath(gh, path, leave)
}

// OwnerOf is the owner of the folder dir when it is under <a root of ghq>/github.com/
// <owner> ("" otherwise): the registration screen's first value.
func (r *ReposServices) OwnerOf(ctx context.Context, dir string) string {
	for _, root := range r.roots(ctx) {
		rel, err := filepath.Rel(filepath.Join(root, "github.com"), dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		owner, _, _ := strings.Cut(rel, string(filepath.Separator))
		if _, _, ok := app.ParseRepoQuery(owner); ok {
			return owner
		}
	}
	return ""
}

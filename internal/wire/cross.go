package wire

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The cross-repo view of a folder (openspec/changes/archive/2026-12-05-cross-repo-view design.md 7 章, 10 章):
// its registration in the host's settings (workspace), the registered repositories'
// stores opened only to read for the rows (store.OpenReadOnly), opened to write without
// making or migrating them for the sync of the user's own pull requests
// (store.OpenExisting), and one GitHub client that only reads. No git runs, and the key
// that signs approvals is never loaded: only the link key, to check links.

// CrossServices are the cross-repo view's use cases.
type CrossServices struct {
	Cross *app.Cross
	// Search reads an owner's repositories for the registration, sharing Cross's pause.
	Search *app.RepoSearch
	Folder string
	// Home is the user's home folder ("": none), decided once from the environment
	// (openspec/changes/archive/2026-12-14-test-env design.md 2.1): the view shortens paths with it.
	Home      string
	folder    *workspace.Folder
	book      workspace.Book
	configDir string
	// env is the environment the repositories gone into are opened with (OpenMine,
	// OpenPlanned; the caller's options come after it).
	env env.Env
	// started is the bare repository (forms 1 and 2) the TUI started in, not registered
	// (StartBare): looked up by key as an entry, never written.
	started *workspace.Entry
	// Here is the view of the TUI opened in a repository (OpenCrossHere; nil otherwise).
	Here *HereCross
	// here is the repository the TUI started in (OpenCrossHere; nil otherwise).
	here *hereEntry
	// watch is the record of the agents' waits, only read here (nil: none).
	watch app.WatchLog
	// autoRequest is the user's setting [agent] auto_request as it is now (auto_request.go).
	autoRequest func() string
}

// Watches are the agents' waits of every repository (agent_watch.go), for the dashboard:
// the file is read again only when it changed. One for each writer and narrowing
// (app.MergeWatches); NudgeDesk reads them all.
func (c *CrossServices) Watches() []app.Watch {
	if c.watch == nil {
		return nil
	}
	return app.MergeWatches(c.watch.Watches(), app.SystemClock{}.Now())
}

// OpenCross builds the global cross-repo view (launched from folder), using repos.toml
// (or read-only from folders.toml while repos.toml does not exist). It never runs ghq.
func OpenCross(ctx context.Context, folder string, opts ...Option) (*CrossServices, error) {
	return openCross(folder, newOptions(opts), nil)
}

// openCross is OpenCross, with the repository the TUI started in when here is not nil:
// found in the registration as its key, or by its temporary entry (here.go).
func openCross(folder string, o options, here *Services) (*CrossServices, error) {
	cfg, err := o.configDir()
	if err != nil {
		return nil, err
	}
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	f, err := workspace.New(cfg, folder)
	if err != nil {
		return nil, err
	}
	book := workspace.NewBook(registry, f)
	var h *hereEntry
	if here != nil {
		if h, err = findHere(book, here.common); err != nil {
			return nil, err
		}
	}
	reader := ghsync.NewImporter(ghsync.ImportWith(o.newClient()))
	clock := app.SystemClock{}
	reg := registryAdapter{book: book, places: &placeChecker{o: o}, here: h}
	peeker := registryPeeker{book: book, clock: clock, here: h, reviews: true, noArtifacts: o.noArtifacts}
	syncers := registrySyncers{book: book, key: filepath.Join(cfg, approvalkey.FileName), reader: reader, beforeApply: o.beforeApply, o: o}
	cross := app.NewCross(reg, peeker, othersReader{reader}, syncers, clock)
	// The search of an owner's repositories (the registration screen) shares the view's
	// pause after GitHub's rate limit (design-github.md 1 章).
	search := app.NewRepoSearch(reader, clock, cross.GitHubGate())
	cs := &CrossServices{Cross: cross, Search: search, Folder: f.Path(), Home: o.home, folder: f, book: book, configDir: cfg,
		env: o.env, here: h, watch: watchLogOf(o, approvalkey.NoRepo()), autoRequest: autoRequestMode(o)}
	if h != nil {
		cs.Here = &HereCross{hereView: hereView{cross}, key: h.key,
			// The syncs of the user's own pull requests leave this repository to its screen
			// (design-inrepo.md 2 章).
			hereSyncs: app.NewCross(withoutHere{reg}, peeker, othersReader{reader}, syncers, clock),
			reviews: func(r app.RegisteredRepo) app.StatusReviewsReader {
				return app.NewRepoReviews(r, othersReader{reader}, hereGate{o: o, book: book, here: h}, clock)
			}}
	}
	return cs, nil
}

var (
	_ app.Registry            = registryAdapter{}
	_ app.RepoWorktreesSetter = registryAdapter{}
	_ app.Peeker              = registryPeeker{}
	_ app.HeadsPeeker         = registryPeeker{}
	_ app.OthersPRs           = othersReader{}
	_ app.OthersReady         = othersReader{}
	_ app.Syncers             = registrySyncers{}
	_ app.Git                 = app.NoGit{}
)

func entryName(e workspace.Entry) string {
	if e.GitHub != "" {
		_, name, _ := strings.Cut(e.GitHub, "/")
		return name
	}
	return filepath.Base(e.Path)
}

// registryAdapter makes the registration (workspace.Book) an app.Registry: only the
// mapping to app's types.
type registryAdapter struct {
	book workspace.Book
	// places checks places of worktrees before they are written (nil: none are, the
	// registration is only read here).
	places *placeChecker
	// here is the repository the TUI started in (nil: none): while it is not registered,
	// the registration is its temporary entry alone.
	here *hereEntry
}

func (a registryAdapter) Load(context.Context) (app.Registration, error) {
	es, err := a.book.Load()
	if err != nil {
		return app.Registration{}, err
	}
	out := app.Registration{
		Worktrees:   es.Planned,
		Skipped:     es.Skipped,
		Refused:     es.Refused,
		FromFolders: es.FromFolders,
		Unmovable: app.Unmovable{
			Unusable: es.Unmovable.Unusable,
			Over:     es.Unmovable.Over,
			Bad:      es.Unmovable.Bad,
			SamePath: es.Unmovable.SamePath,
		},
	}
	for _, e := range es.Repos {
		out.Repos = append(out.Repos, registeredOf(e))
	}
	if a.here != nil && !a.here.in(out) {
		// The repository the TUI started in, not registered: its temporary entry alone
		// (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md 1 章), written nowhere.
		r := registeredOf(a.here.entry())
		r.Key = a.here.key
		out.Repos = []app.RegisteredRepo{r}
	}
	return out, nil
}

// registeredOf is the entry e as app's.
func registeredOf(e workspace.Entry) app.RegisteredRepo {
	var form app.RepoForm
	var common string
	needsPlace := false
	switch {
	case e.Duplicate:
		form = app.FormNormal
	case e.Path == "":
		form = app.FormMissing
	default:
		if f, ferr := workspace.FindRepo(e.Path); ferr == nil {
			common = f.Common.String()
			if f.Form.Bare() {
				form = app.FormBare
				needsPlace = f.Form == workspace.FormNameGit
			} else {
				form = app.FormNormal
			}
		} else {
			form = app.FormNormal
		}
	}
	return app.RegisteredRepo{
		Key:        e.Key(),
		Name:       entryName(e),
		GitHub:     e.GitHub,
		Path:       e.Path,
		Form:       form,
		Common:     common,
		Worktrees:  e.Worktrees,
		Duplicate:  e.Duplicate,
		NeedsPlace: needsPlace,
	}
}

func (a registryAdapter) Scan(context.Context) (app.Candidates, error) {
	s, err := a.book.Scan()
	if err != nil {
		return app.Candidates{}, err
	}
	out := app.Candidates{Excluded: s.Excluded, Truncated: s.Truncated}
	for _, c := range s.Candidates {
		out.List = append(out.List, app.Candidate{
			Name:    c.Name,
			GitHub:  c.GitHub,
			Path:    filepath.Join(a.book.Folder(), c.Name),
			HasData: c.HasData,
		})
	}
	return out, nil
}

func (a registryAdapter) Add(_ context.Context, repos []app.RegisteredRepo) error {
	folder := a.book.Folder()
	for _, r := range repos {
		if a.here != nil && r.Path != "" && r.Path == a.here.path {
			// The repository the TUI started in: checked again as it was when it opened.
			if err := a.here.check(); err != nil {
				return err
			}
		}
		path := r.Path
		if path == "" && r.Key == "" && r.Form != app.FormMissing && r.Name != "" && folder != "" {
			path = filepath.Join(folder, r.Name)
		}
		e := workspace.Entry{
			GitHub:    r.GitHub,
			Path:      path,
			Worktrees: r.Worktrees,
		}
		if err := a.book.Add(e); err != nil {
			return err
		}
	}
	return nil
}

func (a registryAdapter) Remove(_ context.Context, key string) error {
	return a.book.Remove(key)
}

func (a registryAdapter) Worktrees(_ context.Context, key string, dir []string) (app.Worktrees, error) {
	e, ok := a.book.Lookup(key)
	if !ok {
		e, ok = a.here.lookup(key)
	}
	if !ok {
		return app.Worktrees{}, errMissing
	}
	if e.Duplicate {
		return app.Worktrees{}, reasonError{i18n.Errorf(tDuplicateRepo)}
	}
	if e.Path == "" {
		return app.Worktrees{}, errMissing
	}
	return worktreesOf(a.book.Worktrees(e.Path, dir))
}

// worktreesOf is workspace's worktrees as app's: a repository not there is errMissing,
// another error is shown as reason shows it.
func worktreesOf(w workspace.Worktrees, err error) (app.Worktrees, error) {
	if errors.Is(err, workspace.ErrMissing) {
		return app.Worktrees{}, errMissing
	}
	if err != nil {
		return app.Worktrees{}, reasonError{err}
	}
	out := app.Worktrees{Excluded: w.Excluded, NoBranch: w.NoBranch, More: w.More, Unusable: w.Unusable, Head: w.Head}
	for _, t := range w.List {
		out.List = append(out.List, app.Worktree{Dir: t.Dir, Branch: t.Branch})
	}
	return out, nil
}

func (a registryAdapter) SetWorktrees(_ context.Context, dir string) error {
	return a.book.SetWorktrees(dir)
}

// CheckRepoWorktrees checks places for the entry key as its folder is found now
// (placeChecker; openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章).
func (a registryAdapter) CheckRepoWorktrees(_ context.Context, key string, places []string) (app.PlaceCheck, error) {
	e, ok := a.book.Lookup(key)
	if !ok {
		return app.PlaceCheck{}, app.ErrRepoPlaceGone
	}
	return a.places.check(e, places)
}

// SetRepoWorktrees writes places for the entry key, checked again first.
func (a registryAdapter) SetRepoWorktrees(ctx context.Context, key string, places []string) error {
	if _, err := a.CheckRepoWorktrees(ctx, key, places); err != nil {
		return err
	}
	return a.book.SetRepoWorktrees(key, places)
}

// registryPeeker reads a registered repository's store only to read (design.md 5.1,
// 5.2), found through the registration.
type registryPeeker struct {
	book  workspace.Book
	clock app.Clock // the rows' ReadAt
	// here is the repository the TUI started in (nil: none), read by its temporary entry
	// while it is not registered.
	here *hereEntry
	// reviews has Peek read the marks of the reviews too (peekOpt): the dashboard's only.
	reviews bool
	// noArtifacts leaves the artifacts to put out of the rows ([github] artifacts = false):
	// they are the dashboard's only (readmodel.CrossRow.Artifacts is in no output).
	noArtifacts bool
}

func (a registryPeeker) Peek(ctx context.Context, key string) (readmodel.CrossRepo, error) {
	r, _, err := a.peek(ctx, key, peekOpt{reviews: a.reviews, noArtifacts: a.noArtifacts})
	if a.noArtifacts {
		for i := range r.Rows {
			r.Rows[i].Artifacts = readmodel.CrossArtifacts{}
		}
	}
	return r, err
}

// PeekHeads reads a registered repository's store only to read, as Peek does, and in the
// same transaction which of heads one's own changes have as their head
// (openspec/changes/cross-planned design.md 3 章, app.HeadsPeeker).
func (a registryPeeker) PeekHeads(ctx context.Context, key string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	return a.peek(ctx, key, peekOpt{heads: heads})
}

func (a registryPeeker) peek(ctx context.Context, key string, opt peekOpt) (readmodel.CrossRepo, map[string]bool, error) {
	e, ok := a.book.Lookup(key)
	if !ok {
		e, ok = a.here.lookup(key)
	}
	if !ok {
		name := key
		if filepath.IsAbs(key) {
			name = filepath.Base(key)
		}
		return readmodel.CrossRepo{
			Key:       key,
			Name:      termsafe.Visible(name),
			Status:    readmodel.CrossUnreadable,
			Reason:    unreadable(errMissing),
			ReadAt:    a.clock.Now(),
			Worktrees: -1,
		}, nil, nil
	}
	out := readmodel.CrossRepo{
		Key:       key,
		Name:      termsafe.Visible(entryName(e)),
		Scope:     entryScope(a.book, e),
		ReadAt:    a.clock.Now(),
		Worktrees: -1,
	}
	if e.Duplicate {
		out.Status, out.Reason = readmodel.CrossUnreadable, say(tDuplicateRepo)
		return out, nil, nil
	}
	if e.Path == "" {
		out.Status, out.Reason = readmodel.CrossMissing, say(tMissingLocal)
		return out, nil, nil
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		// An entry with a registered path that disappeared or swapped is unreadable, never
		// "手元にありません" (design.md 1.2).
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		return out, nil, nil
	}
	if f.Form.Bare() {
		out.Bare = true
		w, werr := a.book.Worktrees(e.Path, e.Worktrees)
		if werr != nil {
			out.WorktreeNote = reason(werr)
		} else {
			out.Worktrees = len(w.List)
		}
	}
	return peekStoreWith(ctx, out, f.Common, opt)
}

// entryScope is e's scope (its owner/name) when it is e's alone in book's registration
// (Scopes().ByKey), else "" (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.2).
func entryScope(book workspace.Book, e workspace.Entry) string {
	if e.GitHub == "" || !workspace.ValidRepoGitHub(e.GitHub) {
		return ""
	}
	es, err := book.Load()
	if err != nil || es.Refused != "" {
		return ""
	}
	if s, ok := es.Scopes().ByKey[workspace.ScopeKey(e.GitHub)]; ok && s.Key() == e.Key() {
		return termsafe.Visible(s.GitHub)
	}
	return ""
}

// registrySyncers opens a registered repository's store for the sync of the user's own
// pull requests, found through the registration, only when it may be written (design.md
// 5.4 の 1-3).
type registrySyncers struct {
	book workspace.Book
	key  string // approval.key, whose link key checks the links
	// reader reads GitHub for the syncs.
	reader *ghsync.Importer
	// beforeApply is the test's hook for the syncs (options.beforeApply).
	beforeApply func()
	o           options // for the setting [agent] auto_request
}

func (a registrySyncers) Open(ctx context.Context, key, _ string) (*app.Sync, func(), error) {
	e, ok := a.book.Lookup(key)
	if !ok || e.Path == "" {
		return nil, nil, errMissing
	}
	if e.Duplicate {
		return nil, nil, i18n.Errorf(tDuplicateRepo)
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		if errors.Is(err, workspace.ErrMissing) {
			return nil, nil, errMissing
		}
		return nil, nil, reasonError{err}
	}
	st, err := store.OpenExisting(ctx, f.Common)
	if err != nil {
		return nil, nil, reasonError{err}
	}
	// The key may be in neither the repository's work tree nor its git folder (a sandbox
	// can write them).
	inside := approvalkey.Inside{Top: f.Dir, Common: f.Common.String()}
	verify := linkVerifier{approvalkey.NewLinkVerifier(approvalkey.New(a.key, inside))}
	s := hooked(app.NewSync(storeAdapter{st}, app.NoGit{}, app.SystemClock{}, a.reader, verify), a.beforeApply).
		WithAutoRequest(autoRequests{o: a.o, in: []approvalkey.Inside{inside}})
	return s, func() { st.Close() }, nil
}

// peekStore reads the store of the repository whose git folder is common only to read
// into out (design.md 5.1, 5.2).
func peekStore(ctx context.Context, out readmodel.CrossRepo, common repopath.Common) (readmodel.CrossRepo, error) {
	r, _, err := peekStoreHeads(ctx, out, common, nil)
	return r, err
}

// peekStoreHeads is peekStore with which of heads one's own changes have as their head.
func peekStoreHeads(ctx context.Context, out readmodel.CrossRepo, common repopath.Common, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	return peekStoreWith(ctx, out, common, peekOpt{heads: heads})
}

// peekOpt is what a reading of a store reads beside the rows.
type peekOpt struct {
	heads []string // peekStoreHeads'
	// reviews: the marks of the reviews of other people's open changes (CrossRepo.Reviews,
	// openspec/changes/archive/2026-12-23-approval-marks design.md 7.1), and what the
	// changes waiting for approval have to send (CrossRepo.ToSend), the artifacts left out
	// with noArtifacts.
	reviews, noArtifacts bool
}

// maxCounted bounds the changes of a store whose things to send are counted.
const maxCounted = 200

// peekStoreWith is peekStore with what opt asks for.
func peekStoreWith(ctx context.Context, out readmodel.CrossRepo, common repopath.Common, opt peekOpt) (readmodel.CrossRepo, map[string]bool, error) {
	heads := opt.heads
	ro, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		r, err := storeFailed(out, err)
		return r, nil, err
	}
	defer ro.Close()
	sum, err := ro.CrossSummary(ctx, heads...)
	if err != nil {
		r, err := storeFailed(out, err)
		return r, nil, err
	}
	out.Status = readmodel.CrossOK
	out.Rows = make([]readmodel.CrossRow, 0, len(sum.Changes))
	for _, c := range sum.Changes {
		row := readmodel.CrossRowOf(out.Name, c)
		row.Key = out.Key
		out.Rows = append(out.Rows, row)
	}
	readmodel.SortCrossRows(out.Rows)
	// The layers for joining the stacks (stacked-prs design.md 2.1): readmodel.StackRepos
	// joins them where the rows are shown.
	out.StackEntries = app.CrossStackEntries(sum, out.ReadAt)
	out.More = int(min(sum.More, readmodel.MaxCount+1))
	if len(sum.Theirs) > 0 {
		out.Theirs = sum.Theirs
	}
	for n, k := range sum.TheirsAwaiting {
		if _, ok := sum.Theirs[n]; !ok || k <= 0 {
			continue
		}
		if out.TheirsAwaiting == nil {
			out.TheirsAwaiting = map[int]int{}
		}
		out.TheirsAwaiting[n] = int(min(k, readmodel.MaxCount+1))
	}
	out.TheirsOpen, out.TheirsFetch = readmodel.TheirsOpenOf(sum.TheirsOpen)
	if len(sum.Linked) > 0 {
		out.Linked = sum.Linked
	}
	out.LinkedFull = sum.LinkedFull
	out.DashMany = sum.DashMany
	out.Requests = readmodel.CrossRequestsOf(sum.Requests)
	if reviews := opt.reviews && len(sum.TheirsOpen) > 0; sum.HasGroups || reviews {
		// The agents' groups of approvals (#213, approval-groups design-ui.md 1.1) and the
		// reviews' marks, judged as approval list judges them: a group that cannot be read is
		// not shown, and reviews not read are said (ReviewsFailed).
		cands, err := ro.ApprovalCandidates(ctx, review.MaxApprovalCandidates)
		if err == nil && sum.HasGroups {
			out.Groups, _ = app.ListedGroups(out.Scope, cands)
		}
		if err == nil && reviews {
			out.Reviews, err = app.ListedReviews(cands)
			out.ReviewsMore = cands.More > 0
		}
		out.ReviewsFailed = reviews && err != nil
	}
	if ids := out.Approvals(); opt.reviews && len(ids) > 0 {
		// (a hint: what cannot be counted is shown without its numbers)
		_ = ro.View(ctx, func(t *store.ReadTx) error {
			out.ToSend = app.SendCounts(t, ids[:min(len(ids), maxCounted)], !opt.noArtifacts)
			return nil
		})
	}
	for _, c := range sum.Closed {
		row := readmodel.CrossRowOf(out.Name, c)
		row.Key, row.State = out.Key, "closed"
		out.Closed = append(out.Closed, row)
	}
	out.Merged = mergedRows(out.Name, common, sum.Merged)
	for i := range out.Merged {
		out.Merged[i].Key = out.Key
	}
	out.LocalWatch = localWatchOf(ctx, ro)
	return out, sum.MineHeads, nil
}

// localWatchOf is the scope of the agents' waits on the store ro, which sends to no GitHub
// repository ("" for one that does, and when it is not known: the waits are shown only).
func localWatchOf(ctx context.Context, ro *store.ReadOnly) string {
	var out string
	_ = ro.View(ctx, func(t *store.ReadTx) error {
		m, _, err := t.RepoMeta()
		if err != nil || m.Repo() != "" {
			return err
		}
		epoch, err := t.EventEpoch()
		out = app.LocalWatchScope(epoch)
		return err
	})
	return out
}

// storeFailed is the status row of a store that could not be read; busy and out of time
// are worth trying again, and are the error.
func storeFailed(out readmodel.CrossRepo, err error) (readmodel.CrossRepo, error) {
	var ve *store.VersionError
	switch {
	case errors.Is(err, store.ErrNoData):
		out.Status, out.Reason = readmodel.CrossNoData, say(tNoData)
	case errors.As(err, &ve) && ve.Older():
		out.Status, out.Version = readmodel.CrossOlder, ve.Have
		out.Reason = say(tOlderEnter)
	case errors.As(err, &ve):
		out.Status, out.Version = readmodel.CrossNewer, ve.Have
		out.Reason = say(tNewerOpenNew)
	case errors.Is(err, store.ErrBusy), errors.Is(err, store.ErrTimeout):
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		return out, err
	default:
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
	}
	return out, nil
}

// reason is err shown on one line, made safe, at most 200 characters, in i18n.Default().
func reason(err error) string { return reasonIn(i18n.Default(), err) }

// reasonIn is reason in l (an error of a pair, i18n.Message).
func reasonIn(l i18n.Lang, err error) string {
	s := strings.Join(strings.Fields(termsafe.Visible(termsafe.String(i18n.Message(l, err)))), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// say is t in i18n.Default(): a reason kept in a read model's field.
func say(t i18n.Text) termsafe.Text { return termsafe.TextOf(t.In(i18n.Default())) }

// unreadable is the reason of a store or folder that could not be read for err.
func unreadable(err error) termsafe.Text {
	return termsafe.TextOf(tUnreadable.F(i18n.Default(), reason(err)))
}

// reasonError is an error shown as reason shows it, in the language of whoever shows it.
// It does not wrap err (errors.Is does not see through it), as the text it stood for.
type reasonError struct{ err error }

func (e reasonError) Error() string               { return reason(e.err) }
func (e reasonError) Localize(l i18n.Lang) string { return reasonIn(l, e.err) }

// errMissing is a registered repository that is not there any more.
var errMissing = i18n.Errorf(tMissing)

// othersReader makes ghsync.Importer an app.OthersPRs.
type othersReader struct{ imp *ghsync.Importer }

func (a othersReader) Read(ctx context.Context, repos []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	return a.imp.OthersPRs(ctx, repos, withOrg)
}

// Ready is whether there is a token, without asking GitHub (app.OthersReady).
func (a othersReader) Ready(ctx context.Context) error { return a.imp.Ready(ctx) }

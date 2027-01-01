// Package wire builds the use cases on the adapters: the repository yugao started in
// (gitrepo), its store under the git common directory (store, ADR 0106), the sender to
// GitHub (ghsync) and the clock. The entry points get the use cases from here and never
// import the adapters (ADR 0003).
//
// Each other way in has its file, whose first comment says what it may open: the cross-repo
// view (cross.go), the web of one repository (web.go) and of all (web_cross.go: OpenCrossWeb,
// called by cmd/yugao only), the other repositories of `yugao mcp` (mcp_repos.go, ADR 0115),
// Chrome's host (chrome.go, ADR 0120), and what only reads (status*.go, approval.go,
// approval_list.go, events.go).
package wire

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/ghq"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Services are the use cases of one repository, on its open store.
type Services struct {
	Review *app.Review
	Query  *app.Query
	// Groups are an agent's groups of approvals (#213): the user's screens read, exclude,
	// restore and discard them; the agents make them through Review.
	Groups  *app.Groups
	Publish *app.Publish // nil for the MCP server
	Sync    *app.Sync
	// FastForward takes in the commits only GitHub's branch has (design.md 5.7; nil for
	// the MCP server).
	FastForward *app.FastForward
	// Cleanup removes the worktree and the branch of a pull request merged (#258; nil but
	// for the TUI and `yugao web`: WithCleanup).
	Cleanup *app.Cleanup
	// Status is the MCP server's get_status: this repository only, read as `yugao status`
	// reads it (nil but for the MCP server).
	Status *app.Status
	// Approval is the MCP server's get_approval: read as `yugao approval show` reads it,
	// the store opened only to read on every call (nil but for the MCP server).
	Approval *app.ApprovalShow
	// ApprovalList is the MCP server's list_approvals: this repository only, read as
	// `yugao approval list` reads it inside one (nil but for the MCP server).
	ApprovalList *app.ApprovalList
	// Events is the MCP server's list_events: this repository only, read as `yugao events`
	// reads it inside one (nil but for the MCP server).
	Events *app.Events
	// localBase is the remote of a bare repository without a fetch refspec, whose base is
	// read from the local branch ("" otherwise: design-bare.md 4.4).
	localBase string
	// agent is the agents' side of the use cases (Agent).
	agent app.Agent
	store *store.Store
	// approvalKey is the key that signs approvals (nil for the MCP server).
	approvalKey *approvalkey.Key
	// common and top are the repository's common directory and the work tree it was
	// opened in (MCPRepos's guards and the server's own scope).
	common repopath.Common
	top    repopath.Top
}

// ErrOtherCommonDir is a repository whose common directory git finds is not the one
// expected (WithCommonDir).
var ErrOtherCommonDir = i18n.Errorf(tOtherCommonDir)

// Close closes the store, once what is moving or removing a work tree has ended.
func (s *Services) Close() error {
	if s.FastForward != nil {
		s.FastForward.Stop()
	}
	if s.Cleanup != nil {
		s.Cleanup.Wait() // a worktree being removed is not left half gone
	}
	return s.store.Close()
}

// Agent is the agents' side of the use cases (#143), the only thing the agents' entry
// points (internal/cli, internal/mcpserver) are given: the review's agent writes, the
// reads and, for the MCP server (OpenMCP) only, the agent's sync, which checks links
// without the key that signs. Open's sync (the user's, with the signer) is never in it.
func (s *Services) Agent() app.Agent { return s.agent }

// LocalBase is, in l, the notice said once on the repository's screen and the mark put by
// the base when the repository is bare and has no remote-tracking refs, so that the base
// is read from the local branch (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 4.4); "",
// "" otherwise.
func (s *Services) LocalBase(l i18n.Lang) (notice, mark string) {
	if s.localBase == "" {
		return "", ""
	}
	return tLocalBase.F(l, termsafe.Visible(s.localBase)), tLocalBaseMark.In(l)
}

// Option changes how the services are built.
type Option func(*options)

type options struct {
	// env is the environment everything below reads (WithEnv; the process's by default).
	env env.Env
	// home is the user's home folder read from env once ("": none), newOptions.
	home string

	client func(ctx context.Context) (*github.Client, error)
	agent  bool
	links  app.PRLinks
	sender []ghsync.Option
	// reviewers are the settings' [review] reviewers, offered on the confirmation screens.
	reviewers []string
	// sendMode is the settings' [review] send.
	sendMode string
	// noArtifacts: the settings' [github] artifacts is false (WithArtifacts).
	noArtifacts bool
	// noFollow: the settings' [github] follow_branch is false (WithFollowBranch).
	noFollow bool

	// The way in from the cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md
	// 8.4, 8.5).
	common    repopath.Common // the common directory git must find (zero: any)
	noMigrate bool            // open the store only when it is there and of this version
	createNew bool            // make the store only when there is none at all (WithCreateNew)
	// existingOrNew opens the store there or makes one, never migrating it
	// (WithExistingOrNew).
	existingOrNew bool
	migrate       bool // migrate it from migrateFrom only
	migrateFrom   int

	// stateDir is where the agents' syncs are counted ("": xdg.StateDir()). Only this
	// package's tests set it, so that each counts its own while they run at once.
	stateDir string

	// reviews gives OpenStatus's status the reader of the reviews (WithStatusReviews).
	reviews bool
	// planned gives OpenStatus's status the reader of the planned branches
	// (WithStatusPlanned).
	planned bool

	// beforeApply runs in every sync built, after GitHub was read and before the write
	// (nil: nothing). Only this package's tests set it (withBeforeApply).
	beforeApply func()

	// nudge changes what NudgeDesk makes (its clock, whether it puts the line by itself;
	// nil: nothing). Only this package's tests set it.
	nudge func(*app.NudgeDeskOptions)

	// ghq is the settings' [ghq] (WithGhq), how yugao repos get runs ghq get.
	ghq ghq.GetOptions

	// mcpLog is where MCPRepos writes its lines for the user (WithMCPLog; nil: nowhere).
	mcpLog io.Writer

	// cleanup is the user's programs' cleanup after a merge (WithCleanup; nil: none).
	cleanup *CleanupSetup

	// peek: OpenPeek's services, the reads and the answers to the proposals only.
	peek bool

	// watchLane is the MCP server's lane written with its waits (WithWatchLane).
	watchLane review.Lane

	// chrome: the services of `yugao chrome host` (ChromeRepos), Review and Query only, with
	// no key at all: not even the link key is read.
	chrome bool
}

// hooked gives s the test's hook f (beforeApply), when there is one.
func hooked(s *app.Sync, f func()) *app.Sync {
	if f == nil {
		return s
	}
	return s.WithBeforeApplyForTests(f)
}

// WithEnv makes everything built read the environment from e (the settings' and state's
// folders, the home folder, PATH for gh, ghq and the agent's command) instead of the
// process's (openspec/changes/archive/2026-12-14-test-env design.md 2 章). cmd/yugao always gives it.
func WithEnv(e env.Env) Option {
	return func(o *options) { o.env = e }
}

// newOptions applies opts. Without WithEnv the environment is the process's. The home
// folder is decided here, once (design.md 2.1): when e has none it is "", "no home
// folder" everywhere below, as before (this is the one place its error becomes "").
func newOptions(opts []Option) options {
	var o options
	for _, f := range opts {
		f(&o)
	}
	if o.env == nil {
		o.env = env.OS()
	}
	if h, err := env.Home(o.env); err == nil && filepath.IsAbs(h) { // a relative one is none (#230)
		o.home = h
	}
	return o
}

// configDir is the settings' folder ($XDG_CONFIG_HOME/yugao) of o's environment, or
// config.ErrNoHome when it is not known (no absolute home folder, #232): "" would be the
// working directory, a repository a sandbox may write.
func (o options) configDir() (string, error) {
	d := xdg.ConfigDir(o.env)
	if d == "" {
		return "", config.ErrNoHome
	}
	return d, nil
}

// registry is the global registration (repos.toml) of o's environment, or
// config.ErrNoHome when its folders are not known.
func (o options) registry() (*workspace.Registry, error) {
	cfg, err := o.configDir()
	if err != nil {
		return nil, err
	}
	state, err := stateDirOf(o)
	if err != nil {
		return nil, err
	}
	return workspace.NewRegistry(cfg, o.home).WithStateDir(state), nil
}

// registryAndConfig is registry and configDir, or the error of either.
func (o options) registryAndConfig() (*workspace.Registry, string, error) {
	reg, err := o.registry()
	if err != nil {
		return nil, "", err
	}
	cfg, err := o.configDir()
	return reg, cfg, err
}

// newClient is the GitHub client every Sender and Importer is given: WithGitHubClient's,
// else gh auth token run with o's environment, for api.github.com.
func (o options) newClient() func(ctx context.Context) (*github.Client, error) {
	if o.client != nil {
		return o.client
	}
	e := o.env
	return func(ctx context.Context) (*github.Client, error) {
		token, err := github.GHToken(ctx, e)
		if err != nil {
			return nil, err
		}
		return github.New(token)
	}
}

// WithCommonDir refuses, before any store is opened, a repository whose common directory
// git finds (its real path) is not common, compared as it is: the .git the cross-repo view read, not one a
// sandbox points elsewhere with .git/commondir, nor the repository above once .git is
// taken away (design.md 8.4).
func WithCommonDir(common repopath.Common) Option {
	return func(o *options) { o.common = common }
}

// WithoutMigrate opens the store as store.OpenExisting does: neither made nor migrated
// nor its permissions mended. A store that is not there, of another version or of
// another form is refused (design.md 8.4).
func WithoutMigrate() Option {
	return func(o *options) { o.noMigrate = true }
}

// WithExistingOnly is WithoutMigrate under the name the MCP server's other repositories
// use (openspec/changes/archive/2026-12-15-mcp-repos design.md 3 章): the reading tools never make a store.
func WithExistingOnly() Option { return WithoutMigrate() }

// WithExistingOrNew opens the store when it is there and of this version, makes it when
// there is none at all, and neither migrates nor mends it (openspec/changes/archive/2026-12-15-mcp-repos
// design.md 3 章): the writing tools of the MCP server's other repositories.
func WithExistingOrNew() Option {
	return func(o *options) { o.existingOrNew = true }
}

// openExistingOrNew is store.OpenExisting, then store.OpenNew when there is no store,
// then store.OpenExisting once more when another process made it meanwhile.
func openExistingOrNew(ctx context.Context, common repopath.Common) (*store.Store, error) {
	st, err := store.OpenExisting(ctx, common)
	if !errors.Is(err, store.ErrNoData) {
		return st, err
	}
	st, err = store.OpenNew(ctx, common)
	if !errors.Is(err, store.ErrNotNew) {
		return st, err
	}
	return store.OpenExisting(ctx, common)
}

// WithCreateNew makes the store and opens it, only when there is none at all
// (store.OpenNew, openspec/changes/cross-planned design.md 4.2 の 3): a yugao.db, -wal or
// -shm there already (or a yugao/ that does not check out) is store.ErrNotNew and is
// neither opened nor migrated; a yugao/ without them is made in (#99). Only the cross-repo
// view's start of a planned branch uses it, after the user was shown there was no data.
func WithCreateNew() Option {
	return func(o *options) { o.createNew = true }
}

// WithMigrateFrom opens the store migrating it from version from only, the one the user
// was shown and said yes to (store.OpenMigrateFrom, design.md 8.5). Only the cross-repo
// view's way in after its confirmation uses it.
func WithMigrateFrom(from int) Option {
	return func(o *options) { o.migrate, o.migrateFrom = true, from }
}

// WithReviewers makes the confirmation screens offer names (the settings' [review]
// reviewers, openspec/changes/archive/2026-12-05-request-reviewers design.md 2.2), not picked to begin with.
func WithReviewers(names []string) Option {
	return func(o *options) { o.reviewers = append([]string(nil), names...) }
}

// WithSendMode is the settings' [review] send (openspec/changes/archive/2026-12-06-review-others
// design-pending.md 1 章): how the screen to respond sends the replies at first, and what
// get_review shows the agents as pr.send_mode.
func WithSendMode(mode string) Option {
	return func(o *options) { o.sendMode = mode }
}

// WithArtifacts is the settings' [github] artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md
// 2 章): false makes the syncs read no artifacts and the queries show none. Without the
// option they are read, as when the settings say nothing.
func WithArtifacts(on bool) Option {
	return func(o *options) { o.noArtifacts = !on }
}

// WithFollowBranch is the settings' [github] follow_branch (openspec/changes/archive/2026-12-26-send-all
// design-follow.md 7 章): false never moves a local branch with no one asked. Without the
// option it is as when the settings say nothing: true.
func WithFollowBranch(on bool) Option {
	return func(o *options) { o.noFollow = !on }
}

// WithWriteGap keeps GitHub's writes d apart instead of a second (the tests).
func WithWriteGap(d time.Duration) Option {
	return func(o *options) { o.sender = append(o.sender, ghsync.WithWriteGap(d)) }
}

// WithPRLinks makes the fast-forward read the changes' PR links from links instead of the
// signed links of the store (the tests).
func WithPRLinks(links app.PRLinks) Option {
	return func(o *options) { o.links = links }
}

// WithGitHubClient makes the GitHub client with newClient instead of `gh auth token` and
// api.github.com: for the tests, with a fake GitHub.
func WithGitHubClient(newClient func(ctx context.Context) (*github.Client, error)) Option {
	return func(o *options) { o.client = newClient }
}

// Open finds the repository dir is in, opens its store (checking where it lives first)
// and builds the use cases on them.
func Open(ctx context.Context, dir string, opts ...Option) (*Services, error) {
	o := newOptions(opts)
	// yugao's folders first (#232): with none known, nothing is opened.
	registry, cfgDir, err := o.registryAndConfig()
	if err != nil {
		return nil, err
	}
	stateDir, err := stateDirOf(o)
	if err != nil {
		return nil, err
	}
	repo, err := gitrepo.Open(ctx, o.env, dir)
	if err != nil {
		return nil, err
	}
	// Compared as it is, not resolved: a .git made a link to another repository's between
	// the check and git resolves to that one, and is refused; one made a link after git is
	// refused by the store's own Lstat of the common directory.
	if !o.common.IsZero() && o.common.String() != repo.CommonDir().String() {
		return nil, ErrOtherCommonDir
	}
	// The work tree's .git must be the repository's own before its store is opened (#54):
	// a sandbox that rewrote .git (a link, a gitfile to another repository's, a linked
	// worktree whose record does not name it back) does not read another store.
	top, err := gitrepo.TopLevel(ctx, o.env, dir)
	if err != nil {
		return nil, err
	}
	// Resolved once here (OwnTree resolved it on every check before #154 段 c): a top
	// that cannot be resolved is not the repository's own work tree, as before.
	wt, err := repopath.ResolveTop(top)
	if err != nil {
		return nil, ErrForeignGitDir
	}
	if err := checkOwnTree(ctx, o.env, dir, wt, repo.CommonDir()); err != nil {
		return nil, err
	}
	var st *store.Store
	switch {
	case o.migrate:
		st, err = store.OpenMigrateFrom(ctx, repo.CommonDir(), o.migrateFrom)
	case o.createNew:
		st, err = store.OpenNew(ctx, repo.CommonDir())
	case o.existingOrNew:
		st, err = openExistingOrNew(ctx, repo.CommonDir())
	case o.noMigrate:
		st, err = store.OpenExisting(ctx, repo.CommonDir())
	default:
		st, err = store.OpenInRepo(ctx, repo.CommonDir())
	}
	if err != nil {
		return nil, err
	}
	sopts := []ghsync.Option{ghsync.WithClient(o.newClient())}
	sa := storeAdapter{st}
	// The approvals' key lives outside the repository (design.md 7.5): a sandboxed agent
	// can write the work tree and .git, not yugao's config folder.
	ak := approvalkey.New(filepath.Join(cfgDir, approvalkey.FileName),
		approvalkey.Inside{Top: top, Common: repo.CommonDir().String()})
	// The MCP server checks links with the link key alone: the key that signs approvals is
	// never loaded (design.md 2.5). The TUI keeps the links' checks (#16): the list is read
	// again every time the store changes, not approval.key each time.
	agentVerify := linkVerifier{approvalkey.NewLinkVerifier(ak)}
	var verify app.LinkVerifier = agentVerify
	switch {
	case o.chrome:
		verify = app.NoLinkKey{}
	case !o.agent:
		verify = &verifiedLinks{v: keyAdapter{ak}, seen: map[string]bool{}}
	}
	rv, q := app.New(sa, repo, app.SystemClock{}, verify)
	rv.WithFixTrees(repo)
	if !o.agent && !o.chrome {
		// What the user saw is signed with a key of its own (the dashboard's preview accepts
		// proposals too): neither the MCP server nor Chrome's host gets it.
		rv.WithSendSeen(keyAdapter{ak}, repo)
	}
	// An agent's groups of approvals (#213): made by the agents through Review, excluded,
	// restored, discarded and read by the user's screens through Groups.
	groups := app.NewGroups(sa, repo, app.SystemClock{}).
		WithWebScope(webScope(repoScope(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env})))
	rv.WithGroups(groups)
	q.WithSendMode(o.sendMode)
	if o.noArtifacts {
		q.WithoutArtifacts()
		rv.WithoutArtifacts()
	}
	// Who waits is written in the state folder (agent_watch.go): the waits are reads, and
	// write no store.
	watches := watchLogOf(o, []approvalkey.Inside{{Top: top, Common: repo.CommonDir().String()}})
	q.WithWatch(watches, o.watchLane)
	reader := ghsync.NewImporter(ghsync.ImportWith(o.newClient()))
	s := &Services{Review: rv, Query: q, Groups: groups, agent: app.Agent{Review: rv, Query: q}, store: st, common: repo.CommonDir(), top: wt}
	if repo.Bare() {
		if remote, err := repo.DefaultRemote(ctx); err == nil {
			// (A git that fails here leaves the notice out only: what reads the base asks again.)
			if local, err := repo.LocalBase(ctx, remote); err == nil && local {
				s.localBase = remote
			}
		}
	}
	if o.peek || o.chrome {
		// The dashboard's preview and Chrome's host: no sync, no publishing, no fast-forward.
		return s, nil
	}
	if o.agent {
		// The MCP server: no publishing, and only the check of a link's signature — the
		// key that signs approvals is never loaded (design.md 2.5). The agents' syncs are
		// counted outside the repository, for all repositories and processes (2.1).
		here := []approvalkey.Inside{{Top: top, Common: repo.CommonDir().String()}}
		count := agentCounter{approvalkey.NewAgentSyncs(filepath.Join(stateDir, approvalkey.AgentSyncFile), here)}
		s.Sync = hooked(app.NewSync(sa, repo, app.SystemClock{}, reader, agentVerify), o.beforeApply).WithAgentCounter(count).
			WithTheirs(repo, reader, agentVerify, sa).WithRegisteredRepo(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}).
			WithAgentOthers(othersReader{reader}, othersGateOf(o, here)).WithAutoRequest(autoRequests{o: o, in: here})
		if !o.noArtifacts {
			s.Sync.WithArtifacts(reader)
		}
		s.agent.Sync = s.Sync
		// get_status reads the reviews and the planned branches only when asked (ReadWith).
		s.Status = RepoStatus(repo.CommonDir(), registeredScope(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env})).WithReviews(agentReviews(s.Sync, repo.CommonDir())).
			WithPlanned(repoPlanned(o, registry, repo.CommonDir(), wt)).WithWatchers(watches, storeScopeOf(repo.CommonDir())).
			WithAutoRequest(autoRequestMode(o))
		s.Approval = RepoApproval(repo, o.env, o.home, registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}, o.noArtifacts)
		s.ApprovalList = RepoApprovalList(repo.CommonDir(), repoScope(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}), o.noArtifacts)
		s.Events = RepoEvents(repo.CommonDir(), repoScope(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}))
		return s, nil
	}
	s.approvalKey = ak
	key := keyAdapter{ak}
	home := o.home
	sender := ghsync.New(repo, append(sopts, o.sender...)...)
	lock := app.LookTolerant(sa, sa)
	s.Sync = hooked(app.NewSync(sa, repo, app.SystemClock{}, reader, key), o.beforeApply).WithSigner(key).WithTheirs(repo, reader, key, lock).
		WithOthers(othersReader{reader}).
		// link_pr reads only of the repository the user registered (openspec/changes/archive/2026-12-15-link-own-pr
		// design.md 4.2): repo_meta and the proposal can be written from a sandbox.
		WithRegisteredRepo(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}).
		WithAutoRequest(autoRequests{o: o, in: []approvalkey.Inside{{Top: top, Common: repo.CommonDir().String()}}})
	if !o.noArtifacts {
		s.Sync.WithArtifacts(reader)
	}
	rv.WithPRRefs(repo, sa)
	// One ghsync.Sender: the screens get its reading side, the app's sender the sending one.
	s.Publish = app.NewPublish(sa, repo, app.SystemClock{}, sender, sender, sa, key).WithHome(home).WithLinkSigner(key).WithResponding(s.Sync).
		WithReviewers(o.reviewers).WithSendMode(o.sendMode).WithFixTrees(repo).
		WithApproveProposal(approveProposal(registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}, home)).
		WithSeenVerifier(key)
	if o.noArtifacts {
		s.Publish.WithoutArtifacts()
	}
	// The fast-forward reads the link only when its signature checks out (design.md 2.5).
	var links app.PRLinks = s.Sync
	if o.links != nil {
		links = o.links
	}
	s.FastForward = app.NewFastForward(sa, repo, repo, app.SystemClock{}, sender, links, lock, home)
	s.Sync.WithHeadFollow(s.FastForward, !o.noFollow)
	if o.cleanup != nil {
		s.Cleanup, err = newCleanup(o, s, repo, sa, key, registeredRepo{common: repo.CommonDir(), top: wt, reg: registry, env: o.env}, reader)
		if err != nil {
			st.Close()
			return nil, err
		}
	}
	return s, nil
}

// OpenPeek is Open for the dashboard's preview (openspec/changes/archive/2026-12-17-tui-redesign
// design-dashboard.md 5 章): the store only when it is there and of this build's version
// (store.OpenExisting: never made nor migrated; another version is store.ErrVersion), and
// only Review and Query: the preview reads the change and git, and writes nothing but the
// user's answers to the agents' proposals (accept, edit, throw away). No Sync, Publish nor
// FastForward: nothing is read from GitHub nor sent to it.
func OpenPeek(ctx context.Context, dir string, opts ...Option) (*Services, error) {
	return Open(ctx, dir, append(opts, WithoutMigrate(), func(o *options) {
		o.peek, o.agent, o.migrate, o.createNew, o.existingOrNew = true, false, false, false, false
	})...)
}

// OpenMCP is Open for the MCP server (an agent's entry point): Publish is nil, and Sync
// checks links without the key that signs and counts the agents' syncs. The server is
// given Agent (and Status, Approval) only, never the use cases whole (#143).
func OpenMCP(ctx context.Context, dir string, opts ...Option) (*Services, error) {
	return Open(ctx, dir, append(opts, func(o *options) { o.agent = true })...)
}

// SignLink and VerifyLink make the key an app.LinkSigner.
func (a keyAdapter) SignLink(msg []byte) (string, error) { return a.k.SignLink(msg) }

// SignTheirs makes the key an app.TheirsSigner (the TUI's).
func (a keyAdapter) SignTheirs(msg []byte) (string, error) { return a.k.SignTheirs(msg) }

func (a keyAdapter) VerifyLink(msg []byte, sig string) (bool, error) {
	ok, err := a.k.VerifyLink(msg, sig)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return false, nil
	}
	return ok, err
}

// SignSeen and VerifySeen make the key an app.SeenSigner.
func (a keyAdapter) SignSeen(msg []byte) (string, error) { return a.k.SignSeen(msg) }

func (a keyAdapter) VerifySeen(msg []byte, sig string) (bool, error) {
	ok, err := a.k.VerifySeen(msg, sig)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return false, nil
	}
	return ok, err
}

// verifiedLinks keeps what v answered for each signed link. The key it checks with does
// not change while the TUI runs (approval.key is made once and never written again), so a
// link's answer stays; a link the store changes is another message. Nothing is kept when v
// fails, or when there is no key yet (it may be made later).
type verifiedLinks struct {
	v    app.LinkVerifier
	mu   sync.Mutex
	seen map[string]bool
}

func (c *verifiedLinks) VerifyLink(msg []byte, sig string) (bool, error) {
	k := sig + "\x00" + string(msg)
	c.mu.Lock()
	ok, hit := c.seen[k]
	c.mu.Unlock()
	if hit {
		return ok, nil
	}
	ok, err := c.v.VerifyLink(msg, sig)
	if err != nil || !ok {
		return ok, err
	}
	c.mu.Lock()
	if len(c.seen) >= maxVerifiedLinks {
		clear(c.seen)
	}
	c.seen[k] = true
	c.mu.Unlock()
	return true, nil
}

// maxVerifiedLinks bounds what verifiedLinks keeps.
const maxVerifiedLinks = 4096

// linkVerifier makes approvalkey.LinkVerifier an app.LinkVerifier.
type linkVerifier struct{ v *approvalkey.LinkVerifier }

// SignTheirs signs the link of another person's pull request with the link key only (the
// MCP server's: it never makes a key).
func (a linkVerifier) SignTheirs(msg []byte) (string, error) {
	sig, err := a.v.SignTheirs(msg)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return "", app.ErrNoKey
	}
	return sig, err
}

func (a linkVerifier) VerifyLink(msg []byte, sig string) (bool, error) {
	ok, err := a.v.VerifyLink(msg, sig)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return false, app.ErrNoKey
	}
	return ok, err
}

// agentCounter makes the agents' count an app.AgentSyncCounter.
type agentCounter struct{ c *approvalkey.AgentSyncs }

func (a agentCounter) Take() error {
	err := a.c.Take()
	var lim *approvalkey.ErrAgentSyncLimit
	if errors.As(err, &lim) {
		return &app.AgentLimitError{Message: lim.Error(), RetryAfter: lim.RetryAfter}
	}
	return err
}

// keyAdapter makes the approval key an app.Signer: no key yet is no valid signature.
type keyAdapter struct{ k *approvalkey.Key }

func (a keyAdapter) Sign(msg []byte) (string, error) { return a.k.Sign(msg) }

func (a keyAdapter) Revoke(id string) error               { return a.k.Revoke(id) }
func (a keyAdapter) Revoked(id string) (bool, error)      { return a.k.Revoked(id) }
func (a keyAdapter) RevokedIDs() (map[string]bool, error) { return a.k.RevokedIDs() }
func (a keyAdapter) RevokedNearFull() bool                { return a.k.RevokedNearFull() }

func (a keyAdapter) Verify(msg []byte, sig string) (bool, error) {
	ok, err := a.k.Verify(msg, sig)
	if errors.Is(err, approvalkey.ErrNoKey) {
		return false, nil
	}
	return ok, err
}

// storeAdapter makes *store.Store an app.Store: the store's transactions are *store.Tx,
// which has app.Tx's methods (and app.ReadTx's, through store.ReadTx).
type storeAdapter struct{ s *store.Store }

var (
	_ app.Tx     = (*store.Tx)(nil)
	_ app.ReadTx = (*store.ReadTx)(nil)
	_ app.Git    = (*gitrepo.Repo)(nil)
	// (What the screen align_base asks of its git before it offers commands: without it,
	// none are offered.)
	_ interface {
		LocalBase(context.Context, string) (bool, error)
	} = (*gitrepo.Repo)(nil)
	_ app.PublishGit    = (*gitrepo.Repo)(nil)
	_ app.RemoteReader  = (*ghsync.Sender)(nil)
	_ app.RemoteSender  = (*ghsync.Sender)(nil)
	_ app.FFGit         = (*gitrepo.Repo)(nil)
	_ app.FFRemote      = (*ghsync.Sender)(nil)
	_ app.DataVersioner = storeAdapter{}
	_ app.SendLock      = storeAdapter{}
	_ app.Signer        = keyAdapter{}
	_ app.LinkSigner    = keyAdapter{}
	_ app.SeenSigner    = keyAdapter{}
	_ app.LinkVerifier  = linkVerifier{}
	_ app.PRReader      = (*ghsync.Importer)(nil)
	_ app.TheirsGit     = (*gitrepo.Repo)(nil)
	_ app.TheirsReader  = (*ghsync.Importer)(nil)
	_ app.TheirsSigner  = keyAdapter{}
	_ app.TheirsSigner  = linkVerifier{}
)

func (a storeAdapter) Update(ctx context.Context, fn func(app.Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(t) })
}

// DataVersion lets app.Query.Wait look only when someone wrote (app.DataVersioner).
func (a storeAdapter) DataVersion(ctx context.Context) (int64, error) { return a.s.DataVersion(ctx) }

func (a storeAdapter) View(ctx context.Context, fn func(app.ReadTx) error) error {
	// Only the reading functions: the transaction cannot be asserted back to app.Tx.
	return a.s.View(ctx, func(t *store.Tx) error { return fn(&t.ReadTx) })
}

// LockSend takes the store's send lock (app.SendLock).
func (a storeAdapter) LockSend(ctx context.Context) (func(), error) {
	unlock, err := a.s.LockSend(ctx)
	if errors.Is(err, store.ErrSendLocked) {
		return nil, app.ErrSendBusy
	}
	return unlock, err
}

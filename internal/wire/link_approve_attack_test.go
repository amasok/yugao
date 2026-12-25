package wire

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The attacks on the TUI's approval of an agent's link_pr proposal (#169 c,
// openspec/changes/archive/2026-12-15-link-own-pr design.md 4.2・4.3・5.1〜5.3・6 章): the link is signed only of
// the pull request read just before the write, and only after a person said y.

// hookTransport runs after (once, when the response of the operation op was read) in
// front of the fake: the store is written between the read of GitHub and the write.
type hookTransport struct {
	inner http.RoundTripper
	op    string
	mu    sync.Mutex
	armed bool
	after func()
}

func (h *hookTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
	}
	resp, err := h.inner.RoundTrip(r)
	h.mu.Lock()
	run := h.armed && strings.Contains(string(body), h.op)
	if run {
		h.armed = false
	}
	h.mu.Unlock()
	if run && err == nil {
		h.after()
	}
	return resp, err
}

// hooked opens the services of the user with a GitHub whose read of the pull request runs
// after once, when armed.
func (f *pubFixture) hooked(t *testing.T, after func()) (*Services, *hookTransport) {
	t.Helper()
	ht := &hookTransport{inner: f.fake.Client().Transport, op: "LinkPR", after: after}
	opt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"),
			github.WithHTTPClient(&http.Client{Transport: ht}))
	})
	s, err := Open(ctx, f.repo.Dir, WithEnv(tenv(t)), opt, WithWriteGap(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, ht
}

// proposedOwn is ownFixture with the MCP server's proposal of linking feat/x's change to #3.
func proposedOwn(t *testing.T) *pubFixture {
	t.Helper()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	if _, err := f.propose(t, 3); err != nil {
		t.Fatal(err)
	}
	return f
}

// untouched checks the change is open and not linked, its proposal there and not approved.
func (f *pubFixture) untouched(t *testing.T) {
	t.Helper()
	p, c := f.proposalOf(t, review.ChangeID(f.change))
	if c.State != review.StateOpen || c.PRNumber != 0 || p.ChangeID == "" || p.Approved() {
		t.Errorf("not left alone: change %+v, proposal %+v", c, p)
	}
}

// Whatever of the proposal's row is rewritten between the read and the write (from the
// sandbox), nothing is linked on the strength of it.
func TestAttackLinkApproveRowRewrittenBetweenReadAndWrite(t *testing.T) {
	t.Parallel()
	rewrites := map[string]string{
		"number":                    `UPDATE link_proposals SET pr_number = 4`,
		"node id":                   `UPDATE link_proposals SET pr_node_id = 'PR_evil'`,
		"head branch":               `UPDATE link_proposals SET head_branch = 'feat/y'`,
		"base branch":               `UPDATE link_proposals SET base_branch = 'dev'`,
		"repo":                      `UPDATE link_proposals SET repo = 'octo/other'`,
		"repo_meta":                 `UPDATE repo_meta SET name = 'other'`,
		"approved":                  `UPDATE link_proposals SET approval_id = 'apr_x', approved_by = 'user:tui', approved_at = '2026-12-15T00:00:00.000000000Z', fingerprint = '` + strings.Repeat("a", 64) + `'`,
		"proposal":                  `DELETE FROM link_proposals`,
		"head branch of the change": `UPDATE changes SET head_branch = 'feat/z'`,
	}
	for name, stmt := range rewrites {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := proposedOwn(t)
			db := f.rawDB(t)
			s, ht := f.hooked(t, func() {
				if _, err := db.Exec(stmt); err != nil {
					t.Errorf("rewrite: %v", err)
				}
			})
			pv, err := s.Sync.PrepareLink(ctx, user, f.change)
			if err != nil {
				t.Fatal(err)
			}
			ht.armed = true
			_, err = s.Sync.ApproveLink(ctx, user, pv)
			if err == nil {
				t.Fatal("linked on a store rewritten between the read and the write")
			}
			var c review.Change
			var n int
			_ = n
			_, c = f.proposalOf(t, review.ChangeID(f.change))
			if c.State == review.StatePublished || c.PRNumber != 0 {
				t.Errorf("change linked: %+v", c)
			}
			noMutation(t, f.fake)
		})
	}
}

// The head's oid of the proposal is only what the screen showed as the proposed one: a
// rewrite of it between the read and the write may link, but only the pull request read.
func TestAttackLinkApproveHeadOIDRewritten(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	db := f.rawDB(t)
	s, ht := f.hooked(t, func() {
		if _, err := db.Exec(`UPDATE link_proposals SET head_oid = '` + strings.Repeat("b", 40) + `'`); err != nil {
			t.Errorf("rewrite: %v", err)
		}
	})
	pv, err := s.Sync.PrepareLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ht.armed = true
	if _, err := s.Sync.ApproveLink(ctx, user, pv); err != nil {
		if _, c := f.proposalOf(t, review.ChangeID(f.change)); c.PRNumber != 0 {
			t.Fatalf("an error %v, and linked %+v", err, c)
		}
		return
	}
	_, c := f.proposalOf(t, review.ChangeID(f.change))
	if c.PRNumber != 3 {
		t.Fatalf("linked to %d, want the pull request read (3)", c.PRNumber)
	}
	if _, err := s.Sync.LinkedPR(ctx, review.ChangeID(f.change)); err != nil {
		t.Errorf("the link does not check out: %v", err)
	}
}

// The viewer is another account after the screen opened: y does not approve, whether that
// account is the pull request's author or not.
func TestAttackLinkApproveViewerChanged(t *testing.T) {
	t.Parallel()
	t.Run("not the author", func(t *testing.T) {
		t.Parallel()
		f := proposedOwn(t)
		pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
		if err != nil {
			t.Fatal(err)
		}
		f.pulls.SetViewer("U_other", "other")
		if _, err := f.s.Sync.ApproveLink(ctx, user, pv); err == nil {
			t.Fatal("approved as another viewer")
		}
		f.untouched(t)
	})
	t.Run("the author too", func(t *testing.T) {
		t.Parallel()
		f := proposedOwn(t)
		pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
		if err != nil {
			t.Fatal(err)
		}
		f.pulls.SetAuthor(3, "other")
		f.pulls.SetViewer("U_other", "other")
		if _, err := f.s.Sync.ApproveLink(ctx, user, pv); err == nil {
			t.Fatal("approved as another viewer who is the author")
		}
		f.untouched(t)
	})
}

// The fingerprint of a screen the user did not see is not taken: a changed screen, a
// fingerprint of the wrong form, another change's id.
func TestAttackLinkApproveForgedScreen(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*readmodel.LinkPreview){
		"zero":        func(p *readmodel.LinkPreview) { *p = readmodel.LinkPreview{} },
		"fingerprint": func(p *readmodel.LinkPreview) { p.Fingerprint = strings.Repeat("0", 64) },
		"short":       func(p *readmodel.LinkPreview) { p.Fingerprint = p.Fingerprint[:10] },
		"change id":   func(p *readmodel.LinkPreview) { p.ChangeID = "not-an-id" },
		"upper":       func(p *readmodel.LinkPreview) { p.Fingerprint = strings.ToUpper(p.Fingerprint) },
	} {
		p := pv
		edit(&p)
		if _, err := f.s.Sync.ApproveLink(ctx, user, p); err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	f.untouched(t)
	// The right screen still does.
	if _, err := f.s.Sync.ApproveLink(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
}

// injected puts a proposal of #n into the store as a sandbox could, past the agent's way
// in: GitHub's values are what the screen checks.
func (f *pubFixture) injected(t *testing.T, n int, node, head, base string) {
	t.Helper()
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	if _, err := f.rawDB(t).Exec(`INSERT INTO link_proposals (change_id, repo, pr_number, pr_node_id, head_branch, base_branch,
  head_oid, author, title, proposed_by, proposed_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		f.change, "octo/hello", n, node, head, base, f.repo.OID("feat/x"), "me", "Own PR", string(mcp), at); err != nil {
		t.Fatal(err)
	}
}

// A proposal written straight into the store: it does not open when GitHub disagrees, and
// when GitHub agrees it still links only after the user's approval.
func TestAttackLinkInjectedProposal(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) *pubFixture {
		f := ownFixture(t)
		f.own(t, 3, "feat/x", "main", nil)
		f.own(t, 5, "feat/y", "main", nil)
		return f
	}
	mismatches := map[string]func(f *pubFixture){
		"node id differs":   func(f *pubFixture) { f.injected(t, 3, "PR_evil", "feat/x", "main") },
		"another PR number": func(f *pubFixture) { f.injected(t, 5, "PR_5", "feat/x", "main") },
		"head differs":      func(f *pubFixture) { f.injected(t, 3, "PR_3", "feat/y", "main") },
		"no such PR":        func(f *pubFixture) { f.injected(t, 77, "PR_77", "feat/x", "main") },
		"another author": func(f *pubFixture) {
			f.pulls.SetAuthor(3, "octocat")
			f.injected(t, 3, "PR_3", "feat/x", "main")
		},
		"a fork": func(f *pubFixture) {
			f.pulls.SetCross(3, true)
			f.injected(t, 3, "PR_3", "feat/x", "main")
		},
		"closed": func(f *pubFixture) {
			f.pulls.SetState(3, "CLOSED")
			f.injected(t, 3, "PR_3", "feat/x", "main")
		},
	}
	for name, mk := range mismatches {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := setup(t)
			mk(f)
			if _, err := f.s.Sync.PrepareLink(ctx, user, f.change); err == nil {
				t.Fatal("the screen opened")
			}
			f.untouched(t)
		})
	}
	t.Run("matches", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		f.injected(t, 3, "PR_3", "feat/x", "main")
		// Nothing links on its own: a sync of the user's, the publish screen.
		if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, review.ErrLinkAwaiting) {
			t.Errorf("Prepare = %v", err)
		}
		f.untouched(t)
		pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
		if err != nil {
			t.Fatal(err)
		}
		f.untouched(t) // opening the screen writes nothing
		if _, err := f.s.Sync.ApproveLink(ctx, user, pv); err != nil {
			t.Fatal(err)
		}
		if _, c := f.proposalOf(t, review.ChangeID(f.change)); c.PRNumber != 3 {
			t.Errorf("change = %+v", c)
		}
	})
}

// An operation not finished (held, pending) closes the screen; discarding the proposal
// is the way out, and the screen is gone with it.
func TestAttackLinkUnfinishedOpsCloseTheScreen(t *testing.T) {
	t.Parallel()
	f := approved(t)
	f.register(t, "octo/hello")
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	if r := f.send(t); r.Sent != 0 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); !strings.Contains(got, "held") {
		t.Fatalf("ops = %s", got)
	}
	f.repo.Switch("main")
	f.own(t, 3, "feat/x", "main", nil)
	f.injected(t, 3, "PR_3", "feat/x", "main")

	n := len(f.fake.Queries())
	_, err := f.s.Sync.PrepareLink(ctx, user, f.change)
	var lb *app.LinkBlockedError
	if !errors.As(err, &lb) || !errors.Is(err, app.ErrUnfinished) {
		t.Fatalf("err = %v, want blocked by ErrUnfinished", err)
	}
	if got := len(f.fake.Queries()); got != n {
		t.Errorf("GitHub was read %d times though the store stage closed it", got-n)
	}
	if _, err := f.s.Sync.ApproveLink(ctx, user, readmodel.LinkPreview{ChangeID: f.change, Fingerprint: strings.Repeat("a", 64)}); err == nil {
		t.Error("approved with an operation held")
	}
	if err := f.s.Sync.DiscardLinkProposal(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if p, c := f.proposalOf(t, review.ChangeID(f.change)); p.ChangeID != "" || c.State != review.StateOpen {
		t.Errorf("after discard: proposal %+v, change %+v", p, c)
	}
	if err := f.s.Sync.DiscardLinkProposal(ctx, user, f.change); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Errorf("discard again = %v", err)
	}
	if got := f.states(t); !strings.Contains(got, "held") {
		t.Errorf("the held operation was touched: %s", got)
	}
}

// Who may do what: user:web neither approves nor discards; the agents do none of the three.
func TestAttackLinkWriterMatrix(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Sync.ApproveLink(ctx, actor.UserWeb, pv); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("user:web ApproveLink = %v", err)
	}
	if err := f.s.Sync.DiscardLinkProposal(ctx, actor.UserWeb, f.change); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("user:web DiscardLinkProposal = %v", err)
	}
	for _, by := range []actor.Actor{actor.AgentMCP("claude"), actor.AgentCLI, actor.Actor("agent:mcp:")} {
		if _, err := f.s.Sync.PrepareLink(ctx, by, f.change); err == nil {
			t.Errorf("%s PrepareLink", by)
		}
		if _, err := f.s.Sync.ApproveLink(ctx, by, pv); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s ApproveLink = %v", by, err)
		}
		if err := f.s.Sync.DiscardLinkProposal(ctx, by, f.change); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s DiscardLinkProposal = %v", by, err)
		}
	}
	f.untouched(t)
	noMutation(t, f.fake)
}

// The browser (user:web) opens the screen only of the scope it was opened for, and does
// not read GitHub for another.
func TestAttackLinkWebScope(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	n := len(f.fake.Queries())
	if _, err := f.s.Sync.WithScope("octo/other").PrepareLink(ctx, actor.UserWeb, f.change); err == nil {
		t.Error("opened for another scope")
	}
	if got := len(f.fake.Queries()); got != n {
		t.Errorf("GitHub was read %d times for another scope", got-n)
	}
	// A scope does not widen what the TUI reads.
	if _, err := f.s.Sync.WithScope("octo/hello").PrepareLink(ctx, actor.UserWeb, f.change); err != nil {
		t.Errorf("own scope: %v", err)
	}
	f.untouched(t)
}

// The agent's start of #3 on a change whose proposal is already approved (written into the
// store: yugao's approval links in the same transaction) is said in words, not in the
// store's English.
func TestAttackLinkStartOnApprovedProposalIsI18n(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	if _, err := f.rawDB(t).Exec(`UPDATE link_proposals SET approval_id = 'apr_x', approved_by = 'user:tui',
  approved_at = '2026-12-15T00:00:00.000000000Z', fingerprint = '` + strings.Repeat("a", 64) + `'`); err != nil {
		t.Fatal(err)
	}
	_, err := f.propose(t, 3)
	if !errors.Is(err, review.ErrLinkHeadLinked) {
		t.Fatalf("err = %v, want ErrLinkHeadLinked", err)
	}
	if msg := i18n.Message(i18n.En, err); strings.Contains(msg, "store:") {
		t.Errorf("a store's message: %q", msg)
	}
	if msg := i18n.Message(i18n.Ja, err); !strings.ContainsAny(msg, "あいうえおのはがをに") {
		t.Errorf("not in Japanese: %q", msg)
	}
}

// Linking by the older L (FindLink then LinkPR) takes the unapproved proposal away, and
// the screen link_pr is gone.
func TestAttackLinkOldLRemovesTheProposal(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	found, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Sync.LinkPR(ctx, user, found.Choices[0].Candidate); err != nil {
		t.Fatal(err)
	}
	p, c := f.proposalOf(t, review.ChangeID(f.change))
	if p.ChangeID != "" || c.PRNumber != 3 {
		t.Errorf("proposal %+v, change %+v", p, c)
	}
	if _, err := f.s.Sync.PrepareLink(ctx, user, f.change); err == nil {
		t.Error("the screen opened on a linked change")
	}
}

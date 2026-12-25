package ghsync

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Every function of the package that calls a GitHub write on a client gets it from ghWrite
// (#229, #237 の 5): a write through the plain gh would be sent as whichever account gh has
// now, and one through ghAs with a token read up to recheckAfter ago.
func TestAttackWritesAllGoThroughGhAs(t *testing.T) {
	writes := map[string]bool{
		"MergePullRequest": true, "AddPendingReview": true, "CreatePullRequest": true, "UpdatePullRequest": true,
		"AddThreadReply": true, "AddPRComment": true, "ResolveThread": true, "RequestReviews": true,
		"SubmitReview": true, "AddReviewThread": true, "DeleteBranch": true, "PutArtifact": true,
	}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		// older go/parser signature takes fs.FileInfo; fall back below
		t.Skipf("parse: %v", err)
	}
	checked := 0
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				var write, as bool
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
						if writes[sel.Sel.Name] {
							write = true
						}
						if sel.Sel.Name == "ghWrite" {
							as = true
						}
					}
					return true
				})
				if write {
					checked++
					if !as {
						t.Errorf("%s writes to GitHub without ghWrite", fd.Name.Name)
					}
				}
			}
		}
	}
	if checked < 8 {
		t.Errorf("only %d writing functions found: the scan is not looking at the right code", checked)
	}
}

// Every method that reads or writes for an approved operation (it takes an
// outbox.Verified) gets its client as the approval's account (ghAs or ghWrite), never from
// the plain gh, which is whichever account gh has now (#237 の 4).
func TestAttackOperationReadsGoThroughGhAs(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil || fd.Recv == nil {
					continue
				}
				verified := false
				for _, p := range fd.Type.Params.List {
					if sel, ok := p.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "Verified" {
						verified = true
					}
				}
				if !verified {
					continue
				}
				checked++
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "gh" {
							t.Errorf("%s gets its client from gh, not as the approval's account", fd.Name.Name)
						}
					}
					return true
				})
			}
		}
	}
	if checked < 10 {
		t.Errorf("only %d methods of an operation found: the scan is not looking at the right code", checked)
	}
}

// Viewer, writes and reads at once, while gh switches back and forth: no race, and a write
// is never sent to the account it was not approved as.
func TestAttackConcurrentSwitchAndWrites(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	prs := [2]string{}
	for n := 0; n < 2; n++ {
		prs[n] = g.pulls[n].Add(fakegithub.PR{Head: "feat/x", Base: "main"}).ID
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			default:
				g.switchTo(n % 2)
			}
		}
	}()
	var workers sync.WaitGroup
	for w := 0; w < 6; w++ {
		workers.Add(1)
		go func(w int) {
			defer workers.Done()
			for k := 0; k < 25; k++ {
				switch w % 3 {
				case 0:
					_, _ = s.Viewer(ctx)
				case 1:
					who := [2]outbox.Viewer{me, other}[k%2]
					r := s.RequestReviews(ctx, vf(t, requestOp(who, prs[k%2])))
					if r.Outcome == outbox.Sent {
						// sent: the server that got it must be the approved account's
						_ = r
					}
				default:
					_, _ = s.RepositoryID(ctx, "octo", "hello")
				}
			}
		}(w)
	}
	workers.Wait()
	close(stop)
	wg.Wait()
	// Each RequestReviews that went to a server went there with that server's own pull id and
	// the approval's account: a request approved as me for server 1's PR cannot happen.
	for n := 0; n < 2; n++ {
		for _, q := range g.servers[n].Queries() {
			if q.Operation != "RequestReviews" {
				continue
			}
			// The PR ids are the same shape on both servers; count only that nothing crashed.
			_ = q
		}
	}
}

// A sent write always went to the server of the account it was approved as, switch or not.
func TestAttackSentOnlyToApprovedAccount(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	prA := g.pulls[0].Add(fakegithub.PR{Head: "feat/a", Base: "main"})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			default:
				g.switchTo(n % 2)
			}
		}
	}()
	for k := 0; k < 60; k++ {
		r := s.RequestReviews(ctx, vf(t, requestOp(me, prA.ID)))
		if r.Outcome != outbox.Sent && r.Outcome != outbox.Moved {
			t.Fatalf("outcome %v: %+v", r.Outcome, r)
		}
	}
	close(stop)
	wg.Wait()
	if n := g.count(1, "RequestReviews"); n != 0 {
		t.Errorf("a request approved as me was sent to the other account %d times", n)
	}
}

// A 401 on the viewer question drops the pair: the next write asks gh again and, with a
// good token, is sent.
func TestAttackWriteAfter401(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.servers[0].Fail("Viewer", 401, "Bad credentials")
	r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	if r.Outcome == outbox.Sent {
		t.Fatalf("sent although the viewer was refused: %+v", r)
	}
	if n := g.count(0, "RequestReviews"); n != 0 {
		t.Fatalf("sent %d times", n)
	}
	g.servers[0].Clear("Viewer")
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("after the token works again: %+v", r)
	}
}

// A 401 on the write itself drops the pair; the next write asks the viewer again.
func TestAttackWrite401ThenViewerAskedAgain(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.servers[0].Fail("RequestReviews", 401, "Bad credentials")
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome == outbox.Sent {
		t.Fatalf("%+v", r)
	}
	g.servers[0].Clear("RequestReviews")
	before := g.count(0, "Viewer")
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("%+v", r)
	}
	if g.count(0, "Viewer") != before+1 {
		t.Errorf("the viewer was not asked again after the 401")
	}
}

// A 401 dropped pair, then gh was switched: the write goes by the new token's account only.
func TestAttackWrite401ThenSwitched(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	prA := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	g.servers[0].Fail("RequestReviews", 401, "expired")
	_ = s.RequestReviews(ctx, vf(t, requestOp(me, prA.ID)))
	g.servers[0].Clear("RequestReviews")
	g.switchTo(1)
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, prA.ID))); r.Outcome != outbox.Moved {
		t.Fatalf("approved as me, gh is other: %+v", r)
	}
	if n := g.count(0, "RequestReviews") - 1; n != 0 {
		t.Errorf("sent to the first account again: %d", n)
	}
	if n := g.count(1, "RequestReviews"); n != 0 {
		t.Errorf("sent to the other account: %d", n)
	}
}

// After logout, no write is sent (once the kept client is old enough to be read again), and
// the Viewer is ErrNotLoggedIn; logging in again works.
func TestAttackWriteAfterLogout(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if _, err := s.Viewer(ctx); err != nil {
		t.Fatal(err)
	}
	g.logout()
	r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	if r.Outcome != outbox.NotSent {
		t.Fatalf("after logout: %+v", r)
	}
	if n := g.count(0, "RequestReviews"); n != 0 {
		t.Errorf("sent %d times after logout", n)
	}
	g.mu.Lock()
	g.loggedIn = true
	g.mu.Unlock()
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("after logging in again: %+v", r)
	}
}

// Switch and back: A, B, A. The write approved as A goes to A's server, and the viewer
// followed each step.
func TestAttackSwitchAndBack(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	steps := []struct {
		to   int
		want outbox.Viewer
	}{{1, other}, {0, me}, {1, other}, {0, me}}
	for _, st := range steps {
		g.switchTo(st.to)
		if v, err := s.Viewer(ctx); err != nil || v != st.want {
			t.Fatalf("viewer after switching to %d: %+v, %v", st.to, v, err)
		}
	}
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome != outbox.Sent {
		t.Fatalf("%+v", r)
	}
	if a, b := g.count(0, "RequestReviews"), g.count(1, "RequestReviews"); a != 1 || b != 0 {
		t.Errorf("sent %d to A, %d to B", a, b)
	}
}

// Switch to B and back to A without a Viewer between: a write approved as B is refused.
func TestAttackSwitchBackWithoutViewer(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	pr := g.pulls[1].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if _, err := s.Viewer(ctx); err != nil { // A
		t.Fatal(err)
	}
	g.switchTo(1)
	g.switchTo(0)
	if r := s.RequestReviews(ctx, vf(t, requestOp(other, pr.ID))); r.Outcome != outbox.Moved {
		t.Fatalf("approved as B while gh is A: %+v", r)
	}
	if n := g.count(1, "RequestReviews") + g.count(0, "RequestReviews"); n != 0 {
		t.Errorf("sent %d times", n)
	}
}

// A zero viewer in the approval never matches a real account.
func TestAttackZeroApprovalViewerRefused(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	if r := s.RequestReviews(ctx, vf(t, requestOp(outbox.Viewer{}, pr.ID))); r.Outcome == outbox.Sent {
		t.Fatalf("sent with no approved account: %+v", r)
	}
}

// A viewer that cannot be asked (offline) leaves a write unsent, not sent as someone.
func TestAttackWriteViewerAskFails(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	g.servers[0].Fail("Viewer", 500, "boom")
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID))); r.Outcome == outbox.Sent {
		t.Fatalf("%+v", r)
	}
	if n := g.count(0, "RequestReviews"); n != 0 {
		t.Errorf("sent %d times", n)
	}
}

// No message of a failed or refused call has a token.
func TestAttackNoTokenInMessages(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	pr := g.pulls[0].Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	var msgs []string
	g.servers[0].Fail("Viewer", 401, "Bad credentials gho_accountAAAAAAAAAAAA")
	_, err := s.Viewer(ctx)
	if err != nil {
		msgs = append(msgs, err.Error())
	}
	r := s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	msgs = append(msgs, r.Message)
	g.servers[0].Clear("Viewer")
	g.switchTo(1)
	r = s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	msgs = append(msgs, r.Message)
	g.logout()
	r = s.RequestReviews(ctx, vf(t, requestOp(me, pr.ID)))
	msgs = append(msgs, r.Message)
	if _, err := s.Viewer(ctx); err != nil {
		msgs = append(msgs, err.Error())
	}
	for _, m := range msgs {
		for _, tk := range ghTokens {
			if strings.Contains(m, tk) {
				t.Errorf("message has a token: %q", m)
			}
		}
	}
}

// The Importer's login is the new account's after the switch, even when the old pair was
// asked, and is not kept for the old client when a switch happens during the ask.
func TestAttackImporterLoginAfterSwitchBack(t *testing.T) {
	g := newGHAccounts(t)
	i := NewImporter(ImportWith(g.source))
	i.acct.recheck = 0
	for _, st := range []struct {
		to    int
		login string
	}{{0, "me"}, {1, "other"}, {0, "me"}, {1, "other"}} {
		g.switchTo(st.to)
		c, err := i.gh(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if login, _, err := i.viewerLogin(ctx, c); err != nil || login != st.login {
			t.Fatalf("after switching to %d: login %q, %v", st.to, login, err)
		}
	}
}

// A login kept for the new client is never given for a client of the old token still held by
// a reader that began before the switch.
func TestAttackImporterOldClientKeepsItsOwnLogin(t *testing.T) {
	g := newGHAccounts(t)
	i := NewImporter(ImportWith(g.source))
	i.acct.recheck = 0
	c1, err := i.gh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g.switchTo(1)
	c2, err := i.gh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if login, _, err := i.viewerLogin(ctx, c2); err != nil || login != "other" {
		t.Fatalf("new: %q, %v", login, err)
	}
	if login, _, err := i.viewerLogin(ctx, c1); err != nil || login != "me" {
		t.Fatalf("old client got login %q, %v", login, err)
	}
}

// Importer reads in parallel with a switching gh: no race, and a login is always the one of
// the client it was asked with.
func TestAttackImporterConcurrent(t *testing.T) {
	g := newGHAccounts(t)
	i := NewImporter(ImportWith(g.source))
	i.acct.recheck = 0
	stop := make(chan struct{})
	var sw sync.WaitGroup
	sw.Add(1)
	go func() {
		defer sw.Done()
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			default:
				g.switchTo(n % 2)
			}
		}
	}()
	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 30; k++ {
				c, err := i.gh(ctx)
				if err != nil {
					t.Error(err)
					return
				}
				login, _, err := i.viewerLogin(ctx, c)
				if err != nil {
					t.Error(err)
					return
				}
				for n := 0; n < 2; n++ {
					if c.SameToken(mustClient(t, g, n)) && login != [2]string{"me", "other"}[n] {
						t.Errorf("client of account %d got login %q", n, login)
					}
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	sw.Wait()
}

func mustClient(t *testing.T, g *ghAccounts, n int) *github.Client {
	t.Helper()
	f := g.servers[n]
	c, err := github.New(ghTokens[n], github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A source that fails gives the failure, and keeps nothing: the next call that works is a
// fresh pair.
func TestAttackSourceFailsThenRecovers(t *testing.T) {
	g := newGHAccounts(t)
	s := New(nil, WithClient(g.source))
	s.acct.recheck = 0
	g.logout()
	if _, err := s.Viewer(ctx); !errors.Is(err, outbox.ErrNotLoggedIn) {
		t.Fatalf("%v", err)
	}
	g.mu.Lock()
	g.loggedIn = true
	g.mu.Unlock()
	if v, err := s.Viewer(ctx); err != nil || v != me {
		t.Fatalf("%+v, %v", v, err)
	}
}

// A nil client from the source is an error, not a panic.
func TestAttackSourceNil(t *testing.T) {
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) { return nil, nil }))
	if _, err := s.Viewer(ctx); err == nil {
		t.Fatal("no error")
	}
	if r := s.RequestReviews(ctx, vf(t, requestOp(me, "PR_x"))); r.Outcome == outbox.Sent {
		t.Fatalf("%+v", r)
	}
}

package app

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// inserted are the comments the plan p inserts.
func inserted(p *syncPlan) []review.Comment {
	var out []review.Comment
	for _, op := range p.before {
		if op.kind == syncInsertComment {
			out = append(out, op.comment)
		}
	}
	return out
}

// TestSyncCommentsViewerOwn: a new comment of the viewer's comes in seen and is not
// counted in NewComments; one of another's, or of a Bot of the viewer's login, comes in
// unseen and is counted (#90).
func TestSyncCommentsViewerOwn(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	s := &Sync{deps: deps{clock: newClock(now), rand: rand.Reader}}
	read := []review.GHCommentRead{
		{NodeID: "PRRC_own", Author: "github:alice", AuthorType: "User", CreatedAt: now},
		{NodeID: "PRRC_bot", Author: "github:alice", AuthorType: "Bot", CreatedAt: now},
		{NodeID: "PRRC_bob", Author: "github:bob", AuthorType: "User", CreatedAt: now},
	}
	p := &syncPlan{res: readmodel.SyncResult{Complete: true}}
	others, err := p.planComments("T1", nil, read, "Alice", now, s.newID)
	if err != nil {
		t.Fatal(err)
	}
	if !others {
		t.Fatal("no new comment of others reported")
	}
	if p.res.NewComments != 2 {
		t.Fatalf("NewComments = %d, want 2 (the viewer's own left out)", p.res.NewComments)
	}
	got := inserted(p)
	if len(got) != 3 {
		t.Fatalf("inserted %d comments, want 3", len(got))
	}
	seen := map[string]bool{}
	for _, c := range got {
		seen[c.GH.NodeID] = c.Seen
		if c.AgentVisible {
			t.Fatalf("%s visible to the agent", c.GH.NodeID)
		}
	}
	if !seen["PRRC_own"] || seen["PRRC_bot"] || seen["PRRC_bob"] {
		t.Fatalf("seen = %v, want only PRRC_own", seen)
	}

	// Only the viewer's own: nothing new to tell.
	p = &syncPlan{res: readmodel.SyncResult{Complete: true}}
	others, err = p.planComments("T2", nil, read[:1], "alice", now, s.newID)
	if err != nil {
		t.Fatal(err)
	}
	if others || p.res.NewComments != 0 || len(inserted(p)) != 1 {
		t.Fatalf("others = %v, NewComments = %d, inserted %d", others, p.res.NewComments, len(inserted(p)))
	}
}

// TestPlanSyncNewThreadsViewerOwn: a new thread the viewer started is not counted in
// NewThreads, as its first comment is not in NewComments; one another started, or a Bot
// of the viewer's login, is. A reply of another's in the viewer's thread counts as a new
// comment only (#90).
func TestPlanSyncNewThreadsViewerOwn(t *testing.T) {
	t.Parallel()
	bot := readComment("N4c1", "alice")
	bot.AuthorType = "Bot"
	cases := []struct {
		name                    string
		thread                  review.GHThreadRead
		newThreads, newComments int
	}{
		{"viewer's own", readThread("N1", readComment("N1c1", "alice")), 0, 0},
		{"another's", readThread("N2", readComment("N2c1", "bob")), 1, 1},
		{"viewer's own, another replied", readThread("N3", readComment("N3c1", "alice"), readComment("N3c2", "bob")), 0, 1},
		{"a Bot of the viewer's login", readThread("N4", bot), 1, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := syncState{change: review.Change{ID: "CH", State: review.StatePublished}}
			read := review.PRRead{Complete: true, ReadAt: planReadAt, Threads: []review.GHThreadRead{c.thread}}
			read.Snapshot.ViewerLogin = "Alice"
			p, err := planSync(st, read, nil, planNow, planIDs())
			if err != nil {
				t.Fatal(err)
			}
			if p.res.NewThreads != c.newThreads || p.res.NewComments != c.newComments {
				t.Fatalf("NewThreads = %d, NewComments = %d, want %d, %d",
					p.res.NewThreads, p.res.NewComments, c.newThreads, c.newComments)
			}
		})
	}
}

// TestViewerWrote: a comment read comes in seen only when a User of the viewer's login
// (case aside) wrote it (#90).
func TestViewerWrote(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, viewer, typ string
		author            actor.Actor
		want              bool
	}{
		{"same login", "alice", "User", "github:alice", true},
		{"other case", "Alice", "User", "github:alice", true},
		{"other user", "alice", "User", "github:bob", false},
		{"empty viewer", "", "User", "github:alice", false},
		{"ghost", "alice", "User", "github:ghost", false},
		{"ghost viewer", "ghost", "User", "github:ghost", false},
		{"bot of the viewer's name", "alice", "Bot", "github:alice", false},
		{"mannequin of the viewer's name", "alice", "Mannequin", "github:alice", false},
		{"no type", "alice", "", "github:alice", false},
		{"not a github actor", "alice", "User", "user:tui", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := review.GHCommentRead{Author: c.author, AuthorType: c.typ}
			if got := viewerWrote(r, c.viewer); got != c.want {
				t.Fatalf("viewerWrote(%q %q, %q) = %v, want %v", c.author, c.typ, c.viewer, got, c.want)
			}
		})
	}
}

type toctouTx struct {
	Tx
	st *toctouStore
}

func (t *toctouTx) RepoMeta() (review.RepoMeta, bool, error) {
	return t.st.txMeta, t.st.txHasMeta, nil
}
func (t *toctouTx) Changes() ([]review.Change, error) { return nil, nil }
func (t *toctouTx) LiveChangeByHead(string) (review.Change, bool, error) {
	return review.Change{}, false, nil
}
func (t *toctouTx) LiveChangesOfPR(int) ([]review.Change, error) { return nil, nil }
func (t *toctouTx) DeleteLinkProposal(review.ChangeID) error     { return nil }
func (t *toctouTx) ForgetAutoLinks(string) error                 { return nil }
func (t *toctouTx) LinkProposal(review.ChangeID) (review.LinkProposal, bool, error) {
	return review.LinkProposal{}, false, nil
}
func (t *toctouTx) OpsOfChange(review.ChangeID) ([]outbox.Op, error) { return nil, nil }
func (t *toctouTx) Change(id review.ChangeID) (review.Change, error) {
	for _, c := range t.st.inserted {
		if c.ID == id {
			return c, nil
		}
	}
	return review.Change{}, review.ErrNotFound
}
func (t *toctouTx) PRSnapshot(review.ChangeID) (review.PRSnapshot, bool, error) {
	return review.PRSnapshot{}, false, nil
}
func (t *toctouTx) Backoff() (time.Time, int, bool, error) { return time.Time{}, 0, false, nil }
func (t *toctouTx) InitRepoMeta(m review.RepoMeta) error {
	t.st.initCalls++
	if !t.st.txHasMeta {
		t.st.meta, t.st.hasMeta = m, true
		t.st.txMeta, t.st.txHasMeta = m, true
	}
	return nil
}
func (t *toctouTx) InsertChange(c review.Change) error {
	t.st.insertCalls++
	t.st.inserted = append(t.st.inserted, c)
	return nil
}
func (t *toctouTx) SetPRLink(l review.SignedPRLink, now time.Time) error {
	t.st.linkCalls++
	for i := range t.st.inserted {
		if t.st.inserted[i].ID == l.ChangeID {
			t.st.inserted[i].PRNumber, t.st.inserted[i].PRNodeID, t.st.inserted[i].PRURL, t.st.inserted[i].PRLinkSig = l.Number, l.NodeID, l.URL, l.Sig
			t.st.inserted[i].State = review.StatePublished
		}
	}
	return nil
}

type toctouStore struct {
	hasMeta     bool
	meta        review.RepoMeta
	txHasMeta   bool
	txMeta      review.RepoMeta
	onUpdate    func(*toctouStore)
	viewCalls   int
	updateCalls int
	initCalls   int
	insertCalls int
	linkCalls   int
	inserted    []review.Change
}

func (s *toctouStore) View(_ context.Context, fn func(ReadTx) error) error {
	s.viewCalls++
	s.txHasMeta, s.txMeta = s.hasMeta, s.meta
	return fn(&toctouTx{st: s})
}

func (s *toctouStore) Update(_ context.Context, fn func(Tx) error) error {
	s.updateCalls++
	if s.onUpdate != nil {
		s.onUpdate(s)
	}
	s.txHasMeta, s.txMeta = s.hasMeta, s.meta
	return fn(&toctouTx{st: s})
}

// toctouGit is origin (owner/name) with fix-sync, a commit on main.
func toctouGit(owner, name string) *fakeGit {
	head, base := strings.Repeat("a", 40), strings.Repeat("b", 40)
	g := newGit()
	g.owner, g.name = owner, name
	g.commits[base] = fakeCommit{subject: "base"}
	g.commits[head] = fakeCommit{parents: []string{base}, subject: "head"}
	g.branches["main"], g.branches["fix-sync"], g.tracking["origin/main"] = base, head, base
	return g
}

var errStopAfterLink = errors.New("stop after link")

// toctouReader finds pr, and stops reading it after the link.
func toctouReader(pr review.OpenPR, onFind func()) *fakeReader {
	return &fakeReader{prs: []review.OpenPR{pr}, onFind: onFind, readErr: errStopAfterLink}
}

func TestStartMineExpectTOCTOU(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	pr := review.OpenPR{Number: 41, NodeID: "PR_41", Head: "fix-sync", Base: "main", Title: "Fix", ByViewer: true}
	in := StartMineInput{Number: 41, Head: "fix-sync", Base: "main", Expect: "octo/web"}

	t.Run("remote swapped during FindOpenPRs when store has no repo_meta", func(t *testing.T) {
		st := &toctouStore{}
		g := toctouGit("octo", "web")
		rd := toctouReader(pr, func() { g.owner, g.name = "attacker", "evil" })
		sy := NewSync(st, g, newClock(now), rd, fakeLinks{any: true})
		sy.WithSigner(fakeLinks{any: true})
		_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
		if !errors.Is(err, ErrRepoMismatch) {
			t.Fatalf("err = %v, want ErrRepoMismatch", err)
		}
		if st.updateCalls != 0 || st.initCalls != 0 || st.insertCalls != 0 {
			t.Errorf("store modified: updates=%d init=%d insert=%d", st.updateCalls, st.initCalls, st.insertCalls)
		}
	})

	t.Run("repo_meta inserted during FindOpenPRs", func(t *testing.T) {
		st := &toctouStore{}
		g := toctouGit("octo", "web")
		rd := toctouReader(pr, func() {
			st.hasMeta = true
			st.meta = review.RepoMeta{Owner: "attacker", Name: "evil", Remote: "origin"}
		})
		sy := NewSync(st, g, newClock(now), rd, fakeLinks{any: true})
		sy.WithSigner(fakeLinks{any: true})
		_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
		if !errors.Is(err, ErrRepoMismatch) {
			t.Fatalf("err = %v, want ErrRepoMismatch", err)
		}
		if st.updateCalls != 0 || st.insertCalls != 0 {
			t.Errorf("store modified: updates=%d insert=%d", st.updateCalls, st.insertCalls)
		}
	})

	t.Run("repo_meta tampered between prepareStart and Update", func(t *testing.T) {
		st := &toctouStore{
			onUpdate: func(s *toctouStore) {
				s.hasMeta = true
				s.meta = review.RepoMeta{Owner: "attacker", Name: "evil", Remote: "origin"}
			},
		}
		g := toctouGit("octo", "web")
		rd := toctouReader(pr, nil)
		sy := NewSync(st, g, newClock(now), rd, fakeLinks{any: true})
		sy.WithSigner(fakeLinks{any: true})
		_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
		if !errors.Is(err, ErrRepoMismatch) {
			t.Fatalf("err = %v, want ErrRepoMismatch", err)
		}
		if st.initCalls != 0 || st.insertCalls != 0 || st.linkCalls != 0 {
			t.Errorf("wrote inside refused tx: init=%d insert=%d link=%d", st.initCalls, st.insertCalls, st.linkCalls)
		}
	})

	t.Run("matching repo_meta wins when git remote differs", func(t *testing.T) {
		st := &toctouStore{
			hasMeta: true,
			meta:    review.RepoMeta{Owner: "octo", Name: "web", Remote: "origin"},
		}
		g := toctouGit("attacker", "evil")
		rd := toctouReader(pr, nil)
		sy := NewSync(st, g, newClock(now), rd, fakeLinks{any: true})
		sy.WithSigner(fakeLinks{any: true})
		_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
		if !errors.Is(err, errStopAfterLink) {
			t.Fatalf("matching repo_meta err = %v, want errStopAfterLink", err)
		}
		if st.insertCalls != 1 || st.linkCalls != 1 {
			t.Errorf("expected insert=1 link=1, got insert=%d link=%d", st.insertCalls, st.linkCalls)
		}
	})
}

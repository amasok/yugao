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

// insertTx keeps the comments syncComments inserts (nothing else is used).
type insertTx struct {
	Tx
	got []review.Comment
}

func (t *insertTx) InsertGHComment(c review.Comment) error { t.got = append(t.got, c); return nil }

// TestSyncCommentsViewerOwn: a new comment of the viewer's comes in seen and is not
// counted in NewComments; one of another's, or of a Bot of the viewer's login, comes in
// unseen and is counted (#90).
func TestSyncCommentsViewerOwn(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	s := &Sync{deps: deps{clock: fixedClock(now), rand: rand.Reader}}
	read := []review.GHCommentRead{
		{NodeID: "PRRC_own", Author: "github:alice", AuthorType: "User", CreatedAt: now},
		{NodeID: "PRRC_bot", Author: "github:alice", AuthorType: "Bot", CreatedAt: now},
		{NodeID: "PRRC_bob", Author: "github:bob", AuthorType: "User", CreatedAt: now},
	}
	tx := &insertTx{}
	res := &readmodel.SyncResult{Complete: true}
	others, err := s.syncComments(tx, "T1", nil, read, "Alice", now, res)
	if err != nil {
		t.Fatal(err)
	}
	if !others {
		t.Fatal("no new comment of others reported")
	}
	if res.NewComments != 2 {
		t.Fatalf("NewComments = %d, want 2 (the viewer's own left out)", res.NewComments)
	}
	if len(tx.got) != 3 {
		t.Fatalf("inserted %d comments, want 3", len(tx.got))
	}
	seen := map[string]bool{}
	for _, c := range tx.got {
		seen[c.GH.NodeID] = c.Seen
		if c.AgentVisible {
			t.Fatalf("%s visible to the agent", c.GH.NodeID)
		}
	}
	if !seen["PRRC_own"] || seen["PRRC_bot"] || seen["PRRC_bob"] {
		t.Fatalf("seen = %v, want only PRRC_own", seen)
	}

	// Only the viewer's own: nothing new to tell.
	tx, res = &insertTx{}, &readmodel.SyncResult{Complete: true}
	others, err = s.syncComments(tx, "T2", nil, read[:1], "alice", now, res)
	if err != nil {
		t.Fatal(err)
	}
	if others || res.NewComments != 0 || len(tx.got) != 1 {
		t.Fatalf("others = %v, NewComments = %d, inserted %d", others, res.NewComments, len(tx.got))
	}
}

// TestViewerWrote: a comment read comes in seen only when a User of the viewer's login
// (case aside) wrote it (#90).
func TestViewerWrote(t *testing.T) {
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
func (t *toctouTx) OpsOfChange(string) ([]outbox.Op, error)      { return nil, nil }
func (t *toctouTx) Change(id string) (review.Change, error) {
	for _, c := range t.st.inserted {
		if c.ID == id {
			return c, nil
		}
	}
	return review.Change{}, review.ErrNotFound
}
func (t *toctouTx) PRSnapshot(string) (review.PRSnapshot, bool, error) {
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
func (t *toctouTx) SetPRLink(id string, num int, nodeID, url, sig string, now time.Time) error {
	t.st.linkCalls++
	for i := range t.st.inserted {
		if t.st.inserted[i].ID == id {
			t.st.inserted[i].PRNumber, t.st.inserted[i].PRNodeID, t.st.inserted[i].PRURL, t.st.inserted[i].PRLinkSig = num, nodeID, url, sig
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

type toctouGit struct {
	Git
	owner, name string
	headOID     string
	baseOID     string
}

func (g *toctouGit) DefaultRemote(context.Context) (string, error) { return "origin", nil }
func (g *toctouGit) DefaultBranch(context.Context, string) string  { return "main" }
func (g *toctouGit) Identity(context.Context, string) (string, string) {
	return g.owner, g.name
}
func (g *toctouGit) CheckBranch(context.Context, string) error         { return nil }
func (g *toctouGit) BranchOID(context.Context, string) (string, error) { return g.headOID, nil }
func (g *toctouGit) MergeBase(context.Context, string, string, string) (string, error) {
	return g.baseOID, nil
}

var errStopAfterLink = errors.New("stop after link")

type toctouReader struct {
	PRReader
	onFind func()
	pr     review.OpenPR
}

func (r *toctouReader) FindOpenPRs(_ context.Context, _, _, _, _ string) ([]review.OpenPR, error) {
	if r.onFind != nil {
		r.onFind()
	}
	return []review.OpenPR{r.pr}, nil
}

func (r *toctouReader) ReadPR(context.Context, review.PRLink) (review.PRRead, review.GitHubRate, error) {
	return review.PRRead{}, review.GitHubRate{}, errStopAfterLink
}

type toctouLinker struct{}

func (toctouLinker) VerifyLink([]byte, string) (bool, error) { return true, nil }
func (toctouLinker) SignLink([]byte) (string, error)         { return "sig", nil }

func TestStartMineExpectTOCTOU(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	pr := review.OpenPR{Number: 41, NodeID: "PR_41", Head: "fix-sync", Base: "main", Title: "Fix", ByViewer: true}
	in := StartMineInput{Number: 41, Head: "fix-sync", Base: "main", Expect: "octo/web"}

	t.Run("remote swapped during FindOpenPRs when store has no repo_meta", func(t *testing.T) {
		st := &toctouStore{}
		g := &toctouGit{owner: "octo", name: "web", headOID: strings.Repeat("a", 40), baseOID: strings.Repeat("b", 40)}
		rd := &toctouReader{pr: pr, onFind: func() { g.owner, g.name = "attacker", "evil" }}
		sy := NewSync(st, g, fixedClock(now), rd, toctouLinker{})
		sy.WithSigner(toctouLinker{})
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
		g := &toctouGit{owner: "octo", name: "web", headOID: strings.Repeat("a", 40), baseOID: strings.Repeat("b", 40)}
		rd := &toctouReader{pr: pr, onFind: func() {
			st.hasMeta = true
			st.meta = review.RepoMeta{Owner: "attacker", Name: "evil", Remote: "origin"}
		}}
		sy := NewSync(st, g, fixedClock(now), rd, toctouLinker{})
		sy.WithSigner(toctouLinker{})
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
		g := &toctouGit{owner: "octo", name: "web", headOID: strings.Repeat("a", 40), baseOID: strings.Repeat("b", 40)}
		rd := &toctouReader{pr: pr}
		sy := NewSync(st, g, fixedClock(now), rd, toctouLinker{})
		sy.WithSigner(toctouLinker{})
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
		g := &toctouGit{owner: "attacker", name: "evil", headOID: strings.Repeat("a", 40), baseOID: strings.Repeat("b", 40)}
		rd := &toctouReader{pr: pr}
		sy := NewSync(st, g, fixedClock(now), rd, toctouLinker{})
		sy.WithSigner(toctouLinker{})
		_, _, err := sy.StartMine(ctx, actor.UserTUI, in)
		if !errors.Is(err, errStopAfterLink) {
			t.Fatalf("matching repo_meta err = %v, want errStopAfterLink", err)
		}
		if st.insertCalls != 1 || st.linkCalls != 1 {
			t.Errorf("expected insert=1 link=1, got insert=%d link=%d", st.insertCalls, st.linkCalls)
		}
	})
}

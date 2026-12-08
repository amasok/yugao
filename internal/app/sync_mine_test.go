package app

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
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

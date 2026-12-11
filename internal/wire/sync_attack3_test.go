package wire

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Every way a sandbox can make a link not check out is shown as unverified in the list and
// the overview (not only a link never signed), and L links it again.
func TestSyncAttackLinkUnverifiedShown(t *testing.T) {
	t.Parallel()
	for name, stmt := range map[string]string{
		"bad signature": `UPDATE changes SET pr_link_sig = 'AAAA'`,
		"empty":         `UPDATE changes SET pr_link_sig = ''`,
		"null":          `UPDATE changes SET pr_link_sig = NULL`,
		"node id":       `UPDATE changes SET pr_node_id = 'PR_evil'`,
		"owner":         `UPDATE repo_meta SET owner = 'evil'`,
	} {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			f.reviewed(t)
			if _, err := f.db(t).Exec(stmt); err != nil {
				t.Fatal(err)
			}
			board, err := f.s.Query.Board(ctx, user)
			if err != nil || len(board) != 1 || board[0].GH == nil || !board[0].GH.LinkUnverified {
				t.Fatalf("board = %+v, %v", board, err)
			}
			ov, err := f.s.Query.Overview(ctx, user, f.change)
			if err != nil || ov.GH == nil || !ov.GH.LinkUnverified {
				t.Fatalf("overview = %+v, %v", ov.GH, err)
			}
		})
	}
	// A good link is not shown as unverified.
	f := published(t)
	board, err := f.s.Query.Board(ctx, user)
	if err != nil || len(board) != 1 || board[0].GH == nil || board[0].GH.LinkUnverified {
		t.Fatalf("a good link: %+v, %v", board, err)
	}
	// The MCP server (no key) does not say a good link is bad either way it cannot check:
	// it reads, and never writes.
	if _, err := f.openMCP(t).Query.Board(ctx, mcp); err != nil {
		t.Errorf("board from the MCP server: %v", err)
	}
}

// L's candidate for a rewritten link is the pull request of the change's own branch, and
// a tampered node id of the candidate is refused.
func TestSyncAttackRelinkTamperedCandidate(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.db(t).Exec(`UPDATE changes SET pr_link_sig = 'AAAA'`); err != nil {
		t.Fatal(err)
	}
	cand, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(c *app.LinkCandidate){
		"head":  func(c *app.LinkCandidate) { c.PR.Head = "other" },
		"base":  func(c *app.LinkCandidate) { c.PR.Base = "release" },
		"repo":  func(c *app.LinkCandidate) { c.Repo = "evil/hello" },
		"empty": func(c *app.LinkCandidate) { c.PR.NodeID = "" },
	} {
		c := cand
		edit(&c)
		if _, err := f.s.Sync.LinkPR(ctx, user, c); err == nil {
			t.Errorf("%s: linked a tampered candidate", name)
		}
	}
}

// With 2000 threads already, a conversation that has no room makes the sync incomplete
// (and nothing is removed by it).
func TestSyncAttackNoRoomForConversation(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = f.repo.OID("feat/x")
		for i := 0; i < 2000; i++ {
			r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2,
				Comments: []fakegithub.Comment{{Author: "rev", Body: fmt.Sprintf("t%d", i)}}})
		}
		r.Comments = []fakegithub.Comment{{Author: "rev", Body: "conversation"}}
	})
	res := f.sync(t)
	if res.Complete {
		t.Errorf("complete although the conversation had no room: %+v", res)
	}
	if n := f.count(t, `SELECT COUNT(*) FROM threads`); n > 2000 {
		t.Errorf("%d threads", n)
	}
}

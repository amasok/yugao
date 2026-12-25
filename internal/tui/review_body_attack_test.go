package tui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// #41: the review body on another person's pull request with an empty conversation, from
// the TUI: the conversation thread is there, the reply is written on it, and S shows it as
// the body.

// theirsEmpty makes pull request #2 of octocat (no comment on it) and starts it as the
// user's review. The TUI fixture has its own change on feat/x too.
func theirsEmpty(t *testing.T, f *pubFixture) string {
	t.Helper()
	f.repo.Git("push", "-q", f.bare, "main")
	f.repo.Git("push", "-q", "-f", f.bare, "feat/x:refs/pull/2/head")
	f.pulls.Add(fakegithub.PR{Number: 2, Head: "fix", Base: "main", Title: "Fix parser", Body: "直しました",
		AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
	head, base := f.repo.OID("feat/x"), f.repo.OID("main")
	f.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = head, base, "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
	c, _, err := f.tui.Sync.StartTheirs(context.Background(), actor.UserTUI, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	return string(c.ID)
}

func TestTheirsEmptyConversationBodyOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	r := start(t, f.syncOptions())
	r.waitFor("Fix parser")
	// Go to the pull request's row.
	r.key("j")
	r.key("enter")
	// The overview's own line, not the list's row or the "読み込み中…" frame (which shows
	// the keys too): t before the overview is read does nothing.
	r.waitFor("PR #2  作った人 octocat")
	r.waitFor("t コメント")
	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("(なし。e で書けます)")
	r.key("e")
	r.waitFor("GitHub に送る返信")
	r.typeText("全体として良いと思います")
	r.key("ctrl+s")
	r.waitFor("全体として良いと思います")
	r.waitFor("下書きを保存しました")
	r.key("q")
	r.waitFor("スレッド (1)")
	r.key("1") // the overview's tab (q on the comments' tab leaves the review screen)
	r.waitFor("t コメント")
	r.key("S")
	// The user's draft is in to begin with (design-send.md 2.2).
	r.waitFor("[✓] レビュー    コメント ・ 本文 1 行")
	r.waitFor("全体として良いと思います")
	r.yAgain()
	r.waitFor("送りました")
	ws := f.pulls.ReviewWrites()
	if len(ws) != 1 || ws[0].Body == "" || len(ws[0].Threads) != 0 {
		t.Fatalf("review writes = %+v (change %s)", ws, id)
	}
}

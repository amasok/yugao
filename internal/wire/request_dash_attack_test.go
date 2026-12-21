package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The requests to the agents on the dashboard's section 4 (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 3・4 章), through the real store and the cross-repo reading: the fake
// GitHub only, the user's own folders never.

// reqRows are the section-4 rows of kind DashRequest of the repositories rows.
func reqRows(repos []readmodel.CrossRepo, now time.Time) []readmodel.DashRow {
	for i := range repos {
		repos[i].ReadAt = now
	}
	var out []readmodel.DashRow
	for _, r := range readmodel.DashRows(repos, nil, nil, nil)[readmodel.DashApprovals] {
		if r.Kind == readmodel.DashRequest {
			out = append(out, r)
		}
	}
	return out
}

func (f *pubFixture) crossRepos(t *testing.T, cs *CrossServices) []readmodel.CrossRepo {
	t.Helper()
	repos, _, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return repos
}

// asked → taken → a draft tied to the request → done: section 4 shows the request with
// the proposal waiting; accepting it empties the count and the reply is in what the user
// is asked to send.
func TestAttackRequestEndToEndDashboard(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	line := f.lineThread(t)
	req, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Note: "短く"})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	now := time.Now()
	rows := reqRows(f.crossRepos(t, cs), now)
	if len(rows) != 1 || rows[0].Request.State != "queued" || rows[0].Request.Waiting != 0 || rows[0].Request.Threads != 1 ||
		rows[0].Request.Note != "短く" || rows[0].ChangeID != f.change {
		t.Fatalf("queued rows = %+v", rows)
	}
	if _, err := f.s.Review.Take(ctx, agent, req.ID); err != nil {
		t.Fatalf("take: %v", err)
	}
	if _, err := f.s.Review.DraftReplyFor(ctx, agent, line.ID, "2 にしました", "", req.ID); err != nil {
		t.Fatalf("draft for: %v", err)
	}
	if rows = reqRows(f.crossRepos(t, cs), now); len(rows) != 1 || rows[0].Request.State != "taken" || rows[0].Request.Waiting != 1 {
		t.Fatalf("taken rows = %+v", rows)
	}
	if _, err := f.s.Review.Finish(ctx, agent, app.FinishInput{Request: req.ID, Result: "done", Note: "返信案を 1 つ書いた\x1b[2J"}); err != nil {
		t.Fatalf("finish: %v", err)
	}
	rows = reqRows(f.crossRepos(t, cs), now)
	if len(rows) != 1 || rows[0].Request.State != "done" || rows[0].Request.Waiting != 1 || rows[0].Proposals != 1 {
		t.Fatalf("done rows = %+v", rows)
	}
	if strings.ContainsRune(rows[0].Request.ResultNote.String(), 0x1b) {
		t.Errorf("the agent's escape is in the read model: %q", rows[0].Request.ResultNote)
	}
	// A week later a done request with a proposal waiting is still there.
	if rows = reqRows(f.crossRepos(t, cs), now.Add(7*24*time.Hour)); len(rows) != 1 {
		t.Errorf("a request with a proposal waiting was dropped after a week: %d", len(rows))
	}
	if _, _, err := f.s.Review.RequestReview(ctx, agent, "", f.change, "返信案を書きました"); err != nil {
		t.Fatalf("request review: %v", err)
	}
	// Accept: nothing waits, and the reply is among those to send.
	if _, err := f.s.Review.AcceptSeen(ctx, user, line.ID, "2 にしました", 1); err != nil {
		t.Fatalf("accept: %v", err)
	}
	rows = reqRows(f.crossRepos(t, cs), now)
	if len(rows) != 1 || rows[0].Request.Waiting != 0 {
		t.Fatalf("after accept rows = %+v", rows)
	}
	// Done, nothing waiting, over 24 hours: it goes.
	if rows = reqRows(f.crossRepos(t, cs), now.Add(25*time.Hour)); len(rows) != 0 {
		t.Errorf("an old done request stays: %+v", rows)
	}
	pv := f.prepareRespond(t)
	found := false
	for _, r := range pv.Replies {
		if strings.Contains(string(r.Body), "2 にしました") {
			found = true
		}
	}
	if !found {
		t.Errorf("the accepted reply is not in the respond preview: %+v", pv.Replies)
	}
}

// A request from an agent is refused (the writer is the user's only), and so is one taken
// by the user; the same kind open twice is refused; a canceled one leaves section 4, is
// not taken, and its agent cannot finish it.
func TestAttackRequestWritersAndCancel(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	line := f.lineThread(t)
	if _, err := f.s.Review.Request(ctx, agent, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err == nil {
		t.Error("an agent (cli) asked the agents")
	}
	if _, err := f.s.Review.Request(ctx, mcp, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err == nil {
		t.Error("an agent (mcp) asked the agents")
	}
	req, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Take(ctx, user, req.ID); err == nil {
		t.Error("the user took a request")
	}
	_, err = f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("the same kind twice: %v", err)
	}
	if _, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "review"}); err == nil {
		t.Error("a review of one's own PR was queued")
	}
	// A fix makes its worktree in the repository's .worktrees/ (stage 11); canceled, the
	// worktree stays till it is thrown away, which an open one refuses.
	fix, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "fix", Threads: []string{line.ID}})
	if err != nil {
		t.Fatalf("a fix: %v", err)
	}
	sep := string(filepath.Separator)
	if !strings.Contains(fix.Worktree, sep+".worktrees"+sep+"yugao-fix-octo-hello-") {
		t.Fatalf("the fix's worktree = %q", fix.Worktree)
	}
	if fi, err := os.Lstat(filepath.Join(fix.Worktree, ".git")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("the fix's worktree is not made: %v", err)
	}
	if err := f.s.Review.DiscardFix(ctx, user, fix.ID); !errors.Is(err, review.ErrFixStillOpen) {
		t.Errorf("an open fix thrown away: %v", err)
	}
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Cancel(ctx, user, req.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := f.s.Review.Cancel(ctx, user, fix.ID); err != nil {
		t.Fatalf("cancel the fix: %v", err)
	}
	if _, err := os.Lstat(fix.Worktree); err != nil {
		t.Errorf("the canceled fix's worktree is gone: %v", err)
	}
	if err := f.s.Review.DiscardFix(ctx, user, fix.ID); err != nil {
		t.Errorf("throw the fix away: %v", err)
	}
	if _, err := os.Lstat(fix.Worktree); !os.IsNotExist(err) {
		t.Errorf("the fix's worktree stays after x: %v", err)
	}
	if rows := reqRows(f.crossRepos(t, cs), time.Now()); len(rows) != 0 {
		t.Errorf("a canceled request is on the dashboard: %+v", rows)
	}
	if _, err := f.s.Review.Take(ctx, agent, req.ID); err == nil {
		t.Error("a canceled request was taken")
	}
	if _, err := f.s.Review.Cancel(ctx, user, req.ID); !errors.Is(err, review.ErrRequestNotOpen) {
		t.Errorf("cancel twice: %v", err)
	}
	// It can be asked again.
	if _, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err != nil {
		t.Errorf("asking again after the cancel: %v", err)
	}
}

// A canceled request whose agent had taken it cannot be finished, and drafts tied to it
// are refused; what the agent wrote before stays a proposal the user may see.
func TestAttackRequestCanceledWhileTaken(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	line := f.lineThread(t)
	req, err := f.s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Take(ctx, agent, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Cancel(ctx, user, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.Finish(ctx, agent, app.FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestCanceled) {
		t.Errorf("finish after cancel: %v", err)
	}
	if _, err := f.s.Review.DraftReplyFor(ctx, agent, line.ID, "遅い返事", "", req.ID); err == nil {
		t.Error("a draft was tied to a canceled request")
	}
}

// Rows the store should not hold (the CHECKs off): a broken id, an unknown kind or state,
// escapes, direction changers and a huge text. The dashboard reads them without breaking
// and shows nothing unsafe.
func TestAttackRequestHostileRows(t *testing.T) {
	t.Parallel()
	f := handedOffMine(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	db := f.db(t)
	if _, err := db.Exec(`PRAGMA ignore_check_constraints = ON`); err != nil {
		t.Skip(err)
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	huge := strings.Repeat("あ\x1b[31m", 5000)
	ins := func(id, change, kind, state, note, result, threads string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, note, threads, head_oid, state, result_note, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, 'abc', ?, ?, 'user:tui', ?, ?)`, id, change, kind, note, threads, state, result, now, now); err != nil {
			t.Fatalf("insert %q: %v", id, err)
		}
	}
	ins("req_BADID\x1b[2J", f.change, "reply", "queued", "x", "", "[]")
	ins("req_01J00000000000000000000001", "chg_nonexistent", "reply", "queued", "x", "", "[]")
	ins("req_01J00000000000000000000002", f.change, "bogus\x1b]52;c;aGk=\x07", "queued", "x", "", "[]")
	ins("req_01J00000000000000000000003", f.change, "reply", "weird‮", "x", "", "[]")
	ins("req_01J00000000000000000000004", f.change, "review", "done", "一言\x1b[2J‮⁦", huge, "not json")
	ins("req_01J00000000000000000000005", f.change, "reply", "taken", huge, "", `{"a":1}`)
	ins("req_01J00000000000000000000006", f.change, "reply", "queued", "x", "", "[1e999, null]")
	repos := f.crossRepos(t, cs)
	rows := reqRows(repos, time.Now())
	if len(rows) == 0 || len(rows) > review.MaxCrossRequests {
		t.Fatalf("rows = %d", len(rows))
	}
	for _, r := range rows {
		q := r.Request
		if !review.ValidID(review.PrefixRequest, q.ID) {
			t.Errorf("a broken id is shown: %q", q.ID)
		}
		for _, s := range []string{q.Kind, q.State, q.Note.String(), q.ResultNote.String(), q.Title.String()} {
			if strings.ContainsAny(s, "\x1b‮⁦\a") {
				t.Errorf("unsafe text in %+v: %q", q.ID, s)
			}
		}
		if n := len([]rune(q.Note.String())); n > review.MaxCrossText+1 {
			t.Errorf("note of %d characters", n)
		}
		if n := len([]rune(q.ResultNote.String())); n > review.MaxCrossText+1 {
			t.Errorf("result note of %d characters", n)
		}
		switch q.Kind {
		case "reply", "fix", "review", "?":
		default:
			t.Errorf("kind %q", q.Kind)
		}
		switch q.State {
		case "queued", "taken", "done", "failed", "withdrawn", "canceled", "?":
		default:
			t.Errorf("state %q", q.State)
		}
		if q.Threads < 0 {
			t.Errorf("threads %d", q.Threads)
		}
	}
}

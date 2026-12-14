package wire

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on approval show (openspec/changes/archive/2026-12-07-approval-show design-output.md 4 章): what it
// must not write, not send, not show, and not believe.

func approvalJSON(t *testing.T, a readmodel.Approval) string {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A thread of GitHub's the agent was not given, and a reply of the user's to it: neither
// its text nor its writer is in the output; they are counted.
func TestApprovalAttackHiddenThreadsNotShown(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	f.viewerStarts()
	f.sync(t)
	line := f.lineThread(t)
	const secret = "SECRET-USER-DRAFT-9f3"
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, secret); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	if _, err := f.s.Review.SetResolveOnSend(ctx, user, line.ID, true); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// What the TUI would show, to know the setup is real.
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 || pv.Replies[0].Body != secret {
		t.Fatalf("setup: the TUI's replies = %+v, resolves %+v", pv.Replies, pv.Resolves)
	}
	a := showApproval(t, f.repo.Dir, "feat/x")
	out := approvalJSON(t, a)
	for _, leak := range []string{secret, viewerNote, "ci-bot", "coverage 80%", "直してください", "aGk=", "github:rev"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is in the output: %s", leak, out)
		}
	}
	s := screenOf(t, a, readmodel.ScreenRespond)
	if s.HiddenItems == nil || *s.HiddenItems < 1 {
		t.Errorf("hidden_items = %v, want the reply and the resolve counted", s.HiddenItems)
	}
	for _, x := range s.Sends {
		if x.Op == "reply_thread" || x.Op == "resolve_thread" {
			t.Errorf("a hidden thread's operation is shown: %+v", x)
		}
	}
	// Whatever the output names of "rev" (a reviewer to ask again) is the one place a
	// login of a hidden thread could come out.
	if strings.Contains(out, `"rev"`) && !strings.Contains(out, "reviewers") {
		t.Errorf("rev's login is in the output: %s", out)
	}
}

// Showing writes nothing, asks GitHub nothing, whichever screens the change has.
func TestApprovalAttackWritesAndAsksNothing(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	git := f.repo.Dir + "/.git"
	f.quiesce(t)
	before := fileSums(t, git)
	fk := len(f.fake.Queries())
	for i := range 3 {
		a := showApproval(t, f.repo.Dir, "feat/x")
		if a.Status != readmodel.ApprovalOK || len(a.Screens) != 2 {
			t.Fatalf("round %d: %+v", i, a)
		}
	}
	if got := fileSums(t, git); got != before {
		t.Errorf(".git changed:\nbefore %s\nafter  %s", before, got)
	}
	if got := len(f.fake.Queries()); got != fk {
		t.Errorf("%d requests reached the fake GitHub", got-fk)
	}
}

// rewrite runs SQL on the store as a sandboxed agent could.
func (f *pubFixture) rewrite(t *testing.T, q string, args ...any) {
	t.Helper()
	f.quiesce(t)
	db := f.rawDB(t)
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	db.Close()
}

// A body of 900 KiB, controls and bidi in the title: washed, cut, and the whole within
// 512 KiB.
func TestApprovalAttackHugeAndHostileText(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.rewrite(t, `UPDATE changes SET title = ?, body = ? WHERE id = ?`,
		"t\x1b]52;c;aGk=\x07‮evil‬\x00\r", strings.Repeat("あ\x1b[31m<", 100<<10)[:900<<10], f.change)
	// 1 MiB is the store's read bound: stay under it here.
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Status != readmodel.ApprovalOK {
		t.Fatalf("status = %s %s", a.Status, a.Reason)
	}
	out := approvalJSON(t, a)
	if len(out) > readmodel.MaxApprovalOutput {
		t.Errorf("output is %d bytes", len(out))
	}
	s := screenOf(t, a, readmodel.ScreenPublish)
	create := sendOf(s, "create_pr")
	if create == nil || create.Text == nil || !create.Text.Truncated || create.Text.Bytes < 800<<10 || len(create.Text.Body) > readmodel.MaxApprovalPRBody {
		t.Fatalf("create = %+v", create)
	}
	for _, bad := range []string{"\x1b", "‮", "‬", "\x00", "\r", "\x07"} {
		if strings.Contains(create.Text.Title.String(), bad) || strings.Contains(create.Text.Body.String(), bad) {
			t.Errorf("%q survived: %q", bad, create.Text.Title)
		}
	}
}

// A value over what the store is read at: unreadable, not a crash and not a partial
// output.
func TestApprovalAttackOverMiBIsUnreadable(t *testing.T) {
	t.Parallel()
	for _, col := range []string{"body", "title"} {
		t.Run(col, func(t *testing.T) {
			f := newPubFixture(t)
			f.rewrite(t, `UPDATE changes SET `+col+` = (SELECT replace(hex(zeroblob(700000)), '0', 'a')) WHERE id = ?`, f.change)
			a := showApproval(t, f.repo.Dir, "feat/x")
			if a.Status != readmodel.ApprovalUnreadable || a.Reason == "" || len(a.Screens) != 0 {
				t.Fatalf("approval = %+v", a)
			}
			if strings.Contains(approvalJSON(t, a), "aaaaaaaaaaaaaaaa") {
				t.Error("the value is in the output")
			}
		})
	}
}

// manyCommits is TestApprovalAttackManyCommits's 150 commits: what many.txt holds in each,
// and each message (the first with a long subject and an escape).
func manyCommits() (contents, msgs []string) {
	for i := range 150 {
		msg := fmt.Sprintf("c%d ", i)
		if i == 0 {
			msg += strings.Repeat("長", 5000) + "\x1b[2J"
		}
		contents = append(contents, fmt.Sprintf("%d\n", i))
		msgs = append(msgs, msg)
	}
	return contents, msgs
}

// commitAll makes on the branch checked out in r one commit for each msgs[i] whose file at
// path holds contents[i], by one git fast-import: the same commits as r.Write and r.Commit
// for each (one-line messages, as git commit leaves them: trailing blanks taken off; the
// identity and date of gitfixture's environment), without starting git twice per commit.
func commitAll(t *testing.T, r *gitfixture.Repo, path string, contents, msgs []string) {
	t.Helper()
	branch := strings.TrimSpace(r.Git("symbolic-ref", "-q", "HEAD"))
	ident := strings.TrimSpace(r.Git("var", "GIT_COMMITTER_IDENT"))
	var stream strings.Builder
	for i, msg := range msgs {
		if strings.Contains(msg, "\n") {
			t.Fatalf("commitAll takes one-line messages: %q", msg)
		}
		msg = strings.TrimRight(msg, " \t") + "\n"
		fmt.Fprintf(&stream, "commit %s\nauthor %s\ncommitter %s\ndata %d\n%s", branch, ident, ident, len(msg), msg)
		if i == 0 {
			fmt.Fprintf(&stream, "from %s^0\n", branch)
		}
		fmt.Fprintf(&stream, "M 100644 inline %s\ndata %d\n%s\n", path, len(contents[i]), contents[i])
	}
	imp := exec.Command("git", "-C", r.Dir, "fast-import", "--quiet")
	imp.Stdin = strings.NewReader(stream.String())
	if out, err := imp.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import: %v\n%s", err, out)
	}
	// The work tree and the index as after the last commit.
	r.Git("reset", "-q", "--hard")
}

// commitAll makes the same commits as Write and Commit one by one.
func TestCommitAllIsWriteAndCommit(t *testing.T) {
	t.Parallel()
	contents, msgs := manyCommits()
	contents, msgs = contents[:5], msgs[:5]
	one, all := gitfixture.New(t), gitfixture.New(t)
	for i := range msgs {
		one.Write("many.txt", contents[i])
		one.Commit(msgs[i])
	}
	commitAll(t, all, "many.txt", contents, msgs)
	if one.Head() != all.Head() {
		t.Errorf("head %s, want %s:\n%s", all.Head(), one.Head(), all.Git("log", "--format=raw", "-2"))
	}
	if st := all.Git("status", "--porcelain"); st != "" {
		t.Errorf("work tree after commitAll: %s", st)
	}
}

// 150 commits and a long subject: at most 100 shown, the rest counted.
func TestApprovalAttackManyCommits(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	contents, msgs := manyCommits()
	commitAll(t, f.repo, "many.txt", contents, msgs)
	a := showApproval(t, f.repo.Dir, "feat/x")
	s := screenOf(t, a, readmodel.ScreenPublish)
	if s.Push == nil || len(s.Push.Commits) > readmodel.MaxApprovalCommits || s.Push.MoreCommits < 50 {
		t.Fatalf("push = %+v", s.Push)
	}
	out := approvalJSON(t, a)
	if len(out) > readmodel.MaxApprovalOutput || strings.Contains(out, "\\u001b") {
		t.Errorf("output %d bytes, escape in it: %v", len(out), strings.Contains(out, "\\u001b"))
	}
}

// outboxCopy writes a forged approval: a copy of the latest approval's rows, with a new
// approval id and no valid signature, and anything fn changes in the copy.
func (f *pubFixture) forgeApproval(t *testing.T, set string) {
	t.Helper()
	f.quiesce(t)
	db := f.rawDB(t)
	rows, err := db.Query(`SELECT name FROM pragma_table_info('outbox')`)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		cols = append(cols, n)
	}
	rows.Close()
	list := strings.Join(cols, ",")
	sel := make([]string, len(cols))
	for i, c := range cols {
		switch c {
		case "id":
			sel[i] = `id || '-forged'`
		case "approval_id":
			sel[i] = `'forged-approval'`
		case "signature":
			sel[i] = `'deadbeef'`
		case "created_at", "updated_at", "approved_at":
			sel[i] = `'2999-01-01T00:00:00Z'`
		default:
			sel[i] = c
		}
	}
	q := fmt.Sprintf(`INSERT INTO outbox (%s) SELECT %s FROM outbox`, list, strings.Join(sel, ","))
	if _, err := db.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if set != "" {
		if _, err := db.Exec(`UPDATE outbox SET ` + set + ` WHERE approval_id = 'forged-approval'`); err != nil {
			t.Fatalf("%s: %v", set, err)
		}
	}
	db.Close()
}

// A row written from elsewhere is shown as a record, never as checked.
func TestApprovalAttackForgedRowsAreNotChecked(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.forgeApproval(t, `payload = json_set(payload, '$.push_url', 'https://x:ghp_forged@evil.example/o/r.git')`)
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Status != readmodel.ApprovalOK || a.Recorded == nil {
		t.Fatalf("approval = %+v", a)
	}
	r := a.Recorded
	if r.SignatureChecked || len(r.Ops) == 0 || len(r.Fingerprint) != 64 {
		t.Errorf("recorded = %+v", r)
	}
	out := approvalJSON(t, a)
	for _, leak := range []string{"deadbeef", "ghp_forged", `"signature":"`} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is in the output", leak)
		}
	}
	if !strings.Contains(out, `"signature_checked":false`) {
		t.Errorf("signature_checked:false is not in the output: %s", out)
	}
}

// Unknown kinds, states and writers in the rows come out as values the contract names or
// are left out; control characters never reach the output.
func TestApprovalAttackUnknownKindsInRecorded(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.forgeApproval(t, "target = 'T\x1b[2J', viewer_login = 'v\x1b]0;x\x07'")
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Status == readmodel.ApprovalOK && a.Recorded != nil {
		out := approvalJSON(t, a)
		if strings.Contains(out, "\x1b") || strings.Contains(out, "\\u001b") || strings.Contains(out, "\\u0007") {
			t.Errorf("a control character is in the output: %s", out)
		}
		for _, o := range a.Recorded.Ops {
			if strings.Contains(o.Op, "evil") {
				t.Errorf("an unknown value is passed on: %+v", o)
			}
		}
	}
}

// The screens' opening is the TUI's: the screen to respond and to merge open when the
// TUI's Prepare gives a preview, and not when it refuses.
func TestApprovalAttackRespondMergeParityWithTUI(t *testing.T) {
	t.Parallel()
	type tc struct {
		name  string
		setup func(t *testing.T) *pubFixture
	}
	for _, c := range []tc{
		{"reviewed", func(t *testing.T) *pubFixture { f := published(t); f.reviewed(t); f.sync(t); return f }},
		{"fixed and picked", func(t *testing.T) *pubFixture { f, _, _ := fixed(t); f.sync(t); return f }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := c.setup(t)
			_, rerr := f.s.Publish.PrepareRespond(ctx, user, f.change, false)
			_, merr := f.s.Publish.PrepareMerge(ctx, user, f.change)
			mergeOpens := merr == nil
			a := showApproval(t, f.repo.Dir, "feat/x")
			if got := screenOf(t, a, readmodel.ScreenRespond).Opens; got != (rerr == nil) {
				t.Errorf("respond: opens %v, the TUI's error %v", got, rerr)
			}
			if got := screenOf(t, a, readmodel.ScreenMerge).Opens; got != mergeOpens {
				t.Errorf("merge: opens %v, the TUI's error %v", got, merr)
			}
		})
	}
}

// Another person's pull request: the screen to review opens as the TUI's does, and not
// once the author pushed (the TUI refuses with a head that moved).
func TestApprovalAttackReviewParityWithTUI(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	giveTheirs(t, w, string(c.ID))
	if _, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: string(c.ID), Path: "b.go", Line: 1, Body: "名前が分かりにくい"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Sync.SyncPR(ctx, user, string(c.ID), app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	check := func(label string) {
		t.Helper()
		_, err := w.s.Publish.PrepareReview(ctx, user, string(c.ID), false)
		a := showApproval(t, w.repo.Dir, string(c.ID))
		if a.Status != readmodel.ApprovalOK || len(a.Screens) != 1 || a.Screens[0].Kind != readmodel.ScreenReview {
			t.Fatalf("%s: approval = %+v", label, a)
		}
		if got := a.Screens[0].Opens; got != (err == nil) {
			t.Errorf("%s: opens %v, the TUI's error %v (why %v)", label, got, err, a.Screens[0].WhyNot)
		}
	}
	check("as it is")
	// The author pushes again: GitHub's head is not the one read.
	head := w.commit(t, "b.go", "parser2\n", "More")
	w.answer(t, head)
	check("pushed")
}

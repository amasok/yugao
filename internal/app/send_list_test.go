package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The list of what to send (openspec/changes/archive/2026-12-26-send-all design.md 2・3 章), on the hub's fake
// GitHub and the real store.

func (f *sendFix) sendList(t *testing.T) readmodel.SendList {
	t.Helper()
	l, err := f.publish.SendList(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatalf("the list: %v", err)
	}
	return l
}

// listRows writes l's rows: the kind, x when it is picked, ? when it was not seen, ! when it
// cannot be, and how its last approval stands.
func listRows(l readmodel.SendList) string {
	var out []string
	for _, r := range l.Rows {
		s := string(r.Kind)
		if r.Picked {
			s += "x"
		}
		if !r.AllSeen() {
			s += "?"
		}
		if r.Why != nil {
			s += "!"
		}
		if r.Op != nil {
			s += "(" + r.Op.State + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func rowOf(t *testing.T, l readmodel.SendList, k readmodel.SendKind) readmodel.SendRow {
	t.Helper()
	for _, r := range l.Rows {
		if r.Kind == k {
			return r
		}
	}
	t.Fatalf("no %s row in %q (why %v, sending %+v)", k, listRows(l), l.Why, l.Sending)
	return readmodel.SendRow{}
}

// sawRow records that the user saw row r as the list showed it.
func (f *sendFix) sawRow(t *testing.T, r readmodel.SendRow) {
	t.Helper()
	ctx := context.Background()
	if r.Item != "" {
		if err := f.review.MarkSendSeen(ctx, pubUser, f.change, r.Item, r.Digest); err != nil {
			t.Fatalf("seen %s: %v", r.Key, err)
		}
	}
	if r.RunsDigest != "" {
		if err := f.review.MarkSendSeen(ctx, pubUser, f.change, review.SendPushRuns, r.RunsDigest); err != nil {
			t.Fatalf("seen what runs: %v", err)
		}
	}
}

// screensOf are the screens of what l picked, as the TUI hands them over.
func screensOf(l readmodel.SendList) SendSelection {
	return SendSelection{Screens: l.Screens(), GroupID: l.Group, GroupRev: l.GroupRev}
}

// Everything is one list in the order it goes; what the agent wrote is out until it was
// seen as it is, with the digest the list gives; then one y sends all of it.
func TestSendListAll(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allThree(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
	l := f.sendList(t)
	if got := listRows(l); !strings.HasPrefix(got, "push? edit? reply") || !strings.HasSuffix(got, "artifact?") {
		t.Fatalf("rows = %s", got)
	}
	if r := rowOf(t, l, readmodel.SendRowReply); !r.NeedsPush || r.Picked || !r.Seen {
		t.Errorf("the reply that links to the fix not pushed = %+v", r)
	}
	if !rowOf(t, l, readmodel.SendRowEdit).Agent || l.Viewer == "" || l.Base != "main" {
		t.Errorf("list = %+v", l)
	}
	for _, r := range l.Rows {
		f.sawRow(t, r)
	}
	l = f.sendList(t)
	for _, r := range l.Rows {
		if r.Kind != readmodel.SendRowRequest && (!r.Picked || !r.AllSeen()) {
			t.Errorf("%s is not picked once seen", r.Key)
		}
	}
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
		t.Fatalf("one y: %v", err)
	}
	during := f.sendList(t)
	if done, all := during.Sending.Count(); !during.Sending.Active || done != 0 || all < 4 || len(during.Rows) != 0 {
		t.Errorf("while sending = %+v", during)
	}
	f.send(t)
	if l = f.sendList(t); l.Sending.Active || strings.Contains(listRows(l), "push") || strings.Contains(listRows(l), "artifact") {
		t.Errorf("after = %s", listRows(l))
	}
}

// The diff of a push is from GitHub's head to the one here, for the user alone; when either
// is another by then, it is not given as if it were what is sent.
func TestPushDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, fix := fixed(t)
	f.hgit.setDiff(fix, anchor.File{Path: "sent.go", Status: anchor.Modified})
	pv := f.sendList(t).Respond
	from, to := pv.GitHubOID, pv.LocalOID
	if to != fix || from == to {
		t.Fatalf("the push is %s → %s, the fix %s", from, to, fix)
	}
	d, err := f.publish.PushDiff(ctx, pubUser, f.change, from, to)
	if err != nil || d.BaseOID != from || d.HeadOID != to || len(d.Files) != 1 || d.Files[0].Path.String() != "sent.go" {
		t.Fatalf("diff = %+v, %v", d, err)
	}
	for _, by := range []actor.Actor{pubAgent, actor.UserAuto} {
		if _, err := f.publish.PushDiff(ctx, by, f.change, from, to); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s = %v", by, err)
		}
	}
	other := strings.Repeat("a", len(to))
	for _, x := range [][2]string{{other, to}, {from, other}, {to, from}} {
		if _, err := f.publish.PushDiff(ctx, pubUser, f.change, x[0], x[1]); !errors.Is(err, ErrChanged) {
			t.Errorf("%v = %v", x, err)
		}
	}
	f.git.commit("feat/x", "more", line.ID)
	f.sendList(t) // (the store has the new head)
	if _, err := f.publish.PushDiff(ctx, pubUser, f.change, from, to); !errors.Is(err, ErrChanged) {
		t.Errorf("committed since = %v", err)
	}
}

// The base the list says is GitHub's, where it all goes, also while the change here is on
// another.
func TestSendListBaseIsGitHubs(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.hub.edit(1, func(p *hubPR) { p.base = "release" })
	if l := f.sendList(t); l.Base != "release" || l.Head != "feat/x" {
		t.Errorf("%s → %s", l.Head, l.Base)
	}
}

// Stacked on the pending review, what the user chose is counted, not the review it is made
// with.
func TestSendProgressPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	l := f.sendList(t)
	for _, r := range l.Rows {
		f.sawRow(t, r)
	}
	l = f.sendList(t)
	l.Respond.SendMode = readmodel.SendPending
	if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
		t.Fatal(err)
	}
	p, err := f.publish.SendProgress(ctx, pubUser, f.change)
	if err != nil || !p.Active {
		t.Fatalf("progress = %+v, %v", p, err)
	}
	for _, o := range p.Ops {
		if o.Asks == string(outbox.KindPendingReview) {
			t.Errorf("the review is counted: %+v", p.Ops)
		}
	}
	f.send(t)
	if p, err = f.publish.SendProgress(ctx, pubUser, f.change); err != nil || p.Active {
		t.Fatalf("after = %+v, %v", p, err)
	}
	if done, all := p.Count(); done == 0 || done != all {
		t.Errorf("%d of %d", done, all)
	}
}

// GitHub is read once for the list, however many kinds it has.
func TestSendListReadsOnce(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	before := f.hub.reads
	f.sendList(t)
	if n := f.hub.reads - before; n != 1 {
		t.Errorf("the pull request was read %d times, want 1", n)
	}
}

// What was seen and written again is not seen, and is out.
func TestSendListWrittenAgain(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.sawRow(t, rowOf(t, f.sendList(t), readmodel.SendRowEdit))
	old := rowOf(t, f.sendList(t), readmodel.SendRowEdit)
	if !old.Picked {
		t.Fatalf("seen = %+v", old)
	}
	f.propose(t, pubAgent, ptr("newer title"), nil)
	if r := rowOf(t, f.sendList(t), readmodel.SendRowEdit); r.Picked || r.Seen {
		t.Errorf("written again = %+v", r)
	}
	if err := f.review.MarkSendSeen(context.Background(), pubUser, f.change, old.Item, old.Digest); !errors.Is(err, ErrChanged) {
		t.Errorf("recording the old one = %v, want ErrChanged", err)
	}
}

// Who the agent recommends: picked unless the pull request is a draft, nor when a thread of
// theirs would be left.
func TestSendListRecommended(t *testing.T) {
	t.Parallel()
	for _, draft := range []bool{false, true} {
		t.Run(fmt.Sprint(draft), func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.published(t)
			f.hub.edit(1, func(p *hubPR) { p.draft = draft })
			f.hub.knows("octocat")
			if _, err := f.review.ProposeReviewers(context.Background(), pubAgent, f.change, []string{"octocat"}); err != nil {
				t.Fatal(err)
			}
			l := f.sendList(t)
			r := rowOf(t, l, readmodel.SendRowRequest)
			if r.Name != "octocat" || !r.Agent || r.Picked == draft {
				t.Errorf("draft %v: %+v", draft, r)
			}
			if l.Respond.Reviewers[r.At].Selected != r.Picked {
				t.Error("the screen is not as the row")
			}
		})
	}
}

// Refused by GitHub, a reply stays picked with why; given up, the mark goes and the draft
// stays.
func TestSendListLeft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := oneY(t)
	no := refused("422")
	f.hub.fail("AddThreadReply", &no)
	f.send(t)
	l := f.sendList(t)
	r := rowOf(t, l, readmodel.SendRowReply)
	if r.Op == nil || r.Op.State != string(outbox.Failed) || r.Op.Message == "" {
		t.Fatalf("refused = %+v (%s)", r, listRows(l))
	}
	if n, err := f.publish.StopSending(ctx, pubUser, f.change, r.Op.ID); err != nil || n != 2 { // with its resolve
		t.Fatalf("give up = %d, %v", n, err)
	}
	if again := rowOf(t, f.sendList(t), readmodel.SendRowReply); again.Op != nil {
		t.Errorf("given up = %+v", again.Op)
	}
	if _, err := f.publish.StopSending(ctx, pubUser, f.change, r.Op.ID); !errors.Is(err, ErrNothingToDiscard) {
		t.Errorf("twice = %v", err)
	}
}

// Waiting with GitHub away: the list opens on what is here, and giving one up gives up all
// of its y; with nothing left it does not open.
func TestSendListAway(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := oneY(t)
	l := f.sendList(t)
	if !l.Sending.Active || len(l.Sending.Ops) != len(inOneY) {
		t.Fatalf("waiting = %+v", l.Sending)
	}
	for _, by := range []actor.Actor{pubAgent, actor.UserAuto} {
		if _, err := f.publish.StopSending(ctx, by, f.change, l.Sending.Ops[0].ID); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s = %v", by, err)
		}
	}
	n, err := f.publish.StopSending(ctx, pubUser, f.change, l.Sending.Ops[3].ID)
	if err != nil || n != len(inOneY) {
		t.Fatalf("give up = %d, %v", n, err)
	}
	if r := f.send(t); r.Sent != 0 || f.wroteAll() != "" {
		t.Errorf("sent %+v, %s", r, f.wroteAll())
	}
	f.hub.readErr = outbox.ErrOffline
	if _, err := f.publish.SendList(ctx, pubUser, f.change); err == nil {
		t.Error("the list opened with GitHub away and nothing left")
	}
}

// countsOf are f's change's numbers for the dashboard.
func (f *sendFix) countsOf(t *testing.T) readmodel.SendCounts {
	t.Helper()
	var out map[string]readmodel.SendCounts
	if err := f.publish.store.View(context.Background(), func(tx ReadTx) error {
		out = SendCounts(tx, []string{f.change, "chg_none", ""}, true)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	n, ok := out[f.change]
	if !ok || len(out) != 1 {
		t.Fatalf("counts = %+v", out)
	}
	return n
}

// The dashboard's numbers are the tabs', by kind in the list's order, with whether there is
// only the merge left; a change that is not there has none.
func TestSendCountsByKind(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	n := f.countsOf(t)
	var kinds []readmodel.SendKind
	rows, unseen := 0, 0
	for _, k := range n.Kinds {
		kinds = append(kinds, k.Kind)
		rows, unseen = rows+k.N, unseen+k.Unseen
	}
	if want := []readmodel.SendKind{readmodel.SendRowPush, readmodel.SendRowEdit, readmodel.SendRowReply,
		readmodel.SendRowRequest, readmodel.SendRowArtifact}; !slices.Equal(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
	if rows != n.Rows || unseen != n.Unseen || n.Unseen != 2 || n.OnlyMerge() {
		t.Errorf("counts = %+v", n)
	}
	f = mergeable(t)
	f.syncPR(t)
	if n := f.countsOf(t); !n.Merge || !n.OnlyMerge() {
		t.Errorf("only to merge: %+v", n)
	}
	f.propose(t, pubAgent, ptr("new title"), nil)
	if n := f.countsOf(t); !n.Merge || n.OnlyMerge() || n.Rows != 1 {
		t.Errorf("to merge, and a rewrite: %+v", n)
	}
}

// The tabs' number, from the store alone, is the rows of the list.
func TestSendCount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allThree(t)
	l := f.sendList(t)
	count := func() readmodel.SendCount {
		t.Helper()
		ov, err := f.query.Overview(ctx, pubUser, f.change)
		if err != nil {
			t.Fatal(err)
		}
		return ov.ToSend
	}
	if n := count(); n.Rows != len(l.Rows) || n.Unseen != 2 { // (the push is not looked at)
		t.Errorf("count = %+v, rows %s", n, listRows(l))
	}
	f.sawRow(t, rowOf(t, l, readmodel.SendRowEdit))
	if n := count(); n.Unseen != 1 {
		t.Errorf("count = %+v", n)
	}
	if ov, _ := f.query.Overview(ctx, pubAgent, f.change); ov.ToSend != (readmodel.SendCount{}) {
		t.Errorf("an agent is told %+v", ov.ToSend)
	}
	if msg := i18n.Message(i18n.En, ErrOnlyLeft); !strings.Contains(msg, "x") {
		t.Errorf("message = %q", msg)
	}
}

package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen of a rewrite of the pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit
// design-ui.md 1 章), on fakes of the use cases: E opens it, e writes the proposal as the
// user's, x discards it, y approves what it shows; when it does not open it says why and,
// when GitHub changed after the proposal, e writes it again on GitHub's text.

// fakeRewriter is Options.Publish's rewrite: PrepareEdit gives pv (or err), ApproveEdit
// records what it was given.
type fakeRewriter struct {
	Publisher
	mu       sync.Mutex
	pv       readmodel.EditPreview
	err      error
	prepared []actor.Actor
	approved []readmodel.EditPreview
}

func (f *fakeRewriter) PrepareEdit(_ context.Context, by actor.Actor, id string) (readmodel.EditPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepared = append(f.prepared, by)
	return f.pv, f.err
}

func (f *fakeRewriter) ApproveEdit(_ context.Context, by actor.Actor, pv readmodel.EditPreview) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if by != me {
		return nil, actor.ErrUserOnly
	}
	f.approved = append(f.approved, pv)
	return nil, nil
}

// fakeProposals is Options.Review's proposal: what SaveDescription and DiscardEdit were
// given.
type fakeProposals struct {
	Threads
	mu        sync.Mutex
	by        []actor.Actor
	titles    []*string
	bodies    []*string
	discarded []actor.Actor
	lanes     []review.Lane
	shown     []app.TextsShown
}

// The input of a pull request's title and body says on saving what branches it was opened
// on, whatever the screen has since.
func TestDescriptionSaysWhatWasShown(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(&fakeRewriter{pv: editPV()}, rv)
	ps := &pubView{pv: readmodel.PublishPreview{ChangeID: "c1", Base: "main", Head: "feat/x", Title: "T", Body: "B"}}
	ps.openDescription(m)
	ps.pv.Base = "release"
	cmd := m.save()
	if cmd == nil {
		t.Fatalf("no write: %q", m.status)
	}
	cmd()
	if len(rv.shown) != 1 || rv.shown[0] != (app.TextsShown{Base: "main", Head: "feat/x"}) {
		t.Errorf("shown = %+v", rv.shown)
	}
}

func (f *fakeProposals) SaveDescription(_ context.Context, by actor.Actor, lane review.Lane, _ string, title, body *string, shown app.TextsShown) (review.Change, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shown = append(f.shown, shown)
	f.by, f.titles, f.bodies = append(f.by, by), append(f.titles, title), append(f.bodies, body)
	f.lanes = append(f.lanes, lane)
	return review.Change{}, nil
}

func (f *fakeProposals) DiscardEdit(_ context.Context, by actor.Actor, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.discarded = append(f.discarded, by)
	return nil
}

var editAt = time.Date(2026, 12, 14, 10, 31, 0, 0, time.UTC)

func editPV() readmodel.EditPreview {
	before := "Why: uploads fail on a transient 503.\n\nRefs: https://app.asana.com/0/1/2\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	after := "Why: uploads fail on a transient 503.\n\nRefs: https://app.asana.com/0/1/2\nRefs: https://app.asana.com/0/1/3\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	lines, added, removed := app.EditDiff(before, after)
	return readmodel.EditPreview{ChangeID: "c1", Repo: "acme/api", Owner: "acme", Name: "api", Number: 42, PRNodeID: "PR_1",
		Viewer: "octocat", ViewerID: "U_1", ReadAt: editAt, HasProposal: true, ProposedBy: "agent:mcp:claude-code",
		ProposerKind: "agent", ProposedAt: editAt, BeforeTitle: "Retry the upload on a 503", AfterTitle: "Retry the upload on a 503",
		SetBody: true, BeforeBody: termsafe.TextOf(before), AfterBody: termsafe.TextOf(after), BodyDiff: lines, Added: added,
		Removed: removed, Markers: 1, Warnings: []termsafe.Text{}}
}

func editModel(pub *fakeRewriter, rv *fakeProposals) *Model {
	m := &Model{ctx: context.Background(), width: 100, height: 40, oview: newOverviewView()}
	m.stack = []view{m.oview}
	m.opt.Publish, m.opt.Review = pub, rv
	m.opt.Now = func() time.Time { return editAt.Add(3 * time.Minute) }
	m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "c1", State: "published"},
		PRNumber: 42}}
	m.changeID = "c1"
	return m
}

// openEdit opens the rewrite of an agent's group, which has the screen still (from the
// overview, E goes to what is to be sent), and hands it what PrepareEdit gave.
func openEdit(t *testing.T, m *Model) {
	t.Helper()
	m.fromGroup = true
	cmd := m.oview.key(m, "E")
	m.fromGroup = false
	if cmd == nil {
		t.Fatalf("E made no command: %q", m.status)
	}
	msg, ok := cmd().(confirmReadMsg)
	if !ok {
		t.Fatal("E did not read the screen")
	}
	m.gotConfirmRead(msg)
}

func editOf(m *Model) *editView { return viewOf[*editView](m) }

func TestEditScreenOpensOnE(t *testing.T) {
	t.Parallel()
	pub := &fakeRewriter{pv: editPV()}
	m := editModel(pub, &fakeProposals{})
	openEdit(t, m)
	ev := editOf(m)
	if ev == nil || ev.blocked != nil {
		t.Fatalf("the screen did not open: %q", m.status)
	}
	if len(pub.prepared) != 1 || pub.prepared[0] != me {
		t.Errorf("prepared by %v", pub.prepared)
	}
	text := strings.Join(ev.all(m, 100), "\n")
	for _, want := range []string{"agent:mcp:claude-code", "@octocat", "(変えない) Retry the upload on a 503", "+1 −0 行",
		"+ Refs: https://app.asana.com/0/1/3", "yugao の印 1 つを引き継ぎます"} {
		if !strings.Contains(text, want) {
			t.Errorf("the screen lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(ev.title(m), "acme/api #42") {
		t.Errorf("title = %q", ev.title(m))
	}
	// d: the after whole, as its lines (the marker too: nothing hidden).
	ev.key(m, "d")
	if text := strings.Join(ev.all(m, 100), "\n"); !strings.Contains(text, "<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->") {
		t.Errorf("the whole after lacks the marker:\n%s", text)
	}
}

// A title is shown whole, wrapped (y approves all of it): its end is on a narrow screen.
func TestEditTitleShownWhole(t *testing.T) {
	t.Parallel()
	pv := editPV()
	pv.SetTitle, pv.AfterTitle = true, termsafe.TextOf(strings.Repeat("あ", 190)+" TAIL-OF-THE-TITLE")
	m := editModel(&fakeRewriter{pv: pv}, &fakeProposals{})
	openEdit(t, m)
	if text := strings.Join(editOf(m).all(m, 60), ""); !strings.Contains(text, "TAIL-OF-THE-TITLE") {
		t.Errorf("the title's end is not shown:\n%s", text)
	}
}

// E opens the screen only for one's own published change.
func TestEditKeyOnlyOnPublished(t *testing.T) {
	t.Parallel()
	pub := &fakeRewriter{pv: editPV()}
	m := editModel(pub, &fakeProposals{})
	m.ov.State = "open"
	if cmd := m.oview.key(m, "E"); cmd != nil {
		t.Error("E on an open change read the screen")
	}
	if !strings.Contains(m.status, "PR を出した後の自分の変更だけ") {
		t.Errorf("status = %q", m.status)
	}
	m.ov.State, m.ov.Role = "published", "theirs"
	if cmd := m.oview.key(m, "E"); cmd != nil {
		t.Error("E on another person's pull request read the screen")
	}
	if len(pub.prepared) != 0 {
		t.Errorf("prepared %v", pub.prepared)
	}
}

// e writes the proposal as the user's: the title back to GitHub's is left out, the body
// sent; the screen is read again, and y waits for it.
func TestEditWritesTheUsersProposal(t *testing.T) {
	t.Parallel()
	pub, rv := &fakeRewriter{pv: editPV()}, &fakeProposals{}
	m := editModel(pub, rv)
	openEdit(t, m)
	editOf(m).key(m, "e")
	if m.input == nil || m.input.kind != inPREdit {
		t.Fatal("e opened no input")
	}
	if !strings.HasPrefix(m.input.initial, "Retry the upload on a 503\n\n") || strings.Contains(m.input.initial, "yugao:op=") {
		t.Errorf("initial = %q (the markers are not the user's to write)", m.input.initial)
	}
	m.input.setText(m.input.initial + "\nMore.")
	cmd := m.save()
	if cmd == nil {
		t.Fatalf("save made no command: %q", m.status)
	}
	done := cmd().(doneMsg)
	if len(rv.by) != 1 || rv.by[0] != me {
		t.Fatalf("written by %v", rv.by)
	}
	if pv := editPV(); rv.shown[0] != (app.TextsShown{Title: pv.BeforeTitle.String(), Body: review.CanonBody(pv.BeforeBody.String())}) {
		t.Errorf("shown = %+v, want GitHub's", rv.shown[0])
	}
	if rv.titles[0] != nil {
		t.Errorf("the title, GitHub's, was written: %q", *rv.titles[0])
	}
	if rv.bodies[0] == nil || !strings.HasSuffix(*rv.bodies[0], "More.") {
		t.Errorf("body = %v", rv.bodies[0])
	}
	done.after(m)
	if again := done.then(m); again == nil || editOf(m).reads != 1 {
		t.Fatal("the screen is not read again")
	}
	if editOf(m).key(m, "y"); len(pub.approved) != 0 || !strings.Contains(m.status, "読み直しています") {
		t.Errorf("y approved the screen from before e: %q", m.status)
	}
}

// Saving the text GitHub has, on a screen with no proposal, writes nothing.
func TestEditSameAsGitHubWritesNothing(t *testing.T) {
	t.Parallel()
	pv := editPV()
	pv.HasProposal, pv.SetBody, pv.AfterBody, pv.BodyDiff, pv.Unchanged = false, false, pv.BeforeBody, nil, true
	rv := &fakeProposals{}
	m := editModel(&fakeRewriter{pv: pv}, rv)
	openEdit(t, m)
	editOf(m).key(m, "e")
	if cmd := m.save(); cmd != nil || len(rv.by) != 0 {
		t.Errorf("an unchanged text was written: %v", rv.by)
	}
	// y on the unchanged screen is refused.
	if editOf(m).key(m, "y"); !m.isErr {
		t.Errorf("y on an unchanged screen: %q", m.status)
	}
}

// x discards the proposal after asking; y approves what the screen shows.
func TestEditDiscardAndApprove(t *testing.T) {
	t.Parallel()
	pub, rv := &fakeRewriter{pv: editPV()}, &fakeProposals{}
	m := editModel(pub, rv)
	openEdit(t, m)
	editOf(m).key(m, "x")
	if m.confirm == nil {
		t.Fatal("x did not ask")
	}
	cmd := m.confirmKey("y")
	if cmd == nil {
		t.Fatal("no discard")
	}
	done := cmd().(trackedMsg).msg.(doneMsg)
	if done.err != nil || len(rv.discarded) != 1 || rv.discarded[0] != me {
		t.Fatalf("discarded %v, %v", rv.discarded, done.err)
	}
	done.after(m)
	if editOf(m) != nil {
		t.Error("the screen stayed after its proposal was discarded")
	}

	openEdit(t, m)
	cmd = editOf(m).key(m, "y")
	if cmd == nil {
		t.Fatal("y made no command")
	}
	msg := cmd().(confirmDoneMsg)
	if len(pub.approved) != 1 || pub.approved[0].AfterBody != editPV().AfterBody {
		t.Fatalf("approved %+v", pub.approved)
	}
	m.gotConfirmDone(msg)
	if editOf(m) != nil || !strings.Contains(m.status, "承認しました") {
		t.Errorf("after y: %q", m.status)
	}
}

// When GitHub changed after the proposal was made, the screen says so and e writes the
// proposal again on GitHub's text (the proposal's fields written, back to GitHub's taken
// out); for another reason only the words.
func TestEditBlockedWritesAgainOnGitHub(t *testing.T) {
	t.Parallel()
	moved := &app.EditBlockedError{Reasons: []string{"案を作った後に GitHub で本文が変わりました"}, Moved: true}
	rv := &fakeProposals{}
	m := editModel(&fakeRewriter{err: moved}, rv)
	m.ov.PR = &readmodel.PRState{External: true, Title: "T", Body: "GitHub's body now"}
	m.ov.PREdit = &readmodel.PREditState{SetBody: true, Body: "the agent's body", Author: "agent:cli", AuthorKind: "agent",
		UpdatedAt: editAt}
	openEdit(t, m)
	ev := editOf(m)
	if ev == nil || ev.blocked == nil {
		t.Fatalf("no blocked screen: %q", m.status)
	}
	text := strings.Join(ev.all(m, 100), "\n")
	for _, want := range []string{"案を作った後に GitHub で本文が変わりました", "agent:cli", "− GitHub's body now", "+ the agent's body"} {
		if !strings.Contains(text, want) {
			t.Errorf("the screen lacks %q:\n%s", want, text)
		}
	}
	ev.key(m, "e")
	if m.input == nil || m.input.initial != "T\n\nGitHub's body now" {
		t.Fatalf("input = %+v", m.input)
	}
	cmd := m.save()
	if cmd == nil {
		t.Fatal("no write")
	}
	cmd()
	if len(rv.bodies) != 1 || rv.bodies[0] == nil || *rv.bodies[0] != "GitHub's body now" || rv.titles[0] != nil {
		t.Errorf("written title %v body %v", rv.titles, rv.bodies)
	}

	other := &app.EditBlockedError{Reasons: []string{"ほかの承認の送り出しが終わっていません"}}
	m = editModel(&fakeRewriter{err: other}, &fakeProposals{})
	openEdit(t, m)
	if editOf(m).key(m, "e"); m.input != nil {
		t.Error("e opened the input for a reason other than GitHub's change")
	}
	if k := editOf(m).keys(m); strings.Contains(k, "e ") {
		t.Errorf("keys = %q", k)
	}
}

// Another error does not leave a screen.
func TestEditPrepareFails(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{err: errors.New("boom")}, &fakeProposals{})
	openEdit(t, m)
	if editOf(m) != nil || !m.isErr {
		t.Errorf("status = %q", m.status)
	}
}

// The overview says a proposal is there, and that the user's cannot be changed by an
// agent; a held rewrite is approved again with E.
func TestEditOverviewLine(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{}, &fakeProposals{})
	m.ov.PREdit = &readmodel.PREditState{SetBody: true, Author: "agent:mcp:claude-code", AuthorKind: "agent", UpdatedAt: editAt}
	if l := m.editLine(100); !strings.Contains(l, "✎ 書き換えの案があります (agent:mcp:claude-code、3 分前)") ||
		!strings.Contains(l, "E で確かめる") {
		t.Errorf("line = %q", l)
	}
	m.ov.PREdit.Author, m.ov.PREdit.AuthorKind = "user:tui", "user"
	if l := m.editLine(100); !strings.Contains(l, "エージェントは直せません") {
		t.Errorf("line = %q", l)
	}
	m.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalEdit), Kind: string(outbox.KindUpdatePR), State: "held"}}
	if k := m.overviewKeys(); !strings.Contains(k, "E 承認し直す") {
		t.Errorf("keys = %q", k)
	}
	if text := strings.Join(m.overviewOutbox(100), "\n"); !strings.Contains(text, "題と本文を書き換える (#42)") ||
		!strings.Contains(text, "S 残りを開く") {
		t.Errorf("outbox = %q", text)
	}
}

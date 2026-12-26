package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The rewrite of the pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit
// design-ui.md 1 章), on fakes of the use cases: the input that writes the proposal as the
// user's, and the overview's line of it. It is approved on what to send (send_test.go).

// fakeProposals is Options.Review's proposal: what SaveDescription was given.
type fakeProposals struct {
	Threads
	mu     sync.Mutex
	by     []actor.Actor
	titles []*string
	bodies []*string
	lanes  []review.Lane
	shown  []app.TextsShown
}

func (f *fakeProposals) SaveDescription(_ context.Context, by actor.Actor, lane review.Lane, _ string, title, body *string, shown app.TextsShown) (review.Change, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shown = append(f.shown, shown)
	f.by, f.titles, f.bodies = append(f.by, by), append(f.titles, title), append(f.bodies, body)
	f.lanes = append(f.lanes, lane)
	return review.Change{}, nil
}

var editAt = time.Date(2026, 12, 14, 10, 31, 0, 0, time.UTC)

// noReads is Options.Publish that reads and sends nothing: any use of it panics.
type noReads struct{ Publisher }

// editModel is a model on the overview of a published change with GitHub's title and body.
func editModel(rv *fakeProposals) *Model {
	m := &Model{ctx: context.Background(), width: 100, height: 40, oview: newOverviewView()}
	m.stack = []view{m.oview}
	m.opt.Publish, m.opt.Review = noReads{}, rv
	m.opt.Now = func() time.Time { return editAt.Add(3 * time.Minute) }
	m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: "c1", State: "published"},
		PRNumber: 42}}
	m.ov.PR = &readmodel.PRState{External: true, Title: "T", Body: "GH body"}
	m.changeID = "c1"
	return m
}

// agentEdit is an agent's proposal on m's change, of the fields said.
func agentEdit(m *Model, title, body bool) {
	m.ov.PREdit = &readmodel.PREditState{SetTitle: title, SetBody: body, Title: "agent T", Body: "agent body",
		Author: "agent:cli", AuthorKind: "agent", UpdatedAt: editAt}
}

// The input of a pull request's title and body says on saving what branches it was opened
// on, whatever the screen has since.
func TestDescriptionSaysWhatWasShown(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(rv)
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

// E is for one's own published change only.
func TestEditKeyOnlyOnPublished(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeProposals{})
	m.ov.State = "open"
	if cmd := m.oview.key(m, "E"); cmd != nil || m.input != nil {
		t.Error("E on an open change went on")
	}
	if !strings.Contains(m.status, "PR を出した後の自分の変更だけ") {
		t.Errorf("status = %q", m.status)
	}
	m.ov.State, m.ov.Role = "published", "theirs"
	if cmd := m.oview.key(m, "E"); cmd != nil || m.input != nil {
		t.Error("E on another person's pull request went on")
	}
}

// With no proposal yet, E opens the input on GitHub's title and body; saved, the proposal is
// the user's, of what they changed only, and says what it was written over.
func TestEditWritesTheUsersProposal(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(rv)
	m.oview.key(m, "E")
	if m.input == nil || m.input.kind != inPREdit || m.input.initial != "T\n\nGH body" {
		t.Fatalf("input = %+v", m.input)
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
	if rv.shown[0] != (app.TextsShown{Title: "T", Body: "GH body"}) {
		t.Errorf("shown = %+v, want GitHub's", rv.shown[0])
	}
	if rv.titles[0] != nil {
		t.Errorf("the title, GitHub's, was written: %q", *rv.titles[0])
	}
	if rv.bodies[0] == nil || *rv.bodies[0] != "GH body\nMore." {
		t.Errorf("body = %v", rv.bodies[0])
	}
	done.after(m)
	if m.input != nil || done.then == nil {
		t.Error("the input stayed, or nothing follows")
	}
}

// Saving the text GitHub has, with no proposal there, writes nothing.
func TestEditSameAsGitHubWritesNothing(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(rv)
	m.firstPREdit()
	if cmd := m.save(); cmd != nil || len(rv.by) != 0 || m.input != nil {
		t.Errorf("an unchanged text was written: %v", rv.by)
	}
}

// When GitHub changed after the proposal was made, it is written again on GitHub's text: the
// fields the proposal had are written, back to GitHub's taken out.
func TestEditWritesAgainOnGitHub(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(rv)
	agentEdit(m, false, true)
	m.rewriteOnGitHub()
	if m.input == nil || m.input.initial != "T\n\nGH body" {
		t.Fatalf("input = %+v", m.input)
	}
	cmd := m.save()
	if cmd == nil {
		t.Fatal("no write")
	}
	cmd()
	if len(rv.bodies) != 1 || rv.bodies[0] == nil || *rv.bodies[0] != "GH body" || rv.titles[0] != nil {
		t.Errorf("written title %v body %v", rv.titles, rv.bodies)
	}
}

// The overview says a proposal is there, and that the user's cannot be changed by an
// agent; a held rewrite is approved again with E.
func TestEditOverviewLine(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeProposals{})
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

package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on #42 (2, 3, 6, 7).

func TestAttackWhereSides(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a    readmodel.Anchor
		want string
	}{
		{readmodel.Anchor{Path: "a/b.go", Side: "LEFT", StartLine: 3, Line: 5}, "b.go:3-5 (LEFT)"},
		{readmodel.Anchor{Path: "a/b.go", Side: "RIGHT", StartLine: 5, Line: 5}, "b.go:5"},
		{readmodel.Anchor{Path: "a/b.go", Side: "", StartLine: 5, Line: 5}, "b.go:5"},
		{readmodel.Anchor{Path: "b.go", Side: "LEFT", StartLine: 5, Line: 5}, "b.go:5 (LEFT)"},
	} {
		a := tc.a
		if got := where(i18n.Ja, readmodel.Thread{Anchor: &a}); got != tc.want {
			t.Errorf("where(%+v) = %q, want %q", tc.a, got, tc.want)
		}
	}
}

func TestAttackAwaitingMarkOnlyForWaitingThreads(t *testing.T) {
	t.Parallel()
	base := readmodel.Thread{State: "open", Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 1}}
	// The comments' tab (tasks.md 4.4) draws the mark from the thread's status alone
	// (review.ThreadStatus decides it): the GitHub columns do not put it.
	for _, tc := range []struct {
		name   string
		g      *readmodel.ThreadGitHub
		status []string
		want   bool
	}{
		{"waiting", &readmodel.ThreadGitHub{Theirs: true, Awaiting: true}, []string{"unreplied"}, true},
		{"awaiting, no status", &readmodel.ThreadGitHub{Theirs: true, Awaiting: true}, nil, false},
		{"resolved", &readmodel.ThreadGitHub{Theirs: true, Awaiting: true, Resolved: true}, []string{"resolved"}, false},
		{"no github", nil, nil, false},
	} {
		th := base
		th.ID = "th_x"
		th.GitHub, th.Status = tc.g, tc.status
		m := &Model{width: 120, height: 20, opt: Options{Now: time.Now}, ov: &readmodel.Overview{Threads: []readmodel.Thread{th}}}
		if got := strings.Contains(m.renderView(&commentsTab{}), "!自分の返事待ち (1)"); got != tc.want {
			t.Errorf("%s: awaiting = %v", tc.name, got)
		}
	}
}

func TestAttackWriterKindBotBeatsMine(t *testing.T) {
	t.Parallel()
	c := readmodel.Comment{GitHub: &readmodel.CommentGitHub{AuthorType: "Bot", Mine: true}}
	if got := writerKind(i18n.Ja, c); got != "bot" {
		t.Errorf("writerKind = %q", got)
	}
}

func TestAttackOpNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		o       readmodel.PublishOp
		nth, of int
		want    string
	}{
		{readmodel.PublishOp{Kind: "review_thread"}, 1, 1, "行のコメント"},
		{readmodel.PublishOp{Kind: "review_thread"}, 3, 12, "行のコメント 3/12"},
		{readmodel.PublishOp{Kind: "submit_review"}, 1, 1, "レビュー"},
		{readmodel.PublishOp{Kind: "push_branch"}, 1, 1, "push"},
	} {
		if got := opName(i18n.Ja, tc.o, tc.nth, tc.of); got != tc.want {
			t.Errorf("opName(%s) = %q, want %q", tc.o.Kind, got, tc.want)
		}
	}
	// A mixed approval to respond keeps its own title.
	m := &Model{ov: &readmodel.Overview{Outbox: []readmodel.PublishOp{{Approval: "respond_pr", Kind: "push_branch", State: "done"}}}}
	if s := strings.Join(m.overviewOutbox(200), "\n"); !strings.Contains(s, "返信を送る") || strings.Contains(s, "レビューを送る") {
		t.Errorf("outbox:\n%s", s)
	}
}

func newRegCross(t *testing.T) *CrossModel {
	t.Helper()
	c := newCrossAll(context.Background(), CrossOptions{Poll: -1, Auto: time.Hour})
	t.Cleanup(c.Close)
	c.regOK = true
	empty := readmodel.Others{PRs: []readmodel.OtherPR{}}
	c.others = &empty
	return c
}

func reg(repos ...app.RegisteredRepo) app.Registration { return app.Registration{Repos: repos} }

// A registration that changes only in case, in a name, or in repositories with no GitHub
// owner/name reads no GitHub; a removal reads.
func TestAttackRegistrationChangeKinds(t *testing.T) {
	t.Parallel()
	api := app.RegisteredRepo{Name: "api", GitHub: "acme/api"}
	for _, tc := range []struct {
		name     string
		from, to app.Registration
		wantRead bool
	}{
		{"case", reg(api), reg(app.RegisteredRepo{Name: "api", GitHub: "ACME/API"}), false},
		{"local name", reg(api), reg(app.RegisteredRepo{Name: "other", GitHub: "acme/api"}), false},
		{"no remote added", reg(api), reg(api, app.RegisteredRepo{Name: "local"}), false},
		{"removed", reg(api), reg(), true},
		{"duplicate added", reg(api), reg(api, app.RegisteredRepo{Name: "api2", GitHub: "Acme/Api"}), false},
		{"swapped", reg(api), reg(app.RegisteredRepo{Name: "web", GitHub: "acme/web"}), true},
	} {
		c := newRegCross(t)
		c.reg = tc.from
		c.Update(regMsg{gen: c.gen, reg: tc.to})
		if c.othBusy != tc.wantRead {
			t.Errorf("%s: read = %v, want %v", tc.name, c.othBusy, tc.wantRead)
		}
	}
}

// The first registration read (nothing known yet) and a manual-only view (Auto < 0) read nothing here.
func TestAttackRegistrationNoReadWhenOff(t *testing.T) {
	t.Parallel()
	api := reg(app.RegisteredRepo{Name: "api", GitHub: "acme/api"})
	c := newRegCross(t)
	c.regOK = false
	c.Update(regMsg{gen: c.gen, reg: api})
	if c.othBusy {
		t.Error("the first registration read the others")
	}
	c = newCrossAll(context.Background(), CrossOptions{Poll: -1, Auto: -1})
	t.Cleanup(c.Close)
	c.regOK = true
	c.Update(regMsg{gen: c.gen, reg: api})
	if c.othBusy {
		t.Error("a view with no automatic reading read the others")
	}
}

package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// fakeSend is Options.Publish and Options.Seen for the list of what to send (send.go): list
// is what app would make of the store and GitHub, edited by the test; what the user saw is
// kept by its digest, as the store does, and the first picks follow it.
type fakeSend struct {
	Publisher
	SeenMarker
	mu       sync.Mutex
	list     readmodel.SendList
	seen     map[string]bool
	err      error // of SendList
	reads    int
	calls    []string // mark <item>, approve <keys>, stop <op>, send
	approved []app.SendSelection
	appErr   error
	stackErr error // of RetryStack
	// onApprove changes the list once approved (nil: all is sent).
	onApprove func(l *readmodel.SendList)
	progress  []readmodel.SendProgress // what SendProgress gives, one after the other, the last kept
	diff      readmodel.Diff
	diffErr   error
	// group is what an agent asked for together (nil: nothing), and others the lists of its
	// other changes, by their ids, in the group's order; list is the one of any other id.
	group  *readmodel.GroupScreen
	others []readmodel.SendList
}

// alone is the answer of SendTogether for a change that waits in no group.
func alone(l readmodel.SendList, err error) (readmodel.SendTogether, error) {
	return readmodel.SendTogether{Lists: []readmodel.SendList{l}}, err
}

// listOf is the list of change id (f.mu held).
func (f *fakeSend) listOf(id string) *readmodel.SendList {
	for i := range f.others {
		if f.others[i].ChangeID == id {
			return &f.others[i]
		}
	}
	return &f.list
}

func (f *fakeSend) SendTogether(ctx context.Context, by actor.Actor, id, _ string) (readmodel.SendTogether, error) {
	l, err := f.SendList(ctx, by, id)
	f.mu.Lock()
	g := f.group
	f.mu.Unlock()
	if err != nil || g == nil {
		return alone(l, err)
	}
	cp := *g
	out := readmodel.SendTogether{Group: &cp}
	for _, it := range g.Items {
		x := l
		if it.ChangeID != id {
			if x, err = f.SendList(ctx, by, it.ChangeID); err != nil {
				return out, err
			}
			for i := range x.Rows {
				if r := &x.Rows[i]; x.Kind(*r) != it.Kind {
					r.Picked, r.Unasked = false, true
				}
			}
		}
		x.Group, x.GroupRev = g.ID, g.Rev
		out.Lists = append(out.Lists, x)
	}
	out.JoinLabels()
	return out, nil
}

func (f *fakeSend) edit(fn func(l *readmodel.SendList)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.list)
}

func (f *fakeSend) SendList(_ context.Context, by actor.Actor, id string) (readmodel.SendList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if by != me {
		return readmodel.SendList{}, actor.ErrUserOnly
	}
	if f.err != nil {
		return readmodel.SendList{}, f.err
	}
	l := *f.listOf(id)
	l.ChangeID, l.Rows = id, slices.Clone(l.Rows)
	for i := range l.Rows {
		r := &l.Rows[i]
		r.Seen = r.Seen || f.seen[string(r.Item)+r.Digest]
		r.RunsSeen = r.RunsSeen || f.seen[string(review.SendPushRuns)+r.RunsDigest]
		r.Picked = (r.Picked || r.Item != "" && !r.Memo) && r.AllSeen() && r.Why == nil
	}
	l.VerdictSeen = l.VerdictSeen || f.seen[string(review.SendVerdict)+l.Verdict]
	l.AskVerdict()
	return l, nil
}

func (f *fakeSend) MarkSendSeen(_ context.Context, by actor.Actor, id string, item review.SendItemName, shown string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if by != me {
		return actor.ErrUserOnly
	}
	l := f.listOf(id)
	for _, r := range l.Rows {
		if r.Item == item && r.Digest == shown || item == review.SendPushRuns && r.RunsDigest == shown ||
			item == review.SendVerdict && l.Verdict == shown {
			f.calls = append(f.calls, "mark "+string(item))
			if f.seen == nil {
				f.seen = map[string]bool{}
			}
			f.seen[string(item)+shown] = true
			return nil
		}
	}
	return app.ErrChanged
}

func (f *fakeSend) MarkHeadSeen(context.Context, actor.Actor, string) (string, error) { return "", nil }

func (f *fakeSend) MarkFileSeen(context.Context, actor.Actor, app.FileSeenInput) error {
	return errors.New("no file of the diff is marked seen from the screen to send")
}

// pickedOf are the things of sel approved, in its order.
func pickedOf(sel app.SendSelection) []string {
	var out []string
	for _, s := range sel.Screens {
		switch pv := s.(type) {
		case readmodel.RespondPreview:
			if pv.Push && !pv.PushOff {
				out = append(out, "push")
			}
			for _, x := range pv.Replies {
				if x.Selected {
					out = append(out, "reply:"+x.ThreadID)
				} else if !x.Aside {
					out = append(out, "memo:"+x.ThreadID)
				}
			}
			for _, x := range pv.Resolves {
				if x.Selected {
					out = append(out, "resolve:"+x.ThreadID)
				}
			}
			for _, x := range pv.Reviewers {
				if x.Selected {
					out = append(out, "request:"+x.Login.String())
				}
			}
		case readmodel.EditPreview:
			out = append(out, "edit")
		case readmodel.ArtifactPreview:
			out = append(out, "artifact:"+pv.Name.String())
		case readmodel.PublishPreview:
			what := "publish"
			if pv.Draft {
				what += " draft"
			}
			if pv.TaskOff {
				what += " no-task"
			}
			if pv.Stack != nil {
				what += fmt.Sprintf(" stack %d", pv.Stack.AddTo)
			}
			out = append(out, what)
			for _, x := range pv.Reviewers {
				if x.Selected {
					out = append(out, "request:"+x.Name.String())
				}
			}
		case readmodel.ReviewPreview:
			what := "review " + pv.SendMode + " " + pv.Event
			if pv.EventPicked {
				what += " picked"
			}
			out = append(out, what)
			put := func(k string, x readmodel.SendItem) {
				if x.Selected {
					out = append(out, k+":"+x.ThreadID)
				} else if !x.Aside {
					out = append(out, "memo:"+x.ThreadID)
				}
			}
			if pv.Body != nil {
				put("body", pv.Body.SendItem)
			}
			for _, x := range pv.Lines {
				put("line", x.SendItem)
			}
			for _, x := range pv.Replies {
				put("reply", x.SendItem)
			}
			for _, x := range pv.Resolves {
				if x.Selected {
					out = append(out, "resolve:"+x.ThreadID)
				}
			}
		}
	}
	return out
}

func (f *fakeSend) ApproveAll(_ context.Context, by actor.Actor, sel app.SendSelection) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if by != me {
		return nil, actor.ErrUserOnly
	}
	if f.appErr != nil {
		return nil, f.appErr
	}
	f.approved = append(f.approved, sel)
	f.calls = append(f.calls, "approve "+strings.Join(pickedOf(sel), " "))
	if f.onApprove != nil {
		f.onApprove(&f.list)
	} else {
		f.list.Rows, f.list.Respond, f.list.Edit, f.list.Publish, f.list.Review = nil, nil, nil, nil, nil
	}
	return nil, nil
}

func (f *fakeSend) LookupReviewer(_ context.Context, _ actor.Actor, _, name string) (readmodel.PublishReviewer, error) {
	return readmodel.PublishReviewer{ID: "U_" + name, Name: termsafe.TextOf(name), Source: readmodel.SourceTyped, Selected: true}, nil
}

func (f *fakeSend) SendProgress(context.Context, actor.Actor, string) (readmodel.SendProgress, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.progress) == 0 {
		return f.list.Sending, nil
	}
	p := f.progress[0]
	if len(f.progress) > 1 {
		f.progress = f.progress[1:]
	}
	return p, nil
}

func (f *fakeSend) StopSending(_ context.Context, by actor.Actor, _, op string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("stop %s %s", by, op))
	for i := range f.list.Rows {
		if o := f.list.Rows[i].Op; o != nil && o.ID == op {
			f.list.Rows[i].Op = nil
		}
	}
	return 1, nil
}

func (f *fakeSend) RetryStack(_ context.Context, by actor.Actor, _, op string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("retry stack %s %s", by, op))
	return f.stackErr
}

func (f *fakeSend) PushDiff(_ context.Context, by actor.Actor, _, from, to string) (readmodel.Diff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if by != me {
		return readmodel.Diff{}, actor.ErrUserOnly
	}
	f.calls = append(f.calls, "diff "+shortOID(from)+" "+shortOID(to))
	return f.diff, f.diffErr
}

func (f *fakeSend) Send(context.Context) (readmodel.SendResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "send")
	return readmodel.SendResult{}, nil
}

func (f *fakeSend) called(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// sendRowAs makes the record of r asked for.
func sendRowAs(kind readmodel.SendKind, key, name, by string, at int) readmodel.SendRow {
	r := readmodel.SendRow{Kind: kind, Key: key, At: at, Name: termsafe.TextOf(name), By: termsafe.TextOf(by),
		Agent: strings.HasPrefix(by, "agent:"), Item: review.SendItemName(key), Digest: "d-" + key}
	if r.By != "" && !r.Agent {
		r.Seen = true // (one's own words)
	}
	return r
}

// repliesList is the list of what to send with pv's replies alone, read and picked: what a
// fake of the use cases that has only pv gives.
func repliesList(id string, pv readmodel.RespondPreview) readmodel.SendList {
	l := readmodel.SendList{ChangeID: id, Repo: pv.Repo, Number: pv.Number, Viewer: pv.Viewer, Respond: &pv}
	for i, r := range pv.Replies {
		row := sendRowAs(readmodel.SendRowReply, sendThreadKey+r.ThreadID, r.Label.String(), string(me), i)
		row.Thread, row.Picked = r.ThreadID, true
		l.Rows = append(l.Rows, row)
	}
	return l
}

// respPV is one's own pull request with a reply on t1 to send, of change id.
func respPV(id string) readmodel.RespondPreview {
	return readmodel.RespondPreview{ChangeID: id, Repo: "octo/hello", Number: 7, Viewer: "me", Head: "feat/x",
		LocalOID: "1111111111", GitHubOID: "1111111111",
		Replies: []readmodel.RespondItem{{SendItem: readmodel.SendItem{ThreadID: "t1", Label: "a.go:3", Body: "**直しました**",
			CanSend: true, Selected: true}, Kind: string(outbox.KindReply)}}}
}

// fakeSender is Options.Publish with only what to send (anything else panics): respPV's
// reply, of any change.
type fakeSender struct{ Publisher }

func (*fakeSender) SendTogether(_ context.Context, _ actor.Actor, id, _ string) (readmodel.SendTogether, error) {
	return alone(repliesList(id, respPV(id)), nil)
}

// toSendOf is the list of what to send open on m (nil: none).
func toSendOf(m *Model) *sendView { return viewOf[*sendView](m) }

// sendClock is the clock of sendFixture's model.
type sendClock struct{ now time.Time }

func (c *sendClock) add(d time.Duration) { c.now = c.now.Add(d) }

const (
	sendFrom = "9f8e7d6000000000000000000000000000000000"
	sendTo   = fakeHeadOID
)

// sendFixture is the design's example (send-all design.md 2.1): one's own pull request #42
// with a push, the agent's rewrite of the title and body, an agent's reply on th_a (seen),
// one's own on th_b, a resolve and two reviewers, on its overview.
func sendFixture(t *testing.T, w, h int, lang i18n.Lang) (*Model, *fakeChange, *fakeSend, *sendClock) {
	t.Helper()
	q, c := fakeFixture()
	c.ov.Repo, c.ov.PRNumber, c.ov.State, c.ov.Role = "acme/api", 42, "published", "mine"
	c.ov.PRURL, c.ov.Title = "https://github.com/acme/api/pull/42", "指数バックオフにする"
	c.ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", GitHubHeadOID: sendFrom, Complete: true, External: true,
		Title: "指数バックオフにする", Body: "旧い本文\n"}
	gh := func(id string, line int) readmodel.Thread {
		th := fakeLineThread(id, "a.go", "RIGHT", line, line, fakeComment(id+"q", "github:hanako", "ここは要りますか"))
		th.Origin, th.GitHub = string(review.OriginGitHub), &readmodel.ThreadGitHub{Subject: "line", CanReply: true, CanResolve: true}
		return th
	}
	a, b := gh("th_a", 3), gh("th_b", 4)
	a.ReplyDraft = &readmodel.ReplyDraft{ID: "rep_a", WrittenBy: termsafe.TextOf(string(agent)), Body: "直しました\n", Picked: true, Version: 1}
	b.ReplyDraft = &readmodel.ReplyDraft{ID: "rep_b", WrittenBy: termsafe.TextOf(string(me)), Body: "要ります\n", Picked: true, Version: 1}
	c.ov.Threads = []readmodel.Thread{a, b, gh("th_c", 5)}
	m := fakeModel(q, c)
	m.stack = m.stack[:1]
	m.pushView(m.newTabs(tabOverview))
	m.width, m.height, m.lang = w, h, lang

	diff, added, removed := app.EditDiff("旧い本文\n", "新しい本文\n\n待ち時間を倍にする\n")
	item := func(th, by, body string) readmodel.SendItem {
		return readmodel.SendItem{ThreadID: th, ReplyID: "rep_" + th[3:], Label: termsafe.TextOf("a.go:3 (hanako)"), Body: termsafe.TextOf(body),
			WrittenBy: termsafe.TextOf(by), Selected: true}
	}
	f := &fakeSend{seen: map[string]bool{}, diff: readmodel.Diff{BaseOID: sendFrom, HeadOID: sendTo, Files: slices.Clone(c.diff.Files)}}
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	f.list = readmodel.SendList{Repo: "acme/api", Number: 42, Title: c.ov.Title, Head: "feat/x", Base: "main", Viewer: "me",
		Respond: &readmodel.RespondPreview{ChangeID: c.ov.ID, Repo: "acme/api", Number: 42, Viewer: "me", Head: "feat/x", Push: true,
			GitHubOID: sendFrom, LocalOID: sendTo, SendMode: readmodel.SendSubmit,
			Commits: []readmodel.PublishCommit{{OID: sendTo, Subject: "change a.go"}, {OID: "c1", Subject: "add a test", Unreviewed: true}},
			Replies: []readmodel.RespondItem{
				{SendItem: item("th_a", string(agent), "直しました\n"), Kind: "reply_thread", CanResolve: true, Mine: true},
				{SendItem: item("th_b", string(me), "要ります\n"), Kind: "reply_thread"}},
			Resolves:  []readmodel.RespondItem{{SendItem: readmodel.SendItem{ThreadID: "th_c", Label: "a.go:5"}, Kind: "resolve_thread", Mine: true}},
			Reviewers: []readmodel.RespondReviewer{{ID: "U_h", Login: "hanako", State: "COMMENTED"}, {ID: "U_t", Login: "taro", Source: readmodel.SourceAgent}}},
		Edit: &readmodel.EditPreview{ChangeID: c.ov.ID, HasProposal: true, SetBody: true, BeforeTitle: c.ov.Title, AfterTitle: c.ov.Title,
			BeforeBody: "旧い本文\n", AfterBody: "新しい本文\n\n待ち時間を倍にする\n", BodyDiff: diff, Added: added, Removed: removed},
		Kept: readmodel.SendKept{Talks: 3},
		Rows: []readmodel.SendRow{
			sendRowAs(readmodel.SendRowPush, "push", "feat/x", "", -1),
			sendRowAs(readmodel.SendRowEdit, "edit", "", string(agent), -1),
			sendRowAs(readmodel.SendRowReply, "thread:th_a", "a.go:3 (hanako)", string(agent), 0),
			sendRowAs(readmodel.SendRowReply, "thread:th_b", "a.go:4 (hanako)", string(me), 1),
			{Kind: readmodel.SendRowResolve, Key: "resolve:th_c", At: 0, Name: "a.go:5", Thread: "th_c", Picked: true},
			{Kind: readmodel.SendRowRequest, Key: "request:hanako", At: 0, Name: "hanako", Picked: true},
			{Kind: readmodel.SendRowRequest, Key: "request:taro", At: 1, Name: "taro", By: termsafe.TextOf(string(agent)), Agent: true},
		}}
	f.list.Rows[2].Thread, f.list.Rows[3].Thread = "th_a", "th_b"
	f.seen["thread:th_ad-thread:th_a"] = true
	f.list.Rows[1].Wrote = at.Add(-5 * time.Minute)
	clock := &sendClock{now: at}
	m.opt.Publish, m.opt.Seen, m.opt.Now = f, f, func() time.Time { return clock.now }
	m.opt.Review, f.SeenMarker = q.writes(), &fakeSeen{q: q}
	return m, c, f, clock
}

// sendTop is the list of what to send, on top.
func sendTop(t *testing.T, m *Model) *sendView {
	t.Helper()
	v, ok := m.top().(*sendView)
	if !ok {
		t.Fatalf("on top: %T (status %q)", m.top(), m.status)
	}
	return v
}

// pickedKeys are the rows picked on v.
func pickedKeys(v *sendView) []string {
	var out []string
	for _, r := range v.list.Rows {
		if r.Picked {
			out = append(out, r.Key)
		}
	}
	return out
}

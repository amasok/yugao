package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The results of the requests under their rows in the dashboard's section 4
// (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 4 章, dash_results.go).

const (
	resReqA = "req_01J0000000000000000000000A" // done, its results: a reply waiting and one thrown away
	resReqB = "req_01J0000000000000000000000B" // taken, its result: a reply waiting
)

// resWrites records what the dashboard wrote: the proposals' (convWrites) and c's.
type resWrites struct {
	*convWrites
	mu        sync.Mutex
	cancels   []string
	cancelErr error
}

func (w *resWrites) Cancel(_ context.Context, by actor.Actor, id string) (review.Request, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cancels = append(w.cancels, string(by)+" "+id)
	return review.Request{}, w.cancelErr
}

// hereResults is the TUI opened in api with its change c1 (#61, published, turn) having two
// requests: B taken with a reply to th_b waiting, A done with a reply to th_a (bob's
// comment) waiting and a line proposal thrown away; and a draft tied to no request.
// edit (if any) changes c1 before the dashboard reads it.
func hereResults(t *testing.T, w, h int, turn string, edit ...func(*fakeChange)) (*hereView, *resWrites) {
	t.Helper()
	hv := newHere(t, true)
	c := hv.c
	c.width, c.height = w, h
	ch := &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題", Role: "mine", State: "published", PRNumber: 61}}
	ch.ov.Turn = turn
	tha := askGHThread("th_a", 42, "bob", "", false, "unreplied")
	tha.Comments[0].Body = termsafe.TextOf("backoff の上限がありません")
	ch.ov.Threads = []readmodel.Thread{tha, askGHThread("th_b", 57, "carol", "", false, "unreplied")}
	ch.drafts = []readmodel.DraftItem{
		{Thread: "th_a", Kind: "thread_reply", Path: "a.go", Line: 42, Body: "上限を 5 分にしました", WrittenBy: "agent:mcp:claude",
			AuthorKind: "agent", Proposal: "waiting", Request: resReqA},
		{Thread: "th_b", Kind: "thread_reply", Path: "a.go", Line: 57, Body: "B の返信案", WrittenBy: "agent:mcp:claude",
			AuthorKind: "agent", Proposal: "waiting", Request: resReqB},
		{Thread: "th_e", Kind: "line", Path: "c.go", Line: 7, Body: "A の 2 つ目の案", WrittenBy: "agent:mcp:claude",
			AuthorKind: "agent", Proposal: "waiting", Request: resReqA},
		{Thread: "th_c", Kind: "line", Path: "b.go", Line: 1, Body: "結んでいない提案", WrittenBy: "agent:mcp:claude",
			AuthorKind: "agent", Proposal: "waiting"},
	}
	ch.msgs = []readmodel.Message{
		{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "discarded", Body: "捨てた文", Path: "a.go", Line: 9,
			Thread: "th_d", Request: resReqA},
		{ID: "msg_2", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "ほかの話", Thread: "th_c"},
	}
	for _, f := range edit {
		f(ch)
	}
	hv.q.changes = append(hv.q.changes, ch)
	wr := &resWrites{convWrites: &convWrites{}}
	c.opt.Here.Options.Review = wr
	hereResultsRead(c, turn)
	press2(c, "4")
	return hv, wr
}

// hereResultsRead gives the dashboard the reading of api's store hereResults makes.
func hereResultsRead(c *CrossModel, turn string) {
	c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "published", PRNumber: 61,
			Updated: reposNow, Turn: turn}},
		Requests: []readmodel.CrossRequest{
			{ID: resReqB, ChangeID: "c1", PR: 61, Title: "題", Kind: "reply", State: "taken", Threads: 1, Waiting: 1,
				CreatedAt: reposNow.Add(-time.Minute), UpdatedAt: reposNow.Add(-time.Minute)},
			{ID: resReqA, ChangeID: "c1", PR: 61, Title: "題", Kind: "reply", State: "done", Threads: 2, Waiting: 2,
				Note: termsafe.TextOf("上限は 5 分で"), CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-time.Hour)},
		}}})
}

// rowKinds are the rows of the section shown: a request's ID, or a result's request and id.
func rowKinds(c *CrossModel) []string {
	var out []string
	for _, r := range c.dashRows() {
		switch r.Kind {
		case readmodel.DashRequest:
			out = append(out, "req "+r.Request.ID[len(r.Request.ID)-1:])
		case readmodel.DashResult:
			out = append(out, "  "+r.Request.ID[len(r.Request.ID)-1:]+" "+r.Result.ID+" "+r.Result.State)
		default:
			out = append(out, string(r.Kind))
		}
	}
	return out
}

// Each request's results are under its row: the reply with the comment it answers and its
// state, the one thrown away from the conversation; a draft tied to no request is not.
func TestDashResultsUnderTheirRequest(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 160, 44, "user")
	c := hv.c
	got := strings.Join(rowKinds(c), "|")
	want := "req B|  B th_b waiting|req A|  A th_a waiting|  A th_e waiting|  A mmsg_1 discarded"
	if got != want {
		t.Fatalf("rows = %s, want %s\n%s", got, want, crossScreen(c))
	}
	s := crossScreen(c)
	for _, w := range []string{"── ◆ 返信案 api #61", "一言「上限は 5 分で」", "終わった", "a.go:42 bob「backoff の上限がありません」",
		"┃ ✎ 返信案 上限を 5 分にしました", "受け入れ待ち", "✗ 行の提案 a.go:9 捨てた文", "捨てた", "まだ GitHub には何も送っていません"} {
		if !strings.Contains(s, w) {
			t.Errorf("no %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, "結んでいない提案") {
		t.Errorf("an untied draft is shown")
	}
	// The count is of the requests (and approvals), not of their results.
	if !strings.Contains(s, "4 承認待ち 2") || !strings.Contains(s, " 2 件") {
		t.Errorf("counts:\n%s", s)
	}
}

// }/{ go to the next and the previous request; past the last, it says so.
func TestDashResultsNextRequest(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 120, 30, "user")
	c := hv.c
	press2(c, "}")
	if r := c.dashRows()[c.dash.cursor(c.dashRows())]; r.Kind != readmodel.DashRequest || r.Request.ID != resReqA {
		t.Fatalf("} went to %+v", r)
	}
	press2(c, "}")
	if !strings.Contains(c.status, "ほかに頼んだことはありません") {
		t.Errorf("} past the last: %q", c.status)
	}
	press2(c, "{")
	if r := c.dashRows()[c.dash.cursor(c.dashRows())]; r.Request == nil || r.Request.ID != resReqB || r.Kind != readmodel.DashRequest {
		t.Errorf("{ went to %+v", r)
	}
}

// a on a result accepts its proposal (the one picked by j/k, not the preview's first),
// also on a screen too narrow for the preview; x throws it away; e opens the input on it.
func TestDashResultsAcceptEditDiscard(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 160} {
		hv, wr := hereResults(t, w, 30, "user")
		c := hv.c
		press2(c, "j", "j", "j") // A's reply to th_a
		if r := c.dashRows()[c.dash.cursor(c.dashRows())]; r.Kind != readmodel.DashResult || r.Result.Thread != "th_a" {
			t.Fatalf("%d: cursor on %+v", w, r)
		}
		press2(c, "a")
		if got := wr.got(); got != "accept user:tui th_a" {
			t.Errorf("%d: a wrote %q (status %q)", w, got, c.status)
		}
		press2(c, "x")
		if got := wr.got(); !strings.HasSuffix(got, "discard user:tui th_a") {
			t.Errorf("%d: x wrote %q", w, got)
		}
		c.Update(keyMsg("e")) // (the input's cursor blinks for ever: not run)
		if !c.peekTyping() {
			t.Errorf("%d: e did not open the input", w)
		}
	}
}

// a, e and x on a result thrown away or accepted write nothing and say why.
func TestDashResultsEndedRefuse(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 120, 30, "user")
	c := hv.c
	press2(c, "G") // the one thrown away
	for _, k := range []string{"a", "e", "x"} {
		press2(c, k)
		if !strings.Contains(c.status, "捨てた提案です") {
			t.Errorf("%s: %q", k, c.status)
		}
	}
	if wr.got() != "" {
		t.Errorf("wrote %q", wr.got())
	}
}

// The preview of a request shows that request's proposals and messages only.
func TestDashResultsPreviewOfTheRequest(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 160, 44, "user")
	c := hv.c
	press2(c, "j", "k") // B's row, read
	s := crossScreen(c)
	if !strings.Contains(s, "B の返信案") {
		t.Fatalf("B's preview lacks its proposal:\n%s", s)
	}
	prev := previewPart(s)
	for _, no := range []string{"結んでいない提案", "ほかの話"} {
		if strings.Contains(prev, no) {
			t.Errorf("B's preview shows %q:\n%s", no, prev)
		}
	}
}

// previewPart is the right of the dashboard's │ on each line (the preview).
func previewPart(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if i := strings.LastIndex(l, "│"); i >= 0 {
			out = append(out, l[i:])
		}
	}
	return strings.Join(out, "\n")
}

// enter on a result opens its change with its thread on top.
func TestDashResultsEnterOpensTheThread(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 120, 30, "user")
	c := hv.c
	c.here.opt.Query = &originReads{fakeQuery: hv.q} // the response screen reads the code
	press2(c, "j", "j", "j", "enter")
	if c.inner != c.here {
		t.Fatalf("not gone in (status %q)", c.status)
	}
	rv, ok := c.here.top().(*responseView)
	if !ok || rv.thread != "th_a" {
		t.Errorf("top %T %+v, want th_a's response", c.here.top(), rv)
	}
}

// S opens the confirmation to send of the request's change; on the agent's turn it asks
// first, on the change, and one asked for from outside is refused, also when only the change
// read again says whose turn it is.
func TestDashResultsSend(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 120, 30, "user")
	c := hv.c
	press2(c, "S")
	if c.inner != c.here || hv.send.preps.Load() != 1 {
		t.Errorf("S: inner %v, prepared %d (status %q)", c.inner != nil, hv.send.preps.Load(), c.status)
	}
	hv, _ = hereResults(t, 120, 30, "agent")
	c = hv.c
	press2(c, "S")
	if c.inner != c.here || hv.send.preps.Load() != 0 || c.inner.confirm == nil || !strings.Contains(c.inner.confirm.text, "取り戻して、送る確認の画面を開きますか") {
		t.Fatalf("S on the agent's turn: inner %v, prepared %d (status %q)", c.inner != nil, hv.send.preps.Load(), c.status)
	}
	press2(c, "n")

	hv, _ = hereResults(t, 120, 30, "agent")
	c = hv.c
	runAll(c, c.dashSendFrom(c.dashRows()[0], "外から開きました"))
	if c.inner != nil || !c.isErr || hv.send.preps.Load() != 0 {
		t.Errorf("from outside: inner %v, prepared %d (status %q)", c.inner != nil, hv.send.preps.Load(), c.status)
	}
	hv, _ = hereResults(t, 120, 30, "user", func(ch *fakeChange) { ch.ov.Turn = "agent" }) // (the row is from before)
	c = hv.c
	runAll(c, c.dashSendFrom(c.dashRows()[0], "外から開きました"))
	if c.inner == nil || c.inner.confirm != nil || !c.inner.isErr || hv.send.preps.Load() != 0 {
		t.Errorf("from outside, the turn moved: inner %v, prepared %d (status %q)", c.inner != nil, hv.send.preps.Load(), c.status)
	}
}

// c twice: the second does not cancel again; a request ended before c reached it is said
// so, not as an error.
func TestDashResultsCancelTwice(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 120, 30, "user")
	c := hv.c
	// The stores not read again between the two (the row still says taken).
	cmd := c.dashKey("c")
	if cmd == nil {
		t.Fatalf("c gave nothing: %q", c.status)
	}
	c.Update(cmd())
	if cmd := c.dashKey("c"); cmd != nil {
		c.Update(cmd())
	}
	if len(wr.cancels) != 1 || !strings.Contains(c.status, "取り消し済み") || c.isErr {
		t.Errorf("cancels %v, status %q (err %v)", wr.cancels, c.status, c.isErr)
	}
	hv, wr = hereResults(t, 120, 30, "user")
	c = hv.c
	wr.cancelErr = review.ErrRequestNotOpen
	c.Update(c.dashKey("c")())
	if c.isErr || c.status != i18n.Message(c.lang, review.ErrRequestNotOpen) {
		t.Errorf("ended: status %q (err %v)", c.status, c.isErr)
	}
}

// a on a request's second result accepts that one, not the first the agent tab picks.
func TestDashResultsAcceptTheSecond(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 120, 30, "user")
	c := hv.c
	press2(c, "j", "j", "j", "j")
	if r := c.dashRows()[c.dash.cursor(c.dashRows())]; r.Kind != readmodel.DashResult || r.Result.Thread != "th_e" {
		t.Fatalf("cursor on %+v", r)
	}
	press2(c, "a")
	if got := wr.got(); got != "accept user:tui th_e" {
		t.Errorf("a wrote %q (status %q)", got, c.status)
	}
}

// S then esc before the change is read, then enter on the change's own row: the
// confirmation to send is not opened (what S asked is dropped on leaving).
func TestDashResultsSendLeftNotDoneLater(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 120, 30, "user")
	c := hv.c
	_, cmd := c.Update(keyMsg("S")) // not run: the overview is not read yet
	_ = cmd
	if c.inner != c.here || c.here.afterOv == nil {
		t.Fatalf("S did not go in (status %q)", c.status)
	}
	press2(c, "esc")
	if c.inner != nil {
		t.Fatalf("esc did not come back")
	}
	hereResultsRead(c, "user")
	press2(c, "2", "enter")
	if c.inner != c.here || hv.send.preps.Load() != 0 {
		t.Errorf("enter: inner %v, prepared %d (status %q, rows %v)\n%s", c.inner != nil, hv.send.preps.Load(), c.status,
			dashOrder(c), crossScreen(c))
	}
}

// A write that moves no request (the store's stamp changes) reads the results again on
// the 2 seconds' tick.
func TestDashResultsReadAgainOnStamp(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	stamp := "1"
	c.opt.Stamp = func(string) string { return stamp }
	reads := 0
	q, ch := fakeFixture()
	ch.ov.ID = dashPubID
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		reads++
		return Options{Query: q}, func() error { return nil }, nil
	}
	runAll(c, c.dashResSync(true))
	first := reads
	if first == 0 {
		t.Fatal("the results were not read")
	}
	runAll(c, c.dashResSync(true))
	if reads != first {
		t.Errorf("read again with nothing changed: %d", reads)
	}
	stamp = "2"
	runAll(c, c.dashResSync(false))
	if reads != first {
		t.Errorf("read again between the ticks: %d", reads)
	}
	runAll(c, c.dashResSync(true))
	if reads == first {
		t.Error("not read again when the store's stamp changed")
	}
}

// The threads past review.MaxRequestThreads are left out of the screen of asking, and it
// says how many.
func TestAskSaysThreadsCut(t *testing.T) {
	t.Parallel()
	m, _, c := askModel(t, false)
	var ths []readmodel.Thread
	for i := range review.MaxRequestThreads + 3 {
		ths = append(ths, askGHThread("th_"+itoa(i), i+1, "bob", "auto", false, "unreplied"))
	}
	c.ov.Threads = ths
	ov, _ := m.opt.Query.Overview(context.Background(), me, c.ov.ID)
	m.ov = &ov
	m.height = 60
	keyCmd(m, "@")
	v, ok := m.top().(*askView)
	if !ok || len(v.ths) != review.MaxRequestThreads {
		t.Fatalf("top %T, threads %d", m.top(), len(v.ths))
	}
	if s := screenOf(m); !strings.Contains(s, "ほか 3 を出していません") {
		t.Errorf("no word of the 3 left out:\n%s", s)
	}
}

// The section with results fits 80x24, 100x30 and 160x44, the cursor's result in sight.
func TestDashResultsSizes(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		hv, _ := hereResults(t, sz[0], sz[1], "user")
		c := hv.c
		press2(c, "G")
		lines := strings.Split(crossScreen(c), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: a line of %d cells: %q", sz[0], sz[1], ansi.StringWidth(l), l)
			}
		}
		if !strings.Contains(strings.Join(lines, "\n"), "▌") {
			t.Errorf("%dx%d: the cursor is out of sight:\n%s", sz[0], sz[1], strings.Join(lines, "\n"))
		}
	}
}

package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The request in one line (a, #243; openspec/changes/archive/2026-12-22-agent-watch design-ask.md 5.2) on the
// screen of asking: the kinds each case offers, the keys that move between them, and the
// threads' field that a is not part of.

func askTop(t *testing.T, m *Model) *askView {
	t.Helper()
	v, ok := m.top().(*askView)
	if !ok {
		t.Fatalf("top %T, status %q", m.top(), m.status)
	}
	return v
}

func typeNote(m *Model, s string) {
	for _, r := range s {
		keyCmd(m, string(r))
	}
}

// One's own PR: r first; r f a are all taken; v is refused; a skips the threads' field and
// asks with none, even with threads put in before; r comes back to the threads.
func TestAskOneOnOwnPR(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	keyCmd(m, "@")
	v := askTop(t, m)
	if v.kind != review.RequestReply {
		t.Fatalf("first kind %q", v.kind)
	}
	s := screenOf(m)
	for _, want := range []string{"r 返信案を作る", "f 指摘を直す", "a 一言で頼む"} {
		if !strings.Contains(s, want) {
			t.Errorf("own PR lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "v PR 全体のレビュー") {
		t.Errorf("own PR offers v:\n%s", s)
	}
	keyCmd(m, "v")
	if v.kind != review.RequestReply || m.status == "" {
		t.Errorf("v on own PR: kind %q status %q", v.kind, m.status)
	}
	// a from the threads' field: back on the kinds' field, no threads field.
	keyCmd(m, "tab")
	if v.field != askThreads {
		t.Fatalf("field %v, want threads", v.field)
	}
	keyCmd(m, "a")
	if v.kind != review.RequestAsk || v.field != askKinds {
		t.Fatalf("a: kind %q field %v", v.kind, v.field)
	}
	if s := screenOf(m); strings.Contains(s, "対象のスレッド") || !strings.Contains(s, "(●) a 一言で頼む") {
		t.Errorf("a screen:\n%s", s)
	}
	// tab goes to the note, not the threads; tab again to the kinds.
	keyCmd(m, "tab")
	if v.field != askNote {
		t.Fatalf("tab after a: field %v, want note", v.field)
	}
	// Typed letters r f v a go into the note, not into the kinds.
	typeNote(m, "raf va")
	if v.kind != review.RequestAsk || v.ta.Value() != "raf va" {
		t.Fatalf("typing: kind %q note %q", v.kind, v.ta.Value())
	}
	keyCmd(m, "tab")
	if v.field != askKinds {
		t.Fatalf("field %v, want kinds", v.field)
	}
	keyCmd(m, "shift+tab")
	if v.field != askNote {
		t.Fatalf("shift+tab: field %v, want note", v.field)
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 {
		t.Fatalf("asked %+v (status %q)", w.asked, m.status)
	}
	if got := w.asked[0]; got.Kind != "ask" || len(got.Threads) != 0 || got.Note != "raf va" || got.Change != m.changeID {
		t.Errorf("request = %+v", got)
	}

	// Back to r: the threads' field is there again, the first still put in.
	m2, w2, _ := askModel(t, false)
	keyCmd(m2, "@")
	v2 := askTop(t, m2)
	keyCmd(m2, "a")
	keyCmd(m2, "r")
	if v2.kind != review.RequestReply || !strings.Contains(screenOf(m2), "[✓] a.go:3") {
		t.Errorf("r after a: kind %q\n%s", v2.kind, screenOf(m2))
	}
	keyCmd(m2, "tab")
	if v2.field != askThreads {
		t.Errorf("field %v, want threads", v2.field)
	}
	askRun(m2, keyCmd(m2, "ctrl+s"))
	if len(w2.asked) != 1 || w2.asked[0].Kind != "reply" || len(w2.asked[0].Threads) != 1 {
		t.Errorf("reply after a: %+v", w2.asked)
	}
}

// Another person's PR: v first; v a are taken; r and f are refused and keep the kind.
func TestAskOneOnTheirs(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, true)
	keyCmd(m, "@")
	v := askTop(t, m)
	if v.kind != review.RequestReview {
		t.Fatalf("first kind %q", v.kind)
	}
	s := screenOf(m)
	if !strings.Contains(s, "v PR 全体のレビュー") || !strings.Contains(s, "a 一言で頼む") ||
		strings.Contains(s, "r 返信案を作る") || strings.Contains(s, "f 指摘を直す") {
		t.Errorf("theirs:\n%s", s)
	}
	for _, k := range []string{"r", "f"} {
		keyCmd(m, k)
		if v.kind != review.RequestReview || m.status == "" {
			t.Errorf("%s on theirs: kind %q status %q", k, v.kind, m.status)
		}
	}
	keyCmd(m, "a")
	if v.kind != review.RequestAsk {
		t.Fatalf("a: kind %q", v.kind)
	}
	if s := screenOf(m); strings.Contains(s, "対象のスレッド") {
		t.Errorf("a on theirs shows threads:\n%s", s)
	}
	// An empty note is not sent; a note is.
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 0 || !strings.Contains(m.status, "一言を書いてください") {
		t.Fatalf("empty ask: %+v %q", w.asked, m.status)
	}
	keyCmd(m, "tab")
	typeNote(m, "この PR の意図は")
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || w.asked[0].Kind != "ask" || len(w.asked[0].Threads) != 0 || w.asked[0].Note != "この PR の意図は" {
		t.Fatalf("asked %+v", w.asked)
	}
	// And v comes back to the review.
	m2, w2, _ := askModel(t, true)
	keyCmd(m2, "@")
	keyCmd(m2, "a")
	keyCmd(m2, "v")
	askRun(m2, keyCmd(m2, "ctrl+s"))
	if len(w2.asked) != 1 || w2.asked[0].Kind != "review" {
		t.Errorf("review after a: %+v", w2.asked)
	}
}

// A change before its PR: a first, headed as before the PR, with no threads' field;
// whitespace is no note; 2 KiB + 1 is refused (r and f: ask_local_test.go).
func TestAskOneBeforeThePR(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	m.ov.PRNumber = 0
	keyCmd(m, "@")
	v := askTop(t, m)
	s := screenOf(m)
	if v.kind != review.RequestAsk || !strings.Contains(s, "PR の前") || !strings.Contains(s, "a 一言で頼む") ||
		strings.Contains(s, "r 返信案を作る") || strings.Contains(s, "f 指摘を直す") || strings.Contains(s, "v PR 全体") ||
		strings.Contains(s, "対象のスレッド") || strings.Contains(s, "#0") {
		t.Errorf("before the PR:\n%s", s)
	}
	keyCmd(m, "a")
	if v.kind != review.RequestAsk {
		t.Fatal("a changed the kind")
	}
	keyCmd(m, "tab")
	if v.field != askNote {
		t.Fatalf("tab: field %v", v.field)
	}
	keyCmd(m, "tab")
	if v.field != askKinds {
		t.Fatalf("tab round: field %v", v.field)
	}
	keyCmd(m, "tab")
	typeNote(m, "   ")
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 0 || !strings.Contains(m.status, "一言を書いてください") {
		t.Errorf("blank note: %+v %q", w.asked, m.status)
	}
	v.ta.SetValue(strings.Repeat("a", review.MaxRequestNoteBytes+1))
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 0 {
		t.Errorf("a note over 2 KiB was sent")
	}
	v.ta.SetValue(strings.Repeat("a", review.MaxRequestNoteBytes))
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || w.asked[0].Kind != "ask" || len(w.asked[0].Threads) != 0 {
		t.Errorf("a note of exactly 2 KiB: %+v (%q)", w.asked, m.status)
	}
}

// A closed change is not asked in any kind; the use case's refusal keeps the screen.
func TestAskOneRefusals(t *testing.T) {
	t.Parallel()
	m, _, _ := askModel(t, false)
	m.ov.State = string(review.StateClosed)
	m.ov.PRNumber = 0
	keyCmd(m, "@")
	if _, ok := m.top().(*askView); ok {
		t.Error("a closed change opened the screen")
	}
	m, w, _ := askModel(t, false)
	m.ov.PRNumber = 0
	w.err = review.ErrRequestKindOpen
	keyCmd(m, "@")
	keyCmd(m, "tab")
	typeNote(m, "x")
	askRun(m, keyCmd(m, "ctrl+s"))
	if _, ok := m.top().(*askView); !ok || m.status == "" {
		t.Errorf("a refused ask: top %T status %q", m.top(), m.status)
	}
	// The keys' line names the kinds taken before the PR.
	if k := m.top().(*askView).keys(m); !strings.Contains(k, "r/f/a") {
		t.Errorf("keys %q", k)
	}
}

// The overview's field names what each case takes.
func TestAskBoxOneKinds(t *testing.T) {
	t.Parallel()
	own, _, _ := askModel(t, false)
	theirs, _, _ := askModel(t, true)
	none, _, _ := askModel(t, false)
	none.ov.PRNumber = 0
	for name, c := range map[string]struct {
		m    *Model
		want []string
		not  []string
	}{
		"own":    {own, []string{"@r", "@f", "@a 一言で頼む"}, nil},
		"theirs": {theirs, []string{"@a 一言で頼む", "レビュー"}, []string{"@r ", "@f "}},
		"no PR":  {none, []string{"@r レビュー", "@f 直す", "@a 一言で頼む"}, []string{"@r 返信案", "@f 指摘"}},
	} {
		s := screenOf(c.m)
		for _, w := range c.want {
			if !strings.Contains(s, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, s)
			}
		}
		for _, w := range c.not {
			if strings.Contains(s, w) {
				t.Errorf("%s has %q:\n%s", name, w, s)
			}
		}
	}
}

// The screen before the PR fits the small terminals.
func TestAskOneSizesBeforeThePR(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		m, _, _ := askModel(t, false)
		m.ov.PRNumber = 0
		m.width, m.height = sz[0], sz[1]
		keyCmd(m, "@")
		lines := strings.Split(screenOf(m), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: wide line %q", sz[0], sz[1], l)
			}
		}
	}
}

// The dashboard's @: rows before the PR open the screen, a planned branch and a group do
// not; the request rows of a change before its PR read no #0.
func TestDashAskBeforeThePR(t *testing.T) {
	t.Parallel()
	// Section 3's row of the repository opened in (a change with no PR).
	h := newHere(t, true)
	c := h.c
	h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題", Role: "mine", State: "open"}})
	c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "open", Updated: reposNow}}}})
	press2(c, "3")
	if len(c.dashRows()) != 1 || c.dashRows()[0].Number != 0 {
		t.Fatalf("rows %v:\n%s", dashOrder(c), crossScreen(c))
	}
	press2(c, "@")
	if c.inner != c.here {
		t.Fatalf("went into %p, not its screen %p (status %q)", c.inner, c.here, c.status)
	}
	v, ok := c.here.top().(*askView)
	if !ok {
		t.Fatalf("top %T", c.here.top())
	}
	if s := crossScreen(c); v.kind != review.RequestAsk || !strings.Contains(s, "PR の前") {
		t.Errorf("kind %q:\n%s", v.kind, s)
	}
	if c.enterAsk {
		t.Error("the ask is left for the next change opened")
	}
}

func TestDashAskRowsRefused(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	for name, r := range map[string]readmodel.DashRow{
		"planned":              {Section: readmodel.DashLocal, Kind: readmodel.DashPlanned},
		"planned with a id":    {Section: readmodel.DashLocal, Kind: readmodel.DashPlanned, ChangeID: "chg_x"},
		"group":                {Section: readmodel.DashApprovals, Kind: readmodel.DashGroup, ChangeID: "chg_x"},
		"closed":               {Section: readmodel.DashLocal, Kind: readmodel.DashChange, ChangeID: "chg_x", Closed: true},
		"not imported, no PR":  {Section: readmodel.DashLocal, Kind: readmodel.DashChange},
		"section 1 not in":     {Section: readmodel.DashReview, Kind: readmodel.DashOther, Number: 3},
		"mine PR not imported": {Section: readmodel.DashMine, Kind: readmodel.DashMinePR, Number: 3},
	} {
		c.status = ""
		if cmd := c.dashAsk(r); cmd != nil || c.enterAsk || c.status == "" {
			t.Errorf("%s: cmd %v, enterAsk %v, status %q", name, cmd != nil, c.enterAsk, c.status)
		}
	}
}

// Section 4's approval row of a change before its PR (publish_pr) is asked on: it is not
// refused as "not here" (it may go on to need an import or a way in).
func TestDashAskOnPublishRow(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	r := readmodel.DashRow{Section: readmodel.DashApprovals, Kind: readmodel.DashApproval, Key: "api", ChangeID: "chg_x",
		Change: &readmodel.CrossRow{Repo: "api", ChangeID: "chg_x", State: "open"}}
	c.dashAsk(r)
	if strings.Contains(c.status, "この行では頼めません") {
		t.Errorf("refused as not here: %q", c.status)
	}
	r.ChangeID = ""
	c.status = ""
	if cmd := c.dashAsk(r); cmd != nil || !strings.Contains(c.status, "この行では頼めません") {
		t.Errorf("a row with no change and no PR: cmd %v status %q", cmd != nil, c.status)
	}
}

// The preview's field on rows before the PR has @r, @f and @a; a planned branch has none.
func TestDashAskBoxBeforeThePR(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	local := readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashChange, ChangeID: "chg_x"}
	got := strings.Join(c.dashAskBox(local, 80), "\n")
	if !strings.Contains(got, "@r レビュー ・ @f 直す ・ @a 一言で頼む") {
		t.Errorf("local change:\n%s", got)
	}
	narrow := c.dashAskBox(local, 24)
	if s := strings.Join(narrow, "\n"); !strings.Contains(s, "@r レビュー") || !strings.Contains(s, "@a 一言で頼む") {
		t.Errorf("narrow:\n%s", s)
	}
	for _, l := range narrow {
		if ansi.StringWidth(l) > 24 {
			t.Errorf("wide line %q", l)
		}
	}
	if got := c.dashAskBox(readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashPlanned}, 80); got != nil {
		t.Errorf("planned: %v", got)
	}
	own := readmodel.DashRow{Section: readmodel.DashMine, Kind: readmodel.DashChange, Number: 7, ChangeID: "chg_x"}
	if got := strings.Join(c.dashAskBox(own, 80), "\n"); !strings.Contains(got, "@a 一言で頼む") || !strings.Contains(got, "@r") {
		t.Errorf("own PR:\n%s", got)
	}
	theirs := readmodel.DashRow{Section: readmodel.DashReview, Kind: readmodel.DashOther, Number: 7}
	if got := strings.Join(c.dashAskBox(theirs, 80), "\n"); !strings.Contains(got, "@a 一言で頼む") {
		t.Errorf("theirs:\n%s", got)
	}
}

// A request before the PR has no #0 on the dashboard's rows of section 4.
func TestDashRequestRowNoPRNumber(t *testing.T) {
	t.Parallel()
	row := xrow("api", "chg_loc000000000000000000001", "user")
	row.Title = "Local only"
	api := okRepo("api", row)
	api.Requests = []readmodel.CrossRequest{
		{ID: dashStuckRQ, ChangeID: "chg_loc000000000000000000001", PR: 0, Title: "Local only", Kind: "ask", State: "queued",
			CreatedAt: reposNow.Add(-time.Minute), UpdatedAt: reposNow.Add(-time.Minute)},
	}
	c := reposModel(t, reposOpts(), 140, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	rpress(c, "4")
	s := crossScreen(c)
	if !strings.Contains(s, "一言") || !strings.Contains(s, "api") {
		t.Fatalf("no request row:\n%s", s)
	}
	if strings.Contains(s, "#0") {
		t.Errorf("a request before the PR reads #0:\n%s", s)
	}
	// Its band names the change by its title in place of the number.
	if !strings.Contains(s, "api Local only") {
		t.Errorf("the band lacks the change's title:\n%s", s)
	}
}

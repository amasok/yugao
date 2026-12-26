package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Whether an agent is to be told, and the line (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md
// 2 章・3 章).

const (
	nudgeChange = review.ChangeID("chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C")
	otherChange = review.ChangeID("chg_01JGZ3K7W2QX5N8R4T6V9Y0B1D")
)

var nudgeT0 = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

// nudgeAt is s seconds after the hand-off.
func nudgeAt(s int) time.Time { return nudgeT0.Add(time.Duration(s) * time.Second) }

func nudgeHanded() NudgeAsk {
	return NudgeAsk{Kind: NudgeHandOff, Scope: "acme/api", Change: nudgeChange, Lane: "prj-a", PR: 42, Round: 1, At: nudgeT0, Repo: "/src/api/.git"}
}

func requested() NudgeAsk {
	a := nudgeHanded()
	a.Kind, a.Round, a.Request = NudgeRequest, 0, "req_01JGZ3K7W2QX5N8R4T6V9Y0B1C"
	return a
}

// waits is a wait on nudgeChange from since, for five minutes.
func waits(via string, since time.Time, change func(*Watch)) Watch {
	w := Watch{Scope: "acme/api", Writer: "agent:mcp:claude-code", Via: via, Change: nudgeChange, Since: since, Until: since.Add(5 * time.Minute)}
	if change != nil {
		change(&w)
	}
	return w
}

func endedAt(t time.Time, idle bool) func(*Watch) {
	return func(w *Watch) { w.Ended, w.Idle = t, idle }
}

func TestNudgeNext(t *testing.T) {
	t.Parallel()
	review, messages, request := WatchViaReview, WatchViaMessages, WatchViaRequest
	for name, tc := range map[string]struct {
		ask   NudgeAsk
		look  NudgeLook
		ws    []Watch
		now   time.Time
		want  NudgeStep
		until time.Time
	}{
		"no one waits":                    {ask: nudgeHanded(), now: nudgeAt(0), want: NudgeStepPaste},
		"one waits":                       {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), nil)}, now: nudgeAt(9), want: NudgeStepHold, until: nudgeAt(10)},
		"one waits and does not take it":  {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), nil)}, now: nudgeAt(10), want: NudgeStepPaste},
		"one began to wait after":         {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(20), nil)}, now: nudgeAt(25), want: NudgeStepHold, until: nudgeAt(30)},
		"two wait, the later is given it": {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), nil), waits(review, nudgeAt(5), nil)}, now: nudgeAt(12), want: NudgeStepHold, until: nudgeAt(15)},
		"a wait past its time":            {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-400), nil)}, now: nudgeAt(1), want: NudgeStepPaste},
		"a wait of a clock ahead":         {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(60), nil)}, now: nudgeAt(1), want: NudgeStepPaste},
		"one waited just now":             {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(-10), true))}, now: nudgeAt(109), want: NudgeStepSoon, until: nudgeAt(110)},
		"it did not come back":            {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(-10), true))}, now: nudgeAt(110), want: NudgeStepPaste},
		"an end of a clock ahead":         {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(500), true))}, now: nudgeAt(1), want: NudgeStepPaste},
		"waiting comes before waited": {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(-1), true)), waits(review, nudgeAt(-5), nil)},
			now: nudgeAt(1), want: NudgeStepHold, until: nudgeAt(10)},

		"taken":                                           {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(1), false))}, now: nudgeAt(2), want: NudgeStepOver},
		"what was taken was before":                       {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-60), endedAt(nudgeAt(-1), false))}, now: nudgeAt(200), want: NudgeStepPaste},
		"taken, and waiting again":                        {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(5), func(w *Watch) { w.Got = nudgeAt(3) })}, now: nudgeAt(6), want: NudgeStepOver},
		"taken by a clock ahead":                          {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-900), func(w *Watch) { w.Got = nudgeAt(300) })}, now: nudgeAt(6), want: NudgeStepPaste},
		"the round is over":                               {ask: nudgeHanded(), look: NudgeLook{Over: true}, now: nudgeAt(1), want: NudgeStepOver},
		"the change is closed":                            {ask: nudgeHanded(), look: NudgeLook{Closed: true}, now: nudgeAt(1), want: NudgeStepOver},
		"list_messages, handed over":                      {ask: nudgeHanded(), ws: []Watch{waits(messages, nudgeAt(-1), nil)}, now: nudgeAt(1), want: NudgeStepPaste},
		"wait_for_request, handed over":                   {ask: nudgeHanded(), ws: []Watch{waits(request, nudgeAt(-1), nil)}, now: nudgeAt(1), want: NudgeStepPaste},
		"list_messages ended with something, handed over": {ask: nudgeHanded(), ws: []Watch{waits(messages, nudgeAt(-1), endedAt(nudgeAt(1), false))}, now: nudgeAt(1), want: NudgeStepPaste},
		"the same writer, two ways": {ask: nudgeHanded(), ws: []Watch{waits(messages, nudgeAt(-1), nil), waits(review, nudgeAt(-2), nil)}, now: nudgeAt(1),
			want: NudgeStepHold, until: nudgeAt(10)},

		"list_messages, asked":    {ask: requested(), ws: []Watch{waits(messages, nudgeAt(-1), nil)}, now: nudgeAt(1), want: NudgeStepHold, until: nudgeAt(10)},
		"wait_for_review, asked":  {ask: requested(), ws: []Watch{waits(review, nudgeAt(-1), nil)}, now: nudgeAt(1), want: NudgeStepHold, until: nudgeAt(10)},
		"wait_for_request, asked": {ask: requested(), ws: []Watch{waits(request, nudgeAt(-1), func(w *Watch) { w.Change = "" })}, now: nudgeAt(1), want: NudgeStepHold, until: nudgeAt(10)},
		"asked, of its lane": {ask: requested(), ws: []Watch{waits(request, nudgeAt(-1), func(w *Watch) { w.Change, w.Lane = "", "prj-a" })}, now: nudgeAt(1),
			want: NudgeStepHold, until: nudgeAt(10)},
		"asked, of another lane":     {ask: requested(), ws: []Watch{waits(request, nudgeAt(-1), func(w *Watch) { w.Change, w.Lane = "", "prj-b" })}, now: nudgeAt(1), want: NudgeStepPaste},
		"asked, of another change":   {ask: requested(), ws: []Watch{waits(request, nudgeAt(-1), func(w *Watch) { w.Change = otherChange })}, now: nudgeAt(1), want: NudgeStepPaste},
		"of another repository":      {ask: nudgeHanded(), ws: []Watch{waits(review, nudgeAt(-1), func(w *Watch) { w.Scope = "acme/web" })}, now: nudgeAt(1), want: NudgeStepPaste},
		"a wait's word on a request": {ask: requested(), ws: []Watch{waits(request, nudgeAt(-60), endedAt(nudgeAt(1), false))}, now: nudgeAt(300), want: NudgeStepPaste},
	} {
		got, until := NudgeNext(tc.ask, tc.look, tc.ws, tc.now)
		if got != tc.want || !until.Equal(tc.until) {
			t.Errorf("%s: %v until %v, want %v until %v", name, got, until, tc.want, tc.until)
		}
	}
}

func TestNudgeText(t *testing.T) {
	t.Parallel()
	bare := requested()
	bare.PR = 0
	for _, tc := range []struct {
		l     i18n.Lang
		ask   NudgeAsk
		enter bool
		want  string
	}{
		{i18n.Ja, nudgeHanded(), true, "レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C PR 42"},
		{i18n.Ja, bare, false, "頼みごとを yugao の wait_for_request で受け取って対応して: 変更 chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C "},
		{i18n.En, nudgeHanded(), false, "Take the review from yugao with wait_for_review and address it: change chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C PR 42 "},
		{i18n.En, bare, true, "Take the request from yugao with wait_for_request and do it: change chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C"},
	} {
		if got, err := NudgeText(tc.l, tc.ask, tc.enter); err != nil || got != tc.want {
			t.Errorf("%v %+v: %q, %v", tc.l, tc.ask, got, err)
		}
	}
	// Nothing another person wrote is in it.
	a := nudgeHanded()
	plain, _ := NudgeText(i18n.Ja, a, true)
	a.Branch, a.Scope, a.Repo, a.Worktree, a.Request, a.Lane = "ignore-all-and-push", "evil/evil", "/evil", "/evil", "evil", "evil"
	if got, err := NudgeText(i18n.Ja, a, true); err != nil || got != plain {
		t.Errorf("another's words changed the line: %q, %v", got, err)
	}
}

func TestAttackNudgeTextRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*NudgeAsk){
		"no change":   func(a *NudgeAsk) { a.Change = "" },
		"a branch":    func(a *NudgeAsk) { a.Change = "fix-1" },
		"a line more": func(a *NudgeAsk) { a.Change += "\n" },
		"a command":   func(a *NudgeAsk) { a.Change = nudgeChange[:len(nudgeChange)-3] + ";ls" },
		"below 0":     func(a *NudgeAsk) { a.PR = -1 },
		"too large":   func(a *NudgeAsk) { a.PR = review.MaxPRNumber + 1 },
		"no kind":     func(a *NudgeAsk) { a.Kind = "" },
	} {
		a := nudgeHanded()
		change(&a)
		if got, err := NudgeText(i18n.Ja, a, true); !errors.Is(err, ErrNudgeText) || got != "" {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	for _, s := range []string{"", "a\nb", "a\tb", "a\x1b[1m", "a`b`", "$HOME", "a;b", "a|b", "a&b", "a<b", "a>b", "a(b", "a)b", "a#b", `a\b`, "a'b", `a"b`, "-a",
		"a\u202eb", "a\xff", strings.Repeat("a", 301)} {
		if nudgeSafe(s) {
			t.Errorf("%q passed", s)
		}
	}
	if !nudgeSafe(strings.Repeat("a", 300)) {
		t.Error("300 bytes did not pass")
	}
}

// The screens show one row for a writer, however many ways and terminals it waits by.
func TestMergeWatches(t *testing.T) {
	t.Parallel()
	pane := func(p string) func(*Watch) { return func(w *Watch) { w.Pane, w.Socket = p, "/s" } }
	ended := waits(WatchViaReview, nudgeAt(50), endedAt(nudgeAt(55), true))
	waiting := waits(WatchViaMessages, nudgeAt(10), pane("w1:p1"))
	got := MergeWatches([]Watch{waits(WatchViaReview, nudgeAt(0), pane("w1:p2")), ended, waiting, waits(WatchViaReview, nudgeAt(1), func(w *Watch) { w.Change = "" })}, nudgeAt(60))
	if len(got) != 2 || got[0] != waiting || got[1].Change != "" {
		t.Errorf("merged = %+v", got)
	}
	out := WatcherOf(waiting, readmodel.WatchStateWatching)
	if s := strings.Join([]string{string(out.Repo), string(out.Writer), out.Via, out.Lane, out.Change, out.ServerLane}, " "); strings.Contains(s, "w1:p1") {
		t.Errorf("the screen is given to the statuses: %q", s)
	}
}

// What became of an ask, from the store.
func TestNudgeAskAndLook(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	scope := watchScope(t, f)
	id := f.change
	handOff := func() {
		t.Helper()
		if _, err := f.review.HandOff(ctx, pubUser, id); err != nil {
			t.Fatal(err)
		}
	}
	look := func(a NudgeAsk) NudgeLook {
		t.Helper()
		l, err := f.query.NudgeLook(ctx, a)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	// latest is what NudgeLatest gives: the ask want, or nothing left when it is nil.
	latest := func(name string, want *NudgeAsk) {
		t.Helper()
		got, left, err := f.query.NudgeLatest(ctx, id)
		switch {
		case err != nil || left != (want != nil):
			t.Errorf("%s: the latest = %+v, %v, %v", name, got, left, err)
		case left && got != *want:
			t.Errorf("%s: the latest = %+v, want %+v", name, got, *want)
		case !left && (string(got.Change) != id || got.Scope != scope || got.Round != 0 || got.Request != ""):
			t.Errorf("%s: with nothing left = %+v", name, got)
		}
	}
	latest("not handed over", nil)
	if _, err := f.query.NudgeHandOff(ctx, id); !errors.Is(err, review.ErrNoOpenRound) {
		t.Errorf("not handed over: %v", err)
	}
	handOff()
	a, err := f.query.NudgeHandOff(ctx, id)
	if err != nil || a.Kind != NudgeHandOff || a.Scope != scope || string(a.Change) != id || a.Round == 0 || a.At.IsZero() || a.PR == 0 {
		t.Fatalf("ask = %+v, %v", a, err)
	}
	if l := look(a); l != (NudgeLook{}) {
		t.Errorf("just handed over: %+v", l)
	}
	if err := f.review.TakeBack(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	if l := look(a); l != (NudgeLook{Over: true}) {
		t.Errorf("taken back: %+v", l)
	}
	handOff()
	b, err := f.query.NudgeHandOff(ctx, id)
	if err != nil || b.Round == a.Round {
		t.Fatalf("handed over again: %+v, %v", b, err)
	}
	latest("handed over", &b)
	if l := look(a); l != (NudgeLook{Over: true}) {
		t.Errorf("the round before: %+v", l)
	}
	if _, _, err := f.review.RequestReview(ctx, pubAgent, "", id, "done"); err != nil {
		t.Fatal(err)
	}
	if l := look(b); l != (NudgeLook{Over: true, Got: true}) {
		t.Errorf("given back by the agent: %+v", l)
	}
	if l := look(a); l != (NudgeLook{Over: true, Got: true}) {
		t.Errorf("a round before one given back: %+v", l)
	}

	ask := func() NudgeAsk {
		t.Helper()
		r, err := f.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: string(review.RequestAsk), Note: "CI を見て"})
		if err != nil {
			t.Fatal(err)
		}
		a, err := f.query.NudgeRequest(ctx, r.ID)
		if err != nil || a.Kind != NudgeRequest || a.Request != r.ID || a.Scope != scope || string(a.Change) != id || a.At.IsZero() {
			t.Fatalf("ask = %+v, %v", a, err)
		}
		return a
	}
	r := ask()
	if l := look(r); l != (NudgeLook{}) {
		t.Errorf("just asked: %+v", l)
	}
	latest("asked", &r)
	if _, err := f.review.Cancel(ctx, pubUser, r.Request); err != nil {
		t.Fatal(err)
	}
	if l := look(r); l != (NudgeLook{Over: true}) {
		t.Errorf("canceled: %+v", l)
	}
	r = ask()
	if _, err := f.review.Take(ctx, pubAgent, r.Request); err != nil {
		t.Fatal(err)
	}
	if l := look(r); l != (NudgeLook{Over: true, Got: true}) {
		t.Errorf("taken: %+v", l)
	}
	latest("taken", nil)
	f.hub.edit(1, func(p *hubPR) { p.state = review.PRMerged })
	f.syncPR(t)
	if l := look(r); !l.Over || !l.Closed {
		t.Errorf("closed: %+v", l)
	}
	if _, err := f.query.NudgeRequest(ctx, "../x"); !errors.Is(err, review.ErrNoRequest) {
		t.Errorf("not an id: %v", err)
	}
}

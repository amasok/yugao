package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The edges of i on a line of another person's pull request
// (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 3 章).

// Which threads i goes on with: only a question not resolved, not outdated, now on the very
// lines; the newest, and of two of the same time the later in the list.
func TestAskQuestionOnEdges(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	q := func(id string, mods ...func(th *readmodel.Thread)) readmodel.Thread {
		th := lineQuestion(id, "RIGHT", 3, 3, review.TalkOpen, t0)
		for _, mod := range mods {
			mod(&th)
		}
		return th
	}
	noFirst := func(th *readmodel.Thread) { th.Talk.First = nil }
	for _, tc := range []struct {
		name        string
		threads     []readmodel.Thread
		side        string
		start, line int
		want        string
	}{
		{"outdated", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Outdated, th.Anchor.Current = true, nil })}, "RIGHT", 3, 3, ""},
		{"outdated with a place left", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Outdated = true })}, "RIGHT", 3, 3, ""},
		{"no place now", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Current = nil })}, "RIGHT", 3, 3, ""},
		{"no anchor", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor = nil })}, "RIGHT", 3, 3, ""},
		{"no talk", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Talk = nil })}, "RIGHT", 3, 3, ""},
		{"not a question", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Question = false })}, "RIGHT", 3, 3, ""},
		{"an empty side is the head's", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Side = "" })}, "RIGHT", 3, 3, "a"},
		{"an empty side is not the base's", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Side = "" })}, "LEFT", 3, 3, ""},
		{"a start of 0 is one line", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Current.StartLine = 0 })}, "RIGHT", 3, 3, "a"},
		{"a start of 0 is not a range", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Current.StartLine = 0 })}, "RIGHT", 2, 3, ""},
		{"another file's line 3", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Current.Path = "b.go" })}, "RIGHT", 3, 3, ""},
		{"moved here since", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.StartLine, th.Anchor.Line = 9, 9 })}, "RIGHT", 3, 3, "a"},
		{"moved away since", []readmodel.Thread{q("a", func(th *readmodel.Thread) { th.Anchor.Current.StartLine, th.Anchor.Current.Line = 9, 9 })}, "RIGHT", 3, 3, ""},
		{"no first word, the later of the two", []readmodel.Thread{q("a", noFirst), q("b", noFirst)}, "RIGHT", 3, 3, "b"},
		{"one with its first word wins, first", []readmodel.Thread{q("a"), q("b", noFirst)}, "RIGHT", 3, 3, "a"},
		{"one with its first word wins, last", []readmodel.Thread{q("b", noFirst), q("a")}, "RIGHT", 3, 3, "a"},
		{"the same time, the later", []readmodel.Thread{q("a"), q("b")}, "RIGHT", 3, 3, "b"},
	} {
		m, _ := theirsDiff(i18n.Ja, 100, false, tc.threads...)
		got := ""
		if th := m.questionOn("a.go", tc.side, tc.start, tc.line); th != nil {
			got = th.ID
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// failAsk refuses StartThread and Say while err is set, counting the calls.
type failAsk struct {
	askRec
	err   error
	calls int
}

func (r *failAsk) StartThread(ctx context.Context, by actor.Actor, in app.CommentInput) (review.Thread, review.Message, error) {
	r.calls++
	if r.err != nil {
		return review.Thread{}, review.Message{}, r.err
	}
	return r.askRec.StartThread(ctx, by, in)
}

// A question that could not be saved stays in the input, nothing is waited for, and it can
// be saved again. One that goes on with a thread the same.
func TestAskSaveFailsKeepsTheWords(t *testing.T) {
	t.Parallel()
	for _, going := range []bool{false, true} {
		var ths []readmodel.Thread
		if going {
			ths = []readmodel.Thread{lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, time.Time{})}
		}
		m, _ := theirsDiff(i18n.Ja, 100, false, ths...)
		rec := &failAsk{err: errors.New("the head moved")}
		rec.sayErr = rec.err
		m.opt.Review = rec
		onLine(t, m, "three")
		keyCmd(m, "i")
		saveInput(t, m, "なぜ?")
		if m.input == nil || m.input.saving || m.input.body() != "なぜ?" || !m.isErr || m.dview.made != "" {
			t.Fatalf("going %v: input %+v, status %q, made %q", going, m.input, m.status, m.dview.made)
		}
		rec.sayErr, rec.err = nil, nil
		saveInput(t, m, "なぜ?")
		if m.input != nil || len(rec.started)+len(rec.says) != 1 {
			t.Errorf("going %v: again: input %v, started %+v, says %+v", going, m.input != nil, rec.started, rec.says)
		}
	}
}

// ctrl+s pressed again, and esc, while it is saved write it once and lose nothing.
func TestAskSavedOnceWhilePressedTwice(t *testing.T) {
	t.Parallel()
	m, _ := theirsDiff(i18n.Ja, 100, false)
	rec := &failAsk{}
	m.opt.Review = rec
	onLine(t, m, "three")
	keyCmd(m, "i")
	m.input.ta.SetValue("なぜ?")
	first := keyCmd(m, "ctrl+s")
	second := keyCmd(m, "ctrl+s")
	keyCmd(m, "esc")
	if second != nil || m.input == nil || m.input.asking {
		t.Fatalf("while saving: cmd %v, input %+v", second != nil, m.input)
	}
	for _, msg := range msgsOf(first) {
		m.update(msg)
	}
	if rec.calls != 1 || m.input != nil {
		t.Errorf("calls %d, input %v", rec.calls, m.input != nil)
	}
}

// Saved for a change no longer the open one: nothing is waited for on the other's diff.
func TestAskMadeNotKeptForAnotherChange(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, false)
	onLine(t, m, "three")
	keyCmd(m, "i")
	m.input.ta.SetValue("なぜ?")
	cmd := keyCmd(m, "ctrl+s")
	msgs := msgsOf(cmd)
	m.changeID = "chg_y"
	for _, msg := range msgs {
		m.update(msg)
	}
	if len(rec.started) != 1 || rec.started[0].Change != "chg_x" || m.dview.made != "" {
		t.Errorf("started %+v, made %q", rec.started, m.dview.made)
	}
}

// The thread made read where the diff has no row for it (no diff, no files, another file,
// outdated): the cursor stays on a row there is, and it is not waited for again.
func TestAskPlaceMadeWithNoRow(t *testing.T) {
	t.Parallel()
	made := func() readmodel.Thread {
		return lineQuestion("th_new", "RIGHT", 3, 3, review.TalkAwaitingAgent, time.Time{})
	}
	for _, tc := range []struct {
		name string
		mod  func(m *Model, th *readmodel.Thread)
	}{
		{"no diff yet", func(m *Model, _ *readmodel.Thread) { m.diff = nil }},
		{"a diff of no files", func(m *Model, _ *readmodel.Thread) { m.diff = &readmodel.Diff{HeadOID: fakeHeadOID} }},
		{"a range not read yet", func(m *Model, _ *readmodel.Thread) { m.dview.rng.mode = app.RangeSinceReview }},
		{"another file's", func(_ *Model, th *readmodel.Thread) { th.Anchor.Path, th.Anchor.Current.Path = "b.go", "b.go" }},
		{"the lines not in the diff", func(_ *Model, th *readmodel.Thread) {
			th.Anchor.StartLine, th.Anchor.Line, th.Anchor.Current.StartLine, th.Anchor.Current.Line = 900, 900, 900, 900
		}},
		{"the tree focused", func(m *Model, _ *readmodel.Thread) { m.dview.treeFocus = true }},
	} {
		m, _ := theirsDiff(i18n.Ja, 100, false)
		onLine(t, m, "twenty")
		th := made()
		tc.mod(m, &th)
		ov := *m.ov
		ov.Threads = []readmodel.Thread{th}
		m.ov = &ov
		m.ovGen++
		m.dview.made = "th_new"
		m.dview.placeMade(m)
		_ = screenOf(m)
		if d := m.dview; d.made != "" || d.cursor < 0 || (len(d.rows) > 0 && d.cursor >= len(d.rows)) {
			t.Errorf("%s: made %q, cursor %d of %d rows", tc.name, d.made, d.cursor, len(d.rows))
		}
	}
}

// A range begun before the change is read again is not stretched over to the heading of the
// thread just made: the cursor stays on a line while a range is selected, as with every
// other key that moves it (j, G, }, search, n).
func TestAskPlaceMadeLeavesNoRangeToTheHeading(t *testing.T) {
	t.Parallel()
	m, _ := theirsDiff(i18n.Ja, 100, false)
	onLine(t, m, "three")
	keyCmd(m, "i")
	saveInput(t, m, "なぜ?")
	onLine(t, m, "twenty") // (another hunk, before the change is read again)
	keyCmd(m, "V")
	ov := *m.ov
	ov.Threads = []readmodel.Thread{lineQuestion("th_new", "RIGHT", 3, 3, review.TalkAwaitingAgent, time.Time{})}
	m.ov = &ov
	m.ovGen++
	m.dview.placeMade(m)
	if d := m.dview; d.anchor >= 0 && d.rows[d.cursor].kind != rowLine {
		t.Errorf("a range is selected from row %d to row %d, a %v (not a line)", d.anchor, d.cursor, d.rows[d.cursor].kind)
	}
}

// V's ranges: kept in their hunk, on the base's side only with removed lines and no added one.
func TestAskRanges(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		from        string
		keys        []string
		side        string
		start, line int
	}{
		{"down past the hunk's end", "three", []string{"j", "j", "j", "j", "j", "j"}, "RIGHT", 3, 5},
		{"to the end of the file", "three", []string{"G"}, "RIGHT", 3, 5},
		{"up over removed to context", "4", []string{"k", "k"}, "LEFT", 2, 4},
		{"removed and added", "3", []string{"j", "j"}, "RIGHT", 3, 3},
		{"added and removed, upwards", "three", []string{"k", "k"}, "RIGHT", 3, 3},
		{"context alone", "1", []string{"j"}, "RIGHT", 1, 2},
	} {
		m, rec := theirsDiff(i18n.Ja, 100, false)
		onLine(t, m, tc.from)
		keyCmd(m, "V")
		for _, k := range tc.keys {
			keyCmd(m, k)
		}
		keyCmd(m, "i")
		saveInput(t, m, "なぜ?")
		if len(rec.started) != 1 || rec.started[0].Side != tc.side || rec.started[0].StartLine != tc.start || rec.started[0].Line != tc.line {
			t.Errorf("%s: started %+v", tc.name, rec.started)
		}
		if m.dview.anchor >= 0 {
			t.Errorf("%s: the range is still selected", tc.name)
		}
	}
}

// i from the other ways the diff is looked at: from the screen to send and with a search
// on, it asks; on the tree and with a range's diff still read, it writes nothing; on a
// thread's diff since it was made (F), it is refused.
func TestAskFromOtherStates(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		mod  func(m *Model)
		asks bool
		want *i18n.Text
	}{
		{"from the screen to send", func(m *Model) { m.dview.fromSend = &sendJump{} }, true, nil},
		{"a search on", func(m *Model) { m.dview.search.term = "three" }, true, nil},
		{"the tree focused", func(m *Model) { _ = screenOf(m); m.dview.treeFocus = true }, false, nil},
		{"a range not read yet", func(m *Model) { m.dview.rng.mode = app.RangeSinceReview }, false, nil},
		{"since a thread was made (F)", func(m *Model) { m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff }, false, &tDiffNoCommentFix},
	} {
		m, rec := theirsDiff(i18n.Ja, 120, false)
		m.height = 40
		onLine(t, m, "three")
		tc.mod(m)
		keyCmd(m, "i")
		if tc.asks {
			if m.input == nil || m.input.kind != inQuestion {
				t.Errorf("%s: input %v, status %q", tc.name, m.input, m.status)
			}
			continue
		}
		if m.input != nil || len(rec.started)+len(rec.says) != 0 || (tc.want != nil && m.status != tc.want.In(m.lang)) {
			t.Errorf("%s: input %v, status %q", tc.name, m.input != nil, m.status)
		}
	}
}

// One's own published pull request keeps its keys; on a closed one of another's, i on a
// question's heading stays the thread's and i on its line says it is not open.
func TestAskOwnPublishedAndClosed(t *testing.T) {
	t.Parallel()
	m, rec := theirsDiff(i18n.Ja, 100, true)
	m.ov.State = "published"
	onLine(t, m, "three")
	keyCmd(m, "i")
	if m.input != nil || m.status != tThreadKeysOn.In(m.lang) {
		t.Errorf("own published i: input %v, status %q", m.input != nil, m.status)
	}
	keyCmd(m, "c")
	if m.input == nil || m.input.kind != inLine || !m.saysNow(m.input.kind) {
		t.Errorf("own published c: status %q", m.status)
	} else {
		saveInput(t, m, "見て")
		if len(rec.started) != 1 || len(rec.drafted) != 0 {
			t.Errorf("own published c: started %+v, drafted %+v", rec.started, rec.drafted)
		}
	}

	m, rec = theirsDiff(i18n.Ja, 100, false, lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, time.Time{}))
	m.ov.State = "closed"
	onLine(t, m, "three")
	keyCmd(m, "i")
	if m.input != nil || m.status != tInputNotOpen.In(m.lang) || len(rec.says)+len(rec.started) != 0 {
		t.Errorf("closed, the line: input %v, status %q", m.input != nil, m.status)
	}
}

// The keys' line at 80 columns in the places design.md 2.1 leaves to the others: since the
// last sending, Markdown with R working, a line with a question under it.
func TestAskHintsMorePlaces(t *testing.T) {
	t.Parallel()
	md := sampleFile()
	md.Path = "docs/a.md"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, tc := range []struct {
			name string
			m    func() *Model
			want []i18n.Text
		}{
			{"Markdown, R works", func() *Model {
				m, _ := theirsDiff(l, 80, false)
				m.diff.Files[0] = md
				m.dview.built = ""
				return m
			}, []i18n.Text{tKeyDraftToSend, tKeyAskOnly, tKeyRange, tKeyThreads, tKeySince}},
			{"a question under the line", func() *Model {
				m, _ := theirsDiff(l, 80, false, lineQuestion("th_a", "RIGHT", 3, 3, review.TalkOpen, time.Time{}))
				return m
			}, []i18n.Text{tKeyDraftToSend, tKeyAskOnly, tKeyRange, tKeyThreads, tKeySince}},
		} {
			m := tc.m()
			onLine(t, m, "three")
			got := m.top().keys(m)
			if want := hintJoin(l, tc.want...); got != want {
				t.Errorf("%s %v: keys %q, want %q", tc.name, l, got, want)
			}
			if cellWidth(got) > 80 || strings.Contains(got, "\n") {
				t.Errorf("%s %v: %d cells", tc.name, l, cellWidth(got))
			}
		}
	}
}

// What the keys' line leaves to ? (design.md 2.1: C where R does not work) is still read
// there as drawn, not cut off the line, and so is that the question is never sent.
func TestAskHelpNotCutOff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		w    int
		want []string
	}{
		{80, []string{"C 全体のコメント", "GitHub に送らない"}},
		{120, []string{"C 全体のコメント", "esc 範囲をやめる", "今の行について書く"}},
	} {
		m, _ := theirsDiff(i18n.Ja, tc.w, false)
		m.height = 200
		keyCmd(m, "?")
		s := screenOf(m)
		for _, want := range tc.want {
			if !strings.Contains(s, want) {
				t.Errorf("? at %d columns does not show %q", tc.w, want)
			}
		}
	}
}

// On the real store, what was asked on removed lines, on a range and on one line is found
// again on those lines only, and not once resolved (the places as readmodel gives them).
func TestAskQuestionOnThroughStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFixture(t)
	id := theirsEmpty(t, f)
	type place struct {
		side        string
		start, line int
	}
	places := []place{{"LEFT", 3, 3}, {"LEFT", 3, 4}, {"RIGHT", 3, 3}, {"RIGHT", 3, 4}, {"RIGHT", 4, 4}}
	ids := map[place]string{}
	for _, p := range places {
		th, _, err := f.tui.Review.StartThread(ctx, actor.UserTUI, app.CommentInput{Change: id, Path: "a.go",
			Side: p.side, StartLine: p.start, Line: p.line, Body: "なぜ?"})
		if err != nil {
			t.Fatalf("%+v: %v", p, err)
		}
		ids[p] = string(th.ID)
	}
	found := func(p place) string {
		t.Helper()
		ov, err := f.tui.Query.Overview(ctx, actor.UserTUI, id)
		if err != nil {
			t.Fatal(err)
		}
		m := &Model{ov: &ov}
		if th := m.questionOn("a.go", p.side, p.start, p.line); th != nil {
			return th.ID
		}
		return ""
	}
	for _, p := range places {
		if got := found(p); got != ids[p] {
			t.Errorf("%+v: found %q, want %q", p, got, ids[p])
		}
	}
	gone := places[1]
	if _, err := f.tui.Review.Resolve(ctx, actor.UserTUI, ids[gone]); err != nil {
		t.Fatal(err)
	}
	if got := found(gone); got != "" {
		t.Errorf("resolved: found %q", got)
	}
}

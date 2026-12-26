package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// fitKeys (openspec key-hints design.md 2 章): six items at most with "? すべて", dropped
// from the right to the width less 2, "? すべて" cut last; the empty items dropped.
func TestFitKeys(t *testing.T) {
	t.Parallel()
	seven := "a 1  b 2  c 3  d 4  e 5  f 6  g 7"
	for _, tc := range []struct {
		name string
		keys string
		w    int
		all  bool
		want string
	}{
		{"seven, all", seven, 100, true, "a 1  b 2  c 3  d 4  e 5  ? すべて"},
		{"seven, not all", seven, 100, false, "a 1  b 2  c 3  d 4  e 5  f 6"},
		{"empty items", "  a 1      b 2  ", 100, true, "a 1  b 2  ? すべて"},
		{"three spaces", "a 1   b 2", 100, true, "a 1  b 2  ? すべて"},
		{"nothing", "", 100, true, "? すべて"},
		{"nothing, not all", "", 100, false, ""},
		{"drops from the right", "aaaa 1  bbbb 2  cccc 3", 30, true, "aaaa 1  bbbb 2  ? すべて"},
		{"20", "aaaa 1  bbbb 2  cccc 3", 20, true, "aaaa 1  ? すべて"},
		{"under 20 is 20", "aaaa 1  bbbb 2  cccc 3", 5, true, "aaaa 1  ? すべて"},
		{"one item too wide, not all", strings.Repeat("x", 30), 20, false, ""},
		{"the screen's own ?", "enter 開く  ? ヘルプ  q 終わる", 100, true, "enter 開く  q 終わる  ? すべて"},
		{"the screen's own ?, not all", "enter 開く  ? ヘルプ", 100, false, "enter 開く"},
	} {
		if got := fitKeys(tc.keys, tc.w, tc.all, i18n.Ja); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
		if got := fitKeys(tc.keys, tc.w, tc.all, i18n.Ja); cellWidth(got) > max(tc.w, 20)-2 {
			t.Errorf("%s: %q is wider than %d", tc.name, got, max(tc.w, 20)-2)
		}
	}
	long := fitKeys(strings.Repeat("あ", 40), 20, true, i18n.Ja)
	if long != "? すべて" {
		t.Errorf("a long item with ? すべて: %q", long)
	}
	if got := hintKeys(" \x1b[1mc\x1b[m コメント  V 範囲   }/{ スレッド  ? すべて"); !slices.Equal(got, []string{"c", "V", "}/{", "?"}) {
		t.Errorf("hintKeys = %q", got)
	}
}

// hintCase is a place and state of design-screens.md 1 章 and the keys its line shows.
type hintCase struct {
	name string
	make func(t *testing.T, l i18n.Lang, w, h int) *Model
	keys []string
	// has are words the line must have (labels that tell states apart).
	has []i18n.Text
}

// notKeyHeads are the heads of items that are no key ("文字 絞り込む": type to filter), in
// English.
var notKeyHeads = map[string]string{"文字": "type"}

// onRow puts the diff's cursor on the first row ok takes.
func onRow(t *testing.T, m *Model, ok func(r row) bool) {
	t.Helper()
	d := m.dview
	d.build(m)
	for i, r := range d.rows {
		if ok(r) {
			d.cursor = i
			return
		}
	}
	t.Fatalf("no such row in %d rows", len(d.rows))
}

// onLine puts the diff's cursor on the line that says text.
func onLine(t *testing.T, m *Model, text string) {
	t.Helper()
	onRow(t, m, func(r row) bool { return r.kind == rowLine && r.line.Text.String() == text })
}

// hintDiff is diffModel in l at w x h, with mod applied before the rows are made.
func hintDiff(l i18n.Lang, w, h int, files []readmodel.DiffFile, mod func(m *Model), threads ...readmodel.Thread) *Model {
	m := diffModel(files, threads...)
	m.lang, m.width, m.height = l, w, h
	m.ov.ReviewedOID = fakeHeadOID
	if mod != nil {
		mod(m)
	}
	m.dview.built = ""
	return m
}

func hintThread(id string, fixes int) readmodel.Thread {
	th := fakeLineThread(id, "a.go", "RIGHT", 3, 3, fakeComment("cm_"+id, me, "見て"))
	th.Comments[0].Draft = false                                             // (handed to the agent)
	th.Talk = &readmodel.ThreadTalk{State: string(review.TalkAwaitingAgent)} // (one's own change's)
	for i := range fixes {
		th.FixCommits = append(th.FixCommits, readmodel.FixCommit{OID: fmt.Sprintf("%040d", i+1)})
	}
	return th
}

func hintGHThread(id string, draft, mine bool) readmodel.Thread {
	th := hintThread(id, 0)
	th.Origin, th.Talk, th.Reached = string(review.OriginGitHub), nil, true
	th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true, CanResolve: true, Mine: mine}
	if draft {
		th.ReplyDraft = &readmodel.ReplyDraft{ID: "rp_1", Body: "直しました", WrittenBy: "agent:cli", AuthorKind: "agent"}
	}
	return th
}

func hintCases() []hintCase {
	sample := []readmodel.DiffFile{sampleFile()}
	line := func(mod func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, mod)
			onLine(t, m, "three")
			return m
		}
	}
	pane := func(drafts ...readmodel.DraftItem) func(m *Model) {
		return func(m *Model) {
			m.convPane = true
			m.conv = convState{key: "k", change: m.changeID, drafts: drafts}
		}
	}
	waiting := readmodel.DraftItem{Thread: "th_w", Kind: "line", Path: "a.go", Line: 3, Body: "案", AuthorKind: "agent", Proposal: "waiting"}
	md := readmodel.DiffFile{Path: "docs/a.md", Status: "modified", Hunks: sampleFile().Hunks}
	big := readmodel.DiffFile{Path: "big.go", Status: "added", Hunks: []readmodel.DiffHunk{{NewStart: 1, NewLines: largeLines + 1}}}
	for i := range largeLines + 1 {
		big.Hunks[0].Lines = append(big.Hunks[0].Lines, readmodel.DiffLine{Kind: "add", New: i + 1, Text: "x"})
	}
	thread := func(th readmodel.Thread, fold bool) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, nil, th)
			if fold {
				m.dview.setOpen(m, th.ID, false)
			}
			onRow(t, m, func(r row) bool { return r.kind == rowThread && r.thread == th.ID })
			return m
		}
	}
	tab := func(which tabKind, mod func(m *Model), threads ...readmodel.Thread) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, mod, threads...)
			m.stack[len(m.stack)-1] = m.newTabs(which)
			return m
		}
	}
	push := func(v view, threads ...readmodel.Thread) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, nil, threads...)
			m.pushView(v)
			return m
		}
	}
	withdrawn := func(open bool, sel string) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			th := fakeLineThread("th_wdn", "a.go", "RIGHT", 3, 3)
			th.Withdrawn = true
			m := tab(tabAgent, func(m *Model) {
				m.conv = convState{key: "k", change: m.changeID, withdrawn: readmodel.WithdrawnDrafts{Total: 1,
					Drafts: []readmodel.WithdrawnDraft{{ID: "rp_1", ThreadID: th.ID, Body: "案", WrittenBy: "agent:cli", WithdrawnBy: "agent:cli", Version: 1, Reason: "直った"}}}}
			}, th)(t, l, w, h)
			at := viewOf[*agentTab](m)
			at.wdOpen, at.sel = open, sel
			return m
		}
	}
	suggested := func(t *testing.T, l i18n.Lang, w, h int) *Model {
		th := fakeLineThread("th_sug", "a.go", "RIGHT", 3, 3)
		m := tab(tabAgent, func(m *Model) {
			m.conv = convState{key: "k", change: m.changeID, suggested: []readmodel.WithdrawSuggestion{
				{ID: "rp_1", ThreadID: th.ID, Body: "案", WrittenBy: "agent:cli", SuggestedBy: "agent:cli", Version: 1, Reason: "直った"}}}
		}, th)(t, l, w, h)
		viewOf[*agentTab](m).sel = sugPrefix + "rp_1"
		return m
	}
	draftOnly := hintThread("th_d", 0)
	draftOnly.Comments[0].Draft = true
	withDraft := hintThread("th_wd", 1)
	withDraft.Comments = append(withDraft.Comments, fakeComment("cm_d2", me, "下書き"))
	withDraft.Comments[1].Draft = true
	resolvedThread := hintThread("th_rs", 0)
	resolvedThread.State, resolvedThread.Talk.State = "resolved", string(review.TalkResolved)
	planned := func(fixes int, state string) readmodel.Thread {
		th := hintThread("th_pl", fixes)
		th.State, th.Talk.State, th.Plan = state, state, planOf("accepted", 1, "直します")
		th.Plan.Fixes = th.FixCommits
		return th
	}
	fixedBefore := planned(1, "open") // (a fix linked before the plan was accepted)
	fixedBefore.Plan.Fixes = nil
	ghWaiting := hintGHThread("th_gw", true, false)
	ghWaiting.ReplyDraft.Proposal = "waiting"
	ghMine := hintGHThread("th_gm", true, true)
	ghMine.ReplyDraft.WrittenBy, ghMine.ReplyDraft.AuthorKind = "user:tui", "user"
	return []hintCase{
		// 1.1
		{"line", line(nil), []string{"c", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeySince}},
		{"line, no last review", line(func(m *Model) { m.ov.ReviewedOID = "" }), []string{"c", "V", "}/{", "n/N", "C", "?"}, nil},
		{"line, since the last review", line(func(m *Model) {
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, m.diff
		}), []string{"c", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeyWholeRange}},
		{"line, since the last review, sent", line(func(m *Model) {
			m.ov.SentOID = m.ov.ReviewedOID
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, m.diff
		}), []string{"c", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeySent}},
		{"line, sent, no last review", line(func(m *Model) { m.ov.ReviewedOID, m.ov.SentOID = "", m.ov.ReviewedOID }),
			[]string{"c", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeySent}},
		{"line, since the last sending", line(func(m *Model) {
			m.ov.SentOID = m.ov.ReviewedOID
			m.dview.rng.mode, m.dview.rng.diff = app.RangeSent, m.diff
		}), []string{"c", "V", "}/{", "n/N", "R", "?"}, []i18n.Text{tKeyWholeRange}},
		{"Markdown", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, []readmodel.DiffFile{md}, nil)
			onLine(t, m, "three")
			return m
		}, []string{"c", "V", "}/{", "p", "R", "?"}, nil},
		{"pane, a proposal waiting", line(pane(waiting)), []string{"@", "a", "e", "x", "c", "?"}, []i18n.Text{tKeyDropProposal}},
		{"pane, none", line(pane()), []string{"@", "c", "V", "}/{", "n/N", "?"}, nil},
		{"big file folded", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, []readmodel.DiffFile{big}, nil)
			onRow(t, m, func(r row) bool { return r.kind == rowLarge })
			return m
		}, []string{"enter", "n/N", "?"}, nil},
		{"binary", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			return hintDiff(l, w, h, []readmodel.DiffFile{{Path: "b.png", Status: "added", Binary: true}}, nil)
		}, []string{"n/N", "?"}, nil},
		{"hunk's heading", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, nil)
			onRow(t, m, func(r row) bool { return r.kind == rowHunk })
			return m
		}, []string{"}/{", "n/N", "R", "?"}, nil},
		// 1.2
		{"range", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, nil)
			onLine(t, m, "three")
			m.dview.anchor = m.dview.cursor
			return m
		}, []string{"j/k", "c", "esc", "?"}, nil},
		{"fix commits' diff", line(func(m *Model) {
			m.dview.rng.mode, m.dview.rng.diff = app.RangeThread, m.diff
		}), []string{"esc", "n/N", "?"}, nil},
		{"from the screen to send", line(func(m *Model) { m.dview.fromSend = &sendJump{nth: 1, of: 1} }), []string{"}/{", "enter", "H/esc", "?"}, nil},
		// 1.3
		{"file tree", line(func(m *Model) { m.dview.treeFocus = true }), []string{"enter", "l/esc", "?"}, nil},
		{"file list", push(&filesView{}), []string{"enter", "?"}, nil},
		{"preview", push(&previewView{}), []string{"c", "}/{", "enter", "p", "m", "?"}, nil},
		// 1.4
		// 1.4 after review-layout's stage 3
		{"thread open, fix commits", thread(hintThread("th_f", 1), false), []string{"r", "X", "z", "enter", "?"}, []i18n.Text{tKeyTalk}},
		{"thread open", thread(hintThread("th_o", 0), false), []string{"r", "X", "z", "enter", "?"}, []i18n.Text{tKeyTalk, tKeyResolveX}},
		{"thread open, resolved", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := hintDiff(l, w, h, sample, nil, resolvedThread)
			m.dview.setOpen(m, resolvedThread.ID, true) // (folded at first)
			onRow(t, m, func(r row) bool { return r.kind == rowThread && r.thread == resolvedThread.ID })
			return m
		}, []string{"r", "X", "z", "enter", "?"}, []i18n.Text{tKeyReopenX}},
		{"thread open, drafts of before", thread(withDraft, false), []string{"e", "r", "X", "z", "?"}, []i18n.Text{tKeyEditDraft}},
		{"thread open, plan accepted", thread(planned(0, "open"), false), []string{"x", "r", "X", "z", "?"}, []i18n.Text{tKeyDropProposal, tKeyFold}},
		{"thread open, plan accepted after a fix", thread(fixedBefore, false), []string{"x", "r", "X", "z", "?"}, []i18n.Text{tKeyDropProposal}},
		{"thread open, plan accepted and fixed", thread(planned(1, "open"), false), []string{"X", "r", "F", "z", "x", "?"}, []i18n.Text{tKeyThisFix}},
		{"thread open, plan accepted, fixed and resolved", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			th := planned(1, "resolved")
			m := hintDiff(l, w, h, sample, nil, th)
			m.dview.setOpen(m, th.ID, true)
			onRow(t, m, func(r row) bool { return r.kind == rowThread && r.thread == th.ID })
			return m
		}, []string{"X", "r", "F", "z", "?"}, []i18n.Text{tKeyReopenX}},
		{"GitHub thread open", thread(hintGHThread("th_gn", false, true), false), []string{"r", "@", "X", "z", "enter", "?"}, []i18n.Text{tKeyReplyIt, tKeyAsk}},
		{"GitHub thread, a proposal waiting", thread(ghWaiting, false), []string{"a", "e", "x", "@", "r", "?"}, []i18n.Text{tKeyDropProposal}},
		{"GitHub thread, one's draft", thread(ghMine, false), []string{"a", "e", "r", "@", "X", "?"}, []i18n.Text{tRespKeysPick}},
		{"thread folded", thread(hintThread("th_z", 0), true), []string{"z", "enter", "}/{", "?"}, nil},
		// 1.5
		{"comments", tab(tabComments, nil, hintThread("th_c", 0)), []string{"enter", "r", "X", "d", "f", "?"}, nil},
		{"comments filtered", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			th := hintThread("th_c", 0)
			th.Status = []string{string(review.StatusNew)}
			m := tab(tabComments, nil, th)(t, l, w, h)
			viewOf[*commentsTab](m).filter = review.StatusNew
			return m
		}, []string{"enter", "r", "X", "d", "F", "?"}, nil},
		{"comments, none", tab(tabComments, nil), []string{"C", "?"}, nil},
		// 1.6
		{"response, draft", push(&responseView{thread: "th_g"}, hintGHThread("th_g", true, true)), []string{"a", "e", "t", "r", "d", "?"}, []i18n.Text{tRespKeysPick, tRespKeyResolve, tKeyToDiff}},
		{"response, draft on another's thread", push(&responseView{thread: "th_g"}, hintGHThread("th_g", true, false)), []string{"a", "e", "r", "d", "?"}, nil},
		{"response, a proposal waiting", push(&responseView{thread: "th_gw", sec: secReply}, ghWaiting), []string{"a", "e", "x", "@", "d", "?"}, []i18n.Text{tRespKeyDrop}},
		{"response, no draft", push(&responseView{thread: "th_g"}, hintGHThread("th_g", false, false)), []string{"e", "r", "@", "s", "d", "?"}, nil},
		// 1.7
		// 1.7 after review-layout's stage 3
		{"thread screen, draft", push(&threadView{thread: "th_wd"}, withDraft), []string{"r", "e", "D", "X", "F", "?"}, []i18n.Text{tKeyTalk}},
		{"thread screen", push(&threadView{thread: "th_f"}, hintThread("th_f", 1)), []string{"r", "X", "F", "m", "?"}, []i18n.Text{tKeyTalk}},
		{"thread screen, drafts only", push(&threadView{thread: "th_d"}, draftOnly), []string{"e", "D", "r", "m", "?"}, []i18n.Text{tKeyTalk}},
		// 1.8
		{"agent tab, waiting", tab(tabAgent, pane(waiting)), []string{"a", "e", "x", "@", "enter", "?"}, nil},
		{"agent tab, none", tab(tabAgent, pane()), []string{"@", "?"}, nil},
		{"agent tab, a suggested withdrawal", suggested, []string{"w", "x", "u", "e", "enter", "?"},
			[]i18n.Text{tSugKeyAll, tSugKeyOne, tSugKeyKeep, tKeyEditIt, tAgentKeyDiff}},
		{"agent tab, withdrawn drafts folded", withdrawn(false, wdFoldID), []string{"enter", "?"}, []i18n.Text{tWdKeyOpen}},
		{"agent tab, withdrawn drafts open", withdrawn(true, wdFoldID), []string{"enter", "?"}, []i18n.Text{tWdKeyClose}},
		{"agent tab, a withdrawn draft", withdrawn(true, wdPrefix+"rp_1"), []string{"u", "enter", "z", "?"},
			[]i18n.Text{tWdKeyRestore, tAgentKeyDiff, tWdKeyFold}},
	}
}

// T1・T2 (design.md 4 章): each place's line is one line of at most six items, within 78
// cells at a width of 80, its keys as the table says, in Japanese and English; and each key
// on it is in the screen's part of the key list (?).
func TestKeyHintsTable(t *testing.T) {
	t.Parallel()
	for _, tc := range slices.Concat(hintCases(), hintCases2(), hintCasesAsk(), hintCasesSeen()) {
		for _, sz := range [][2]int{{80, 24}, {100, 30}} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				label := fmt.Sprintf("%s %dx%d %v", tc.name, sz[0], sz[1], l)
				m := tc.make(t, l, sz[0], sz[1])
				raw := m.top().keys(m)
				// The screen hands over at most six items, five where "? all keys" joins
				// them (design.md 2 章): fitKeys dropping more is a mistake to stop here.
				most := hintMax
				if m.helpReachable() {
					most--
				}
				if n := len(hintItems(raw)); n > most {
					t.Errorf("%s: %d items handed over, at most %d: %q", label, n, most, raw)
				}
				lines := m.keyLines(raw)
				if len(lines) != 1 {
					t.Fatalf("%s: %d lines", label, len(lines))
				}
				line := ansi.Strip(lines[0])
				if w := cellWidth(line) - 1; w > sz[0]-2 {
					t.Errorf("%s: %d cells: %q", label, w, line)
				}
				// The frame's last line is it.
				frame := strings.Split(ansi.Strip(m.render()), "\n")
				if got := frame[len(frame)-1]; strings.TrimRight(got, " ") != strings.TrimRight(line, " ") {
					t.Errorf("%s: the frame's last line %q, not %q", label, got, line)
				}
				keys := hintKeys(line)
				want := slices.Clone(tc.keys)
				for i, k := range want {
					if en, ok := notKeyHeads[k]; ok && l == i18n.En {
						want[i] = en
					}
				}
				if len(keys) > hintMax || !slices.Equal(keys, want) {
					t.Errorf("%s: keys %q, want %q (%q)", label, keys, want, line)
				}
				for _, h := range tc.has {
					if !strings.Contains(line, h.In(l)) {
						t.Errorf("%s: no %q in %q", label, h.In(l), line)
					}
				}
				// Where ? does not open the key list (K7: typing, a name, @), the line has
				// every key there is: none is left to the list.
				if l != i18n.Ja || !m.helpReachable() {
					continue
				}
				for _, k := range keys {
					if k != "?" && !helpHasKey(m, m.top(), k) && !(k == "@" && helpListHasKey(m, m.top(), k)) {
						t.Errorf("%s: %q is not in the key list", label, k)
					}
				}
			}
		}
	}
}

// k3Keys are the keys that mean the same everywhere (K3): they are looked for in the
// anywhere and vim parts of the key list, not the screen's.
var k3Keys = map[string]bool{"j/k": true, "}/{": true, "n/N": true, "esc": true, "H/L": true, "gg/G": true,
	"q": true, "A": true, "ctrl+d/ctrl+u": true, "]u/[u": true, "]u/]r": true}

// helpHasKey reports whether key is at the head of an item of the screen's part of the
// key list in Japanese (design.md 4 章): after the indent, two spaces or "・", a word
// one of whose parts split at "/" is each part of key. The keys of K3 are looked for in
// the anywhere and vim parts.
func helpHasKey(m *Model, v view, key string) bool {
	ja := *m
	ja.lang = i18n.Ja
	lines := v.help(&ja)
	if k3Keys[key] {
		lines = helpLines(&ja, v, ja.askKey())
	}
	return headsHave(lines, key)
}

// headsHave reports whether key is at the head of an item of lines (helpHasKey).
func headsHave(lines []string, key string) bool {
	heads := map[string]bool{}
	for _, l := range lines {
		// A screen's first line begins with its name and one space (" プレビュー enter …"):
		// the word after it is at an item's head too.
		if f := strings.Fields(l); len(f) > 1 && strings.HasPrefix(l, " "+f[0]+" ") && !strings.HasPrefix(l, " "+f[0]+"  ") {
			heads[f[1]] = true
		}
		for _, chunk := range strings.Split(strings.ReplaceAll(l, "・", "  "), "  ") {
			w, _, _ := strings.Cut(strings.TrimSpace(chunk), " ")
			for _, p := range strings.Split(w, "/") {
				heads[p] = true
			}
			heads[w] = true
		}
	}
	if heads[key] {
		return true
	}
	for _, p := range strings.Split(key, "/") {
		if !heads[p] {
			return false
		}
	}
	return true
}

// ? shows "? すべて" only where it opens the key list (K7): with the input open, a y/N
// question or a picker, it is not on the line; where it is, ? opens the list.
func TestKeyHintsAllOnlyWhereHelpOpens(t *testing.T) {
	t.Parallel()
	m := hintDiff(i18n.Ja, 100, 30, []readmodel.DiffFile{sampleFile()}, nil)
	all := tKeysAll.In(i18n.Ja)
	if !strings.HasSuffix(ansi.Strip(m.keyLines(m.top().keys(m))[0]), all) {
		t.Fatal("no ? すべて on the diff")
	}
	m.ask("消しますか", func() tea.Cmd { return nil })
	if strings.Contains(ansi.Strip(m.render()), all) {
		t.Error("? すべて under a y/N question")
	}
	m.confirm = nil
	l := &listView{filtering: true}
	m.pushView(l)
	if m.helpReachable() {
		t.Error("? reachable while filtering")
	}
	l.filtering = false
	if !m.helpReachable() {
		t.Error("? not reachable on the list")
	}
	press(m, "?")
	if !m.help {
		t.Error("? did not open the key list where the line says it does")
	}
	if m.helpReachable() {
		t.Error("? reachable on the key list")
	}
}

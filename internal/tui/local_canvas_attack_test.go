package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// longPaths moves the model's threads of sort.go deep down a tree, with line numbers told
// apart.
func longPaths(m *Model) {
	const dir = "internal/very/deeply/nested/package/of/the/repository/"
	for _, i := range []int{0, 3} {
		a := *m.ov.Threads[i].Anchor
		a.Path = dir + a.Path
		if a.Current != nil {
			c := *a.Current
			c.Path = a.Path
			a.Current = &c
		}
		m.ov.Threads[i].Anchor = &a
	}
	m.ov.UnreadAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: dir + "sort.go", Line: 41}
}

// From 40 to 140 cells, in both languages, no line of the overview is over its width, whose
// turn it is stays in the heading, and the file and line of what is not read stay.
func TestLocalOverviewEveryWidthAttack(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		turn := "あなたの番 (ラウンド 2)"
		if lang == i18n.En {
			turn = "round 2)"
		}
		for _, long := range []bool{false, true} {
			m := canvasModel(t, 120, 60)
			m.lang = lang
			if long {
				longPaths(m)
			}
			var bad []string
			for w := 40; w <= 140; w++ {
				m.width = w
				for _, l := range strings.Split(screenOf(m), "\n") {
					if cellWidth(l) > w {
						bad = append(bad, itoa(w)+" screen: "+l)
					}
				}
				title := strings.Split(screenOf(m), "\n")[0]
				if !strings.Contains(title, turn) {
					bad = append(bad, itoa(w)+" turn: "+title)
				}
				body := ansi.Strip(strings.Join(m.overviewLines(m.oview, w-1), "\n"))
				for _, l := range strings.Split(body, "\n") {
					// (a rule's title longer than the screen is clipped by the frame)
					if cellWidth(l) > w && !strings.HasPrefix(l, gl().Rule) {
						bad = append(bad, itoa(w)+" body: "+l)
					}
				}
				// (in the parentheses of what is not read, not the list of threads)
				if !strings.Contains(body, "sort.go:41)") {
					bad = append(bad, itoa(w)+" no sort.go:41)")
				}
				if !strings.Contains(body, "sort_test.go:30") {
					bad = append(bad, itoa(w)+" no sort_test.go:30")
				}
			}
			if len(bad) > 0 {
				t.Errorf("%v long=%v: %d bad, the first:\n%s", lang, long, len(bad), strings.Join(bad[:min(len(bad), 8)], "\n"))
			}
		}
	}
}

// The agent tab's rows keep the line's number at every width, also with a long path and
// words not read, and no line is over the width.
func TestAgentListEveryWidthAttack(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, h := range []int{14, 60} {
			m := canvasModel(t, 120, h)
			m.lang = lang
			// The open thread (not the one picked: its heading has its line too) on a file
			// of a long name: a row shows the name alone.
			a := *m.ov.Threads[3].Anchor
			a.Path = "a_very_long_file_name_for_the_sorting_of_the_tasks.go"
			a.Current = nil
			m.ov.Threads[3].Anchor = &a
			m.ov.Threads[3].Unread = 100000
			m.top().(*tabsView).cur = tabAgent
			var bad []string
			for w := 40; w <= 140; w++ {
				m.width = w
				out := screenOf(m)
				for _, l := range strings.Split(out, "\n") {
					if cellWidth(l) > w {
						bad = append(bad, itoa(w)+" over: "+l)
					}
				}
				if h == 60 && !strings.Contains(out, ".go:41") {
					bad = append(bad, itoa(w)+" no .go:41")
				}
			}
			if len(bad) > 0 {
				t.Errorf("%v h=%d: %d bad, the first:\n%s", lang, h, len(bad), strings.Join(bad[:min(len(bad), 8)], "\n"))
			}
		}
	}
}

// Control and direction characters of an agent's name and lane reach neither the overview
// nor the diff's heading.
func TestWatcherControlsAttack(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 140, 40)
	watchAt(m, readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{Writer: "agent:mcp:x\x1b]0;pwn\x07\u202ey\nz", Lane: "l\x1b[2J\r\n\u2066ane",
		State: readmodel.WatchStateWatching, Since: canvasNow.Add(-time.Minute)}}})
	for w := 1; w <= 100; w++ {
		s := m.watchShort(w)
		if cellWidth(s) > w || strings.ContainsAny(s, "\x1b\x07\r\n\u202e\u2066") {
			t.Fatalf("%d: %q", w, s)
		}
	}
}

// A long thread with a plan, a reply draft and versions: the plan and the draft are never
// cut, every element is shown or counted once, and the plan's old versions are before it.
func TestPlanAndDraftCutAttack(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 60)
	th := m.ov.Threads[0]
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r", Body: "返信", State: "draft", Proposal: "waiting", AuthorKind: "agent"}
	for n := 0; n <= 10; n++ {
		for at := 0; at <= n; at++ {
			m.conv.msgs = nil
			for i := range n {
				by := "user:tui"
				if i%3 == 0 {
					by = "agent:mcp:x"
				}
				m.conv.msgs = append(m.conv.msgs, localWord("w"+itoa(i), th.ID, by, time.Duration(60-i)*time.Minute, "言葉"))
			}
			// after the at-th word, at its very time
			th.Plan.At = canvasNow.Add(-time.Duration(60-at+1) * time.Minute)
			flow := threadFlow(m, th)
			if flow[len(flow)-1].id != "draft" {
				t.Fatalf("n=%d at=%d: the draft is not last", n, at)
			}
			shown, hidden := map[string]bool{}, 0
			for _, l := range cardLines(m, th, flow, cardOpt{width: 80, cut: true}) {
				if strings.HasPrefix(l.block, cardGap) {
					s := strings.Fields(ansi.Strip(l.text))
					for _, f := range s {
						if c := int(f[0] - '0'); c >= 0 && c <= 9 {
							for _, r := range f {
								if r < '0' || r > '9' {
									c = -1
									break
								}
							}
							if c >= 0 {
								k := 0
								for _, r := range f {
									k = k*10 + int(r-'0')
								}
								hidden += k
								break
							}
						}
					}
					continue
				}
				shown[l.block] = true
			}
			if !shown["plan"] || !shown["draft"] || len(shown)+hidden != len(flow) {
				t.Errorf("n=%d at=%d: %d shown, %d counted, of %d: %v", n, at, len(shown), hidden, len(flow), shown)
			}
		}
	}
	m.versions = map[string][]readmodel.ProposalVersion{th.ID: {{Kind: kindPlan, Version: 1, Body: "old plan", AuthorKind: "agent", At: canvasNow.Add(-time.Hour)},
		{Kind: "reply", Version: 1, Body: "old reply", AuthorKind: "agent", At: canvasNow.Add(-time.Hour)}}}
	var ids []string
	for _, it := range m.screenFlow(th) {
		ids = append(ids, it.id)
	}
	s := " " + strings.Join(ids, " ") + " "
	if !strings.Contains(s, " v:plan:1 plan ") || !strings.HasSuffix(s, " v:reply:1 draft ") {
		t.Errorf("versions: %s", s)
	}
}

// How a resolved thread ended.
func TestResolvedWordsAttack(t *testing.T) {
	t.Parallel()
	m := canvasModel(t, 120, 40)
	rec := func(kind, pk string, ago time.Duration) readmodel.Message {
		return readmodel.Message{Kind: kind, ProposalKind: pk, CreatedAt: canvasNow.Add(-ago)}
	}
	fix := []readmodel.FixCommit{{OID: strings.Repeat("7", 40)}}
	lost := []readmodel.FixCommit{{OID: strings.Repeat("7", 40), Lost: true}}
	for _, tc := range []struct {
		name string
		th   readmodel.Thread
		ms   []readmodel.Message
		want string
	}{
		{"nothing", readmodel.Thread{}, nil, "解決"},
		{"thrown away", readmodel.Thread{}, []readmodel.Message{rec("discarded", "plan", time.Hour)}, "直さないことにした"},
		{"a reply thrown away", readmodel.Thread{}, []readmodel.Message{rec("discarded", "reply", time.Hour)}, "解決"},
		{"then a reply accepted", readmodel.Thread{}, []readmodel.Message{rec("discarded", "plan", time.Hour), rec("accepted", "reply", time.Minute)}, "解決"},
		{"a new plan since", readmodel.Thread{Plan: planOf("waiting", 2, "p")}, []readmodel.Message{rec("discarded", "plan", time.Hour)}, "解決"},
		{"the fix is lost", readmodel.Thread{FixCommits: lost}, []readmodel.Message{rec("discarded", "plan", time.Hour)}, "直さないことにした"},
		{"fixed otherwise", readmodel.Thread{FixCommits: fix}, []readmodel.Message{rec("discarded", "plan", time.Hour)}, "解決"},
	} {
		if got := m.resolvedWord(&tc.th, nil, tc.ms); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

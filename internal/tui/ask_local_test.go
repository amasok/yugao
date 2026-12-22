package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Asking the agent before the pull request (local-canvas design-ask.md 1 and 4.2 章): r a
// review of the change, f a fix of its local threads, a in one line.

// askTalkThread is a local thread at a.go:line in state, begun by the user's say.
func askTalkThread(id string, line int, state review.TalkState) readmodel.Thread {
	th := fakeLineThread(id, "a.go", "RIGHT", line, line)
	th.Talk = &readmodel.ThreadTalk{State: string(state), Says: 1,
		First: &readmodel.Message{ID: "msg_" + id, Author: termsafe.TextOf(string(actor.UserTUI)), AuthorKind: "user", Kind: "say", Body: "直して", Thread: id}}
	return th
}

// localAskModel is the fake change before its pull request, of threads.
func localAskModel(t *testing.T, threads ...readmodel.Thread) (*Model, *askWrites) {
	t.Helper()
	m, w, _ := askModel(t, false)
	m.ov.PRNumber, m.ov.State = 0, string(review.StateOpen)
	m.ov.Threads = threads
	return m, w
}

// localThreads are one of each state: open, awaited, a plan to accept, resolved, drafts
// alone, and GitHub's.
func localThreads() []readmodel.Thread {
	draft := talkThread("th_draft", string(review.TalkOpen), fakeComment("cm_d", me, "下書き"))
	return []readmodel.Thread{
		askTalkThread("th_open", 3, review.TalkOpen),
		askTalkThread("th_wait", 4, review.TalkAwaitingAgent),
		askTalkThread("th_plan", 5, review.TalkPlanWaiting),
		askTalkThread("th_done", 1, review.TalkResolved),
		draft,
		askGHThread("th_gh", 2, "bob", "auto", false, "unreplied"),
	}
}

func askLine(s, part string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, part) {
			return l
		}
	}
	return ""
}

func TestAskLocalFix(t *testing.T) {
	t.Parallel()
	m, w := localAskModel(t, localThreads()...)
	w.notIgnored = true
	if s := screenOf(m); !strings.Contains(s, "@r レビュー ・ @f 直す (2 件) ・ @a 一言で頼む") {
		t.Errorf("the overview's field:\n%s", s)
	}
	askRun(m, keyCmd(m, "@"))
	v := askTop(t, m)
	s := screenOf(m)
	if v.kind != review.RequestAsk || strings.Contains(s, "対象のスレッド") {
		t.Errorf("first kind %q:\n%s", v.kind, s)
	}
	askRun(m, keyCmd(m, "f"))
	s = screenOf(m)
	if v.kind != review.RequestFix || !strings.Contains(s, "未解決のスレッドを直してコミット (2 件)") || !strings.Contains(s, "対象のスレッド") {
		t.Fatalf("f: kind %q:\n%s", v.kind, s)
	}
	for part, want := range map[string]string{
		"a.go:3": "[✓] a.go:3", "a.go:4": "… agent の返事待ち", "a.go:5": "[ ] a.go:5",
	} {
		if l := askLine(s, part); !strings.Contains(l, want) || !strings.Contains(l, "あなた") {
			t.Errorf("row %s = %q, want %q", part, l, want)
		}
	}
	if l := askLine(s, "a.go:5"); !strings.Contains(l, "◆ 案が受け入れ待ち") {
		t.Errorf("the plan's row %q", l)
	}
	if len(v.ths) != 3 {
		t.Errorf("listed %+v", v.ths)
	}
	// .worktrees/ is not read nor warned about: no worktree is made.
	if v.ignoreAsked || strings.Contains(s, ".gitignore") {
		t.Errorf("asked %v:\n%s", v.ignoreAsked, s)
	}
	keyCmd(m, "tab")
	keyCmd(m, " ") // th_open out
	if s := screenOf(m); !strings.Contains(s, "コミット (1 件)") {
		t.Errorf("the count does not follow:\n%s", s)
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if m.confirm != nil || len(w.asked) != 1 || w.asked[0].Kind != "fix" || strings.Join(w.asked[0].Threads, ",") != "th_wait" || w.asked[0].Show {
		t.Errorf("asked %+v, status %q", w.asked, m.status)
	}
}

// r and v are the review, of no thread.
func TestAskLocalReview(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"r", "v"} {
		m, w := localAskModel(t, localThreads()...)
		keyCmd(m, "@")
		keyCmd(m, k)
		if s := screenOf(m); !strings.Contains(s, "変更全体を見て、気づいたことをスレッドに") || strings.Contains(s, "対象のスレッド") {
			t.Errorf("%s:\n%s", k, s)
		}
		askRun(m, keyCmd(m, "ctrl+s"))
		if len(w.asked) != 1 || w.asked[0].Kind != "review" || len(w.asked[0].Threads) != 0 {
			t.Errorf("%s asked %+v", k, w.asked)
		}
	}
}

// With no thread to fix, f says so and the kind stays.
func TestAskLocalFixNone(t *testing.T) {
	t.Parallel()
	m, w := localAskModel(t, localThreads()[3:]...)
	keyCmd(m, "@")
	keyCmd(m, "f")
	if v := askTop(t, m); v.kind != review.RequestAsk || !strings.Contains(m.status, "未解決のスレッドがありません") {
		t.Errorf("kind %q, status %q", v.kind, m.status)
	}
	if s := screenOf(m); !strings.Contains(s, "コミット (0 件)") {
		t.Errorf("screen:\n%s", s)
	}
	if len(w.asked) != 0 {
		t.Error("asked")
	}
}

// The user's drafts on the threads put in are handed on the user's y only.
func TestAskLocalFixDrafts(t *testing.T) {
	t.Parallel()
	mixed := askTalkThread("th_mixed", 3, review.TalkOpen)
	mixed.Comments = []readmodel.Comment{fakeComment("cm_1", me, "a"), fakeComment("cm_2", me, "b")}
	for _, key := range []string{"n", "y"} {
		m, w := localAskModel(t, mixed, askTalkThread("th_plain", 4, review.TalkOpen))
		keyCmd(m, "@")
		keyCmd(m, "f")
		askRun(m, keyCmd(m, "ctrl+s"))
		if m.confirm == nil || len(w.asked) != 0 || !strings.Contains(screenOf(m), "下書き 2 件も agent に見せて頼みますか (y/N)") {
			t.Fatalf("no confirmation, asked %+v:\n%s", w.asked, screenOf(m))
		}
		askRun(m, keyCmd(m, key))
		if key == "n" {
			if _, ok := m.top().(*askView); !ok || len(w.asked) != 0 {
				t.Errorf("n: top %T, asked %+v", m.top(), w.asked)
			}
			continue
		}
		if len(w.asked) != 1 || !w.asked[0].Show || len(w.asked[0].Threads) != 2 {
			t.Errorf("y: asked %+v", w.asked)
		}
	}
}

// 51 threads: 50 are listed and the one left out is said.
func TestAskLocalFixMany(t *testing.T) {
	t.Parallel()
	var ths []readmodel.Thread
	for i := range review.MaxRequestThreads + 1 {
		ths = append(ths, askTalkThread(fmt.Sprintf("th_%02d", i), 3, review.TalkOpen))
	}
	m, w := localAskModel(t, ths...)
	if s := screenOf(m); !strings.Contains(s, "@f 直す (50 件)") {
		t.Errorf("the overview's count:\n%s", s)
	}
	keyCmd(m, "@")
	keyCmd(m, "f")
	if v := askTop(t, m); len(v.ths) != review.MaxRequestThreads || v.cut != 1 {
		t.Fatalf("listed %d, cut %d", len(v.ths), v.cut)
	}
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || len(w.asked[0].Threads) != review.MaxRequestThreads || w.asked[0].Threads[0] != "th_00" {
		t.Errorf("asked %+v", w.asked)
	}
}

// The pull request made while the screen, or its y/N, is open: nothing is asked and the
// kinds are the pull request's.
func TestAskLocalPRMadeMeanwhile(t *testing.T) {
	t.Parallel()
	mixed := askTalkThread("th_mixed", 3, review.TalkOpen)
	mixed.Comments = []readmodel.Comment{fakeComment("cm_1", me, "a")}
	for _, th := range []readmodel.Thread{askTalkThread("th_open", 3, review.TalkOpen), mixed} {
		m, w := localAskModel(t, th)
		keyCmd(m, "@")
		keyCmd(m, "f")
		if th.ID == "th_mixed" {
			keyCmd(m, "ctrl+s")
			if m.confirm == nil {
				t.Fatal("no confirmation")
			}
		}
		m.ov.PRNumber, m.ov.State = 7, string(review.StatePublished)
		if m.confirm != nil {
			askRun(m, keyCmd(m, "y"))
		} else {
			askRun(m, keyCmd(m, "ctrl+s"))
		}
		v := askTop(t, m)
		if len(w.asked) != 0 || v.busy || v.kind != review.RequestReply || len(v.ths) != 0 || !strings.Contains(m.status, "PR が結び付きました") {
			t.Errorf("%s: asked %+v, kind %q, status %q", th.ID, w.asked, v.kind, m.status)
		}
	}
}

// The screen and the overview fit narrow terminals, in both languages.
func TestAskLocalSizes(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, sz := range [][2]int{{40, 24}, {80, 24}, {120, 30}} {
			m, _ := localAskModel(t, localThreads()...)
			m.lang, m.width, m.height = l, sz[0], sz[1]
			check := func(what string) {
				t.Helper()
				lines := strings.Split(screenOf(m), "\n")
				if len(lines) > sz[1] {
					t.Errorf("%v %v %s: %d lines", l, sz, what, len(lines))
				}
				for _, s := range lines {
					if ansi.StringWidth(s) > sz[0] {
						t.Errorf("%v %v %s: wide line %q", l, sz, what, s)
					}
				}
			}
			check("overview")
			keyCmd(m, "@")
			check("ask")
			keyCmd(m, "f")
			check("fix")
			if l == i18n.En && sz[0] == 120 && !strings.Contains(screenOf(m), "fixes the unresolved threads and commits (2 threads)") {
				t.Errorf("English:\n%s", screenOf(m))
			}
		}
	}
}

// On the dashboard's section 4 a request of a change before its pull request, once done,
// has the agent's word on its band, and a fix with no worktree no result row to accept.
func TestDashLocalFixDone(t *testing.T) {
	t.Parallel()
	const id = "chg_loc000000000000000000001"
	row := xrow("api", id, "user")
	row.Title = "Local only"
	api := okRepo("api", row)
	api.Requests = []readmodel.CrossRequest{
		{ID: dashDoneRQ, ChangeID: id, Title: "Local only", Kind: "fix", State: "done", Threads: 1, ResultNote: termsafe.TextOf("2 か所\n直した"),
			CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-time.Minute)},
	}
	c := reposModel(t, reposOpts(), 160, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	rpress(c, "4")
	rpress(c, "p") // the table alone
	if s := crossScreen(c); !strings.Contains(s, "終わりました (agent の申告: 2 か所 直した)") {
		t.Errorf("the band:\n%s", s)
	}
	q := &fakeQuery{changes: []*fakeChange{{ov: readmodel.Overview{ID: id, Title: "Local only", Role: "mine", State: "open"},
		reqs: []readmodel.Request{{ID: dashDoneRQ, ChangeID: id, Kind: "fix", State: "done", Branch: "feat/x"}}}}}
	// (even a row written with a result past the use case)
	q.changes[0].reqs[0].ResultOID = strings.Repeat("ab", 20)
	if items, _, err := dashReadResults(context.Background(), q, id); err != nil || len(items) != 0 {
		t.Errorf("results %+v %v", items, err)
	}
	if got := crossStateWord(i18n.Ja, readmodel.CrossRequest{State: "done", PR: 7, ResultNote: termsafe.TextOf("x")}); got != reqStateWord(i18n.Ja, "done") {
		t.Errorf("a pull request's request: %q", got)
	}
}

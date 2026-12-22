package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to publish and the overview once it is sent (openspec/changes/local-canvas
// design-publish.md, cards 7 and 8 of #262).

// canvasPV is the screen of card 7.
func canvasPV(id string) readmodel.PublishPreview {
	return readmodel.PublishPreview{ChangeID: id, Repo: "acme/tasknote", Viewer: "you", PushURL: "https://github.com/acme/tasknote.git",
		Base: "main", BaseOID: "1a2b3c4000", BaseRef: "origin/main", Head: "feat/due-date", HeadOID: "9c55f6f000",
		Title: "期限のないタスクを最後に並べる", Local: 3, Unresolved: 1,
		Body: "## 何をするか\n\nbyDue で期限のないタスクを最後に並べます。\n\n## 確かめたこと\n\n- go test ./...\n",
		Commits: []readmodel.PublishCommit{{OID: "1a2b3c4000", Subject: "add Due to Task"}, {OID: "5246227000", Subject: "sort: use SliceStable"},
			{OID: "9c55f6f000", Subject: "sort: put tasks with no due date last", Plans: []readmodel.CommitPlan{{Thread: "th_9F2A", Version: 1}}}},
		PushRuns: []readmodel.PushRun{{Kind: "hook", Name: ".git/hooks/pre-push", Value: "sha256:3f2a, 412 バイト", InRepo: true, Command: true}},
		Reviewers: []readmodel.PublishReviewer{{ID: "U1", Name: "octocat", Source: readmodel.SourceAgent, Selected: true},
			{ID: "T1", Name: "acme/core", Team: true, Source: readmodel.SourceAgent, Selected: true},
			{ID: "U2", Name: "hubot", Source: readmodel.SourceSettings}}}
}

func plain(lines []string) string { return ansi.Strip(strings.Join(lines, "\n")) }

// lineOf is the first line of s that has part ("" none).
func lineOf(s, part string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, part) {
			return l
		}
	}
	return ""
}

// The sections come in the order of card 7, the notes before the body, what is sent last.
func TestPubSectionsInOrder(t *testing.T) {
	t.Parallel()
	m, c := viewModel(t, nil)
	v := &pubView{pv: canvasPV(c.ov.ID)}
	s := plain(v.all(m, 100))
	at := -1
	for _, want := range []string{"レビューを頼む (2)", "push するコミット (3)", "push のときに動くもの", "─ 注意 ─",
		"ローカルのスレッド 3 件", "本文 (全文) ・ 整えた表示 (m で原文)", "何をするか", "─ 送るもの ─", "   push 3 コミット ・ PR の作成 ・ レビューの依頼 2"} {
		i := strings.Index(s, want)
		if i <= at {
			t.Fatalf("%q is at %d, after %d:\n%s", want, i, at, s)
		}
		at = i
	}
	m.pubRaw = true
	if s := plain(v.all(m, 100)); !strings.Contains(s, "本文 (全文) ・ 原文 (m で整えた表示)") {
		t.Errorf("raw:\n%s", s)
	}
}

// A commit's line: the plan behind the subject, its thread's id dropped first, more plans
// counted, ⚠ kept at the head.
func TestPubCommitLine(t *testing.T) {
	t.Parallel()
	one := []readmodel.CommitPlan{{Thread: "th_9F2A", Version: 1}}
	two := append([]readmodel.CommitPlan{}, one[0], readmodel.CommitPlan{Thread: "th_2", Version: 4})
	subject := termsafe.Text("sort: put tasks with no due date last") // 37 cells
	for _, c := range []struct {
		name  string
		c     readmodel.PublishCommit
		w     int
		want  string
		wantE string
	}{
		{"no plan", readmodel.PublishCommit{Subject: subject}, 80, "   9c55f6f  sort: put tasks with no due date last", ""},
		{"named", readmodel.PublishCommit{Subject: subject, Plans: one}, 80,
			"   9c55f6f  sort: put tasks with no due date last  ◆ 対応案 v1 のあと (th_9F2A)", "◆ after plan v1 (th_9F2A)"},
		{"no room for the id", readmodel.PublishCommit{Subject: subject, Plans: one}, 72,
			"   9c55f6f  sort: put tasks with no due date last  ◆ 対応案 v1 のあと", ""},
		{"the subject cut", readmodel.PublishCommit{Subject: subject, Plans: one}, 56, "   9c55f6f  sort: put tasks with no…  ◆ 対応案 v1 のあと", ""},
		{"two", readmodel.PublishCommit{Subject: subject, Plans: two}, 100,
			"   9c55f6f  sort: put tasks with no due date last  ◆ 対応案 v1 のあと ほか 1", "◆ after plan v1 and 1 more"},
		{"unreviewed", readmodel.PublishCommit{Subject: subject, Plans: one, Unreviewed: true}, 130,
			" ⚠ 9c55f6f  sort: put tasks with no due date last  ← 最後に頼まれたあとのコミット (未レビュー)  ◆ 対応案 v1 のあと (th_9F2A)", ""},
		{"unreviewed, narrower", readmodel.PublishCommit{Subject: subject, Plans: one, Unreviewed: true}, 80,
			" ⚠ 9c55f6f  sort: put tasks with no due date last  ◆ 対応案 v1 のあと (th_9F2A)", ""},
		{"unreviewed, the subject cut before the words of ⚠", readmodel.PublishCommit{Subject: subject, Unreviewed: true}, 80,
			" ⚠ 9c55f6f  sort: put tasks with n…  ← 最後に頼まれたあとのコミット (未レビュー)", ""},
	} {
		c.c.OID = "9c55f6f000"
		if got := ansi.Strip(pubCommitLine(i18n.Ja, c.c, c.w)); got != c.want {
			t.Errorf("%s: %q\nwant %q", c.name, got, c.want)
		}
		if got := ansi.Strip(pubCommitLine(i18n.En, c.c, c.w)); !strings.Contains(got, c.wantE) {
			t.Errorf("%s, en: %q lacks %q", c.name, got, c.wantE)
		}
		for w := 1; w <= 140; w++ {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				if got := pubCommitLine(l, c.c, w); cellWidth(got) > w {
					t.Fatalf("%s: %d cells of %d: %q", c.name, cellWidth(got), w, got)
				}
			}
		}
	}
}

// A subject worded as the mark of a plan is not drawn as one, with or without colors.
func TestPubCommitPlanNotForged(t *testing.T) {
	t.Parallel()
	for _, unreviewed := range []bool{false, true} {
		real := readmodel.PublishCommit{OID: "9c55f6f000", Subject: "fix the empty title", Unreviewed: unreviewed,
			Plans: []readmodel.CommitPlan{{Thread: "th_9F2A", Version: 1}}}
		forged := readmodel.PublishCommit{OID: real.OID, Unreviewed: unreviewed,
			Subject: "fix the empty title  ◆ 対応案 v1 のあと (th_9F2A)"}
		a, b := pubCommitLine(i18n.Ja, real, 74), pubCommitLine(i18n.Ja, forged, 74)
		if !unreviewed && ansi.Strip(a) != ansi.Strip(b) {
			t.Fatalf("not the same words: %q, %q", a, b)
		}
		faint := func(s string) bool { return strings.Contains(s, "\x1b[2;") || strings.Contains(s, ";2;38") }
		if a == b || !faint(a[:strings.Index(a, "◆")]) {
			t.Errorf("unreviewed %v: the mark is drawn as a subject: %q, %q", unreviewed, a, b)
		}
		if i := strings.Index(b, "◆"); i >= 0 && faint(b[:i]) {
			t.Errorf("unreviewed %v: the subject is drawn as a mark: %q", unreviewed, b)
		}
	}
}

// What is sent goes with the choices: the draft, the reviewers picked, a head already there.
func TestPubSends(t *testing.T) {
	t.Parallel()
	pv := canvasPV("c1")
	v := &pubView{pv: pv}
	check := func(ja, en string) {
		t.Helper()
		if got := strings.Join(v.sends(i18n.Ja), " / "); got != ja {
			t.Errorf("ja %q, want %q", got, ja)
		}
		if got := strings.Join(v.sends(i18n.En), " / "); got != en {
			t.Errorf("en %q, want %q", got, en)
		}
	}
	check("push 3 コミット / PR の作成 / レビューの依頼 2", "push 3 commits / a pull request / 2 review requests")
	v.draft = true
	v.pv.Reviewers[1].Selected = false
	v.pv.Commits = v.pv.Commits[:1]
	check("push 1 コミット / PR の作成 (draft) / レビューの依頼 1", "push 1 commit / a pull request (draft) / 1 review request")
	v.pv.Reviewers[0].Selected = false
	v.pv.RemoteHas, v.pv.RemoteOID = true, "0000000000"
	check("push 1 コミット / PR の作成 (draft)", "push 1 commit / a pull request (draft)")
	v.pv.RemoteOID = v.pv.HeadOID
	check("push なし / PR の作成 (draft)", "no push / a pull request (draft)")
}

// With a body longer than the screen, what is sent is on it wherever it is scrolled to; a
// page goes on from the last line shown; under 12 lines of the terminal it is the last
// section only.
func TestPubSendsStayOnTheScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80, 40} {
		m, c := viewModel(t, nil)
		m.width, m.height = w, 24
		pv := canvasPV(c.ov.ID)
		var body strings.Builder
		for i := range 80 {
			fmt.Fprintf(&body, "line%02d\n\n", i)
		}
		pv.Body = termsafe.Text(body.String())
		m.update(prepMsg{id: c.ov.ID, pv: pv})
		m.pubRaw = true
		seen := map[string]bool{}
		for range 40 {
			s := ansi.Strip(m.render())
			if !strings.Contains(s, "送るもの: push 3 コミット") || !strings.Contains(s, "レビューの依頼 2") {
				t.Fatalf("width %d, off %d: what is sent is not shown:\n%s", w, pubOf(m).off, s)
			}
			if n := len(strings.Split(s, "\n")); n > 24 {
				t.Fatalf("width %d: %d lines", w, n)
			}
			for i := range 80 {
				if l := fmt.Sprintf("line%02d", i); strings.Contains(s, l) {
					seen[l] = true
				}
			}
			keyCmd(m, "ctrl+f")
		}
		if len(seen) != 80 {
			t.Errorf("width %d: ctrl+f went past %d lines of the body", w, 80-len(seen))
		}
		keyCmd(m, "D")
		if s := ansi.Strip(m.render()); !strings.Contains(s, "PR の作成 (draft)") {
			t.Errorf("width %d: D did not change what is sent:\n%s", w, s)
		}

		m.height, pubOf(m).off = 11, 0
		if s := ansi.Strip(m.render()); strings.Contains(s, "送るもの") {
			t.Errorf("width %d, height 11: kept at the foot:\n%s", w, s)
		}
		pubOf(m).off = 1 << 20
		if s := ansi.Strip(m.render()); !strings.Contains(s, "─ 送るもの ─") || !strings.Contains(s, "PR の作成 (draft)") {
			t.Errorf("width %d, height 11: not the last section:\n%s", w, s)
		}
	}

	// On the unreviewed diff it is not shown.
	m, c := viewModel(t, nil)
	v := &pubView{pv: canvasPV(c.ov.ID), showDiff: true}
	if s := plain(v.lines(m, 80, 8)); strings.Contains(s, "送るもの") || v.pin != 0 {
		t.Errorf("on the diff:\n%s", s)
	}
}

// sentModel is the overview of a change whose pull request was just made, with local
// threads of states.
func sentModel(t *testing.T, w int, states ...string) *Model {
	t.Helper()
	q, c := fakeFixture()
	h := q.hub()
	h.publish(c.ov.ID)
	m := New(context.Background(), h.options())
	m.width, m.height, m.changeID = w, 60, c.ov.ID
	ov, err := q.Overview(context.Background(), me, c.ov.ID)
	if err != nil {
		t.Fatal(err)
	}
	ov.Outbox = append(ov.Outbox, readmodel.PublishOp{Approval: "publish_pr", Kind: "request_reviews", State: "done",
		Reviewers: []termsafe.Text{"octocat", "acme/core"}})
	ov.OutboxFingerprint = "3f2a5c7d9e01aa"
	ov.PR = &readmodel.PRState{State: "OPEN", ReviewDecision: "REVIEW_REQUIRED", SyncedAt: m.opt.Now().Add(-time.Minute), Complete: true,
		Checks:    readmodel.PRChecks{State: "PENDING"},
		Reviewers: []readmodel.PRReviewer{{Login: "octocat", Requested: true}}}
	for i, s := range states {
		th := fakeWholeThread(fmt.Sprintf("th_%d", i), fakeComment("c", agent, "空の題はどうしますか"))
		th.State = s
		ov.Threads = append(ov.Threads, th)
	}
	m.ov = &ov
	m.pushView(m.oview)
	return m
}

func overviewText(m *Model) string { return plain(m.overviewLines(m.oview, m.width)) }

const (
	sentRecord = "承認した内容と GitHub の答えは記録に残りました"
	sentNext   = "次に起きること"
)

// Right after the pull request is made: the record, the local threads, what happens next at
// the bottom.
func TestOverviewJustSent(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80, 40} {
		m := sentModel(t, w, "open", "resolved", "resolved")
		s := overviewText(m)
		flat := strings.Join(strings.Fields(strings.ReplaceAll(s, gl().Sep, " ")), "")
		for _, want := range []string{"yugaoapprovalshowで見られます", "未解決1(PRには載せていません)・解決2",
			"ダッシュボードでは2自分のPRに出ます。", "S(送る前の確認)でまとめて送ります。"} {
			if w < navWide && !strings.Contains(flat, want) {
				t.Errorf("width %d lacks %q:\n%s", w, want, s)
			}
		}
		if !strings.Contains(s, "承認した内容と") || !strings.Contains(s, "ローカル 未解決 1") || !strings.Contains(flat, "レビューの依頼(octocat,acme/core)✓") {
			t.Errorf("width %d:\n%s", w, s)
		}
		if i := strings.Index(s, sentNext); i < 0 || i < strings.Index(s, "change a.go") {
			t.Errorf("width %d: what happens next is not at the bottom:\n%s", w, s)
		}
		if a, b := strings.Index(s, "PR を出す"), strings.Index(s, "GitHub ─"); a < 0 || b < 0 || a > b {
			t.Errorf("width %d: what was sent at %d, GitHub at %d:\n%s", w, a, b, s)
		}
		for _, l := range strings.Split(s, "\n") {
			// (the heading of GitHub's threads is not folded: the frame cuts it)
			if cellWidth(strings.TrimRight(l, " ")) > w && !strings.Contains(l, "GitHub のスレッド") {
				t.Errorf("width %d: %q", w, l)
			}
		}
	}
}

// The local threads' line: none without them, before the first sync too, on one's own only.
func TestOverviewLocalThreadsLine(t *testing.T) {
	t.Parallel()
	line := func(m *Model) string { return lineOf(plain(m.ghLines(100)), "   ローカル ") }
	if got := line(sentModel(t, 100)); got != "" {
		t.Errorf("no threads: %q", got)
	}
	if got := line(sentModel(t, 100, "resolved")); got != "   ローカル 解決 1 (PR には載せていません)" {
		t.Errorf("resolved only: %q", got)
	}
	m := sentModel(t, 100, "open", "addressed")
	if got := line(m); got != "   ローカル 未解決 2 (PR には載せていません)" {
		t.Errorf("unresolved only: %q", got)
	}
	m.ov.PR = nil
	if got := line(m); got == "" {
		t.Error("not said before the first sync")
	}
	m.ov.Role = string(review.RoleTheirs)
	if got := line(m); got != "" {
		t.Errorf("another's pull request: %q", got)
	}
}

// The record is said only once every operation is done, what happens next only until
// something comes or is sent.
func TestOverviewSentEnds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		mod          func(ov *readmodel.Overview)
		record, next bool
	}{
		{"sent", func(*readmodel.Overview) {}, true, true},
		{"not synced yet", func(ov *readmodel.Overview) { ov.PR = nil }, true, true},
		{"held", func(ov *readmodel.Overview) { ov.Outbox[2].State = "held" }, false, false},
		{"failed", func(ov *readmodel.Overview) { ov.Outbox[2].State = "failed" }, false, false},
		{"sending", func(ov *readmodel.Overview) { ov.Outbox[2].State = "sending" }, false, false},
		{"a GitHub thread", func(ov *readmodel.Overview) {
			th := fakeWholeThread("th_gh", fakeComment("c", me, "x"))
			th.Origin = string(review.OriginGitHub)
			ov.Threads = append(ov.Threads, th)
		}, true, false},
		{"replies sent", func(ov *readmodel.Overview) {
			ov.Outbox = []readmodel.PublishOp{{Approval: "respond_pr", Kind: "reply_thread", State: "done"}}
		}, false, false},
		{"closed on GitHub", func(ov *readmodel.Overview) { ov.PR.State = "CLOSED" }, true, false},
		{"merged", func(ov *readmodel.Overview) { ov.PR.State = "MERGED" }, true, false},
		{"linked, nothing sent", func(ov *readmodel.Overview) { ov.Outbox = nil }, false, false},
		{"another's", func(ov *readmodel.Overview) { ov.Role = string(review.RoleTheirs) }, false, false},
	} {
		m := sentModel(t, 90, "open")
		c.mod(m.ov)
		s := overviewText(m)
		if got := strings.Contains(s, sentRecord); got != c.record {
			t.Errorf("%s: record %v, want %v:\n%s", c.name, got, c.record, s)
		}
		if got := strings.Contains(s, sentNext); got != c.next {
			t.Errorf("%s: next %v, want %v:\n%s", c.name, got, c.next, s)
		}
	}
}

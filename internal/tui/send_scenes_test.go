package tui

import (
	"context"
	"slices"
	"strings"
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

// S before the pull request is made and on another person's (openspec/changes/archive/2026-12-26-send-all
// design.md 2.2・2.7・3.3・3.4, specs/pr-publish, specs/review-tui), and M while it cannot be
// merged.

// beforeScene is the design's example before the pull request: the push, the title and body
// an agent wrote, an agent's reviewer and one of the settings.
func beforeScene(f *fakeSend, c *fakeChange) {
	c.ov.State, c.ov.Role, c.ov.PRNumber, c.ov.PRURL, c.ov.PR = "open", "mine", 0, "", nil
	c.ov.Title, c.ov.Threads = "検索を大文字と小文字で分けない", nil
	if ch := c.change(); ch != nil {
		ch.State = "open"
	}
	who := termsafe.TextOf(string(agent))
	f.list = readmodel.SendList{Repo: "acme/api", Title: c.ov.Title, Head: "search-case", Base: "main", Viewer: "you", PushFrom: sendFrom,
		Publish: &readmodel.PublishPreview{ChangeID: c.ov.ID, Repo: "acme/api", Viewer: "you", Head: "search-case", HeadOID: sendTo,
			BaseOID: sendFrom, Base: "main", Title: c.ov.Title, Body: "大文字と小文字を同じに扱います。\n",
			TaskLink: "https://app.asana.com/0/0/12", BodyWithTask: "大文字と小文字を同じに扱います。\n\nAsana のタスク: https://app.asana.com/0/0/12\n",
			Commits: []readmodel.PublishCommit{{OID: sendTo, Subject: "change a.go"}},
			Reviewers: []readmodel.PublishReviewer{{ID: "U_o", Name: "octocat", Source: readmodel.SourceAgent, Selected: true},
				{ID: "U_h", Name: "hubot", Source: readmodel.SourceSettings}}},
		Kept: readmodel.SendKept{Talks: 4},
		Rows: []readmodel.SendRow{
			sendRowAs(readmodel.SendRowPush, sendPushKey, "search-case", "", -1),
			sendRowAs(readmodel.SendRowPublish, sendPublishKey, c.ov.Title.String(), string(agent), -1),
			{Kind: readmodel.SendRowRequest, Key: "request:octocat", At: 0, Name: "octocat", By: who, Agent: true},
			{Kind: readmodel.SendRowRequest, Key: "request:hubot", At: 1, Name: "hubot", Offer: true},
		}}
}

// theirsScene is the design's example of another person's pull request: a review that asks
// for changes with its body, three line comments (one not read), a reply and a resolve.
func theirsScene(f *fakeSend, c *fakeChange) {
	c.ov.State, c.ov.Role, c.ov.Repo, c.ov.PRNumber = "open", "theirs", "acme/web", 17
	c.ov.PRURL, c.ov.Title = "https://github.com/acme/web/pull/17", "ログインの失敗を数える"
	c.ov.PR.Author = &readmodel.PRAuthor{Login: "mona"}
	if ch := c.change(); ch != nil {
		ch.State, ch.Role = "open", "theirs"
	}
	item := func(th, by, body string) readmodel.SendItem {
		return readmodel.SendItem{ThreadID: th, ReplyID: "rep_" + th[3:], Body: termsafe.TextOf(body), WrittenBy: termsafe.TextOf(by), CanSend: true, Selected: true}
	}
	body := readmodel.ReviewItem{SendItem: item("th_body", string(me), "全体として良いです。\n数える場所だけ直してください。\n")}
	f.list = readmodel.SendList{Repo: "acme/web", Number: 17, Title: c.ov.Title, Head: "mona:login-count", Base: "main", Viewer: "you",
		Review: &readmodel.ReviewPreview{ChangeID: c.ov.ID, Repo: "acme/web", Owner: "acme", Name: "web", Number: 17, Title: c.ov.Title,
			Author: "mona", Viewer: "you", HeadOID: sendTo, SendMode: readmodel.SendSubmit, Event: readmodel.ReviewRequestChanges, Body: &body,
			Lines: []readmodel.ReviewItem{
				{SendItem: item("th_a", string(agent), "ここで数えます\n"), Path: "a.go", Side: "RIGHT", Line: 3},
				{SendItem: item("th_b", string(me), "まとめられます\n"), Path: "a.go", Side: "RIGHT", Line: 4},
				{SendItem: item("th_c", string(agent), "名前が違います\n"), Path: "a.go", Side: "RIGHT", Line: 5}},
			Replies:  []readmodel.RespondItem{{SendItem: item("th_r", string(me), "直っています\n"), Kind: "reply_thread"}},
			Resolves: []readmodel.RespondItem{{SendItem: readmodel.SendItem{ThreadID: "th_s", Label: "login.go:20"}, Kind: "resolve_thread", Mine: true}},
			Proposal: &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, By: termsafe.TextOf(string(agent)),
				Reason: "数え方が違います", Current: true, At: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)},
			EventPicked: true},
		Verdict: "d-verdict", Kept: readmodel.SendKept{Talks: 2},
		Rows: []readmodel.SendRow{
			sendRowAs(readmodel.SendRowReview, sendReviewKey, "", string(me), -1),
			sendRowAs(readmodel.SendRowLine, sendThreadKey+"th_a", "login.go:31", string(agent), 0),
			sendRowAs(readmodel.SendRowLine, sendThreadKey+"th_b", "login.go:58–61", string(me), 1),
			sendRowAs(readmodel.SendRowLine, sendThreadKey+"th_c", "metrics.go:12", string(agent), 2),
			sendRowAs(readmodel.SendRowReply, sendThreadKey+"th_r", "login.go:20 (mona)", string(me), 0),
			{Kind: readmodel.SendRowResolve, Key: sendResolveKey + "th_s", At: 0, Name: "login.go:20", Thread: "th_s", Picked: true},
		}}
	for i, th := range []string{"th_body", "th_a", "th_b", "th_c", "th_r"} {
		f.list.Rows[i].Thread = th
	}
	f.seen[sendThreadKey+"th_a"+"d-"+sendThreadKey+"th_a"] = true
}

type sceneOf func(*fakeSend, *fakeChange)

// sceneAt is the overview of the change of scene, edited by the test, S not pressed yet.
func sceneAt(t *testing.T, w, h int, l i18n.Lang, scene sceneOf, edit func(*fakeSend)) (*Model, *fakeChange, *fakeSend, *sendClock) {
	t.Helper()
	m, c, f, clock := sendFixture(t, w, h, l)
	f.seen = map[string]bool{}
	scene(f, c)
	if edit != nil {
		edit(f)
	}
	navPump(m, m.reload())
	return m, c, f, clock
}

// sceneOpened is sceneAt with S pressed, its first second over.
func sceneOpened(t *testing.T, w, h int, l i18n.Lang, scene sceneOf, edit func(*fakeSend)) (*Model, *fakeSend, *sendClock) {
	t.Helper()
	m, _, f, clock := sceneAt(t, w, h, l, scene, edit)
	typ(m, "S")
	sendTop(t, m)
	clock.add(2 * time.Second)
	return m, f, clock
}

func seenAll(f *fakeSend) {
	for _, r := range f.list.Rows {
		f.seen[string(r.Item)+r.Digest] = true
	}
	f.seen[string(review.SendVerdict)+f.list.Verdict] = true
}

func rowOn(v *sendView, key string) readmodel.SendRow {
	i := slices.IndexFunc(v.list.Rows, func(r readmodel.SendRow) bool { return r.Key == key })
	if i < 0 {
		return readmodel.SendRow{}
	}
	return v.list.Rows[i]
}

func onSendRow(t *testing.T, m *Model, key string) {
	t.Helper()
	v := sendTop(t, m)
	v.sel = key
	v.settle(m)
	if v.row() == nil {
		t.Fatalf("no row %s", key)
	}
}

// Both scenes in the widths and both languages: no line too wide, the keys not cut, where it
// goes in sight.
func TestToSendScenesDrawn(t *testing.T) {
	t.Parallel()
	for name, scene := range map[string]sceneOf{"before": beforeScene, "theirs": theirsScene} {
		for _, w := range []int{50, 60, 80, 100, 120, 160} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				for _, keys := range [][]string{nil, {"j"}, {"enter"}, {"j", "enter"}, {"esc", "S", "j", "j"}} {
					m, _, _ := sceneOpened(t, w, 30, l, scene, nil)
					typ(m, keys...)
					s := screenOf(m)
					notWider(t, s, w)
					foot := keysOnShow(s)
					if !strings.Contains(foot, "?") || strings.Contains(foot, "…") || strings.Count(foot, "  ") > 5 {
						t.Errorf("%s %d %v %v: keys %q", name, w, l, keys, foot)
					}
					if len(keys) == 0 && w >= 60 {
						want := []string{"search-case → main", i18nPick(l, "(PR はまだ)", "(no pull request yet)")}
						if name == "theirs" {
							want = []string{"→ main", "#17", "(@mona)"}
						}
						hasAllOf(t, s, want...)
					}
				}
			}
		}
	}
}

func i18nPick(l i18n.Lang, ja, en string) string {
	if l == i18n.En {
		return en
	}
	return ja
}

func keysOnShow(s string) string {
	ls := strings.Split(strings.TrimRight(s, "\n "), "\n")
	return ls[len(ls)-1]
}

// S opens the list from every tab and screen of the change in these scenes too, and esc
// comes back to it.
func TestToSendScenesFromAnywhere(t *testing.T) {
	t.Parallel()
	for name, scene := range map[string]sceneOf{"before": beforeScene, "theirs": theirsScene} {
		for _, tab := range []string{"1", "2", "3", "4", "5"} {
			m, _, _, _ := sceneAt(t, 120, 34, i18n.Ja, scene, nil)
			typ(m, tab)
			top := m.top()
			typ(m, "S")
			if !onTop[*sendView](m) {
				t.Errorf("%s, tab %s: on %T (%q)", name, tab, m.top(), m.status)
				continue
			}
			typ(m, "esc")
			if m.top() != top {
				t.Errorf("%s, tab %s: esc is on %T", name, tab, m.top())
			}
		}
	}
	m, _, _, _ := sceneAt(t, 120, 34, i18n.Ja, beforeScene, nil)
	typ(m, "P")
	if v := sendTop(t, m); v.sel != sendPublishKey {
		t.Errorf("P is on %q", v.sel)
	}
}

// The words of the design's example, wide (design.md 2.2・2.7).
func TestToSendScenesWords(t *testing.T) {
	t.Parallel()
	m, _, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, nil)
	typ(m, "n")
	s := screenOf(m)
	hasAllOf(t, s, "送るもの ─ acme/api 検索を大文字と小文字で分けない (PR はまだ)", "@you として送る", "まだ何も選んでいません",
		"新しいブランチ", "push と PR は一緒に送ります", "@octocat", "@hubot", "設定", "PR を出したあと", "ローカルのスレッド 4 件",
		"main ← search-case ・ draft にしない (D)", "D draft")
	m, _, _ = sceneOpened(t, 120, 34, i18n.Ja, theirsScene, nil)
	typ(m, "g", "g")
	s = screenOf(m)
	hasAllOf(t, s, "送るもの ─ acme/web #17 ログインの失敗を数える (@mona)", "選んだ 5 件", "見ていない 1 件は送りません", "変更を求める ・ 本文 2 行",
		"login.go:31", "この PR はあなたのものではありません", "質問だけのスレッド 2 件", "y 5 件を承認して送る", "v レビューの種類",
		"agent の案も「変更を求める」です", "行コメント・本文・種類は")
}

// The agent's reviewer follows the draft until the user touches it: out for a draft, in for
// one ready (tasks.md 5.1 の決まり).
func TestToSendRequestFollowsDraft(t *testing.T) {
	t.Parallel()
	m, _, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, nil)
	v := sendTop(t, m)
	on := func(want bool) {
		t.Helper()
		if got := rowOn(v, "request:octocat").Picked; got != want {
			t.Errorf("octocat picked %v, want %v (draft %v)", got, want, v.list.Publish.Draft)
		}
		if rowOn(v, "request:hubot").Picked {
			t.Error("the settings' reviewer is in")
		}
	}
	on(true) // not a draft
	typ(m, "D")
	on(false)
	typ(m, "D")
	on(true)
	onSendRow(t, m, "request:octocat")
	typ(m, "space") // out by the user: D does not touch it any more
	on(false)
	typ(m, "D")
	on(false)
	typ(m, "D")
	on(false)
	typ(m, "D", "space") // in, though a draft
	on(true)
	typ(m, "D", "D")
	on(true)
}

// The requests stay in while the pull request is not, but are not counted, and y sends
// nothing of them.
func TestToSendRequestAlone(t *testing.T) {
	t.Parallel()
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, nil)
	v := sendTop(t, m)
	if !rowOn(v, "request:octocat").Picked || v.picked() != 0 {
		t.Fatalf("picked %v, counted %d", pickedKeys(v), v.picked())
	}
	typ(m, "y")
	if len(f.called("approve")) != 0 || m.status != tToSendNothing.In(i18n.Ja) {
		t.Errorf("approved %v, said %q", f.called("approve"), m.status)
	}
	seenAll(f)
	typ(m, "ctrl+r")
	clock.add(2 * time.Second)
	if v.picked() != 3 {
		t.Errorf("read: %v, counted %d", pickedKeys(v), v.picked())
	}
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish request:octocat"}) {
		t.Errorf("approved %v (%q)", got, m.status)
	}
}

// The push and the pull request go together: one out takes the other out, one in brings the
// other, unless that one is not read, which is said.
func TestToSendPushAndPRTogether(t *testing.T) {
	t.Parallel()
	m, _, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, seenAll)
	v := sendTop(t, m)
	both := func(want bool) {
		t.Helper()
		if a, b := rowOn(v, sendPushKey).Picked, rowOn(v, sendPublishKey).Picked; a != want || b != want {
			t.Errorf("push %v, publish %v, want %v (%q)", a, b, want, m.status)
		}
	}
	both(true)
	for _, key := range []string{sendPushKey, sendPublishKey} {
		onSendRow(t, m, key)
		typ(m, "space")
		both(false)
		typ(m, "space")
		both(true)
	}
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, nil)
	v = sendTop(t, m)
	onSendRow(t, m, sendPublishKey)
	_ = screenOf(m)
	clock.add(2 * time.Second)
	typ(m, "space")
	if len(f.called("mark publish")) != 1 {
		t.Fatalf("marked %v (%q)", f.called("mark"), m.status)
	}
	if v.picked() != 0 || m.status != tToSendNeedsPair.In(i18n.Ja) {
		t.Errorf("one read: picked %v, said %q", pickedKeys(v), m.status)
	}
}

// What is chosen of the whole reaches the approval: the draft, no task link, and the names
// typed, with one y.
func TestToSendBeforeChosen(t *testing.T) {
	t.Parallel()
	m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, seenAll)
	typ(m, "D", "l", "a")
	for _, k := range "hana" {
		typ(m, string(k))
	}
	typ(m, "enter")
	v := sendTop(t, m)
	if m.input != nil || rowOn(v, "request:hana").Key == "" {
		t.Fatalf("not added: %v (%q)", v.list.Rows, m.status)
	}
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish draft no-task request:hana"}) {
		t.Errorf("approved %v (%q)", got, m.status)
	}
}

// The keys of the screens before only say the key of now, and change nothing.
func TestToSendMovedKeys(t *testing.T) {
	t.Parallel()
	m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, seenAll)
	v := sendTop(t, m)
	before := pickedKeys(v)
	for key, want := range map[string]i18n.Text{"t": tToSendMovedTask, "r": tToSendMovedAsk, "tab": tToSendMovedTab, "v": tToSendNoKind} {
		typ(m, key)
		if !strings.Contains(m.status, want.In(i18n.Ja)) && !strings.Contains(m.status, "enter") {
			t.Errorf("%s says %q", key, m.status)
		}
	}
	typ(m, "+")
	if !strings.Contains(m.status, "a") || v.add != nil {
		t.Errorf("+ says %q", m.status)
	}
	if after := pickedKeys(v); !slices.Equal(before, after) || v.list.Publish.TaskOff || len(f.called("approve")) != 0 {
		t.Errorf("changed: %v → %v", before, after)
	}
}

// Threads about the title and the body not resolved: the row says so, is out at first, and
// goes once the user puts it in, without a question.
func TestToSendPublishThreads(t *testing.T) {
	t.Parallel()
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, func(f *fakeSend) {
		seenAll(f)
		f.list.Rows[1].Threads, f.list.Publish.BodyThreads = 2, 2
	})
	v := sendTop(t, m)
	if v.picked() != 0 || !strings.Contains(screenOf(m), "2 件") {
		t.Fatalf("picked %v:\n%s", pickedKeys(v), screenOf(m))
	}
	typ(m, "+")
	if rowOn(v, sendPublishKey).Picked {
		t.Error("+ put it in")
	}
	clock.add(2 * time.Second) // (what is typed on after + is no key)
	typ(m, "-")
	onSendRow(t, m, sendPublishKey)
	typ(m, "space")
	if !rowOn(v, sendPublishKey).Picked || !rowOn(v, sendPushKey).Picked {
		t.Fatalf("space: %v (%q)", pickedKeys(v), m.status)
	}
	typ(m, "y")
	if m.confirm != nil || len(f.called("approve")) != 1 {
		t.Errorf("approved %v, asked %v", f.called("approve"), m.confirm != nil)
	}
}

// With layers under it, the change is published on the screen of the layers.
func TestToSendSeveralLayers(t *testing.T) {
	t.Parallel()
	m, _, f, _ := sceneAt(t, 120, 34, i18n.Ja, beforeScene, nil)
	p := &layersPub{fakeSend: f}
	f.err, m.opt.Publish = app.ErrSeveralLayers, p
	typ(m, "S")
	if !onTop[*pubView](m) || p.made != 1 {
		t.Errorf("on %T (%q), %d made", m.top(), m.status, p.made)
	}
}

type layersPub struct {
	*fakeSend
	made  int
	alone bool // one layer is left when the screen is read
}

func (p *layersPub) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	p.made++
	pv := readmodel.PublishPreview{ChangeID: id, Repo: "acme/api"}
	if p.alone {
		p.err = nil // (the list has it now)
		return pv, nil
	}
	pv.Stack = &readmodel.PublishStack{Layers: []readmodel.PublishPreview{{ChangeID: "chg_low"}, pv}}
	return pv, nil
}

// The layers under it got their pull requests while the screen of several was read: the one
// left is on the list, where y takes it, and not on a screen that refuses it.
func TestToSendSeveralLayersOneLeft(t *testing.T) {
	t.Parallel()
	m, _, f, _ := sceneAt(t, 120, 34, i18n.Ja, beforeScene, nil)
	p := &layersPub{fakeSend: f, alone: true}
	f.err, m.opt.Publish = app.ErrSeveralLayers, p
	typ(m, "S")
	if toSendOf(m) == nil || p.made != 1 || !strings.Contains(m.status, "この 1 枚は「送るもの」から送ります") {
		t.Errorf("on %T (%q), %d made", m.top(), m.status, p.made)
	}
}

// The review goes with its line comments: out, they are, and come back with it. v and the
// rows reach the approval.
func TestToSendReviewAsOne(t *testing.T) {
	t.Parallel()
	m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, theirsScene, seenAll)
	v := sendTop(t, m)
	all := []string{"review", "thread:th_a", "thread:th_b", "thread:th_c", "thread:th_r", "resolve:th_s"}
	if got := pickedKeys(v); !slices.Equal(got, all) {
		t.Fatalf("at first %v", got)
	}
	onSendRow(t, m, sendReviewKey)
	typ(m, "space")
	if got := pickedKeys(v); !slices.Equal(got, all[4:]) {
		t.Errorf("without the review %v", got)
	}
	onSendRow(t, m, "thread:th_a")
	typ(m, "space")
	if rowOn(v, "thread:th_a").Picked || m.status != tToSendNeedsReview.In(i18n.Ja) {
		t.Errorf("a line alone: %v, said %q", pickedKeys(v), m.status)
	}
	onSendRow(t, m, sendReviewKey)
	typ(m, "space")
	if got := pickedKeys(v); !slices.Contains(got, "thread:th_b") || !slices.Contains(got, sendReviewKey) {
		t.Errorf("back: %v", got)
	}
	onSendRow(t, m, "thread:th_c")
	typ(m, "space", "y")
	if got := f.called("approve"); len(got) != 1 || !strings.Contains(got[0], "review submit REQUEST_CHANGES picked body:th_body") ||
		!strings.Contains(got[0], "memo:th_c") || !strings.Contains(got[0], "reply:th_r resolve:th_s") {
		t.Errorf("approved %v (%q)", got, m.status)
	}
}

// v goes round the three kinds and is the user's pick; the kind proposed as it is asks that
// the proposal was read first.
func TestToSendReviewKind(t *testing.T) {
	t.Parallel()
	agents := func(f *fakeSend) {
		pv := f.list.Review
		pv.EventPicked, pv.Event, pv.Proposal.Event, pv.FromProposal = false, readmodel.ReviewApprove, readmodel.ReviewApprove, true
	}
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, theirsScene, agents)
	v := sendTop(t, m)
	onSendRow(t, m, sendReviewKey)
	if s := screenOf(m); rowOn(v, sendReviewKey).Picked || !strings.Contains(s, "種類も agent の案です") || !strings.Contains(s, "数え方が違います") {
		t.Fatalf("the agent's kind, not read:\n%s", s)
	}
	clock.add(2 * time.Second)
	typ(m, "space")
	if got := f.called("mark"); !slices.Equal(got, []string{"mark verdict"}) || !rowOn(v, sendReviewKey).Picked {
		t.Errorf("marked %v, picked %v (%q)", got, pickedKeys(v), m.status)
	}
	// The user's own pick asks for nothing.
	m, f, _ = sceneOpened(t, 120, 34, i18n.Ja, theirsScene, agents)
	v = sendTop(t, m)
	var kinds []string
	for range 3 {
		typ(m, "v")
		kinds = append(kinds, v.list.Review.Event)
		if !rowOn(v, sendReviewKey).Picked || !v.list.Review.EventPicked || v.list.Review.FromProposal {
			t.Errorf("%s: picked %v", kinds, pickedKeys(v))
		}
	}
	if !slices.Equal(kinds, []string{readmodel.ReviewRequestChanges, readmodel.ReviewComment, readmodel.ReviewApprove}) {
		t.Errorf("v goes %v", kinds)
	}
	if len(f.called("mark")) != 0 {
		t.Errorf("marked %v", f.called("mark"))
	}
	// Stacked on the pending review it is chosen on GitHub, and nothing says it approves.
	typ(m, "p")
	s := screenOf(m)
	if strings.Contains(s, "APPROVE") || !strings.Contains(s, "種類は GitHub で選ぶ") {
		t.Errorf("stacked:\n%s", s)
	}
	typ(m, "v")
	if v.list.Review.Event != readmodel.ReviewApprove || m.status != tSendKindPending.In(i18n.Ja) {
		t.Errorf("v when stacked: %s, %q", v.list.Review.Event, m.status)
	}
}

// The kind is in sight however low the screen is.
func TestToSendReviewKindLow(t *testing.T) {
	t.Parallel()
	for _, h := range []int{8, 10, 14, 24} {
		m, _, _ := sceneOpened(t, 60, h, i18n.Ja, theirsScene, func(f *fakeSend) {
			f.list.Review.Event = readmodel.ReviewApprove
			seenAll(f)
		})
		onSendRow(t, m, sendReviewKey)
		if s := screenOf(m); !strings.Contains(s, "承認") || !strings.Contains(s, "レビュー") {
			t.Errorf("height %d:\n%s", h, s)
		}
	}
}

// The drafts suggested for withdrawing are out with why, + does not put them in, and w takes
// all of them: the rest stays as it was chosen. y then asks nothing.
func TestToSendWithdraw(t *testing.T) {
	t.Parallel()
	m, _, f, clock := sceneAt(t, 120, 34, i18n.Ja, theirsScene, func(f *fakeSend) {
		seenAll(f)
		s := &readmodel.WithdrawSuggestion{ID: "rep_c", ThreadID: "th_c", Version: 1, Reason: "もう直っています", SuggestedBy: termsafe.TextOf(string(agent)), Request: "req_1"}
		f.list.Rows[3].Suggested, f.list.Review.Lines[2].Suggested = s, s
	})
	w := &sceneWrites{Threads: m.opt.Review, f: f}
	m.opt.Review = w
	typ(m, "S")
	clock.add(2 * time.Second)
	v := sendTop(t, m)
	onSendRow(t, m, "thread:th_c")
	if rowOn(v, "thread:th_c").Picked || !strings.Contains(screenOf(m), "もう直っています") {
		t.Fatalf("suggested: %v\n%s", pickedKeys(v), screenOf(m))
	}
	onSendRow(t, m, "thread:th_a")
	typ(m, "space", "v") // out, and approve → comment …
	kind := v.list.Review.Event
	typ(m, "+", "space")
	if rowOn(v, "thread:th_c").Picked {
		t.Error("+ put the suggested one in")
	}
	onSendRow(t, m, "thread:th_a")
	if rowOn(v, "thread:th_a").Picked {
		typ(m, "space")
	}
	typ(m, "w")
	if len(w.seen) != 1 || w.seen[0].ReplyID != "rep_c" {
		t.Fatalf("withdrawn %v (%q)", w.seen, m.status)
	}
	navPump(m, m.toSendDue()) // (Update asks for it)
	clock.add(2 * time.Second)
	if rowOn(v, "thread:th_c").Key != "" || rowOn(v, "thread:th_a").Picked || !rowOn(v, "thread:th_b").Picked || v.list.Review.Event != kind {
		t.Errorf("after w: %v, %s (was %s), %q", pickedKeys(v), v.list.Review.Event, kind, m.status)
	}
	typ(m, "w")
	if len(w.seen) != 1 || m.status != tSugNone.In(i18n.Ja) {
		t.Errorf("w again: %v, %q", w.seen, m.status)
	}
	typ(m, "y")
	if m.confirm != nil || len(f.called("approve")) != 1 {
		t.Errorf("approved %v, asked %v, said %q", f.called("approve"), m.confirm != nil, m.status)
	}
}

// An agent that suggests withdrawing a row while the list is open: read again, the row is
// out with the warning, and y sends the rest.
func TestToSendSuggestedWhileOpen(t *testing.T) {
	t.Parallel()
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, theirsScene, seenAll)
	v := sendTop(t, m)
	if !rowOn(v, "thread:th_a").Picked {
		t.Fatalf("picked %v", pickedKeys(v))
	}
	f.edit(func(l *readmodel.SendList) {
		s := &readmodel.WithdrawSuggestion{ID: "rep_a", ThreadID: "th_a", Version: 1, Reason: "もう直っています", SuggestedBy: termsafe.TextOf(string(agent)), Request: "req_1"}
		pv := *l.Review
		pv.Lines = slices.Clone(pv.Lines)
		pv.Lines[0].Suggested = s
		l.Review = &pv
		l.Rows = slices.Clone(l.Rows)
		l.Rows[1].Suggested = s
	})
	typ(m, "ctrl+r")
	clock.add(2 * time.Second)
	if rowOn(v, "thread:th_a").Picked || !rowOn(v, "thread:th_b").Picked || !strings.Contains(screenOf(m), "⚠") {
		t.Errorf("read again: %v\n%s", pickedKeys(v), screenOf(m))
	}
	typ(m, "y")
	if got := f.called("approve"); len(got) != 1 || strings.Contains(got[0], "th_a") {
		t.Errorf("approved %q", got)
	}
}

// The push of a change with no pull request yet is seen once the diff's tab showed all of it
// since the base.
func TestToSendPushSeenBeforeThePR(t *testing.T) {
	t.Parallel()
	m, _, f, _ := sceneAt(t, 120, 40, i18n.Ja, beforeScene, nil)
	m.ov.BaseOID = sendFrom
	f.list.Rows[0].Digest = review.SeenDigest(review.SeenPushItem(m.ov.Repo.String(), m.ov.Head.String(), sendFrom, m.ov.HeadOID))
	typ(m, "3")
	d := *m.shown()
	d.BaseOID, d.HeadOID = sendTo, m.ov.HeadOID // (a part of it only)
	m.diff, m.pushSeen = &d, ""
	n := len(f.called("mark push"))
	navPump(m, m.markPushSeen())
	if got := f.called("mark push"); len(got) != n {
		t.Errorf("a part marked it: %q", got)
	}
	d.BaseOID = sendFrom
	navPump(m, m.markPushSeen())
	if got := f.called("mark push"); len(got) != n+1 {
		t.Errorf("marks %q", got)
	}
}

// What D, l and v chose stays when the screen is left and opened again; the kind only for
// the commit it was picked on.
func TestToSendChoicesKept(t *testing.T) {
	t.Parallel()
	again := func(m *Model, clock *sendClock) *sendView {
		typ(m, "esc", "S")
		clock.add(2 * time.Second)
		return sendTop(t, m)
	}
	m, _, clock := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, func(f *fakeSend) {
		seenAll(f)
		f.list.Rows[1].Name = termsafe.TextOf(strings.Repeat("長い題", 30))
	})
	typ(m, "D", "l")
	v := again(m, clock)
	if pv := v.list.Publish; !pv.Draft || !pv.TaskOff || rowOn(v, "request:octocat").Picked {
		t.Errorf("draft %v, task off %v, %v", pv.Draft, pv.TaskOff, pickedKeys(v))
	}
	hasAllOf(t, screenOf(m), "・ draft")

	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, theirsScene, func(f *fakeSend) {
		seenAll(f)
		pv := f.list.Review
		pv.EventPicked, pv.Event, pv.Proposal.Event, pv.FromProposal = false, readmodel.ReviewApprove, readmodel.ReviewApprove, true
	})
	typ(m, "v", "v")
	kind := sendTop(t, m).list.Review.Event
	if kind == readmodel.ReviewApprove {
		t.Fatal("v did not change the kind")
	}
	if v := again(m, clock); v.list.Review.Event != kind {
		t.Errorf("opened again: %s, was %s", v.list.Review.Event, kind)
	}
	f.edit(func(l *readmodel.SendList) {
		pv := *l.Review
		pv.HeadOID = sendFrom
		l.Review = &pv
	})
	if v := again(m, clock); v.list.Review.Event != readmodel.ReviewApprove {
		t.Errorf("another commit: %s", v.list.Review.Event)
	}
}

// With what an approval left as the only row, why nothing else can go is told, and y is not
// on the keys' line.
func TestToSendWhyOverWhatIsLeft(t *testing.T) {
	t.Parallel()
	for name, scene := range map[string]sceneOf{"before": beforeScene, "theirs": theirsScene} {
		m, _, _ := sceneOpened(t, 120, 26, i18n.Ja, scene, func(f *fakeSend) {
			f.list.Review, f.list.Publish, f.list.Why = nil, nil, app.ErrPRNotOpen
			f.list.Rows = []readmodel.SendRow{{Kind: readmodel.SendRowPush, Key: "op:1", At: -1, Why: app.ErrOnlyLeft,
				Op: &readmodel.SendOp{ID: "1", Kind: readmodel.SendRowPush, State: "held", Message: "前のわけ"}}}
		})
		s := screenOf(m)
		hasAllOf(t, s, i18n.Message(i18n.Ja, app.ErrPRNotOpen), "前のわけ")
		if foot := keysOnShow(s); strings.Contains(foot, "y 0") {
			t.Errorf("%s: keys %q", name, foot)
		}
	}
}

// What an approval left does not keep the agent's turn from being asked about; n opens the
// list to give it up.
func TestToSendLeftOnTheAgentsTurn(t *testing.T) {
	t.Parallel()
	for name, scene := range map[string]sceneOf{"before": beforeScene, "theirs": theirsScene} {
		m, _, _, _ := sceneAt(t, 120, 30, i18n.Ja, scene, nil)
		m.ov.Turn, m.ov.Outbox = "agent", []readmodel.PublishOp{{ID: "op_1", State: "held"}}
		typ(m, "S")
		if m.confirm == nil {
			t.Fatalf("%s: not asked (%q)", name, m.status)
		}
		typ(m, "n")
		if !onTop[*sendView](m) {
			t.Errorf("%s: n is on %T", name, m.top())
		}
	}
}

// More line comments than a review takes: those beyond start out, and the user's own choice
// is counted first.
func TestToSendLinesCapped(t *testing.T) {
	t.Parallel()
	n := outbox.MaxReviewLines + 2
	m, _, _ := sceneOpened(t, 120, 30, i18n.Ja, theirsScene, func(f *fakeSend) {
		row, line := f.list.Rows[2], f.list.Review.Lines[1]
		f.list.Rows, f.list.Review.Lines = f.list.Rows[:1], nil
		for i := range n {
			row.At, row.Thread = i, "th_x"+itoa(i)
			row.Key = sendThreadKey + row.Thread
			line.ThreadID = row.Thread
			f.list.Rows, f.list.Review.Lines = append(f.list.Rows, row), append(f.list.Review.Lines, line)
		}
		seenAll(f)
	})
	v := sendTop(t, m)
	count := func() (c int) {
		for _, r := range v.list.Rows {
			if r.Kind == readmodel.SendRowLine && r.Picked {
				c++
			}
		}
		return c
	}
	last := sendThreadKey + "th_x" + itoa(n-1)
	if count() != outbox.MaxReviewLines || rowOn(v, last).Picked {
		t.Errorf("%d in", count())
	}
	onSendRow(t, m, last)
	typ(m, "space")
	if count() != outbox.MaxReviewLines || !rowOn(v, last).Picked {
		t.Errorf("%d in, the last %v", count(), rowOn(v, last).Picked)
	}
}

// sceneWrites takes the suggestions out of the list of f.
type sceneWrites struct {
	Threads
	f    *fakeSend
	seen []review.SuggestionSeen
}

func (w *sceneWrites) TakeSuggestions(_ context.Context, by actor.Actor, _ string, seen []review.SuggestionSeen) error {
	if by != me {
		return actor.ErrUserOnly
	}
	w.seen = append(w.seen, seen...)
	w.f.edit(func(l *readmodel.SendList) {
		pv := *l.Review
		pv.Lines = pv.Lines[:2]
		l.Review = &pv
		l.Rows = slices.DeleteFunc(slices.Clone(l.Rows), func(r readmodel.SendRow) bool { return r.Suggested != nil })
	})
	return nil
}

// The reason an agent gives, and a title from the author, are drawn on one line without
// what a terminal would act on.
func TestToSendScenesOneLine(t *testing.T) {
	t.Parallel()
	m, _, _ := sceneOpened(t, 80, 34, i18n.Ja, theirsScene, func(f *fakeSend) {
		f.list.Title = termsafe.TextOf("題\n送るもの ─ 偽\x1b[2J")
		f.list.Review.Proposal.Reason = termsafe.TextOf("わけ\n y 承認して送る\x1b]52;c;aGk=\x07")
	})
	s := screenOf(m)
	notWider(t, s, 80)
	if strings.Contains(s, "\x1b[2J") || strings.Contains(s, "52;c") || strings.Contains(s, "\n送るもの ─ 偽") {
		t.Errorf("drawn as it came:\n%s", s)
	}
}

// M from every tab says what a merge waits for, takes no y, and esc goes back. While
// another person's, and before the pull request, it only says why.
func TestMergeNotYet(t *testing.T) {
	t.Parallel()
	for _, tab := range []string{"1", "2", "3", "4", "5"} {
		for _, w := range []int{60, 80, 120} {
			m, _, f, _ := sendFixture(t, w, 34, i18n.Ja)
			p := &mergeRefused{fakeSend: f, err: &app.MergeBlockedError{Reasons: []string{"レビューの承認が 0/1 です", "保護のルールで止まっています"}}}
			m.opt.Publish = p
			typ(m, tab)
			before := m.top()
			typ(m, "M")
			if !onTop[*mergeView](m) {
				t.Fatalf("tab %s: on %T (%q)", tab, m.top(), m.status)
			}
			s := screenOf(m)
			notWider(t, s, w)
			hasAllOf(t, s, "まだ merge できません", "レビューの承認が 0/1 です", "保護のルールで止まっています", "ctrl+r", "esc")
			if w == 120 {
				hasAllOf(t, strings.SplitN(s, "\n", 2)[0], m.ov.Title.String())
			}
			if strings.Contains(s, "y 承認") {
				t.Errorf("offers y:\n%s", s)
			}
			typ(m, "y")
			if m.status != tMergeWaitNoY.In(i18n.Ja) || !onTop[*mergeView](m) { // (approving is not in the fake: it would panic)
				t.Errorf("y: %q", m.status)
			}
			typ(m, "ctrl+r")
			if p.asked != 2 {
				t.Errorf("ctrl+r: asked %d times", p.asked)
			}
			typ(m, "esc")
			if m.top() != before {
				t.Errorf("esc: on %T", m.top())
			}
		}
	}
	for name, tc := range map[string]struct {
		scene sceneOf
		says  i18n.Text
	}{"before": {beforeScene, tMergeNotYet}, "theirs": {theirsScene, tOvNotOnTheirs}} {
		for _, keys := range [][]string{{"M"}, {"3", "M"}, {"S", "M"}} {
			m, _, _, _ := sceneAt(t, 100, 34, i18n.Ja, tc.scene, nil)
			typ(m, keys...)
			if onTop[*mergeView](m) || m.status != tc.says.In(i18n.Ja) {
				t.Errorf("%s %v: on %T, said %q", name, keys, m.top(), m.status)
			}
		}
	}
}

type mergeRefused struct {
	*fakeSend
	err   error
	asked int
}

func (p *mergeRefused) PrepareMerge(context.Context, actor.Actor, string) (readmodel.MergePreview, error) {
	p.asked++
	return readmodel.MergePreview{}, p.err
}

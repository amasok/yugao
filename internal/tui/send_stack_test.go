package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The row of the stack on the list of what to send (openspec/changes/archive/2026-12-26-stack-add-one design.md
// 2・5 章).

const stackRowKey = "stack"

// overScene is the design's example: search-case over #364, the top of a stack of two.
func overScene(edit func(st *readmodel.PublishStack, r *readmodel.SendRow)) sceneOf {
	return func(f *fakeSend, c *fakeChange) {
		beforeScene(f, c)
		pv := f.list.Publish
		f.list.Base, pv.Base, pv.TaskLink, pv.BodyWithTask = "search-index", "search-index", "", ""
		pv.Reviewers = pv.Reviewers[:1]
		one := *pv
		pv.Stack = &readmodel.PublishStack{Layers: []readmodel.PublishPreview{one}, Trunk: "main", Stack: true, CanStack: true, AddTo: 9, Size: 3,
			Under: []readmodel.PublishUnder{{Number: 364, Head: "search-index", Mine: true}, {Number: 363, Head: "search-schema", Mine: true}},
			With:  []readmodel.PublishWith{{Number: 364, NodeID: "PR_364", Head: "search-index"}}}
		r := readmodel.SendRow{Kind: readmodel.SendRowStack, Key: stackRowKey, At: -1, Digest: "to 9", Picked: true}
		if edit != nil {
			edit(pv.Stack, &r)
		}
		f.list.Rows = append(f.list.Rows[:3:3], r)
		f.list.Rows[2].Picked = true
	}
}

func intoNew(st *readmodel.PublishStack, r *readmodel.SendRow) {
	st.Stack, st.AddTo, st.Size, r.Picked, r.Digest = false, 0, 2, false, "new"
	st.Under = st.Under[:1]
}

func cannotStack(st *readmodel.PublishStack, r *readmodel.SendRow) {
	st.Stack, st.CanStack, st.AddTo, st.With, st.Size = false, false, 0, nil, 0
	st.Why = "下の #364 が GitHub の stack のいちばん上ではないので、stack には足しません"
	r.Picked, r.Why = false, errors.New(st.Why.String())
}

// stackLeftScene is #365 made and only its stack left.
func stackLeftScene(f *fakeSend, c *fakeChange) {
	overScene(nil)(f, c)
	c.ov.State, c.ov.PRNumber, c.ov.PRURL = "published", 365, "https://github.com/acme/api/pull/365"
	c.ov.ToSend.Failed = 1
	left := readmodel.SendOp{ID: "op_1", Kind: readmodel.SendRowStack, Asks: "publish_stack", State: string(outbox.Failed),
		Message: "PR は出しました。GitHub の stack にする所だけ残っています: GitHub が断りました (422)",
		Stack:   &readmodel.SendStack{Of: 364, Adds: true, Layers: 1}}
	made := readmodel.SendOp{ID: "op_1", Kind: readmodel.SendRowPublish, Asks: "create_pr", State: string(outbox.Done), Name: c.ov.Title}
	f.list.Number, f.list.Publish = 365, nil
	f.list.Rows = []readmodel.SendRow{{Kind: readmodel.SendRowStack, Key: stackRowKey, At: -1, Picked: true, Op: &left}}
	f.list.Sending = readmodel.SendProgress{Ops: []readmodel.SendOp{made, left}}
}

// unaskedScene is stackLeftScene with the reviews not asked for either.
func unaskedScene(f *fakeSend, c *fakeChange) {
	stackLeftScene(f, c)
	f.list.Rows[0].Op.Stack.Unasked = []termsafe.Text{"octocat", "acme/core"}
}

// The design's pictures at the widths 80 and 120, and in English and narrow ones: no line too
// wide.
func TestToSendStackDrawn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		scene    sceneOf
		both     []string // at 80 and at 120
		wide     []string // at 120 only
		w80, not []string
	}{
		"add": {scene: overScene(nil),
			both: []string{"▌[✓] stack      #364 の stack に足す (3 枚)", "▌    PR ができたあと、GitHub の stack に入れます", "merge      PR を出したあと", "選んだ 4 件"},
			wide: []string{"stack ・ GitHub の stack に足す (全部で 3 枚)", "3  この PR    search-case   いまから", "2  #364       search-index", "1  #363       search-schema",
				"外すと、PR は出して base でつなぐだけです。", "足せなかったときも、PR は残ります。", "y 4 件を承認して送る"},
			w80: []string{"y 4 件を送る  space 入れる  enter 中身  D draft  esc 戻る  ? すべて"}},
		"new": {scene: overScene(intoNew),
			both: []string{"▌[ ] stack      #364 と stack にする (2 枚)", "選んだ 3 件"},
			wide: []string{"GitHub の stack を作る (全部で 2 枚)", "いまは入れません。"},
			w80:  []string{"▌    #364 はまだ stack に入っていません。入れると、新しい stack を作ります"}},
		"cannot": {scene: overScene(cannotStack),
			both: []string{"▌ ·  stack      足せません", "選んだ 3 件"},
			wide: []string{"PR は出せます。base でつなぐだけになります。"},
			w80:  []string{"▌    下の #364 が GitHub の stack のいちばん上ではないので、stack", "▌    には足しません"}},
		"left": {scene: stackLeftScene,
			both: []string{"1 件が残っています", "✓ 1 件は送りました  PR を出す 1", "▌[✓] stack", "#364 の stack に足す", "✗ 失敗: PR は出しました。", "stack の行を送るか、x でやめたあと", "x 送るのをやめる"},
			wide: []string{"が断りました (422)", "y もう一度 (PR は作り直しません)", "x やめる (PR は base でつながったままです)"},
			w80:  []string{"y 1 件を送る"}, not: []string{"枚)", "レビューの依頼"}},
		"left, reviews not asked": {scene: unaskedScene,
			both: []string{"⚠ レビューの依頼 (octocat, acme/core) もまだです。", "依頼も送りません", "x 送るのをやめる"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				for _, w := range []int{50, 60, 80, 100, 120, 160} {
					m, _, _ := sceneOpened(t, w, 30, l, tc.scene, seenAll)
					onSendRow(t, m, stackRowKey)
					s := screenOf(m)
					notWider(t, s, w)
					if l == i18n.En {
						continue
					}
					switch w {
					case 80:
						hasAllOf(t, s, append(tc.both, tc.w80...)...)
						hasNoneOf(t, s, tc.not...)
						t.Logf("%s, 80 wide:\n%s", name, s)
					case 120:
						hasAllOf(t, s, append(tc.both, tc.wide...)...)
						t.Logf("%s, 120 wide:\n%s", name, s)
					}
				}
			}
		})
	}
}

// space takes it out and puts it in, y sends what is picked, and it is nothing of its own.
func TestToSendStackPicks(t *testing.T) {
	t.Parallel()
	m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, overScene(nil), seenAll)
	v := sendTop(t, m)
	onSendRow(t, m, sendPublishKey)
	typ(m, "space")
	if n := v.list.Count().Rows; v.list.Goes(rowOn(v, stackRowKey)) {
		t.Errorf("goes without the pull request (%d)", n)
	}
	onSendRow(t, m, stackRowKey)
	hasAllOf(t, screenOf(m), tToSendWithPR.In(i18n.Ja))
	onSendRow(t, m, sendPublishKey)
	typ(m, "space")
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish stack 9 request:octocat"}) {
		t.Errorf("approved %v", got)
	}

	m, f, _ = sceneOpened(t, 120, 34, i18n.Ja, overScene(nil), seenAll)
	onSendRow(t, m, stackRowKey)
	typ(m, "space", "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish request:octocat"}) {
		t.Errorf("taken out, approved %v", got)
	}

	// + does not put in a new one: its own space does.
	m, f, _ = sceneOpened(t, 120, 34, i18n.Ja, overScene(intoNew), seenAll)
	v = sendTop(t, m)
	typ(m, "+")
	if rowOn(v, stackRowKey).Picked {
		t.Error("+ makes a new stack")
	}
	m, f, _ = sceneOpened(t, 120, 34, i18n.Ja, overScene(intoNew), seenAll)
	v = sendTop(t, m)
	onSendRow(t, m, stackRowKey)
	typ(m, "space", "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish stack 0 request:octocat"}) {
		t.Errorf("put in, approved %v (%q)", got, m.status)
	}

	m, _, _ = sceneOpened(t, 120, 34, i18n.Ja, overScene(cannotStack), seenAll)
	onSendRow(t, m, stackRowKey)
	typ(m, "space")
	if rowOn(sendTop(t, m), stackRowKey).Picked {
		t.Error("one that cannot be is picked")
	}
}

// Read again and another stack: y does not send, and the user's pick is gone.
func TestToSendStackChanged(t *testing.T) {
	t.Parallel()
	m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, overScene(intoNew), seenAll)
	v := sendTop(t, m)
	onSendRow(t, m, stackRowKey)
	typ(m, "space")
	if !rowOn(v, stackRowKey).Picked {
		t.Fatal("not picked")
	}
	f.edit(func(l *readmodel.SendList) {
		st := l.Publish.Stack.Clone()
		st.Size, st.With = 3, append([]readmodel.PublishWith{{Number: 363, NodeID: "PR_363", Head: "search-schema"}}, st.With...)
		l.Publish.Stack = st
		l.Rows[len(l.Rows)-1].Digest = "another"
	})
	typ(m, "ctrl+r")
	if rowOn(v, stackRowKey).Picked {
		t.Error("the pick stays on another stack")
	}
	typ(m, "y")
	if got := f.called("approve"); len(got) != 0 {
		t.Errorf("sent what was not looked at: %v", got)
	}
	clock.add(2 * time.Second)
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish request:octocat"}) {
		t.Errorf("looked at, approved %v", got)
	}
}

// Only the stack left: y sends that very operation again and approves nothing; with other
// rows it goes after their approval, and not when that is refused.
func TestToSendStackLeft(t *testing.T) {
	t.Parallel()
	const again = "retry stack user:tui op_1"
	withReply := func(f *fakeSend, c *fakeChange) {
		stackLeftScene(f, c)
		pv := respPV(c.ov.ID)
		row := sendRowAs(readmodel.SendRowReply, sendThreadKey+"t1", "a.go:3", string(me), 0)
		row.Thread = "t1"
		f.list.Respond = &pv
		f.list.Rows = append([]readmodel.SendRow{row}, f.list.Rows...)
	}
	calls := func(f *fakeSend) []string {
		return slices.DeleteFunc(append(f.called("approve"), f.called("retry")...), func(s string) bool { return s == "" })
	}
	for name, tc := range map[string]struct {
		scene sceneOf
		edit  func(*fakeSend)
		keys  []string
		want  []string
		said  string
	}{
		"alone":         {scene: stackLeftScene, keys: []string{"y"}, want: []string{again}},
		"taken out":     {scene: stackLeftScene, keys: []string{"space", "y"}},
		"with a reply":  {scene: withReply, keys: []string{"y"}, want: []string{"approve reply:t1", again}},
		"it is refused": {scene: withReply, keys: []string{"y"}, edit: func(f *fakeSend) { f.appErr = app.ErrChanged }},
		"not sent again": {scene: withReply, keys: []string{"y"}, edit: func(f *fakeSend) { f.stackErr = app.ErrNothingToRetry },
			want: []string{"approve reply:t1", again}, said: "ほかは承認しました"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, tc.scene, func(f *fakeSend) {
				seenAll(f)
				if tc.edit != nil {
					tc.edit(f)
				}
			})
			onSendRow(t, m, stackRowKey)
			typ(m, tc.keys...)
			if got := calls(f); !slices.Equal(got, tc.want) {
				t.Errorf("calls %v, want %v (%q)", got, tc.want, m.status)
			}
			if !strings.Contains(m.status, tc.said) {
				t.Errorf("says %q", m.status)
			}
		})
	}

	// Held, it cannot be sent again: x gives it up.
	held := func(f *fakeSend, c *fakeChange) {
		stackLeftScene(f, c)
		r := &f.list.Rows[0]
		r.Op.State, r.Picked, r.Why = string(outbox.Held), false, errors.New("x")
	}
	m, f, _ := sceneOpened(t, 120, 34, i18n.Ja, held, seenAll)
	onSendRow(t, m, stackRowKey)
	hasNoneOf(t, screenOf(m), "y もう一度")
	typ(m, "space", "y")
	if got := calls(f); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
	typ(m, "x", "y")
	if got := f.called("stop"); !slices.Equal(got, []string{"stop user:tui op_1"}) {
		t.Errorf("x: %v (%q)", got, m.status)
	}
}

// While it is sent the pull request and the stack are two lines, with what GitHub would not
// do of the first.
func TestToSendStackSending(t *testing.T) {
	t.Parallel()
	scene := func(f *fakeSend, c *fakeChange) {
		overScene(nil)(f, c)
		f.list.Publish, f.list.Rows = nil, nil
		f.list.Sending = readmodel.SendProgress{Active: true, Ops: []readmodel.SendOp{
			{ID: "op_1", Kind: readmodel.SendRowPublish, Asks: "create_pr", State: string(outbox.Done), Name: c.ov.Title, Warning: termsafe.TextOf("octocat には頼めませんでした")},
			{ID: "op_1", Kind: readmodel.SendRowStack, Asks: "publish_stack", State: string(outbox.Sending), Stack: &readmodel.SendStack{Of: 364, Adds: true, Layers: 1}}}}
	}
	for _, w := range []int{80, 120} {
		m, _, _ := sceneOpened(t, w, 30, i18n.Ja, scene, nil)
		s := screenOf(m)
		notWider(t, s, w)
		hasAllOf(t, s, "PR を出す", "#364 の stack に足す", "octocat には頼めませんでした")
	}
}

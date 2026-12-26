package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's proposal of the stack on the list of what to send and on the screen of several
// layers (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 3・4 章).

// proposed puts the proposal a on the row and its stack as the list has it: used, it is whether
// the row is in at first.
func proposed(a readmodel.StackAdvice, base func(*readmodel.PublishStack, *readmodel.SendRow)) func(*readmodel.PublishStack, *readmodel.SendRow) {
	return func(st *readmodel.PublishStack, r *readmodel.SendRow) {
		if base != nil {
			base(st, r)
		}
		st.Advice, r.Advice = a, a
		if a.Used() && st.CanStack {
			st.Stack, r.Picked, r.Agent = a.Choice != "none", a.Choice != "none", a.Choice != "none"
		}
	}
}

// moved is a row there only to say why the proposal is not used.
func moved(st *readmodel.PublishStack, r *readmodel.SendRow) {
	cannotStack(st, r)
	st.Why, st.Under, st.Trunk, st.Size = "案のあとに base が変わりました", nil, "main", 1
	r.Why = errors.New(st.Why.String())
}

// The design's pictures at the widths 80 and 120.
func TestStackProposalDrawn(t *testing.T) {
	t.Parallel()
	const inOne = "#364 はもう stack に入っています"
	for name, tc := range map[string]struct {
		scene          sceneOf
		w80, w120, not []string
	}{
		"new": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "new"}, intoNew)),
			w80: []string{"▌[✓] stack      ◆ #364 と stack にする (2 枚)", "▌    agent の案 ・ #364 とこの PR で、新しい stack を作ります", "選んだ 4 件"},
			w120: []string{"▌[✓] stack      #364 と stack にする (2 枚)", "◆ agent", "▌    agent の案 ・ #364 とこの PR で、新しい stack を作ります",
				"stack ・ GitHub の stack を作る (全部で 2 枚)", "│ ◆ agent の案 ", "2  この PR    search-case   いまから", "1  #364       search-index",
				"外すと、PR は出して base でつなぐだけです。", "作れなかったときも、PR は残ります。"},
			not: []string{"足せなかったときも", "使いません"}},
		"add": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "add"}, nil)),
			w80:  []string{"▌[✓] stack      ◆ #364 の stack に足す (3 枚)", "▌    agent の案 ・ PR ができたあと、GitHub の stack に入れます"},
			w120: []string{"│ ◆ agent の案 ", "足せなかったときも、PR は残ります。"}},
		"none": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "none"}, nil)),
			w80:  []string{"▌[ ] stack      #364 の stack に足す (3 枚)", "▌    agent の案: stack にしない", "選んだ 3 件"},
			w120: []string{"▌[ ] stack      #364 の stack に足す (3 枚)", "│ agent の案: stack にしない", "いまは入れません。"},
			not:  []string{"PR ができたあと、"}},
		"not used": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "new", Why: inOne}, nil)),
			w80:  []string{"▌[✓] stack      #364 の stack に足す (3 枚)", "▌    PR ができたあと、GitHub の stack に入れます", "▌    agent の案は使いません: " + inOne},
			w120: []string{"│ agent の案は使いません: #364 はもう stack ", "▌    agent の案は使いません: " + inOne}},
		"kept": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "none", Kept: true}, nil)),
			w80:  []string{"▌[✓] stack      #364 の stack に足す (3 枚)", "前の承認の選びのままにしました (agent の案: stack にしない)"},
			w120: []string{"前の承認の選びのまま"}},
		"at another place": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "add", Why: "案のあとに base が変わりました"}, moved)),
			w80:  []string{"▌ ·  stack      足せません", "▌    agent の案は使いません: 案のあとに base が変わりました"},
			w120: []string{"│ agent の案は使いません: 案のあとに base ", "PR は出せます。base でつなぐだけになります。"}},
		"none where none can be": {scene: overScene(proposed(readmodel.StackAdvice{Choice: "none"}, cannotStack)),
			w80: []string{"▌ ·  stack      足せません"}, not: []string{"agent の案"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				for _, w := range []int{50, 60, 80, 100, 120, 160} {
					m, _, _ := sceneOpened(t, w, 30, l, tc.scene, seenAll)
					onSendRow(t, m, stackRowKey)
					s := screenOf(m)
					notWider(t, s, w)
					want := map[int][]string{80: tc.w80, 120: tc.w120}[w]
					if want == nil {
						continue
					}
					t.Logf("%s, %d wide:\n%s", name, w, s)
					if l == i18n.Ja {
						hasAllOf(t, s, want...)
						hasNoneOf(t, s, tc.not...)
					}
				}
			}
		})
	}
}

// The mark says whose proposal it is, not whose choice: put out and in by the user it stays,
// and the words say what comes of it.
func TestStackProposalPicked(t *testing.T) {
	t.Parallel()
	m, f, _ := sceneOpened(t, 80, 30, i18n.Ja, overScene(proposed(readmodel.StackAdvice{Choice: "new"}, intoNew)), seenAll)
	onSendRow(t, m, stackRowKey)
	typ(m, "space")
	hasAllOf(t, screenOf(m), "▌[ ] stack      ◆ #364 と stack にする", "agent の案 ・ #364 はまだ stack に入っていません。")
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish request:octocat"}) {
		t.Errorf("taken out, approved %v", got)
	}
	m, f, _ = sceneOpened(t, 80, 30, i18n.Ja, overScene(proposed(readmodel.StackAdvice{Choice: "none"}, nil)), seenAll)
	onSendRow(t, m, stackRowKey)
	typ(m, "space")
	hasAllOf(t, screenOf(m), "▌[✓] stack      #364 の stack に足す", "PR ができたあと、GitHub の stack に入れます", "agent の案: stack にしない")
	typ(m, "y")
	if got := f.called("approve"); !slices.Equal(got, []string{"approve publish stack 9 request:octocat"}) {
		t.Errorf("put in, approved %v", got)
	}
}

// The proposal changed while the list is open: the look at the change each second reads the
// list again, y is held, and the user's own choice of the row stays while what it goes in is
// the same; a row not touched is as the new proposal has it.
func TestStackProposalChangesWhileOpen(t *testing.T) {
	t.Parallel()
	for name, touched := range map[string]bool{"touched": true, "not touched": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var fc *fakeChange
			scene := overScene(proposed(readmodel.StackAdvice{Choice: "add"}, nil))
			m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, func(f *fakeSend, c *fakeChange) {
				scene(f, c)
				c.ov.StackAsk = &readmodel.ProposedStack{Choice: "add", At: canvasNow}
				fc = c
			}, seenAll)
			v := sendTop(t, m)
			onSendRow(t, m, stackRowKey)
			if touched {
				typ(m, "space")
				typ(m, "space")
				typ(m, "space") // (out)
			}
			navPump(m, m.toSendDue()) // (Update asks for it: the list is of this overview)
			reads := f.reads
			fc.ov.StackAsk = &readmodel.ProposedStack{Choice: "none", At: canvasNow.Add(time.Second)}
			f.edit(func(l *readmodel.SendList) {
				st := l.Publish.Stack.Clone()
				proposed(readmodel.StackAdvice{Choice: "none"}, nil)(st, &l.Rows[len(l.Rows)-1])
				l.Publish.Stack = st
			})
			navPump(m, m.reload())
			navPump(m, m.toSendDue()) // (Update asks for it, and once the list is in)
			navPump(m, m.toSendDue())
			if f.reads == reads {
				t.Fatal("not read again")
			}
			if rowOn(v, stackRowKey).Picked {
				t.Error("in, though it was taken out or proposed out")
			}
			hasAllOf(t, screenOf(m), "agent の案: stack にしない")
			typ(m, "y")
			if got := f.called("approve"); len(got) != 0 {
				t.Errorf("sent what was not looked at: %v", got)
			}
			clock.add(2 * time.Second)
			// Changed once more, to in: what the user took out stays out.
			fc.ov.StackAsk = &readmodel.ProposedStack{Choice: "add", At: canvasNow.Add(2 * time.Second)}
			f.edit(func(l *readmodel.SendList) {
				st := l.Publish.Stack.Clone()
				proposed(readmodel.StackAdvice{Choice: "add"}, nil)(st, &l.Rows[len(l.Rows)-1])
				l.Publish.Stack = st
			})
			navPump(m, m.reload())
			navPump(m, m.toSendDue()) // (Update asks for it, and once the list is in)
			navPump(m, m.toSendDue())
			if got := rowOn(v, stackRowKey).Picked; got == touched {
				t.Errorf("in = %v", got)
			}
		})
	}
}

// Several layers: only none says more, and s puts them in a stack all the same.
func TestPublishLayersProposedNone(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120} {
		rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
			pv.Stack.Stack, pv.Stack.Advice = false, readmodel.StackAdvice{Choice: "none"}
		}}
		m := layersModel(t, w, 45, rec)
		s := screenOf(m)
		t.Logf("%d wide:\n%s", w, s)
		hasAllOf(t, s, "[ ] GitHub の stack にする (#364 と合わせて 3 枚)", "外すと、base でつなぐだけになります", "agent の案: stack にしない")
		if pubOf(m).choices().hadStack {
			t.Error("what the proposal chose is kept as the user's")
		}
		see(m, "s")
		if !pubOf(m).chosenStack().Stack {
			t.Error("s does not put them in")
		}
		// Read again, the user's choice stays; one not made is the screen's own.
		if k := pubOf(m).choices(); !k.hadStack || !k.stack {
			t.Errorf("the choice kept is %+v", k)
		}
	}
	rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
		pv.Stack.Advice = readmodel.StackAdvice{Choice: "none", Why: "案のあとに base が変わりました"}
	}}
	if s := screenOf(layersModel(t, 120, 45, rec)); !strings.Contains(s, "[✓] GitHub の stack にする") || !strings.Contains(s, "agent の案は使いません: 案のあとに base") {
		t.Errorf("not used:\n%s", s)
	}
}

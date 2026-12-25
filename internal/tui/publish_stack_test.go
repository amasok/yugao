package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to publish several layers (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 6 章):
// the order, each layer looked at before y goes, and s.

// layersPV is the design's example: feat/due-sort and feat/due-list, the change id, over #364.
func layersPV(id string) readmodel.PublishPreview {
	layer := func(id, head, title, base, baseOID, oid string, commits int) readmodel.PublishPreview {
		pv := readmodel.PublishPreview{ChangeID: id, Repo: "acme/tasknote", Viewer: "you", ViewerID: "U_me", RepoID: "R_1",
			PushURL: "https://github.com/acme/tasknote.git", Base: termsafe.Text(base), BaseOID: strings.Repeat(baseOID, 40), BaseRef: termsafe.Text("origin/" + base),
			Head: termsafe.Text(head), HeadOID: strings.Repeat(oid, 40), Title: termsafe.Text(title), Body: termsafe.Text(title + "の説明です。"), PushRunsOf: strings.Repeat("a", 64)}
		for range commits {
			pv.Commits = append(pv.Commits, readmodel.PublishCommit{OID: strings.Repeat(oid, 40), Subject: "期限の比べ方を足す"})
		}
		return pv
	}
	low := layer("chg_low", "feat/due-sort", "期限のないタスクを最後に並べる", "feat/due-type", "1", "9", 3)
	low.Reviewers = []readmodel.PublishReviewer{{ID: "U_1", Name: "hubot", Source: readmodel.SourceSettings, Selected: true}}
	low.Local = 3
	top := layer(id, "feat/due-list", "一覧に期限の列を出す", "feat/due-sort", "9", "5", 2)
	out := top
	out.Stack = &readmodel.PublishStack{Layers: []readmodel.PublishPreview{low, top}, Trunk: "main", Stack: true, CanStack: true, Size: 3,
		Under: []readmodel.PublishUnder{{Number: 364, Head: "feat/due-type", Mine: true}},
		With:  []readmodel.PublishWith{{Number: 364, NodeID: "PR_364", Head: "feat/due-type"}}}
	return out
}

// layersRec is a publisher whose screen is of several layers.
type layersRec struct {
	fakePublisher
	clk   groupClock
	edit  func(*readmodel.PublishPreview)
	diffs []string // the changes whose diff was asked for
	send  readmodel.SendResult
}

func (p *layersRec) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	pv := layersPV(id)
	if p.edit != nil {
		p.edit(&pv)
	}
	return pv, nil
}

func (p *layersRec) UnreviewedDiff(_ context.Context, change, base string) (readmodel.Diff, error) {
	p.diffs = append(p.diffs, change)
	return readmodel.Diff{BaseOID: base, HeadOID: strings.Repeat("9", 40), Files: []readmodel.DiffFile{{Path: "low.go", Status: "added"}}}, nil
}

func (p *layersRec) LookupReviewer(_ context.Context, _ actor.Actor, _, name string) (readmodel.PublishReviewer, error) {
	return readmodel.PublishReviewer{ID: "U_" + name, Name: termsafe.TextOf(name), Source: readmodel.SourceTyped, Selected: true}, nil
}

func (p *layersRec) Send(context.Context) (readmodel.SendResult, error) { return p.send, nil }

func layersModel(t *testing.T, w, h int, rec *layersRec) *Model {
	t.Helper()
	rec.clk.now = canvasNow
	m, _ := viewModel(t, func(o *Options) { o.Publish, o.Now = rec, rec.clk.Now })
	m.width, m.height = w, h
	hand(m, msgsOf(m.prepare(false, nil, "")))
	if !onTop[*pubView](m) || pubOf(m).st == nil {
		t.Fatalf("not opened: %T %q", m.top(), m.status)
	}
	screenOf(m)
	return m
}

// see presses the keys, the screen drawn after each: a layer is seen once it is drawn.
func see(m *Model, keys ...string) {
	for _, k := range keys {
		press(m, k)
		screenOf(m)
	}
}

// yesSeen is yes, and the screen drawn.
func yesSeen(m *Model) { yes(m); screenOf(m) }

// A layer counts as seen only once its content was on the screen, in every size of it: with
// one column in a small terminal, the lowest is not there when the screen opens (M1).
func TestPublishLayersSeenOnScreen(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		w, h int
		ys   int // presses of y until it approves
	}{
		"two columns": {120, 45, 2}, "wide and low": {120, 24, 3}, "small": {80, 24, 3}, "narrow and high": {80, 60, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := &layersRec{edit: func(pv *readmodel.PublishPreview) { pv.Stack.Layers[0].Title = "下の段だけの題" }}
			m := layersModel(t, tc.w, tc.h, rec)
			for n := 1; len(rec.approvals()) == 0; n++ {
				st := pubOf(m).st
				if s := screenOf(m); st.seen[0] && n == 1 && !strings.Contains(s, "下の段だけの題") {
					t.Errorf("counted as seen when not on the screen:\n%s", s)
				}
				if n > tc.ys {
					t.Fatalf("not approved by %d y: %v %q", n, st.seen, m.status)
				}
				yesSeen(m)
				if len(rec.approvals()) > 0 && n != tc.ys {
					t.Errorf("approved by the y %d, want %d", n, tc.ys)
				}
			}
		})
	}
	// Two keys before the screen is drawn: the second does not approve what was not shown.
	rec := &layersRec{}
	m := layersModel(t, 120, 45, rec)
	yes(m)
	yes(m)
	if len(rec.approvals()) != 0 {
		t.Error("approved before it was drawn")
	}
}

// Scrolled past where a layer begins, it is seen too.
func TestPublishLayersSeenByScroll(t *testing.T) {
	t.Parallel()
	m := layersModel(t, 80, 24, &layersRec{})
	if pubOf(m).st.seen[0] {
		t.Fatal("seen when opened")
	}
	see(m, "ctrl+d", "ctrl+d")
	if !pubOf(m).st.seen[0] {
		t.Errorf("not seen:\n%s", screenOf(m))
	}
}

// The last layer of an approval that stopped, approved again with the stack: the title says
// what it is, and all that is sent names those already there.
func TestPublishLayersOneLeft(t *testing.T) {
	t.Parallel()
	rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
		s := pv.Stack
		s.Layers = s.Layers[1:]
		s.Layers[0].Reapprove = true
		s.AddTo, s.Size = 9, 4
		s.With = append(s.With, readmodel.PublishWith{Number: 366, NodeID: "PR_366", Head: "feat/due-sort"})
	}}
	m := layersModel(t, 160, 45, rec)
	s := screenOf(m)
	hasAllOf(t, unbroken(s), "途中で止まった承認の、残りの 1 枚です", "#366・①", "#364")
	hasNoneOf(t, s, "下から 1 枚", "まだ PR がない")
	yesSeen(m)
	if got := rec.approvals(); len(got) != 1 || len(got[0].Layers) != 1 || got[0].AddTo != 9 {
		t.Errorf("approved %+v", got)
	}
}

// Where it is pushed and what that does there are both whole, also in a narrow column (M6).
func TestPublishLayersPushTarget(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120} {
		m := layersModel(t, w, 60, &layersRec{edit: func(pv *readmodel.PublishPreview) {
			for i := range pv.Stack.Layers {
				pv.Stack.Layers[i].PushURL = "https://github.com/acme/tasknote-with-a-long-name.git"
				pv.Stack.Layers[i].Head = "feat/a-rather-long-branch"
			}
		}})
		s := screenOf(m)
		t.Logf("%s", s)
		hasAllOf(t, s, "https://github.com/acme/tasknote-with-", "name.git", "リモートにブランチがない → 新しく作る")
		noLinePast(t, s, w)
	}
}

func TestPublishLayersScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m := layersModel(t, w, 45, &layersRec{})
		s := screenOf(m)
		t.Logf("%d cells:\n%s", w, s)
		noLinePast(t, s, w)
		hasAllOf(t, s, "PR を出す ─ acme/tasknote ・ 下から 2 枚", "出す順 ─ j/k で中身を見る", "▌ ① feat/due-sort", "② feat/due-list",
			"今から出す", "✓ 見た", "まだ見ていない", "PR #364 (もうある)", "main", "つなぎ方 ─ s で切り替え",
			"[✓] GitHub の stack にする (#364 と合わせて 3 枚)", "外すと、base でつなぐだけになります",
			"① push 3 コミット ・ PR の作成 ・", "レビューの依頼 1", "② push 2 コミット ・ PR の作成", "#364・①・② を stack にする",
			"ローカルのスレッド 3 件", "途中で失敗したら、そこで止めます", "続きから出し直せます", "1/2",
			"feat/due-type @ 1111111 (#364)", "期限のないタスクを最後に並べる", "レビューを頼む (1)", "push するコミット (3)", "push のときに動くもの",
			"② をまだ見ていません。y を押すと、先に ② の中身を出します", "y 承認して 2 枚出す  j/k 段", "s stack")
		at := func(x string) int { return strings.Index(s, x) }
		if !(at("② feat/due-list") < at("▌ ① feat/due-sort") && at("▌ ① feat/due-sort") < at("PR #364 (もうある)")) {
			t.Errorf("not from the top down:\n%s", s)
		}
		m.Update(keyMsg("k"))
		s = screenOf(m)
		t.Logf("the other layer:\n%s", s)
		hasAllOf(t, s, "② feat/due-list", "2/2", "feat/due-sort @ 9999999 (①)", "一覧に期限の列を出す")
		hasNoneOf(t, s, "まだ見ていない", "まだ見ていません")
		m.lang = i18n.En
		noLinePast(t, screenOf(m), w)
	}
}

// y does not approve before every layer was looked at: it shows the lowest one that was not.
func TestPublishLayersYLooksFirst(t *testing.T) {
	t.Parallel()
	rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
		mid := pv.Stack.Layers[1]
		mid.ChangeID, mid.Head = "chg_mid", "feat/mid"
		pv.Stack.Layers = []readmodel.PublishPreview{pv.Stack.Layers[0], mid, pv.Stack.Layers[1]}
	}}
	m := layersModel(t, 120, 45, rec)
	see(m, "k", "k", "j", "j") // all of them seen
	yes(m)
	if len(rec.approvals()) != 1 {
		t.Fatalf("seen, and not approved: %q", m.status)
	}

	m = layersModel(t, 120, 45, rec)
	for i, want := range []string{"②", "③"} {
		yesSeen(m)
		if st := pubOf(m).st; st.sel != i+1 || !strings.Contains(m.status, want+" をまだ見ていませんでした") {
			t.Errorf("y %d: layer %d, %q", i+1, st.sel, m.status)
		}
	}
	if len(rec.approvals()) != 1 {
		t.Fatal("approved unseen")
	}
	yes(m)
	if len(rec.approvals()) != 2 {
		t.Errorf("not approved: %q", m.status)
	}
}

// What is approved is every layer with its own choices, and the stack's.
func TestPublishLayersApproves(t *testing.T) {
	t.Parallel()
	rec := &layersRec{}
	m := layersModel(t, 120, 45, rec)
	see(m, "D", "r", " ", "r", "k", "s")
	yes(m)
	want := layersPV(m.ov.ID)
	want.Stack.Layers[0].Draft, want.Stack.Layers[0].Reviewers[0].Selected, want.Stack.Stack = true, false, false
	if got := rec.approvals(); !reflect.DeepEqual(got, []app.ApproveInput{app.ApproveInputOf(want)}) || got[0].With != nil || len(got[0].Layers) != 2 {
		t.Errorf("approved %+v\nwant %+v", got, app.ApproveInputOf(want))
	}
	rec = &layersRec{}
	m = layersModel(t, 120, 45, rec)
	see(m, "k")
	yes(m)
	if got := rec.approvals(); len(got) != 1 || !got[0].Stack || len(got[0].With) != 1 || got[0].With[0].NodeID != "PR_364" {
		t.Errorf("approved %+v", got)
	}
}

// Another person's pull request below: no stack to choose, and why.
func TestPublishLayersCannotStack(t *testing.T) {
	t.Parallel()
	rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
		s := pv.Stack
		s.Stack, s.CanStack, s.With, s.Why = false, false, nil, "下の #364 がほかの人の PR なので、GitHub の stack にはしません"
	}}
	m := layersModel(t, 120, 45, rec)
	hasAllOf(t, unbroken(screenOf(m)), "[ ] GitHub の stack にする", "下の #364 がほかの人の PR なので")
	hasNoneOf(t, screenOf(m), "を stack にする ")
	m.Update(keyMsg("s"))
	if pubOf(m).st.on || !strings.Contains(m.status, "下の #364 がほかの人の PR") {
		t.Errorf("s: %q", m.status)
	}
}

// Read again, a layer whose content changed is one not seen; the choices and the layer
// looked at stay.
func TestPublishLayersReadAgain(t *testing.T) {
	t.Parallel()
	rec := &layersRec{}
	m := layersModel(t, 120, 45, rec)
	see(m, "k", "D", "s", "j")
	rec.edit = func(pv *readmodel.PublishPreview) { pv.Stack.Layers[1].Title = "べつの題" }
	hand(m, msgsOf(m.prepare(false, m.keepPub(), "")))
	st := pubOf(m).st
	if st.sel != 0 || !st.seen[0] || st.seen[1] || !st.layers[1].draft || st.on {
		t.Fatalf("read again: %+v", st)
	}
	rec.clk.add(remoteWaitY) // (y waits after another screen came in its place)
	yesSeen(m)
	if len(rec.approvals()) != 0 || st.sel != 1 {
		t.Error("a changed layer was approved unseen")
	}
	// Nothing changed: seen stays.
	hand(m, msgsOf(m.prepare(false, m.keepPub(), "")))
	if st := pubOf(m).st; st.unseen() >= 0 || st.sel != 1 {
		t.Errorf("read again as it was: %+v", st)
	}
	// The approval refused as it changed: read again, and shown anew.
	rec.fail = app.ErrChanged
	rec.edit = func(pv *readmodel.PublishPreview) { pv.Stack.Layers[0].Title = "変わった題" }
	_, cmd := m.Update(keyMsg("y"))
	for range 2 {
		var next []func()
		for _, msg := range msgsOf(cmd) {
			_, c := m.Update(msg)
			next = append(next, func() { cmd = c })
		}
		for _, f := range next {
			f()
		}
	}
	if ps := pubOf(m); ps == nil || ps.st.seen[0] || !ps.st.layers[1].draft {
		t.Errorf("after the refusal: %+v", ps)
	}
}

// What is read for a layer comes to that layer, also when another is looked at by then.
func TestPublishLayersLateReads(t *testing.T) {
	t.Parallel()
	rec := &layersRec{edit: func(pv *readmodel.PublishPreview) {
		pv.Stack.Layers[0].Unreviewed, pv.Stack.Layers[0].UnreviewedOf = 1, strings.Repeat("3", 40)
	}}
	m := layersModel(t, 120, 45, rec)
	_, cmd := m.Update(keyMsg("d"))
	m.Update(keyMsg("k"))
	hand(m, msgsOf(cmd))
	st := pubOf(m).st
	if len(rec.diffs) != 1 || rec.diffs[0] != "chg_low" || st.layers[0].diff == nil || st.layers[1].diff != nil {
		t.Fatalf("diffs %v: %+v", rec.diffs, st.layers)
	}
	press(m, "j", "d", "a", "o", "c", "t", "o")
	_, cmd = m.Update(keyMsg("enter"))
	hand(m, msgsOf(cmd))
	if n := len(st.layers[0].pv.Reviewers); n != 2 || st.layers[0].add != nil || len(st.layers[1].pv.Reviewers) != 0 {
		t.Errorf("%d reviewers: %+v", n, st.layers[0].pv.Reviewers)
	}
	// e writes the title and the body of the layer looked at.
	m.Update(keyMsg("e"))
	if m.input == nil || m.input.change != "chg_low" {
		t.Errorf("e opened %+v", m.input)
	}
}

// The body's screen is of the change open: of another layer it is said where it is.
func TestPublishLayersBodyKey(t *testing.T) {
	t.Parallel()
	m := layersModel(t, 120, 45, &layersRec{})
	m.Update(keyMsg("c"))
	if !onTop[*pubView](m) || !strings.Contains(m.status, "その段を開いて") || pubOf(m).stale {
		t.Errorf("c: %T %q", m.top(), m.status)
	}
}

// What goes on in a small terminal: every layer's content can be scrolled to, and a layer
// chosen is brought into view.
func TestPublishLayersSmall(t *testing.T) {
	t.Parallel()
	m := layersModel(t, 80, 24, &layersRec{})
	noLinePast(t, screenOf(m), 80)
	press(m, "k")
	s := screenOf(m)
	hasAllOf(t, s, "2/2", "一覧に期限の列を出す")
	for range 10 {
		press(m, "ctrl+f")
	}
	hasAllOf(t, screenOf(m), "一覧に期限の列を出すの説明です。")
	for range 10 {
		press(m, "ctrl+b")
	}
	hasAllOf(t, screenOf(m), "出す順")
}

func TestPublishLayersSaid(t *testing.T) {
	t.Parallel()
	made := []readmodel.PublishMade{{ChangeID: "a", Number: 366}, {ChangeID: "b", Number: 368}}
	for want, res := range map[string]readmodel.SendResult{
		"PR #366 ・ #368 を作り、GitHub の stack にしました":     {Sent: 1, PRNumber: 368, Published: made, InStack: 3},
		"PR #366 ・ #368 を作りました":                       {Sent: 1, PRNumber: 368, Published: made},
		"PR #366 は出しました。feat/due-list: push できませんでした": {PRNumber: 366, Published: made[:1], Stopped: "feat/due-list: push できませんでした"},
	} {
		m, _ := viewModel(t, func(o *Options) { o.Publish = &layersRec{} })
		m.gotSend(sendMsg{res: res})
		if m.status != want || m.isErr != (res.Stopped != "") {
			t.Errorf("%q, want %q", m.status, want)
		}
	}
}

// The overview of a layer whose pull request is out while the rest failed: r and x, and no
// screen to approve again on.
func TestPublishLayersOverview(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	m.ov.State, m.ov.PRNumber = "published", 366
	m.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalPublishStack), Kind: "publish_stack", State: "failed", Message: "feat/due-list: だめ"}}
	s := strings.Join(m.overviewOutbox(100), "\n")
	hasAllOf(t, s, "PR をまとめて出す", "✗ 失敗", "feat/due-list: だめ", "x 捨てる (出した PR はそのままです)")
	hasNoneOf(t, s, "承認し直す")
	m.ov.State, m.ov.PRNumber = "open", 0
	hasAllOf(t, strings.Join(m.overviewOutbox(100), "\n"), "P 承認し直す")
}

// In a group it is not made: each layer is to be looked at.
func TestPublishLayersInNoGroup(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, func(o *Options) { o.Publish = &layersRec{} })
	if _, err := m.prepareItem(context.Background(), readmodel.ScreenPublish, m.ov.ID); !errors.Is(err, app.ErrLayersAlone) {
		t.Errorf("err = %v", err)
	}
}

package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen of stacking layers again and what b opens (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 1・7 章, tasks 6.2), on the fakes: ovStackQuery's #366, to be stacked again
// on #364.

// Restack is what app's Query.Restack gives for the fake change's stack: the commands made
// of the layers' branches, two commits that came into the lower layer and a file both
// change.
func (q *fakeQuery) Restack(_ context.Context, viewer actor.Actor, ref string) (readmodel.Restack, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if viewer != me {
		return readmodel.Restack{}, fmt.Errorf("restack read as %s", viewer)
	}
	q.restackReads++
	c, err := q.find(ref)
	if err != nil || q.restackErr != nil {
		return readmodel.Restack{}, errors.Join(err, q.restackErr)
	}
	s := c.ov.Stack
	r := readmodel.Restack{ChangeID: c.ov.ID, Repo: "octo/tasknote", Number: c.ov.PRNumber, Head: c.ov.Head, Base: c.ov.Base, Stack: s}
	if s == nil || s.Restack == nil {
		return r, nil
	}
	r.Reason, r.GitHub, r.Remote = s.Restack.Reason, s.GitHub, "origin"
	var leases, names string
	for _, l := range s.Restack.Layers {
		gh := stackOID(fmt.Sprint(l.Number % 10))
		cmd := "git rebase --onto '" + l.Onto.String() + "' '" + l.UnderOID + "' '" + l.Head.String() + "'"
		r.Steps = append(r.Steps, readmodel.RestackStep{RestackLayer: l, GitHubOID: gh, Command: cmd})
		r.Commands = append(r.Commands, cmd)
		leases += " '--force-with-lease=refs/heads/" + l.Head.String() + ":" + gh + "'"
		names += " 'refs/heads/" + l.Head.String() + ":refs/heads/" + l.Head.String() + "'"
	}
	r.Push = "git push" + leases + " 'origin'" + names
	r.Commands = append(r.Commands, r.Push)
	if first := s.Restack.Layers[0]; first.Position > 1 {
		lo := stackLayerAt(s, first.Position-1)
		r.Lower = &readmodel.RestackLower{Position: lo.Position, Number: lo.Number, Head: lo.Head, From: first.UnderOID, To: stackOID("a")}
		r.Commits = []readmodel.Commit{{OID: stackOID("e"), Subject: "期限の型を日付だけにする"}, {OID: stackOID("a"), Subject: "期限の検証を足す"}}
		r.Conflicts = []readmodel.RestackConflict{{Path: "internal/task/due.go", Layers: []int{first.Position}}}
	}
	if q.restackEdit != nil {
		q.restackEdit(&r)
	}
	return r, nil
}

// restackModel is ovStackModel's #366 (to be stacked again on #364) with b pressed and the
// screen read, w cells wide.
func restackModel(t *testing.T, w int, o ovStackOpt, edit func(*readmodel.Restack)) (*Model, *restackView) {
	t.Helper()
	o.stale = true
	m := ovStackModel(t, w, o)
	m.height = 44
	m.opt.Query.(*fakeQuery).restackEdit = edit
	navPump(m, m.oview.key(m, "b"))
	v, ok := m.top().(*restackView)
	if !ok || v.r == nil {
		t.Fatalf("b did not open the screen read: top %T, status %q", m.top(), m.status)
	}
	return m, v
}

// The design's picture, side by side at 120: what happened with the layers and the lower
// layer's head before and now, the commits that came in, the files that may conflict, and
// the ways with every command whole.
func TestRestackScreenWide(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	s := screenOf(m)
	noLinePast(t, s, 120)
	t.Logf("the screen at 120:\n%s", s)
	for _, want := range []string{
		"積み直し ─ octo/tasknote PR #366   feat/due-sort → feat/due-type",
		"何が起きたか", "下の #364 に、あとからコミットが 2 つ入りました。", "#366 と #368 は、前の #364 の上に載ったままです。",
		"⚠ 積み直す (1 番目)", "⚠ 積み直す (2 番目)", "9999999 → aaaaaaa",
		"#364 に入ったコミット (2)", "eeeeeee  期限の型を日付だけにする", "ぶつかりそうなファイル", "internal/task/due.go (#364 と #366 の両方が変えている)",
		"やり方を選ぶ", "@ agent に頼む  おすすめ", "手元の 2 つの worktree で、下から順に rebase します。",
		"c 自分で打つ  コマンドを写す", "# 1. 2 段目 #366 のブランチの worktree で", "# 2. 3 段目 #368 のブランチの worktree で", "# 3. 確かめてから、GitHub に送る",
		"o GitHub で積み直す", "yugao は rebase も force push もしません",
		"@ agent に頼む  c コマンドを写す  o GitHub で開く  d 差分  esc 戻る",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q on the screen", want)
		}
	}
	// The line of the position is there without J and K: they do not move here.
	if l := stackLineWith(s, "重なり 2/3"); l == "" || strings.Contains(l, "J") || strings.Contains(l, "K 上の段") {
		t.Errorf("the position's line: %q", l)
	}
	for _, k := range []string{"J", "K"} {
		if cmd := v.key(m, k); cmd != nil || m.top() != v {
			t.Errorf("%s did something", k)
		}
	}
	// What happened is on the left of the ways.
	if l := stackLineWith(s, "何が起きたか"); !strings.Contains(l, "やり方を選ぶ") {
		t.Errorf("not side by side: %q", l)
	}
	// Every command is on the screen whole (wrapped, never cut): joined again, its text is there.
	flat := flatColumn(s, 2)
	for _, c := range v.r.Commands {
		if !strings.Contains(flat, strings.Join(strings.Fields(c), "")) {
			t.Errorf("the command is not whole on the screen: %s", c)
		}
	}
	if !strings.Contains(flat, "pushはしません。終わったら、差分と打つコマンドを出します") {
		t.Errorf("the agent does not push, not said:\n%s", s)
	}
}

// flatColumn is the text of column n of the screen s (its cells between the n-th and the
// next │; 1 for a screen of one column) with every space and line end taken out: what a
// wrapped command reads as.
func flatColumn(s string, n int) string {
	var b strings.Builder
	for _, l := range strings.Split(s, "\n") {
		if cols := strings.Split(l, "│"); len(cols) > n {
			b.WriteString(strings.Join(strings.Fields(cols[n]), ""))
		}
	}
	return b.String()
}

// At 80 the ways go under what happened, and nothing is wider than the screen.
func TestRestackScreenNarrow(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 80, ovStackOpt{loose: true}, nil)
	m.height = 60
	s := screenOf(m)
	noLinePast(t, s, 80)
	t.Logf("the screen at 80:\n%s", s)
	i, j := strings.Index(s, "何が起きたか"), strings.Index(s, "やり方を選ぶ")
	if i < 0 || j < i || strings.Contains(stackLineWith(s, "何が起きたか"), "やり方を選ぶ") {
		t.Errorf("the ways are not under what happened:\n%s", s)
	}
	// Joined by their bases only: GitHub cannot rebase it, and o is not offered.
	if strings.Contains(s, "o GitHub") || v.r.GitHub != 0 {
		t.Errorf("o on a stack that is not GitHub's:\n%s", s)
	}
	if !strings.Contains(s, "@ agent に頼む  c コマンドを写す  d 差分  esc 戻る") {
		t.Errorf("the keys:\n%s", s)
	}
	opened := 0
	m.opt.OpenURL = func(string) error { opened++; return nil }
	navPump(m, v.key(m, "o"))
	if opened != 0 || !strings.Contains(m.status, "GitHub の stack ではない") {
		t.Errorf("o opened %d, status %q", opened, m.status)
	}
	flat := flatColumn(s, 1)
	for _, c := range v.r.Commands {
		if !strings.Contains(flat, strings.Join(strings.Fields(c), "")) {
			t.Errorf("the command is not whole on the screen: %s", c)
		}
	}
}

// The words of each reason, and what is left out with them.
func TestRestackReasonsOnScreen(t *testing.T) {
	t.Parallel()
	for reason, tc := range map[string]struct {
		edit func(r *readmodel.Restack)
		want []string
		not  []string
	}{
		review.StaleLowerRewritten: {func(r *readmodel.Restack) { r.Commits, r.Conflicts = nil, nil },
			[]string{"下の #364 が書き換えられました (rebase・amend)。"}, []string{"に入ったコミット", "ぶつかりそうなファイル"}},
		review.StaleUnknownLower: {func(r *readmodel.Restack) {
			r.Commits, r.Conflicts, r.Lower.From = nil, nil, ""
			r.Steps[0].UnderOID, r.Steps[0].Command = "", "git rebase 'feat/due-type' 'feat/due-sort'"
			r.Commands[0] = r.Steps[0].Command
		}, []string{"下の #364 の先頭から始まっていません", "#    前の下の段のコミットも載せ直すことがあります", "git rebase 'feat/due-type' 'feat/due-sort'"}, []string{"9999999 →"}},
		review.StaleLowerLanded: {func(r *readmodel.Restack) { r.Lower, r.Commits, r.Conflicts = nil, nil, nil },
			[]string{"下の段が main に入りました。差分に下の段の分が混ざっています。"}, []string{"載ったままです"}},
		review.StaleTrunkMoved: {func(r *readmodel.Restack) { r.Lower, r.Commits, r.Conflicts = nil, nil, nil },
			[]string{"土台の main が進んで、GitHub が積み直しを求めています。", "o GitHub で積み直す"}, nil},
	} {
		m, _ := restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) { r.Reason = reason; tc.edit(r) })
		s := screenOf(m)
		noLinePast(t, s, 120)
		flat := flatColumn(s, 1) + flatColumn(s, 2)
		for _, w := range tc.want {
			if !strings.Contains(s, w) && !strings.Contains(flat, strings.Join(strings.Fields(w), "")) {
				t.Errorf("%s: no %q:\n%s", reason, w, s)
			}
		}
		for _, w := range tc.not {
			if strings.Contains(s, w) {
				t.Errorf("%s: %q is shown:\n%s", reason, w, s)
			}
		}
		// GitHub asks for the rebase: its way comes first.
		if i, j := strings.Index(s, "o GitHub で積み直す"), strings.Index(s, "@ agent に頼む  おすすめ"); reason == review.StaleTrunkMoved && (i < 0 || i > j) {
			t.Errorf("GitHub's way is not first:\n%s", s)
		}
	}
}

// No command could be made (a name did not pass its check): said so; c copies nothing and
// @ asks nothing.
func TestRestackNoCommands(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) {
		r.Commands, r.Push = nil, ""
		for i := range r.Steps {
			r.Steps[i].Command = ""
		}
	})
	w := &askWrites{}
	m.opt.Review = w
	if s := screenOf(m); !strings.Contains(s, "コマンドを作れません") || strings.Contains(s, "git rebase") {
		t.Errorf("the screen:\n%s", s)
	}
	if cmd := v.key(m, "c"); cmd != nil || !strings.Contains(m.status, "写すコマンドがありません") {
		t.Errorf("c: cmd %v, status %q", cmd != nil, m.status)
	}
	navPump(m, v.key(m, "@"))
	if m.confirm != nil || len(w.asked) != 0 {
		t.Errorf("@ asked: confirm %v, %d requests", m.confirm != nil, len(w.asked))
	}
}

// GitHub's head of a layer is not in the branch here: no command is shown, the screen
// says which layer and what to do first, and c and @ give nothing.
func TestRestackGitHubAhead(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, v := restackModel(t, w, ovStackOpt{}, func(r *readmodel.Restack) {
			r.Commands, r.Push, r.GitHubAhead = nil, "", []int{2, 3}
			for i := range r.Steps {
				r.Steps[i].Command = ""
			}
		})
		rw := &askWrites{}
		m.opt.Review = rw
		s := screenOf(m)
		noLinePast(t, s, w)
		col := 1
		if w >= restackTwoCols {
			col = 2
		}
		if flat := flatColumn(s, col); !strings.Contains(flat, "コマンドを出しません:2,3段目のGitHubのheadが、手元のブランチの履歴に入っていません") ||
			!strings.Contains(flat, "先に手元へ取り込みます") || strings.Contains(s, "git rebase") || strings.Contains(s, "git push") || strings.Contains(s, "コマンドを作れません") {
			t.Errorf("width %d, the screen:\n%s", w, s)
		}
		if cmd := v.key(m, "c"); cmd != nil {
			t.Errorf("width %d: c copied", w)
		}
		navPump(m, v.key(m, "@"))
		if m.confirm != nil || len(rw.asked) != 0 {
			t.Errorf("width %d: @ asked", w)
		}
	}
}

// What c copies is pasted into a shell that may not take # as a comment (zsh, typed at):
// in both languages the lines that begin with # hold no name of a branch and none of the
// shell's characters, and the push held back is the command as app quoted it.
func TestRestackCopiedCommentsHoldNoShellCharacters(t *testing.T) {
	t.Parallel()
	const odd = "y;$(id)`id`'&|z"
	_, v := restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) {
		r.Fetch = true
		r.Commands = append([]string{"git fetch 'origin'"}, r.Commands...)
		r.Head, r.Base = termsafe.PathText(odd), termsafe.PathText(odd)
		r.Steps[0].Head, r.Steps[0].Onto = termsafe.PathText(odd), termsafe.PathText(odd)
		r.Steps[1].Head, r.Steps[1].Number, r.Steps[1].UnderOID = termsafe.PathText(odd), 0, ""
	})
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		script := v.script(l, true)
		if len(script) < 8 {
			t.Fatalf("%v: the script: %q", l, script)
		}
		for _, line := range script {
			if !strings.HasPrefix(line, "#") || line == "# "+v.r.Push {
				continue
			}
			if strings.ContainsAny(line, "'\"`$;&|()<>*?[]{}~!\\=") {
				t.Errorf("%v: the shell's characters in %q", l, line)
			}
		}
	}
}

// c copies the commands with the push held behind a #: pasted whole into a shell, the
// rebases run and nothing is pushed.
func TestRestackCopyHoldsThePush(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	script := v.script(m.lang, true)
	var run []string
	for _, l := range script {
		if !strings.HasPrefix(l, "#") {
			run = append(run, l)
		}
	}
	if want := v.r.Commands[:2]; strings.Join(run, "\n") != strings.Join(want, "\n") {
		t.Errorf("what a shell would run:\n%s\nwant\n%s", strings.Join(run, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(strings.Join(script, "\n"), "\n# "+v.r.Push) {
		t.Errorf("the push is not there behind a #:\n%s", strings.Join(script, "\n"))
	}
	if cmd := v.key(m, "c"); cmd == nil || !strings.Contains(m.status, "コマンドを写しました (push の行は # で止めてあります") {
		t.Errorf("c: cmd %v, status %q", cmd != nil, m.status)
	}
	// The screen itself shows the push as it is typed.
	if shown := v.script(m.lang, false); shown[len(shown)-1] != v.r.Push {
		t.Errorf("the screen's last line: %q", shown[len(shown)-1])
	}
}

// @ asks first, then sends one request as the user: the commands and the change's id,
// the push apart as the user's to run, and no title of a pull request.
func TestRestackAsksAnAgent(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	w := &askWrites{}
	m.opt.Review = w
	navPump(m, v.key(m, "@"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "agent に積み直しを頼みますか") || len(w.asked) != 0 {
		t.Fatalf("@: confirm %+v, %d requests", m.confirm, len(w.asked))
	}
	// n sends nothing.
	navPump(m, m.confirmKey("n"))
	if len(w.asked) != 0 || m.confirm != nil {
		t.Fatalf("n: %d requests", len(w.asked))
	}
	navPump(m, v.key(m, "@"))
	askRun(m, m.confirmKey("y"))
	if len(w.asked) != 1 || w.by[0] != me {
		t.Fatalf("y: %d requests by %v", len(w.asked), w.by)
	}
	in := w.asked[0]
	if in.Change != stk366 || in.Kind != string(review.RequestAsk) || len(in.Note) > review.MaxRequestNoteBytes {
		t.Errorf("the request: %+v", in)
	}
	i, j := strings.Index(in.Note, v.r.Commands[1]), strings.Index(in.Note, v.r.Push)
	k := strings.Index(in.Note, "ユーザーが確かめたあとに打つ (あなたは打たない):")
	if !strings.Contains(in.Note, "push はしないでください") || !strings.Contains(in.Note, v.r.Commands[0]) || i < 0 || k < i || j < k ||
		!strings.Contains(in.Note, "yugao review restack "+stk366) {
		t.Errorf("the note:\n%s", in.Note)
	}
	if strings.Contains(in.Note, "期限のないタスク") || strings.Contains(in.Note, "期限の型を") {
		t.Errorf("a title or a commit's subject is in the note:\n%s", in.Note)
	}
	if _, still := m.top().(*restackView); still || !strings.Contains(m.status, "agent に積み直しを頼みました") {
		t.Errorf("after the request: top %T, status %q", m.top(), m.status)
	}
}

// A note longer than a request takes leaves the commands to the CLI; a request that fails
// keeps the screen and says why.
func TestRestackAskLongAndFailing(t *testing.T) {
	t.Parallel()
	long := "feat/" + strings.Repeat("x", 240)
	m, v := restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) {
		for i := 0; i < 12; i++ {
			r.Commands = append([]string{"git rebase --onto '" + long + "' '" + stackOID("1") + "' '" + long + "'"}, r.Commands...)
		}
	})
	note := v.note(m.lang)
	if len(note) > review.MaxRequestNoteBytes || strings.Contains(note, "git rebase") || !strings.Contains(note, "yugao review restack "+stk366) ||
		!strings.Contains(note, "git push は打たないでください") {
		t.Errorf("the long note (%d bytes):\n%s", len(note), note)
	}
	w := &askWrites{err: errors.New("the store is busy")}
	m.opt.Review = w
	navPump(m, v.key(m, "@"))
	askRun(m, m.confirmKey("y"))
	if _, still := m.top().(*restackView); !still || v.busy || !m.isErr || !strings.Contains(m.status, "the store is busy") {
		t.Errorf("a failed request: top %T, busy %v, status %q", m.top(), v.busy, m.status)
	}
}

// o opens the pull request's page of a GitHub stack, only a URL of the form yugao makes.
func TestRestackOpensGitHub(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	var opened []string
	m.opt.OpenURL = func(u string) error { opened = append(opened, u); return nil }
	m.ov.Repo, m.ov.PRURL = "octo/tasknote", termsafe.TextOf("https://github.com/octo/tasknote/pull/366")
	navPump(m, v.key(m, "o"))
	if len(opened) != 1 || opened[0] != "https://github.com/octo/tasknote/pull/366" {
		t.Fatalf("opened %q, status %q", opened, m.status)
	}
	m.ov.PRURL = termsafe.TextOf("https://evil.example/octo/tasknote/pull/366")
	navPump(m, v.key(m, "o"))
	if len(opened) != 1 || !m.isErr {
		t.Errorf("a URL that is not the pull request's was opened: %q (status %q)", opened, m.status)
	}
}

// What b opens, in its order (design-tui.md 1 章): the base GitHub changed first, then the
// line of a merged lower layer, then the layers to stack again, else nothing to do.
func TestBaseKeyOrder(t *testing.T) {
	t.Parallel()
	// (1) GitHub changed the base: the screen to align it, not this one.
	m := ovStackModel(t, 120, ovStackOpt{stale: true})
	m.ov.BaseMoved = &readmodel.BaseMoved{From: "feat/due-type", To: "main"}
	q := m.opt.Query.(*fakeQuery)
	navPump(m, m.oview.key(m, "b"))
	if _, ok := m.top().(*restackView); ok || q.restackReads != 0 {
		t.Errorf("a moved base opened the screen of stacking again (%d reads)", q.restackReads)
	}
	// (2) The layer below is merged: one line, nothing opens.
	m = ovStackModel(t, 120, ovStackOpt{stale: true})
	m.ov.Stack.Next = readmodel.StackNext{Kind: readmodel.NextFixBase, Layer: 2, Number: 366}
	top := m.top()
	navPump(m, m.oview.key(m, "b"))
	if m.top() != top || m.status != "下の段は merge 済みです ・ GitHub で base を main に変えます ・ 概要の o で開く" {
		t.Errorf("a merged lower layer: top %T, status %q", m.top(), m.status)
	}
	// (3) To be stacked again: the screen, read once, as the user.
	m = ovStackModel(t, 120, ovStackOpt{stale: true})
	q = m.opt.Query.(*fakeQuery)
	navPump(m, m.oview.key(m, "b"))
	if _, ok := m.top().(*restackView); !ok || q.restackReads != 1 {
		t.Errorf("to be stacked again: top %T, %d reads", m.top(), q.restackReads)
	}
	// esc goes back to the overview.
	press(m, "esc")
	if !onTop[*overviewView](m) {
		t.Errorf("after esc: top %T", m.top())
	}
	// (5) Nothing: one line.
	m = ovStackModel(t, 120, ovStackOpt{})
	q = m.opt.Query.(*fakeQuery)
	top = m.top()
	navPump(m, m.oview.key(m, "b"))
	if m.top() != top || q.restackReads != 0 || !strings.Contains(m.status, "b: することはありません") {
		t.Errorf("nothing to do: top %T, status %q", m.top(), m.status)
	}
	// Another person's stack: nothing is theirs to stack again here.
	m = ovStackModel(t, 120, ovStackOpt{stale: true, theirs: true})
	navPump(m, m.oview.key(m, "b"))
	if _, ok := m.top().(*restackView); ok || !strings.Contains(m.status, "b: することはありません") {
		t.Errorf("their stack: top %T, status %q", m.top(), m.status)
	}
}

// The diff's warning of a lower layer that changed tells b, in the heading and in the
// diff's first row, and b opens the screen from the diff too.
func TestRestackFromTheDiff(t *testing.T) {
	t.Parallel()
	m, q := diffStackModel(t, 120, ovStackOpt{stale: true})
	pumpMarks(m)
	s := screenOf(m)
	noLinePast(t, s, 120)
	for _, want := range []string{"範囲: この段だけ ・ ⚠ 下の #364 が変わった ・ b  ", "下の変更が混ざることがあります ・ b で積み直す"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	press(m, "b")
	if _, ok := m.top().(*restackView); !ok {
		t.Fatalf("b on the diff: top %T, status %q", m.top(), m.status)
	}
	if q.restackReads != 0 {
		t.Errorf("%d reads before the command ran", q.restackReads)
	}
	// d on the screen goes back to the diff's tab.
	press(m, "d")
	if _, ok := m.top().(*restackView); ok || m.dview == nil {
		t.Errorf("d: top %T", m.top())
	}
	// A layer that is not to be stacked again: no b in the heading, and b says so.
	calm, _ := diffStackModel(t, 120, ovStackOpt{})
	pumpMarks(calm)
	if s := screenOf(calm); strings.Contains(s, "・ b") {
		t.Errorf("b is told on a diff with nothing to stack again:\n%s", s)
	}
	press(calm, "b")
	if _, ok := calm.top().(*restackView); ok || !strings.Contains(calm.status, "b: することはありません") {
		t.Errorf("b with nothing to do: top %T, status %q", calm.top(), calm.status)
	}
}

// The dashboard's b: the row of a layer to be stacked again has it in the keys' line and
// opens its change for the screen; a row with nothing to do says so; a row whose lower
// layer is merged says the line and opens nothing.
func TestRestackFromTheDashboard(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 120, 30, false, true)
	opened := 0
	c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		opened++
		return Options{}, nil, nil
	}
	rpress(c, "2", "j") // #366, to be stacked again
	if keys := c.dashKeys(); !strings.Contains(keys, "enter 開く  b 積み直す") {
		t.Errorf("the keys of a row to stack again: %q", keys)
	}
	if cmd := c.dashKey("b"); cmd == nil || c.enterThen == nil || strings.Contains(c.status, "することはありません") {
		t.Errorf("b on the row: cmd %v, then %v, status %q", cmd != nil, c.enterThen != nil, c.status)
	}
	// #88, in no stack.
	c = stackModel(t, 120, 30, false, true)
	rpress(c, "2", "j", "j", "j")
	if keys := c.dashKeys(); strings.Contains(keys, "b ") {
		t.Errorf("the keys of a row in no stack: %q", keys)
	}
	if cmd := c.dashKey("b"); cmd != nil || c.enterThen != nil || !strings.Contains(c.status, "b: することはありません") {
		t.Errorf("b on a row in no stack: cmd %v, status %q", cmd != nil, c.status)
	}
	// Nothing to stack again in the stack: no b.
	c = stackModel(t, 120, 30, false, false)
	rpress(c, "2", "j")
	if keys := c.dashKeys(); strings.Contains(keys, "b ") {
		t.Errorf("the keys with nothing to stack again: %q", keys)
	}
	if cmd := c.dashKey("b"); cmd != nil || !strings.Contains(c.status, "b: することはありません") {
		t.Errorf("b with nothing to stack again: cmd %v, status %q", cmd != nil, c.status)
	}
	if opened != 0 {
		t.Errorf("%d changes were opened before a command ran", opened)
	}
}

// Where b is told (design-tui.md 3・4・5・10 章): what to do next, the first of the
// overview's keys, and the diff's warning; none of them when nothing is to be stacked again.
func TestRestackHints(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m := ovStackModel(t, w, ovStackOpt{stale: true})
		s := screenOf(m)
		noLinePast(t, s, w)
		if !strings.Contains(s, "下の #364 が変わった ・ b で積み直す") {
			t.Errorf("%d: what to do next:\n%s", w, s)
		}
		if keys := m.overviewKeys(); !strings.HasPrefix(keys, "b 積み直す") {
			t.Errorf("%d: the keys: %q", w, keys)
		}
		calm := ovStackModel(t, w, ovStackOpt{})
		if s := screenOf(calm); strings.Contains(s, "積み直") || strings.Contains(calm.overviewKeys(), "b ") {
			t.Errorf("%d: b is told with nothing to stack again:\n%s", w, s)
		}
	}
	// The screen shows the reading and its failure.
	m := ovStackModel(t, 120, ovStackOpt{stale: true})
	m.opt.Query.(*fakeQuery).restackErr = errors.New("git is not here")
	cmd := m.oview.key(m, "b")
	if s := screenOf(m); !strings.Contains(s, "積み直しの材料を読んでいます…") {
		t.Errorf("while it is read:\n%s", s)
	}
	navPump(m, cmd)
	if s := screenOf(m); !strings.Contains(s, "git is not here") {
		t.Errorf("a failed reading:\n%s", s)
	}
	// Read again, nothing is left to stack again.
	m, _ = restackModel(t, 120, ovStackOpt{}, func(r *readmodel.Restack) { *r = readmodel.Restack{ChangeID: stk366} })
	if s := screenOf(m); !strings.Contains(s, "積み直すものはありません") {
		t.Errorf("nothing left:\n%s", s)
	}
}

package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// turnText is whose turn it is, in words.
func (m *Model) turnText(it readmodel.BoardItem) string {
	switch it.State {
	case "published":
		return "PR #" + itoa(it.PRNumber) + " を出した"
	case "closed":
		return "閉じた"
	}
	if it.Turn == "agent" {
		s := "番: エージェント"
		if !it.HandedOffAt.IsZero() {
			s += " (" + ago(m.opt.Now(), it.HandedOffAt) + "に渡した)"
		}
		return s + " ・ ラウンド " + itoa(it.Round)
	}
	return "番: あなた ・ ラウンド " + itoa(it.Round)
}

// overviewView is the open change's overview. Like the diff (Model.dview), the Model keeps
// the open change's one (Model.oview): opening another change clears it in place.
type overviewView struct {
	off int // the scroll

	// The published overview's selected thread (GitHub's first, then the local ones).
	sel      int
	selLine  int  // the line it was drawn on (-1: none)
	selMoved bool // the selection moved: the overview scrolls to it
}

func newOverviewView() *overviewView { return &overviewView{selLine: -1} }

func (*overviewView) asksAgent() {}

// showsMD: the overview draws the change's description and the agent's summary.
func (*overviewView) showsMD(*Model) bool { return true }

func (*overviewView) keys(m *Model) string { return m.overviewKeys() }

func (*overviewView) help(*Model) []string {
	return []string{
		" 概要       d 差分  t スレッド一覧  C 全体のコメント  s エージェントに渡す  T 取り戻す  X 変更を閉じる  m 説明の整形 / 生  j/k スクロール",
		"            P PR を出す (保留・失敗のときは承認し直す)  r 送る / もう一度  x 保留・失敗を捨てる  o PR をブラウザで開く",
		"            B 既にある PR を結ぶ (開いた変更・結び付きの確かめられない PR)",
		" PR を出した変更  j/k スレッドを選ぶ  enter 開く  n 渡さない  ctrl+r 取り込む  s 渡す  T 取り戻す  c 貼る 1 行を写す",
		"            S 返信を送る (保留・失敗のときは承認し直す)  M merge (条件がそろったとき)",
		"            o PR を開く  X 変更を閉じる (PR が閉じられたとき)",
		"            E 題と本文の書き換え (案を確かめて承認する。保留・失敗のときは承認し直す)",
		"            F 早送り (GitHub のブランチにだけあるコミットを取り込む)",
		" ほかの人の PR  ctrl+r 取り込む  F 新しい push を取ってくる (チェックアウトしない)  s 渡す  T 取り戻す  X 閉じる",
	}
}

// clampSel keeps the selected thread among n (o nil: none).
func (o *overviewView) clampSel(n int) {
	if o != nil && o.sel >= n {
		o.sel = max(n-1, 0)
	}
}

func (m *Model) overviewKeys() string {
	if m.ov == nil {
		return m.overviewKeysBase()
	}
	return m.withAsk(m.overviewKeysBase())
}

func (m *Model) overviewKeysBase() string {
	ov := m.ov
	if ov != nil && ov.State == "published" {
		s := "j/k 選ぶ  enter 開く  n 渡さない  ctrl+r 取り込む"
		switch {
		case m.prClosed():
		case ov.Turn == "agent":
			s += "  T 取り戻す"
		default:
			s += "  s 渡す"
			if m.opt.Publish != nil {
				switch {
				case m.stuck() && m.merging():
					s += "  M 承認し直す  r もう一度  x 捨てる"
				case m.stuck() && m.editing():
					s += "  E 承認し直す  r もう一度  x 捨てる"
				case m.stuck():
					s += "  S 承認し直す  r もう一度  x 捨てる"
				case !m.unfinishedOutbox():
					s += "  S 返信を送る  M merge  E 題と本文の書き換え"
				}
			}
		}
		if m.paste[ov.ID] != "" {
			s += "  c 貼る 1 行を写す"
		}
		s += "  d 差分  t スレッド一覧"
		if m.opt.FastForward != nil {
			s += "  F 早送り"
		}
		s += "  o PR を開く"
		if ov.GH != nil && ov.GH.LinkUnverified {
			s += "  B 結び直す"
		}
		if m.prClosed() || (ov.GH != nil && ov.GH.LinkUnverified) {
			s += "  X 閉じる"
		}
		return s + "  q 戻る"
	}
	if ov == nil || ov.State != "open" {
		return "d 差分  t スレッド一覧  m 整形 / 生  j/k スクロール  q 戻る"
	}
	if isTheirs(ov.BoardItem) {
		s := "d 差分  t スレッド一覧  C 全体のコメント"
		if ov.Turn == "agent" {
			s += "  T 取り戻す"
		} else {
			s += "  s エージェントに渡す"
		}
		if m.opt.Sync != nil {
			s += "  ctrl+r 取り込む  F 新しい push を取ってくる"
		}
		return s + "  X 閉じる  m 整形 / 生  j/k スクロール  q 戻る"
	}
	link := ""
	if m.opt.Sync != nil {
		link = "  B PR を結ぶ"
	}
	if ov.Turn == "agent" {
		return "d 差分  t スレッド一覧  C 全体のコメント  T 取り戻す" + link + "  X 閉じる  m 整形 / 生  j/k スクロール  q 戻る"
	}
	s := "d 差分  t スレッド一覧  C 全体のコメント  s エージェントに渡す" + link
	if ov.Drafts > 0 {
		s += " (下書き " + itoa(ov.Drafts) + ")"
	}
	if m.opt.Publish != nil {
		switch {
		case m.stuck():
			s += "  P 承認し直す  r もう一度  x 捨てる"
		case len(ov.Outbox) == 0 || !m.unfinishedOutbox():
			s += "  P PR を出す"
		}
	}
	return s + "  X 閉じる  m 整形 / 生  j/k スクロール  q 戻る"
}

// unfinishedOutbox reports whether the latest approval has an operation not finished.
func (m *Model) unfinishedOutbox() bool {
	for _, o := range m.ov.Outbox {
		if o.State != "done" && o.State != "discarded" {
			return true
		}
	}
	return false
}

// fileStats are a diff file's added and removed lines.
func fileStats(f readmodel.DiffFile) (add, del int) {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case "add":
				add++
			case "del":
				del++
			}
		}
	}
	return add, del
}

// fileStat is file i's added and removed lines, counted once when the diff was read.
func (m *Model) fileStat(i int) (add, del int) {
	if i < len(m.stats) {
		return m.stats[i][0], m.stats[i][1]
	}
	return fileStats(m.diff.Files[i])
}

// unresolvedIn is how many unresolved threads point at path now.
func (m *Model) unresolvedIn(path termsafe.Text) int {
	n := 0
	if m.ov == nil {
		return 0
	}
	for _, th := range m.ov.Threads {
		if th.Anchor != nil && th.State != "resolved" && threadPath(th) == path {
			n++
		}
	}
	return n
}

// commitsSinceReview is how many of the change's commits came after the head the user last
// handed off: those after it in the list (oldest first), all of them when it is the
// merge-base. ok is false before the first hand-off and when that head is not in the
// history (it was rewritten). The list is in date order: with merges the number is near,
// not exact (it runs no git of its own on every redraw).
func (m *Model) commitsSinceReview() (n int, ok bool) {
	if m.ov == nil || m.ov.ReviewedOID == "" {
		return 0, false
	}
	if m.ov.ReviewedOID == m.ov.BaseOID {
		return len(m.commits), true
	}
	for i, c := range m.commits {
		if c.OID == m.ov.ReviewedOID {
			return len(m.commits) - 1 - i, true
		}
	}
	return 0, false
}

func (m *Model) overviewLines(o *overviewView, w int) []string {
	ov := m.ov
	var body []string
	body = append(body, spread(" "+oneLine(ov.Title), whoMade(ov.BoardItem), w-1))
	published := ov.State == "published"
	if published {
		if ov.PRURL != "" {
			body = append(body, cut("   ⟨"+oneLine(ov.PRURL)+"⟩", w))
		}
		if l := m.editLine(w); l != "" {
			body = append(body, l)
		}
		body = append(body, m.ghLines(o, w)...)
	}
	if l := m.linkLine(w); l != "" {
		body = append(body, l)
	}
	raw := rawMD[*overviewView](m)
	if isTheirs(ov.BoardItem) {
		body = append(body, m.theirsLines(w)...)
	}
	if ov.Body != "" {
		lines := mdLines(m, ov.Body, "   ", w, raw)
		if len(lines) > 6 {
			lines = append(lines[:6], "   …")
		}
		body = append(body, lines...)
	}
	if ov.LastRoundMessage != "" {
		body = append(body, " ◆ エージェントのまとめ (ラウンド "+itoa(ov.LastRound)+"):")
		lines := mdLines(m, ov.LastRoundMessage, "   ", w, raw)
		if len(lines) > 4 {
			lines = append(lines[:4], "   …")
		}
		body = append(body, lines...)
	}
	body = append(body, m.overviewOutbox(w)...)
	switch {
	case m.gitErr != "":
		body = append(body, stErr.Render(cut(" git を読めません: "+m.gitErr, w)))
	case m.diff == nil:
		body = append(body, " コミットと差分を読み込み中…")
	}
	title := "コミット (" + itoa(len(m.commits))
	if n, ok := m.commitsSinceReview(); ok {
		title += "、前回から " + itoa(n) // design.md 3.2
	}
	body = append(body, rule(title+")", w))
	fixes := m.fixedBy()
	for i, c := range m.commits {
		if i == 8 && len(m.commits) > 9 {
			body = append(body, stDim.Render("   … ほか "+itoa(len(m.commits)-8)+" 件"))
			break
		}
		line := "   " + shortOID(c.OID) + "  " + oneLine(c.Subject)
		// A fix commit points at its threads (design.md 3.2).
		if ths := fixes[c.OID]; len(ths) > 0 {
			line = fit(line, max(w/2, 20)) + "  → " + short(ths[0].ID) + " " + firstLine(ths[0])
			if len(ths) > 1 {
				line += " ほか " + itoa(len(ths)-1)
			}
		}
		body = append(body, cut(line, w))
	}

	var files, threads []string
	nfiles := 0
	if m.diff != nil {
		nfiles = len(m.diff.Files)
		for i, f := range m.diff.Files {
			add, del := m.fileStat(i)
			p := oneLine(f.Path)
			if f.OldPath != "" {
				p = oneLine(f.OldPath) + " → " + p
			}
			files = append(files, "   "+statusLetter(f.Status)+" "+p+"  +"+itoa(add)+" -"+itoa(del))
		}
	}
	// Counted as the CLI counts them (review show): an addressed thread is not unresolved.
	unresolved, addressed := 0, 0
	for _, th := range ov.Threads {
		if th.IsGitHub() {
			continue // in the GitHub part
		}
		switch {
		case onlyDrafts(th):
		case th.State == "open":
			unresolved++
		case th.State == "addressed":
			addressed++
		}
		threads = append(threads, " "+threadMark(th)+" "+short(th.ID)+" "+fit(where(th), 14)+" "+fit(firstLine(th), 16)+" "+threadState(th))
	}
	ftitle := "ファイル (" + itoa(nfiles) + ")"
	ttitle := "スレッド (未解決 " + itoa(unresolved)
	if addressed > 0 {
		ttitle += "・対応済み " + itoa(addressed)
	}
	ttitle += " / 全 " + itoa(len(threads)) + ")"
	if published {
		// The threads are listed above, GitHub's and the local ones apart.
		body = append(body, rule(ftitle, w))
		for _, f := range files {
			body = append(body, cut(f, w))
		}
		return body
	}
	if w >= 100 {
		lw := w / 2
		body = append(body, rule(ftitle, lw)+stDim.Render("┬")+rule(ttitle, w-lw-1))
		for i := 0; i < max(len(files), len(threads)); i++ {
			var l, r string
			if i < len(files) {
				l = files[i]
			}
			if i < len(threads) {
				r = threads[i]
			}
			body = append(body, fit(l, lw)+stDim.Render("│")+cut(r, w-lw-1))
		}
		return body
	}
	body = append(body, rule(ftitle, w))
	for _, f := range files {
		body = append(body, cut(f, w))
	}
	body = append(body, rule(ttitle, w))
	for _, t := range threads {
		body = append(body, cut(t, w))
	}
	return body
}

// title is the branches, the repository and whose turn it is.
func (*overviewView) title(m *Model) string {
	w := max(m.width, 20)
	if m.ov == nil {
		return "読み込み中…"
	}
	ov := m.ov
	head := oneLine(ov.Head) + " → " + oneLine(ov.Base)
	if m.opt.LocalBaseMark != "" {
		head += " (" + m.opt.LocalBaseMark + ")"
	}
	if ov.Repo != "" {
		head += " (" + oneLine(ov.Repo) + ")"
	}
	if ov.PR != nil && ov.PR.ViewerLogin != "" {
		head += "  @" + oneLine(ov.PR.ViewerLogin)
	}
	return spread(head, m.turnText(ov.BoardItem), w-1)
}

func (o *overviewView) lines(m *Model, w, room int) []string {
	if m.ov == nil {
		return nil
	}
	lines := m.overviewLines(o, w)
	// The selected thread stays on the screen.
	if l := o.selLine; m.ov.State == "published" && l >= 0 && o.selMoved {
		o.selMoved = false
		if l < o.off {
			o.off = l
		} else if l >= o.off+room {
			o.off = l - room + 1
		}
	}
	o.off = max(min(o.off, len(lines)-room), 0)
	return lines[o.off:]
}

func (o *overviewView) key(m *Model, s string) tea.Cmd {
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "A":
		return m.askChange()
	}
	if m.ov != nil {
		if cmd, ok := m.ghOverviewKey(o, s); ok {
			return cmd
		}
	}
	switch s {
	case "j", "down":
		o.off++
		return nil
	case "k", "up":
		o.off = max(o.off-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		o.off = max(o.off+pageStep(m.room(o.keys(m)), s), 0)
		return nil
	case "home":
		o.off, o.selMoved = 0, false
		return nil
	case "G", "end":
		o.off, o.selMoved = 1<<30, false
		return nil
	case "m":
		toggleRaw[*overviewView](m)
		return nil
	}
	ov := m.ov
	if ov == nil {
		return nil
	}
	if isTheirs(ov.BoardItem) {
		// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md):
		// F fetches its new push, g syncs it; what is one's own PR's is not offered.
		switch s {
		case "F":
			if ov.State != "open" {
				m.setStatus("この変更は開いていません")
				return nil
			}
			return m.fetchTheirs(ov.ID)
		case "S":
			// The review to send (openspec/changes/archive/2026-12-06-review-others design-review.md 2 章).
			switch {
			case m.opt.Publish == nil:
				return nil
			case ov.State != "open":
				m.setStatus("この変更は開いていません")
				return nil
			case ov.Turn == "agent":
				m.setErr(app.ErrAgentTurnRespond)
				return nil
			case m.unfinishedOutbox() && !m.stuck():
				m.setStatus("送っている途中です。終わってから開いてください")
				return nil
			}
			return m.prepareReview(m.stuck(), "")
		case "r", "x", "o":
			if cmd, ok := m.publishOverviewKey(s); ok {
				return cmd
			}
			return nil
		case "E":
			m.setStatus("PR を出した後の自分の変更だけ書き換えられます")
			return nil
		case "P", "B", "M":
			m.setStatus("ほかの人の PR では使えません")
			return nil
		}
	}
	if cmd, ok := m.publishOverviewKey(s); ok {
		return cmd
	}
	if cmd, ok := m.ffOverviewKey(s); ok {
		return cmd
	}
	switch s {
	case "d":
		m.pushView(m.dview)
		return tea.Batch(m.loadGit(false), m.loadRange(false))
	case "t":
		m.pushView(&threadsView{})
	case "C":
		return m.openWholeComment()
	case "s":
		return m.askHandOff()
	case "T":
		if !m.localWritable() || ov.Turn != "agent" {
			m.setStatus("番がエージェントのときだけ取り戻せます")
			return nil
		}
		id := ov.ID
		m.tookBack[id] = true // the turn coming back is not the agent's request
		return m.write("取り戻しました。あなたの番です", func(ctx context.Context) error {
			return m.opt.Review.TakeBack(ctx, me, id)
		}, nil)
	case "X":
		if ov.State != "open" {
			m.setStatus("この変更は開いていません")
			return nil
		}
		id := ov.ID
		m.ask("この変更を閉じます。スレッドは残りますが、編集できなくなります (y/N)", func() tea.Cmd {
			return m.write("閉じました", func(ctx context.Context) error {
				return m.opt.Review.Close(ctx, me, id)
			}, nil)
		})
	}
	return nil
}

// handedOff is the status after a hand-off; the agent's request clears it.
const handedOff = "エージェントに渡しました"

// localWritable reports whether the open change takes the local exchange: open, or
// published with its pull request not closed (design.md 4.1).
func (m *Model) localWritable() bool {
	return m.ov != nil && (m.ov.State == "open" || (m.ov.State == "published" && !m.prClosed()))
}

// pasteLine is what the user pastes to a new agent session after handing a published
// change (design.md 4.6).
func pasteLine(ov *readmodel.Overview) string {
	return "yugao の変更 " + oneLine(ov.Head) + " (" + ov.ID + ") の指摘を `wait_for_review` (`change: \"" + oneLine(ov.Head) +
		"\"`) で受け取って対応して"
}

// askHandOff asks before handing the drafts and the threads that wait for the agent
// (design.md 3.6); for a published change, it lists the GitHub threads not handed too.
func (m *Model) askHandOff() tea.Cmd {
	ov := m.ov
	if !m.localWritable() || ov.Turn != "user" {
		m.setStatus("あなたの番のときだけ渡せます")
		return nil
	}
	ghNeeds, outsiders, bots, own := 0, 0, 0, 0
	if ov.State == "published" {
		for _, th := range m.ghThreads() {
			g := th.GitHub
			switch {
			case th.NeedsAgent:
				ghNeeds++
			case g == nil || th.State != "open" || g.Gone || !g.Held || g.Hold == string(review.HoldHold):
			case g.HoldReason == "bot":
				bots++
			case g.HoldReason == "outsider":
				outsiders++
			case g.HoldReason == "own":
				own++
			}
		}
	}
	if ov.Drafts == 0 && ov.NeedsAgent == 0 && ghNeeds == 0 {
		m.setStatus("渡すものがありません (下書きか、エージェントの返事を待つスレッドが要ります)")
		return nil
	}
	var parts []string
	if ov.Drafts > 0 {
		parts = append(parts, "下書き "+itoa(ov.Drafts)+" 件")
	}
	if ov.NeedsAgent > 0 {
		parts = append(parts, "エージェントの返事を待つスレッド "+itoa(ov.NeedsAgent)+" 件")
	}
	if ghNeeds > 0 {
		parts = append(parts, "GitHub の指摘 "+itoa(ghNeeds)+" 件")
	}
	text := strings.Join(parts, "と、") + "を渡します"
	var kept []string
	if outsiders > 0 {
		kept = append(kept, "外部の人 "+itoa(outsiders)+" 件")
	}
	if bots > 0 {
		kept = append(kept, "bot "+itoa(bots)+" 件")
	}
	if own > 0 {
		kept = append(kept, "ほかの人のコメントがないもの "+itoa(own)+" 件")
	}
	if len(kept) > 0 {
		text += " (渡さない: " + strings.Join(kept, "・") + "。渡すならスレッドで n)"
	}
	id, published := ov.ID, ov.State == "published"
	line := pasteLine(ov)
	m.ask(text+"。よろしいですか (y/N)", func() tea.Cmd {
		return m.write(handedOff, func(ctx context.Context) error {
			_, err := m.opt.Review.HandOff(ctx, me, id)
			return err
		}, func(m *Model) {
			if published {
				if m.paste == nil {
					m.paste = map[string]string{}
				}
				m.paste[id] = line
			}
		})
	})
	return nil
}

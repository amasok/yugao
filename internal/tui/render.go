package tui

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// Styles. The text they wrap is terminal-safe already; they only add colors.
var (
	stHeader = lipgloss.NewStyle().Bold(true)
	stDim    = lipgloss.NewStyle().Faint(true)
	stAdd    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	stDel    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	stHunk   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	stThread = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stCursor = lipgloss.NewStyle().Reverse(true)
	stSelect = lipgloss.NewStyle().Background(lipgloss.Color("8"))
	stWarn   = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	stErr    = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	stBanner = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3")).Bold(true)
)

func itoa(n int) string { return strconv.Itoa(n) }

// oneLine is s with its line breaks and tabs as spaces: a title or a name from GitHub
// with a newline would make a line of its own on the screen, and a tab is wider than
// ansi.StringWidth counts.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	return lineBreaks.Replace(s)
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// fit is s cut or padded with spaces to w cells, on one line (oneLine).
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = oneLine(s)
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// cursorLine is line as the cursor's row of w cells: its first cell replaced by ▶, in the
// cursor's style. The line's own styles are taken off first: cutting the first byte of a
// styled line would leave the rest of its escape sequence ("[2m") as text.
func cursorLine(line string, w int) string {
	plain := ansi.Strip(line)
	_, size := utf8.DecodeRuneInString(plain)
	return stCursor.Render(fit("▶"+plain[size:], w))
}

// cut is s cut to w cells (not padded), on one line (oneLine).
func cut(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = oneLine(s)
	if ansi.StringWidth(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s
}

// spread is left and right on one line of w cells, right flush right.
func spread(left, right string, w int) string {
	left, right = oneLine(left), oneLine(right)
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if lw+rw+1 > w {
		return cut(left+" "+right, w)
	}
	return left + strings.Repeat(" ", w-lw-rw) + right
}

// rule is a line across w cells, with a title when given.
func rule(title string, w int) string {
	if title == "" {
		return stDim.Render(strings.Repeat("─", max(w, 0)))
	}
	head := "─ " + title + " "
	return stDim.Render(head + strings.Repeat("─", max(w-ansi.StringWidth(head), 0)))
}

// expandTabs makes the tabs of code 4 spaces wide, so that the columns stay put.
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// wrap is text broken into lines of at most w cells, every line indented by indent.
func wrap(text, indent string, w int) []string {
	var out []string
	inner := max(w-ansi.StringWidth(indent), 10)
	for _, line := range strings.Split(text, "\n") {
		line = expandTabs(line)
		wrapped := ansi.Hardwrap(ansi.Wrap(line, inner, ""), inner, true)
		for _, l := range strings.Split(wrapped, "\n") {
			out = append(out, indent+l)
		}
	}
	return out
}

// ago is how long ago t was, in words.
func ago(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "たった今"
	case d < time.Hour:
		return itoa(int(d/time.Minute)) + " 分前"
	case d < 24*time.Hour:
		return itoa(int(d/time.Hour)) + " 時間前"
	case d < 48*time.Hour:
		return "昨日"
	}
	return itoa(int(d/(24*time.Hour))) + " 日前"
}

// short is an id as the screens show it: the prefix and the last 6 characters, which the
// use cases also take.
func short(id string) string {
	if i := strings.IndexByte(id, '_'); i >= 0 && len(id) > i+7 {
		return id[:i+1] + id[len(id)-6:]
	}
	return id
}

// shortOID is the first 7 characters of an oid.
func shortOID(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

// who is the mark and name of a comment's writer, drawn from its author column and
// never from its body (ADR 0101): "● あなた", "◆ agent:mcp:claude-code".
func who(c readmodel.Comment) string {
	if c.Draft {
		return "✎ あなた (下書き)"
	}
	switch c.AuthorKind {
	case "user":
		return "● あなた"
	case "agent":
		return "◆ " + c.Author
	case "github":
		return "○ " + c.Author
	}
	return "? " + c.Author
}

// whoMade is who started a change.
func whoMade(it readmodel.BoardItem) string {
	switch it.CreatedByKind {
	case "user":
		return "● あなたが始めた"
	case "agent":
		return "◆ " + it.CreatedBy + " が始めた"
	}
	return "? " + it.CreatedBy + " が始めた"
}

// commentHead is a comment's heading: who, the round and the time.
func commentHead(c readmodel.Comment) string {
	s := who(c)
	if c.Round != nil {
		s += " ・ ラウンド " + itoa(*c.Round)
	}
	if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
		s += " ・ " + t.Local().Format("01/02 15:04")
	}
	return s
}

// stateWord is a thread's state in words.
func stateWord(th readmodel.Thread) string {
	if onlyGHDraft(th) && th.Lost() != nil {
		return "(届いていません)"
	}
	if onlyDrafts(th) || onlyGHDraft(th) {
		return "(下書き)"
	}
	switch th.State {
	case "open":
		return "未対応"
	case "addressed":
		return "対応済み"
	case "resolved":
		return "解決"
	}
	return th.State
}

// isOutdated reports whether a line thread has no place on the head.
func isOutdated(th readmodel.Thread) bool {
	return th.Anchor != nil && (th.Anchor.Outdated || th.Anchor.Current == nil)
}

// threadState is a thread's state in words, marked when it is outdated.
func threadState(th readmodel.Thread) string {
	if isOutdated(th) {
		return "outdated ・ " + stateWord(th)
	}
	return stateWord(th)
}

// fixLine is a fix commit in words.
func fixLine(fc readmodel.FixCommit) string {
	s := "修正コミット: " + shortOID(fc.OID)
	if fc.Subject != "" {
		s += " " + fc.Subject
	}
	if fc.Lost {
		s += " (見つからない)"
	}
	return s
}

// threadMark is the mark of a thread in a list.
func threadMark(th readmodel.Thread) string {
	switch {
	case onlyGHDraft(th) && th.Lost() != nil:
		return "!"
	case onlyDrafts(th) || onlyGHDraft(th):
		return "✎"
	case th.State == "resolved":
		return "✓"
	}
	return "●"
}

func onlyDrafts(th readmodel.Thread) bool {
	for _, c := range th.Comments {
		if !c.Draft {
			return false
		}
	}
	return len(th.Comments) > 0
}

func hasDraft(th readmodel.Thread) bool {
	for _, c := range th.Comments {
		if c.Draft {
			return true
		}
	}
	return false
}

// where is a thread's place in words: "map.go:42", "map.go:40-42", "map.go:7 (LEFT)" (the
// old side is told, #42), "全体".
func where(th readmodel.Thread) string {
	a := th.Anchor
	if a == nil {
		return "全体"
	}
	p, start, line := a.Path, a.StartLine, a.Line
	if a.Current != nil {
		p, start, line = a.Current.Path, a.Current.StartLine, a.Current.Line
	}
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	side := ""
	if a.Side == "LEFT" {
		side = " (LEFT)"
	}
	if start != line {
		return p + ":" + itoa(start) + "-" + itoa(line) + side
	}
	return p + ":" + itoa(line) + side
}

// firstLine is the first line of a thread's first comment.
func firstLine(th readmodel.Thread) string {
	body := ""
	switch {
	case len(th.Comments) > 0:
		body = th.Comments[0].Body
	case !th.IsGitHub() && ghDraft(th) != nil:
		// A local thread made by a line draft of the review of another person's pull
		// request has no comment: its draft is what it says (#81).
		body = ghDraft(th).Body
	}
	s, _, _ := strings.Cut(body, "\n")
	return s
}

// ghDraft is th's draft to GitHub not sent yet: a reply draft (or, on a local thread of
// another person's pull request, its line comment of the review), stacked on the pending
// review and not submitted, or gone with it. nil: none, or sent.
func ghDraft(th readmodel.Thread) *readmodel.ReplyDraft {
	if r := th.Draft(); r != nil {
		return r
	}
	if r := th.Stacked(); r != nil {
		return r
	}
	return th.Lost()
}

// onlyGHDraft reports whether th is a local thread with no comment and only its draft to
// GitHub (a line draft of the review of another person's pull request).
func onlyGHDraft(th readmodel.Thread) bool {
	return len(th.Comments) == 0 && !th.IsGitHub() && ghDraft(th) != nil
}

// ghDraftHead is the heading of th's draft to GitHub, marked as not sent, with who wrote
// it (from the store's column, never from the body); "" when there is none (#81).
func ghDraftHead(th readmodel.Thread) string {
	what := "返信の下書き"
	if !th.IsGitHub() {
		what = "行のコメントの下書き"
	}
	if r := th.Draft(); r != nil {
		mark := "● あなた"
		if r.AuthorKind == "agent" {
			mark = "◆ " + r.WrittenBy
		}
		s := "✎ " + mark + " ─ " + what + " (未送信)"
		if r.Picked {
			s += " ・ 送るに入れた"
		}
		return s
	}
	// The words that matter first: the right of the row (id and state) may cut the rest.
	if th.Stacked() != nil {
		return "✎ " + what + " (未提出。GitHub の下書きのレビューに積んだ)"
	}
	if th.Lost() != nil {
		return "! " + what + " (届いていません。GitHub の下書きのレビューから消えました)"
	}
	return ""
}

// statusLetter is a file's status as one letter.
func statusLetter(s string) string {
	switch s {
	case "added":
		return "A"
	case "deleted":
		return "D"
	case "modified":
		return "M"
	case "renamed":
		return "R"
	case "copied":
		return "C"
	case "type_changed":
		return "T"
	}
	return "?"
}

// frame lays out a screen: the header, a rule, the body cut to fit, a rule, the status
// or the question, and the keys.
func (m *Model) frame(header string, body []string, keys string) string {
	w, h := max(m.width, 20), max(m.height, 6)
	if c := m.opt.Crumb; c != "" {
		// The crumb takes the room of the spaces between the heading's two sides.
		cw := ansi.StringWidth(c) + 1
		if i := strings.Index(header, strings.Repeat(" ", cw+1)); i >= 0 {
			header = header[:i] + header[i+cw:]
		}
		header = c + " " + header
	}
	var top []string
	top = append(top, stHeader.Render(cut(header, w)), rule("", w))
	if m.banner != "" {
		top = append(top, stBanner.Render(fit(" "+m.banner, w)))
	}
	var bottom []string
	bottom = append(bottom, rule("", w))
	switch {
	case m.confirm != nil:
		bottom = append(bottom, stWarn.Render(cut(" "+m.confirm.text, w)))
	case m.status != "" && m.isErr:
		bottom = append(bottom, stErr.Render(cut(" "+m.status, w)))
	case m.status != "":
		bottom = append(bottom, cut(" "+m.status, w))
	default:
		bottom = append(bottom, "")
	}
	bottom = append(bottom, m.keyLines(keys)...)
	room := max(h-len(top)-len(bottom), 0)
	if len(body) > room {
		body = body[:room]
	}
	out := top
	for _, l := range body {
		out = append(out, cut(l, w))
	}
	for i := len(body); i < room; i++ {
		out = append(out, "")
	}
	out = append(out, bottom...)
	if len(out) > h {
		out = out[:h]
	}
	return strings.Join(out, "\n")
}

// topLines is how many lines frame puts above the body.
func (m *Model) topLines() int {
	if m.banner != "" {
		return 3
	}
	return 2
}

// keyLines are the keys wrapped to the width, as many as leave the body a line on a
// small terminal.
func (m *Model) keyLines(keys string) []string {
	h := max(m.height, 6)
	lines := wrap(keys, " ", max(m.width, 20))
	if n := max(h-m.topLines()-3, 1); len(lines) > n {
		lines = lines[:n]
	}
	return lines
}

// room is how many body lines frame has room for with keys.
func (m *Model) room(keys string) int {
	return max(max(m.height, 6)-m.topLines()-2-len(m.keyLines(keys)), 1)
}

// scrollTo is the first line to show of n lines so that line cur shows in room lines,
// starting from off.
func scrollTo(off, cur, room, n int) int {
	if cur < off {
		off = cur
	}
	if cur >= off+room {
		off = cur - room + 1
	}
	return max(min(off, n-room), 0)
}

func (m *Model) render() string {
	if m.wk != nil {
		header, body, keys, st, bad := m.wk.view()
		status, isErr, confirm := m.status, m.isErr, m.confirm
		m.status, m.isErr, m.confirm = st, bad, nil
		defer func() { m.status, m.isErr, m.confirm = status, isErr, confirm }()
		return m.frame(header, body, keys)
	}
	if m.help {
		return m.frame("yugao ─ キー", helpLines(m.cur(), m.askKey()), "何かキーを押すと戻る")
	}
	if m.input != nil {
		return m.renderInput()
	}
	if m.gh.pick != nil {
		return m.renderPick()
	}
	if m.others != nil {
		return m.renderOthers()
	}
	switch m.cur() {
	case scrOverview:
		return m.renderOverview()
	case scrDiff:
		return m.renderDiff()
	case scrFiles:
		return m.renderFiles()
	case scrThreads:
		return m.renderThreads()
	case scrThread:
		return m.renderThread()
	case scrPreview:
		return m.renderPreview()
	case scrPublish:
		return m.renderPublish()
	case scrFastForward:
		return m.renderFastForward()
	case scrResponse:
		return m.renderResponse()
	case scrSend:
		return m.renderSend()
	case scrMerge:
		return m.renderMerge()
	case scrReviewSend:
		return m.renderReviewSend()
	case scrAsk:
		return m.renderAsk()
	}
	return m.renderList()
}

// helpLines are the keys of a screen (design.md 3.8); ask is A's ("A 相談 (claude)").
func helpLines(s screen, ask string) []string {
	common := []string{" どこでも   ? ヘルプ  q 戻る (一覧では終わる)  ctrl+r 読み直す  ctrl+c 終わる", ""}
	var lines []string
	switch s {
	case scrList:
		lines = []string{" 一覧       j/k 動く  ctrl+f/ctrl+b 1 画面  ctrl+d/ctrl+u 半画面  enter 開く  / 絞り込み (入力中も ↑/↓ で動く)",
			"            g PR を取り込む  N 既にある PR から始める  O ほかの人の PR",
			"            W Web の承認の鍵 (yugao web で使う passkey の登録と削除)"}
	case scrOverview:
		lines = []string{
			" 概要       d 差分  t スレッド一覧  C 全体のコメント  s エージェントに渡す  T 取り戻す  X 変更を閉じる  m 説明の整形 / 生  j/k スクロール",
			"            P PR を出す (保留・失敗のときは承認し直す)  r 送る / もう一度  x 保留・失敗を捨てる  o PR をブラウザで開く",
			"            L 既にある PR を結ぶ (開いた変更・結び付きの確かめられない PR)",
			" PR を出した変更  j/k スレッドを選ぶ  enter 開く  n 渡さない  g 取り込む  s 渡す  T 取り戻す  c 貼る 1 行を写す",
			"            S 返信を送る (保留・失敗のときは承認し直す)  M merge (条件がそろったとき)",
			"            o PR を開く  X 変更を閉じる (PR が閉じられたとき)",
			"            F 早送り (GitHub のブランチにだけあるコミットを取り込む)",
			" ほかの人の PR  g 取り込む  F 新しい push を取ってくる (チェックアウトしない)  s 渡す  T 取り戻す  X 閉じる",
		}
	case scrFastForward:
		lines = []string{" 早送り     y 取り込む  j/k スクロール  esc やめる"}
	case scrResponse:
		lines = []string{
			" 対応の画面 a 送るに入れる / 外す  x 送るときに解決も (自分が立てたスレッド)  e 直す (なければ書く)  r エージェントに質問 (ローカル)  D 消す",
			"            s 渡す  n 渡さない (自動 → 渡さない → 渡す)  tab 段  F 修正の差分を全部  ]/[ 次・前のスレッド",
			"            m 整形 / 生  o GitHub で開く  j/k・ctrl+d/ctrl+u 半画面・ctrl+f/ctrl+b 1 画面・g/G スクロール",
		}
	case scrSend:
		lines = []string{" 返信を送る y 承認して送る  space 入れる / 外す  + レビュアーを足す  e 本文を直す  d 未レビューの差分  m 整形 / 生  j/k・ctrl+d/ctrl+u・ctrl+f/ctrl+b  esc やめる"}
	case scrReviewSend:
		lines = []string{" レビューを送る y 承認して送る (積む)  p 送り方  v 種類 (コメント・承認・変更を求める)  space 入れる / 外す  e 本文を直す  m 整形 / 生  j/k  esc やめる"}
	case scrMerge:
		lines = []string{" merge    y 承認して merge する  1/2/3 方法 (merge commit・squash・rebase)  j/k スクロール  esc やめる"}
	case scrPublish:
		lines = []string{" 確認の画面 y 承認して送る  e 題と本文を直す  D draft にする / しない  t Asana  r レビュアー (space 入れる / 外す)  + 足す  d 未レビューの差分  m 本文の整形 / 生  j/k・ctrl+d/ctrl+u・ctrl+f/ctrl+b スクロール  esc やめる"}
	case scrDiff:
		lines = []string{
			" 差分       j/k 行  ctrl+d/ctrl+u 半画面  ctrl+f/ctrl+b 1 画面  g/G 先頭/末尾  n/N ファイル  ]/[ スレッド",
			"            V 範囲  c コメント  C 全体のコメント  enter スレッド / 畳んだファイルを開く",
			"            f ファイル一覧  z スレッドを畳む  esc 範囲をやめる  p Markdown のプレビュー (.md のとき)",
			"            R 範囲 (全体 / 前回から)  F スレッドの修正コミットの差分 (esc で戻る)",
		}
	case scrFiles:
		lines = []string{" ファイル   j/k 動く  enter そのファイルの差分へ"}
	case scrThreads:
		lines = []string{" スレッド   j/k 動く  enter 開く"}
	case scrThread:
		lines = []string{" スレッド   r 返信  e 下書きを直す  D 下書きを消す  x 解決 / 開き直す  F 修正コミットの差分  m 整形 / 生  j/k スクロール"}
	case scrPreview:
		lines = []string{
			" プレビュー j/k ブロック  ctrl+d/ctrl+u 半画面  ctrl+f/ctrl+b 1 画面  g/G 先頭/末尾  ]/[ スレッド  enter スレッド",
			"            c ブロックにコメント (差分と重なる行に付く)  C 全体のコメント  m 整形 / 生  p 差分に戻る",
			"            ┃+ 足した行がある  ┃~ 変えた行がある  ┃ 前後の行だけが差分にある (印のないブロックには行のコメントを付けられない)",
		}
	case scrAsk:
		lines = []string{" 相談の答え j/k・ctrl+d/ctrl+u・ctrl+f/ctrl+b 動く  d 返信の下書きにする (スレッドについて聞いたとき)  a もう一度聞く  esc 閉じる (待っているあいだは esc でやめる)"}
	}
	switch s {
	case scrOverview, scrDiff, scrThread, scrResponse:
		lines = append(lines, " 相談       "+ask+": 変更全体 (概要)・差分の行や V の範囲・スレッドについてエージェントに聞く (答えは画面に出すだけ)")
	}
	lines = append(lines, " 入力欄     ctrl+s 保存 (相談では送る)  ctrl+e $EDITOR  ctrl+p 整形の確認 / 入力に戻る  esc やめる")
	return append(common, lines...)
}

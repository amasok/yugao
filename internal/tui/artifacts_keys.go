package tui

import "github.com/amasok/yugao/internal/i18n"

// The keys of the artifacts' list and of one artifact (keyTable; openspec/changes/archive/
// 2026-12-25-pr-artifacts design-tui.md 4.2〜4.4): what the key list says of each, and the words of the
// keys' line.
var (
	tArtsKeysName = i18n.New("artifacts", "artifacts")
	tArtKeysName  = i18n.New("artifact", "artifact")

	tArtsDoesMove   = i18n.New("選ぶ", "choose")
	tArtsDoesOpen   = i18n.New("本文を開く (付ける案の上では、GitHub を読んで、承認して送る確認を開く)", "open its body (on a proposal: read GitHub and open the confirmation that approves and sends it)")
	tArtDoesHand    = i18n.New("ほかの人の artifact を agent に渡す / 渡すのをやめる (渡したものだけが agent に見える)", "hand another person's artifact to the agent / take it back (the agent sees only those handed)")
	tArtDoesBrowser = i18n.New("PR を GitHub (ブラウザ) で開く", "open the pull request on GitHub (browser)")
	tArtDoesScroll  = i18n.New("スクロール", "scroll")
	tArtDoesRaw     = i18n.New("Markdown の整形 / 原文 (HTML はいつもソースの文字)", "Markdown drawn / raw (HTML is always its source)")
	tArtsNotePull   = i18n.New("取り込み直すのは ctrl+r (PR と一緒に artifacts も読む)", "to read them again: ctrl+r (the pull request, and its artifacts with it)")
	tArtKeyOpen     = i18n.New("enter 開く", "enter open")
	tArtKeyHand     = i18n.New("n 渡す/渡さない", "n hand/take back")
	tArtKeyBrowser  = i18n.New("o ブラウザ", "o browser")
	tArtKeyRaw      = i18n.New("m 整形/原文", "m drawn/raw")
	tArtKeyPull     = i18n.New("ctrl+r 取り込む", "ctrl+r read again")

	// The proposals to put (design-write.md 3.3).
	tArtDoesWrite = i18n.New("付ける案を新しく書く (自分の PR だけ。自分の artifact の上では、その名前が初めに入り、変えなければその本文から付け直す。GitHub には承認まで送らない)", "write a new proposal (your own pull request only; on your own artifact its name is filled in, and kept, the proposal starts from that one's body. Nothing is sent to GitHub before you approve)")
	tArtDoesEdit  = i18n.New("付ける案を直す", "edit a proposal")
	tArtDoesDrop  = i18n.New("付ける案を捨てる (確かめてから)", "discard a proposal (asks first)")
	tArtKeyWrite  = i18n.New("c 新しく書く", "c write new")
	tArtKeyEdit   = i18n.New("e 直す", "e edit")
	tArtKeyDrop   = i18n.New("x 捨てる", "x discard")
	// The keys' line while the name of a new proposal is typed.
	tArtNameKeys = i18n.New("enter 本文へ  esc やめる", "enter its body  esc cancel")
)

// artifactsPlace is what the list's keys' line depends on: whether an artifact is under the
// cursor (on), or a proposal (draft), or an approval left without one (left), whether r
// sends it again (retry), and whether one may be written (write).
type artifactsPlace struct{ on, draft, left, retry, write bool }

var artifactsKeys = keyTable[artifactsPlace]{name: tArtsKeysName, col: 12, lines: [][]keyRow[artifactsPlace]{
	{
		{keys: "j/k", does: tArtsDoesMove},
		{keys: "enter", does: tArtsDoesOpen, foot: []footKey[artifactsPlace]{
			{10, tArtKeyOpen, func(p artifactsPlace) bool { return p.on || p.draft }},
		}},
		{keys: "o", does: tArtDoesBrowser, foot: []footKey[artifactsPlace]{
			{30, tArtKeyBrowser, func(artifactsPlace) bool { return true }},
		}},
	},
	{
		{keys: "n", does: tArtDoesHand, foot: []footKey[artifactsPlace]{
			{20, tArtKeyHand, func(p artifactsPlace) bool { return p.on }},
		}},
	},
	{
		{keys: "c", does: tArtDoesWrite, foot: []footKey[artifactsPlace]{
			{25, tArtKeyWrite, func(p artifactsPlace) bool { return p.write }},
		}},
		{keys: "e", does: tArtDoesEdit, foot: []footKey[artifactsPlace]{
			{21, tArtKeyEdit, func(p artifactsPlace) bool { return p.draft }},
		}},
		{keys: "x", does: tArtDoesDrop, foot: []footKey[artifactsPlace]{
			{22, tArtKeyDrop, func(p artifactsPlace) bool { return p.draft || p.left }},
		}},
	},
	{
		{keys: "r", does: tArtDoesRetry, foot: []footKey[artifactsPlace]{
			{15, tArtKeyRetry, func(p artifactsPlace) bool { return p.retry }},
		}},
	},
	{
		{does: tArtsNotePull},
	},
}}

// artifactPlace is what one artifact's keys' line depends on: whether it is Markdown, and
// whether it is a proposal (which is not handed, and can be edited and discarded).
type artifactPlace struct{ md, draft bool }

var artifactKeys = keyTable[artifactPlace]{name: tArtKeysName, col: 12, lines: [][]keyRow[artifactPlace]{
	{
		{keys: "j/k", does: tArtDoesScroll},
		{keys: "m", does: tArtDoesRaw, foot: []footKey[artifactPlace]{
			{10, tArtKeyRaw, func(p artifactPlace) bool { return p.md }},
		}},
		{keys: "o", does: tArtDoesBrowser, foot: []footKey[artifactPlace]{
			{30, tArtKeyBrowser, func(artifactPlace) bool { return true }},
		}},
	},
	{
		{keys: "n", does: tArtDoesHand, foot: []footKey[artifactPlace]{
			{20, tArtKeyHand, func(p artifactPlace) bool { return !p.draft }},
		}},
	},
	{
		{keys: "e", does: tArtDoesEdit, foot: []footKey[artifactPlace]{
			{21, tArtKeyEdit, func(p artifactPlace) bool { return p.draft }},
		}},
		{keys: "x", does: tArtDoesDrop, foot: []footKey[artifactPlace]{
			{22, tArtKeyDrop, func(p artifactPlace) bool { return p.draft }},
		}},
	},
}}

func (v *artifactsView) keys(m *Model) string {
	if v.naming {
		return tArtNameKeys.In(m.lang)
	}
	_, on := v.current()
	d, draft := v.draft()
	left := draft && leftOnly(d)
	retry := d.Op != nil && (d.Op.State == "failed" || d.Op.State == "pending")
	place := artifactsPlace{on: on, draft: draft && !left, left: left, retry: retry, write: v.list.CanPropose}
	foot := artifactsKeys.foot(m.lang, place)
	if retry {
		return foot // (the line has no more room: ctrl+r is in ?)
	}
	// ctrl+r is every screen's key (it reads the pull request again, the artifacts with it):
	// said here after the screen's own.
	return foot + "  " + tArtKeyPull.In(m.lang)
}

func (*artifactsView) help(m *Model) []string { return artifactsKeys.help(m.lang) }

func (v *artifactView) keys(m *Model) string {
	return artifactKeys.foot(m.lang, artifactPlace{md: v.isMD(), draft: v.draft != ""})
}

func (*artifactView) help(m *Model) []string { return artifactKeys.help(m.lang) }

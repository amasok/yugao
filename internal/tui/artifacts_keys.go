package tui

import "github.com/amasok/yugao/internal/i18n"

// The keys of the artifacts' list and of one artifact (keyTable; openspec/changes/
// pr-artifacts design-tui.md 4.2〜4.4): what the key list says of each, and the words of the
// keys' line.
var (
	tArtsKeysName = i18n.New("artifacts", "artifacts")
	tArtKeysName  = i18n.New("artifact", "artifact")

	tArtsDoesMove   = i18n.New("選ぶ", "choose")
	tArtsDoesOpen   = i18n.New("本文を開く", "open its body")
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
)

// artifactsPlace is what the list's keys' line depends on: whether an artifact is under the
// cursor.
type artifactsPlace struct{ on bool }

var artifactsKeys = keyTable[artifactsPlace]{name: tArtsKeysName, col: 12, lines: [][]keyRow[artifactsPlace]{
	{
		{keys: "j/k", does: tArtsDoesMove},
		{keys: "enter", does: tArtsDoesOpen, foot: []footKey[artifactsPlace]{
			{10, tArtKeyOpen, func(p artifactsPlace) bool { return p.on }},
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
		{does: tArtsNotePull},
	},
}}

// artifactPlace is what one artifact's keys' line depends on: whether it is Markdown.
type artifactPlace struct{ md bool }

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
			{20, tArtKeyHand, func(artifactPlace) bool { return true }},
		}},
	},
}}

func (v *artifactsView) keys(m *Model) string {
	_, on := v.current()
	// ctrl+r is every screen's key (it reads the pull request again, the artifacts with it):
	// said here after the screen's own.
	return artifactsKeys.foot(m.lang, artifactsPlace{on: on}) + "  " + tArtKeyPull.In(m.lang)
}

func (*artifactsView) help(m *Model) []string { return artifactsKeys.help(m.lang) }

func (v *artifactView) keys(m *Model) string {
	return artifactKeys.foot(m.lang, artifactPlace{md: v.isMD()})
}

func (*artifactView) help(m *Model) []string { return artifactKeys.help(m.lang) }

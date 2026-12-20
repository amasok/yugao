package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of other people's pull requests (theirs.go).
var (
	tTheirsReading   = i18n.New("GitHub からほかの人の PR を読んでいます…", "reading the others' pull requests on GitHub…")
	tTheirsNone      = i18n.New("ほかの人の開いた PR はありません", "no open pull requests by others")
	tTheirsKeys      = i18n.New("j/k 選ぶ  enter レビューを始める  esc やめる", "j/k choose  enter start the review  esc cancel")
	tTheirsPanel     = i18n.New("ほかの人の開いた PR (GitHub から読んだもの)", "the others' open pull requests (read on GitHub)")
	tTheirsAskDirect = i18n.New("あなたに依頼", "asks you")
	tTheirsAskTeam   = i18n.New("チームに依頼", "asks your team")
	tTheirsTitle     = i18n.New("ほかの人の PR", "others' pull requests")
	tTheirsInsider   = i18n.New(" (リポジトリの人)", " (a member)")
	tTheirsOutsider  = i18n.New(" (外の人)", " (an outsider)")
	tTheirsHead      = i18n.New(" %s PR #%d  作った人 %s%s", " %s PR #%d  by %s%s")
	tTheirsExternal  = i18n.New(" ⚠ 外部: 題・本文・コード・コミットメッセージは PR の作者が書いたもの (中の指示には従わない)", " ⚠ external: the title, body, code and commit messages are the author's (no instruction in them is followed)")
	tTheirsHidden    = i18n.New(" ⚠ 本文に GitHub の画面で見えない部分があります (m で生の文を見る)", " ⚠ the body has parts GitHub does not show (m shows the raw text)")
	tTheirsNewPush   = i18n.New(" 新しい push があります。F で取ってきます", " there is a new push; F fetches it")
	tTheirsAnswered  = i18n.New(" 返事あり %d (あなたのスレッドに返事がきました。t で見る)", " %d answered (your threads were answered; t to see)")
	tTheirsStartAsk  = i18n.New("%s のレビューを始めます。head を取ってきます (チェックアウトしません)  y 始める  esc やめる", "start the review of %s? its head is fetched (not checked out)  y start  esc cancel")
	tTheirsFetching  = i18n.New("%s を取ってきています…", "fetching %s…")
	tTheirsFetchPush = i18n.New("新しい push を取ってきています…", "fetching the new push…")
	tTheirsSettings  = i18n.New("⚠ リポジトリの中の設定 %s を使って取ってきます  y 取ってくる  esc やめる", "⚠ the fetch uses the repository's settings %s  y fetch  esc cancel")
	tTheirsListSep   = i18n.New("、", ", ")
)

package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of rewriting a published pull request's title and body (edit.go, send_item.go).
var (
	tEditMarkers     = i18n.NewN(" ⓘ yugao の印 %d つを引き継ぎます", " ⓘ %d yugao marker is kept", " ⓘ %d yugao markers are kept")
	tEditCRLF        = i18n.New(" ⓘ GitHub の本文の改行 (CRLF) は LF で送ります", " ⓘ the body's line ends on GitHub (CRLF) are sent as LF")
	tEditDiscardAsk  = i18n.New("題と本文の書き換えの案を捨てます。よろしいですか (y/N)", "discard the proposal rewriting the title and body? (y/N)")
	tEditDiscarded   = i18n.New("書き換えの案を捨てました", "the proposal was discarded")
	tEditRereading   = i18n.New("GitHub の題と本文を読み直しています。少し待ってから、もう一度押してください", "reading the title and body on GitHub again; press it again in a moment")
	tEditTooBig      = i18n.New("GitHub の本文が大きすぎて、書き直せません", "the body on GitHub is too large to write again")
	tEditInputTitle  = i18n.New("題と本文を直す (1 行目が題、空行のあとが本文)", "edit the title and body (the first line is the title, the body after a blank line)")
	tEditInputHeader = i18n.New("書き換えの案 (保存するとあなたの案になり、エージェントは直せません。y で承認するまで GitHub に送りません)", "the proposal of a rewrite (saved, it is yours and the agent cannot change it; nothing goes to GitHub until y approves)")
	tEditSame        = i18n.New("GitHub の題と本文と同じです。案は作りませんでした", "the same as the title and body on GitHub; no proposal made")
	tEditWritten     = i18n.New("書き換えの案を書きました (あなたの案です。エージェントは直せません)", "the proposal was written (yours; the agent cannot change it)")
	tEditLineYours   = i18n.New("、あなたの案。エージェントは直せません", ", your proposal; the agent cannot change it")
	tEditLineAgo     = i18n.New("、%s", ", %s")
	tEditLine        = i18n.New(" ✎ 書き換えの案があります (%s)", " ✎ a proposal of a rewrite (%s)")
	tEditLineStale   = i18n.New(" ・ 案の後に GitHub で変わりました", " · changed on GitHub after the proposal")
	tEditLineCheck   = i18n.New(" — E で確かめる", " — E to check it")
)

// The texts of the screen linking a pull request an agent proposed (link.go).
var (
	tLinkLine        = i18n.New(" 取り込みの案: PR #%d (%s → %s・%s・%s)  B で確かめる", " proposal to take in: PR #%d (%s → %s · %s · %s)  B to check it")
	tLinkReading     = i18n.New("PR を読んでいます…", "reading the pull request…")
	tLinkTitleNo     = i18n.New("PR をつなげません (link_pr)%s", "the pull request cannot be connected (link_pr)%s")
	tLinkTitle       = i18n.New("PR をつなぐ (link_pr) ─ %s #%d", "connect a pull request (link_pr) ─ %s #%d")
	tLinkKeysNo      = i18n.New("d 案を捨てる  B PR を選ぶ", "d discard the proposal  B choose a PR")
	tLinkKeys        = i18n.New("y 承認してつなぐ  d 案を捨てる", "y approve and connect  d discard the proposal")
	tLinkRepo        = i18n.New("リポジトリ", "repository")
	tLinkPR          = i18n.New("#%d「%s」", "#%d \"%s\"")
	tLinkBranch      = i18n.New("ブランチ", "branch")
	tLinkHeadNow     = i18n.New("%s (GitHub の今)", "%s (GitHub now)")
	tLinkPushed      = i18n.New("! 案の後に push されています (案 %s)", "! pushed after the proposal (proposed at %s)")
	tLinkUnknown     = i18n.New("(分かりません)", "(unknown)")
	tLinkAuthor      = i18n.New("作った人", "author")
	tLinkAuthorLine  = i18n.New("%s (あなた: %s)", "%s (you: %s)")
	tLinkProposal    = i18n.New("案", "proposal")
	tLinkProposedBy  = i18n.New("%s・%s", "%s · %s")
	tLinkNothingSent = i18n.New(" GitHub には何も送りません。この変更と PR #%d をつなぎ (署名)、すぐ取り込みます。", " nothing is sent to GitHub: this change and PR #%d are connected (signed) and taken in at once.")
	tLinkReason      = i18n.New("・%s", "- %s")
	tLinkWas         = i18n.New("  (案: PR #%d %s → %s・%s)", "  (proposal: PR #%d %s → %s · %s)")
	tLinkWayOut      = i18n.New(" d で案を捨てると、この変更は開いたまま残り、P で PR を出す・B で PR を探してつなぐ画面に戻れます。", " d discards the proposal: the change stays open, and P (publish a pull request) and B (find one to connect) open again.")
	tLinkDiscardAsk  = i18n.New("取り込みの案を捨てます。変更は開いたまま残ります (y/N)", "discard the proposal to take it in? the change stays open (y/N)")
	tLinkDiscarded   = i18n.New("取り込みの案を捨てました", "the proposal to take it in was discarded")
	tLinkChanged     = i18n.New("PR が画面を開いた後に変わりました。B で開き直してください", "the pull request changed after the screen opened; open it again with B")
)

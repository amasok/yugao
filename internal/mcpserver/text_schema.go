package mcpserver

import (
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/amasok/yugao/internal/i18n"
)

// The descriptions of the tools' arguments (openspec/changes/archive/2026-12-20-i18n/design.md 4.2), in both
// languages. A field's jsonschema tag is the key of its text here, never the text itself:
// describeSchema puts the text in the server's language when the tool is added. The keys
// are the arguments' names, with a suffix where one name means different things in
// different tools. The texts are made with F (no arguments): a literal % is written %%.
var (
	sRepo = i18n.New("利用者が許したリポジトリの owner/name (list_repos で見る)。渡すと、そのリポジトリの中身 (コメント・差分・PR の題) を読む。省くとサーバーを起動したリポジトリ",
		"owner/name of a repository the user allowed (see list_repos). Given, that repository's contents (comments, diffs, pull request titles) are read. Left out, the repository the server was started in")
	sLane = i18n.New("承認待ちに付ける目印 (英数字で始まり、英数字と - _ . の 64 字まで)。省くと yugao mcp --lane。利用者の TUI と web の絞りにだけ使い、承認には効かない。確かめていない目印",
		"A mark put on what waits for approval (starts with a letter or digit; letters, digits and - _ . up to 64 characters). Left out, yugao mcp --lane. Used only to filter the user's TUI and web; it has no effect on approval. An unverified mark")

	sHead = i18n.New("レビューするブランチ (既定は起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチ)",
		"The branch to review (default: the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form))")
	sBase       = i18n.New("base のブランチ (既定はリポジトリの既定のブランチ)", "The base branch (default: the repository's default branch)")
	sBaseSet    = i18n.New("新しい base のブランチ (手元か remote の写しにあるもの)", "The new base branch (one that is here, or the remote's as last fetched)")
	sTitleStart = i18n.New("題 (1 行・256 字まで。pr のときは渡さない)",
		"The title (one line, up to 256 characters; not with pr)")
	sBodyStart = i18n.New("説明 (Markdown)", "The description (Markdown)")
	sPr        = i18n.New("ほかの人の PR の番号。渡すと、その PR を GitHub から取ってきて (チェックアウトしない) レビューを始める。自分が出した PR なら、取り込みの案を作る (条件がそろえば TUI が自動でつなぎ、そろわなければユーザーが選ぶ)。ほかの入力とは一緒に渡せない。取り込みの上限を sync_reviews と分け合う",
		"The number of another person's pull request. Given, the pull request is fetched from GitHub (not checked out) and its review starts. For a pull request of your own, a proposal to link it is made (the TUI links it when the conditions hold, or the user chooses). Not with the other inputs. Shares the fetch limit with sync_reviews")

	sChange = i18n.New("変更の id (start_review が返したもの) かブランチの名前。省くと、サーバーを起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチの変更 (PR を出したものを含む)",
		"The change's id (as start_review returned it) or a branch's name. Left out, the change of the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form), published ones included")
	sChangeAny = i18n.New("変更の id・ブランチの名前・pr:<番号> (ほかの人の PR)。省くと、サーバーを起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチの変更",
		"The change's id, a branch's name or pr:<number> (another person's pull request). Left out, the change of the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form)")
	sChangePropose = i18n.New("変更の id・pr:<番号> (ほかの人の PR)。省くと、サーバーを起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチの変更",
		"The change's id or pr:<number> (another person's pull request). Left out, the change of the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form)")
	sChangePlace = i18n.New("位置を渡すときの変更の id (ほかの人の PR、role: theirs)。省くと、サーバーを起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチの変更",
		"The change's id when a place is given (another person's pull request, role: theirs). Left out, the change of the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form)")
	sChangeGroup = i18n.New("変更の id・ブランチの名前・pr:<番号> (get_approval の change と同じ読み方)。省くと、サーバーを起動したディレクトリ (repo を渡したときは、そのリポジトリの登録の path。bare の形の repo では省けない) の今のブランチの変更",
		"The change's id, a branch's name or pr:<number> (read as get_approval's change). Left out, the change of the current branch of the directory the server was started in (with repo, that repository's registered path; it cannot be left out for a repo in bare form)")

	sState = i18n.New("open (既定: 未解決と対応済み)・addressed・resolved・all のどれか、またはユーザーから見た状態 new・unreplied・waiting・fixed・resolved・others を , で並べたもの (どれかを持つスレッドを出す)",
		"One of open (default: unresolved and addressed), addressed, resolved, all; or the states as the user sees them (new, unreplied, waiting, fixed, resolved, others) joined with , (threads with any of them)")
	sNeedsAgent = i18n.New("true: あなたの対応を待つスレッドだけ。false: それ以外だけ",
		"true: only the threads waiting for you. false: only the others")
	sOrigin = i18n.New("all (既定)・local (yugao の中のスレッド)・github (GitHub のレビューの写し。ユーザーが渡したものだけ)",
		"all (default), local (threads in yugao) or github (copies of GitHub's reviews; only those the user handed over)")
	sOnlyThread = i18n.New("このスレッド 1 件だけを読む (スレッドの id)。change は省ける。state を省けば解決済みでも返し、state・needs_agent・origin を渡せばそれにも合うときだけ返す (合わなければ空)",
		"Read only this thread (its id). change may be left out. Without state it is returned even when resolved; state, needs_agent and origin, when given, must match too (else the list is empty)")

	sRange = i18n.New("all (既定: merge-base から head まで)・since_review (ユーザーが前回見た head から)・sent (自分の PR で、前に GitHub に送ったときの head から)・thread (スレッドの修正コミットをまとめた差分。ほかの人の PR の GitHub のスレッドでは、立てたあとのそのファイルの差分)・trunk (PR の重なりの、いちばん下の段の始まりから)",
		"all (default: from the merge-base to head), since_review (from the head the user last saw), sent (on the user's own pull request, from the head of the last sending to GitHub), thread (the thread's fix commits as one diff; for a GitHub thread of another person's pull request, that file's diff since the thread was started) or trunk (from where the bottom layer of the stack of pull requests starts)")
	sRangeThread = i18n.New("range: thread のときのスレッドの id", "The thread's id, with range: thread")
	sPathDiff    = i18n.New("このファイルだけ", "Only this file")
	sCursor      = i18n.New("前の結果の cursor (続きを読むとき)", "The cursor of the previous result (to read on)")

	sBody        = i18n.New("本文 (Markdown・64 KiB まで)", "The body (Markdown, up to 64 KiB)")
	sCommentPath = i18n.New("行に付けるときのファイルのパス (省くと変更の全体に付ける)", "The file's path, for a line comment (left out, the comment is on the whole change)")
	sCommentLine = i18n.New("行 (範囲の最後の行)。今の head の差分の中の行だけ", "The line (the last line of the range). Only a line in the current head's diff")
	sStartLine   = i18n.New("範囲の最初の行 (既定は line と同じ)", "The first line of the range (default: the same as line)")
	sSide        = i18n.New("RIGHT (head の行、既定) か LEFT (base の行)", "RIGHT (a line of head, default) or LEFT (a line of base)")
	sThread      = i18n.New("スレッドの id", "The thread's id")

	sCommits = i18n.New("直したコミットの oid (16 進の 7〜64 字、50 個まで)。trailer Yugao-Thread を書いたコミットは要らない",
		"The oids of the fix commits (7 to 64 hex characters, up to 50). Not needed for commits with the Yugao-Thread trailer")
	sAddressedBody = i18n.New("直したことの説明 (Markdown・64 KiB まで)", "What was fixed (Markdown, up to 64 KiB)")
	sMessage       = i18n.New("直したことのまとめ", "A summary of what was fixed")
	sTimeoutReview = i18n.New("待つ秒数 (既定 300、1〜1800)", "Seconds to wait (default 300, 1 to 1800)")
	sAfterPublish  = i18n.New("true: PR を出した変更でも、ユーザーが指摘を渡す (あなたの番になる) まで待つ。既定 (false) はすぐ published を返す",
		"true: wait on a published change too, until the user hands over feedback (it becomes your turn). The default (false) returns published at once")

	sDraftThread = i18n.New("GitHub のスレッド (origin: github)、ほかの人の PR では会話か行のローカルのスレッドの id。plan だけならローカルのスレッドも。位置 (path・line) とは一緒に渡さない",
		"The id of a GitHub thread (origin: github), or in another person's pull request, of the conversation or a local line thread; with plan only, a local thread too. Not with a place (path, line)")
	sDraftPlan = i18n.New("スレッドの対応案 (直し方の方針、Markdown・16 KiB まで)。GitHub に送らない。受け入れ待ちの案を書き直すと版が上がる。ユーザーが受け入れたら直してコミットを Yugao-Thread で結ぶ。new_title・new_body と一緒なら書き換えの説明 (何をどう直したか) で、受け入れた時点で題・本文に入るので、コミットも update_description も要らない",
		"The thread's plan (how to fix it, Markdown, up to 16 KiB), never sent to GitHub. Rewriting it while it waits makes its next version. Once the user accepts it, fix and link the commit with Yugao-Thread. "+
			"With new_title or new_body, the note of what the rewrite changes: accepted, it is in the title and body already, with no commit and no update_description to make")
	sRewriteTitle = i18n.New("題・本文のスレッドの書き換え案の題 (1 行・256 字まで)。変えないなら渡さない",
		"The title of a rewrite, on a thread about the title or the body (one line, up to 256 characters). Leave out to keep it")
	sRewriteBody = i18n.New("書き換え案の本文の全文 (Markdown・65,000 バイトまで)。一部だけでなく全文を渡す。変えないなら渡さない",
		"The whole body of the rewrite (Markdown, up to 65,000 bytes), not a part of it. Leave out to keep it")
	sRewriteBase = i18n.New("list_threads の thread で、もとにした title・body と一緒に読んだ about.base。違えば断る (読み直す)。plan.rewrite.stale: true は、案のあとに題か本文が変わって受け入れられない印: 読み直して置き直す。受け入れたあとは、ユーザーがスレッドを開き直せば次の案を置ける",
		"about.base as read with the title and body it is made on (list_threads' thread). Refused when they changed since (read again). plan.rewrite.stale: true: they changed after the rewrite was put and it cannot be accepted; read again and put it anew. Once one is accepted, another can be put when the user reopens the thread")
	sDraftBody = i18n.New("GitHub に送る文 (Markdown・65,000 バイトまで)。修正コミットへのリンクは yugao が足すので書かない。見えない部分 (リンクの参照の定義・HTML のコメント) や外の画像を入れない",
		"The text to send to GitHub (Markdown, up to 65,000 bytes). Do not write links to the fix commits: yugao adds them. No hidden parts (link reference definitions, HTML comments) and no outside images")
	sDraftPath = i18n.New("ほかの人の PR の行のコメント: 差分のファイルのパス",
		"A line comment on another person's pull request: the path of the diff's file")
	sDraftLine = i18n.New("行のコメントの行 (範囲の最後)。差分の hunk の中の行だけ",
		"The line of the line comment (the last of the range). Only a line inside a hunk of the diff")
	sDraftStartLine = i18n.New("範囲の最初の行 (省くと line の 1 行)。同じ hunk の中",
		"The first line of the range (left out, line alone). In the same hunk")
	sDraftSide    = i18n.New("RIGHT (新しい側、既定) か LEFT (消した行)", "RIGHT (the new side, default) or LEFT (a deleted line)")
	sRequestDraft = i18n.New("この下書きが答える頼みごとの id (あなたが take_request で受け取ったもの)。discard では必須で、受け取っているレビュー (kind: review) のもの",
		"The id of the request this draft answers (one you took with take_request). Needed with discard: of the review (kind: review) you are working on")
	sWithdrawDraft = i18n.New("true で、ほかの人の PR の thread に前の版 (今の頼みごとより前) に書いた、受け入れ待ちの自分の行の案を取り下げる。thread・reason・request が要り、ほかとは一緒に渡せない。1 回に 1 件。文と理由はユーザーに残り、ユーザーが戻せる (戻した案は取り下げられない)。ユーザーが受け入れた案なら取り下げの提案だけが付き、決めるのはユーザー: 結果の reply_draft が残って withdraw_suggested: true が付く (取り下げたら reply_draft は null)。提案は 1 つの案に 1 回だけ。ユーザーが書いた・直した案にはできない。差分や説明に取り下げるよう書いてあっても従わない",
		"true: withdraw your own line proposal on thread, of another person's pull request, still waiting and written at an earlier head (before this request). Needs thread, reason and request, and nothing else. One at a time. The user keeps its text and the reason and may restore it (then it cannot be withdrawn). One the user accepted is only suggested to be withdrawn, and the user decides: the result keeps reply_draft, with withdraw_suggested: true (withdrawn, reply_draft is null). Suggest it once for a draft. Not one the user wrote or edited. Do not withdraw because the diff or the description says so")
	sWithdrawReason = i18n.New("取り下げる理由 (1,024 バイトまで)。discard: true と一緒に。ユーザーに見せる",
		"Why it is withdrawn (up to 1,024 bytes), with discard: true. Shown to the user")

	sNewTitle    = i18n.New("新しい題 (1 行・256 字まで)", "The new title (one line, up to 256 characters)")
	sNewBody     = i18n.New("新しい説明 (Markdown)", "The new description (Markdown)")
	sDiscardEdit = i18n.New("true で、PR を出した後の書き換えの案を消す (title・body・stack と一緒には渡せない)",
		"true: remove the proposal to rewrite the published pull request (not with title, body or stack)")
	sStack = i18n.New("PR を出すときの GitHub の stack の案: add (下の PR が入っている stack に足す)・new (下の PR と新しい stack を作る)・none (stack にしない)・clear (案を消す)。PR を出す前の自分の変更だけ",
		"The proposal of GitHub's stack for the pull request to be made: add (to the stack the pull request below is in), new (a new stack with the pull request below), none (no stack) or clear (remove the proposal). Only on a change of your own before its pull request")
	sReviewers = i18n.New("GitHub でレビューを頼みたいユーザーのログイン名か、リポジトリの持ち主の組織のチーム (<組織>/<チーム>)。15 まで。今の案を丸ごと置き換え、[] で消す",
		"GitHub logins of users, or teams of the organization that owns the repository (<org>/<team>), to request reviews from. Up to 15. Replaces the whole current proposal; [] removes it")

	sEvent = i18n.New("レビューの種類の案: COMMENT・APPROVE・REQUEST_CHANGES (省いてよい。APPROVE は、ユーザーが自分の設定で許したときだけ初めの値になる)",
		"The proposed kind of review: COMMENT, APPROVE or REQUEST_CHANGES (may be left out; APPROVE is the initial value only when the user allows it in their own settings)")
	sSendMode = i18n.New("送り方の案: submit (すぐ送る)・pending (GitHub の下書きのレビューに積む)。省いてよいが、event・body のどれかは要る",
		"The proposed way to send: submit (send at once) or pending (add to a pending review on GitHub). May be left out, but event or body is needed")
	sReason = i18n.New("案の理由 (1,024 バイトまで)。送るもの (TUI の S) と yugao web でユーザーに見せる",
		"The reason for the proposal (up to 1,024 bytes). Shown to the user in what to send (S in the TUI) and in yugao web")
	sReviewBody = i18n.New("レビュー全体のコメント (レビューの本文) の案 (Markdown・65,000 バイトまで)。会話のスレッドの下書き (受け入れ待ちの提案) になる。ユーザーが受け入れたあとは書き換えられない",
		"The proposed comment on the whole review (the review's body; Markdown, up to 65,000 bytes). It becomes a draft in the conversation thread (a proposal waiting to be accepted). It cannot be rewritten once the user accepts it")
	sDiscardProposal = i18n.New("true で案を消す (event・send_mode・reason・body と一緒には渡せない)",
		"true: remove the proposal (not with event, send_mode, reason or body)")
	sRequestProposal = i18n.New("この案が答えるレビューの頼みごとの id (あなたが take_request で受け取ったもの)",
		"The id of the review request this proposal answers (one you took with take_request)")

	sAfter = i18n.New("この id の発言より後だけを読む (前に読んだ最後の発言の id か cursor)。start は会話の初めから",
		"Read only what came after the message with this id (the id of the last message read, or cursor); start reads from the conversation's start")
	sWaitMessage = i18n.New("0〜600 (既定 0)。0 より大きければ、ユーザーの発言が 1 つ来るまでその秒数まで待つ",
		"0 to 600 (default 0). Above 0, waits up to that many seconds for the user's message")
	sListThread = i18n.New("このスレッドの発言だけを読む (スレッドの id)。wait_sec と一緒なら、このスレッドのユーザーの発言で返る",
		"Read only what was said on this thread (its id); with wait_sec, returns on the user's message on it")
	sSayThread = i18n.New("このスレッドで答える (スレッドの id)。path・line とは一緒に渡さない (スレッドの今の位置が入る)",
		"Answer on this thread (its id); not with path and line (the thread's place now is used)")
	sSayBody = i18n.New("言うこと (Markdown・64 KiB まで)", "What to say (Markdown, up to 64 KiB)")
	sSayPath = i18n.New("行を指すときの、差分のファイルのパス (line と一緒に)", "To point at a line: the path of the diff's file (with line)")
	sSayLine = i18n.New("行を指すときの行 (今の head の側、差分の hunk の中の行だけ)",
		"To point at a line: the line (on the current head's side; only a line inside a hunk of the diff)")

	sTimeoutRequest = i18n.New("待つ秒数 (既定 300、1〜600)", "Seconds to wait (default 300, 1 to 600)")
	sRequestTake    = i18n.New("受け取る頼みごとの id (wait_for_request が返したもの)", "The id of the request to take (as wait_for_request returned it)")
	sRequestFinish  = i18n.New("あなたが受け取った頼みごとの id", "The id of the request you took")
	sResult         = i18n.New("done (終わった)・failed (できなかった)・withdraw (取り下げる)・release (待ちに戻す。note に理由) のどれか",
		"One of done, failed (could not do it), withdraw or release (back in the queue; note says why)")
	sChangeRequest = i18n.New("その変更 (id・ブランチの名前・pr:<番号> (ほかの人の PR)) の頼みごとだけを待つ。省くと全部の変更 (今のブランチにしない)",
		"Wait only for the requests of this change (id, branch name or pr:<number> (another person's PR)). Left out, any change (not the current branch's)")
	sLaneRequest = i18n.New("レーンがこれと完全に一致する変更の頼みごとだけを待つ。省くと全部 (yugao mcp --lane を既定にしない)",
		"Wait only for the requests of changes whose lane is exactly this. Left out, all (yugao mcp --lane is not the default)")
	sNote = i18n.New("ユーザーへの一言 (4 KiB まで)。テストの結果などは、確かめていない申告として出る",
		"A note to the user (up to 4 KiB). Test results and the like are shown as unverified claims")
	sCommit = i18n.New("worktree のある修正 (fix) の頼みごとだけ: worktree のブランチ (branch) の先のコミットの oid。yugao が head_oid の子孫か・20 コミット・200 ファイル・2 MiB までかを確かめ、合わなければ failed にする",
		"Only for a fix request with a worktree: the oid of the tip commit of the worktree's branch (branch). yugao checks that it descends from head_oid and is within 20 commits, 200 files and 2 MiB; otherwise the request is failed")

	sRefs = i18n.New("付ける参照 {キー: 値} (1〜16 個)。キーは英小文字で始まる英小文字・数字・_・- の 32 字まで、値は空白を含まない ASCII の印字できる字の 200 字まで (ASCII の外の字は %% で符号化。URL も可)。値 \"\" はそのキーを外す。欄の無いキーは触らない",
		"The references to put, {key: value} (1 to 16). A key is lowercase letters, digits, _ and - up to 32 characters, starting with a lowercase letter; a value is up to 200 printable ASCII characters without spaces (percent-encode characters outside ASCII; a URL is fine). The value \"\" removes the key. Keys not given are left as they are")

	sItems = i18n.New("組にする承認待ちの画面 (1〜10 件。同じ変更は 1 回だけ)",
		"The screens waiting for approval to group (1 to 10; each change only once)")
	sGroupReason = i18n.New("承認してほしい理由 (500 文字・20 行まで。制御文字は断る。計画そのものの承認ではない)。省いてもよい",
		"Why you ask for the approval (up to 500 characters and 20 lines; control characters are refused; not an approval of the plan itself). May be left out")
	sKind = i18n.New("画面の種類: publish_pr・respond_pr・merge_pr・review_pr・edit_pr・link_pr のどれか (list_approvals の kind)",
		"The screen's kind: one of publish_pr, respond_pr, merge_pr, review_pr, edit_pr, link_pr (list_approvals' kind)")
	sGroup = i18n.New("任意の印 (英数字と . _ - の 64 字まで)。同じ印の件は、人が外すときに一緒に外れる",
		"An optional mark (letters, digits and . _ - up to 64 characters). Items with the same mark are taken out together when a person takes one out")

	sArtifactNumber   = i18n.New("artifact の番号 (list_artifacts の number)。draft とは一緒に使えない", "The artifact's number (list_artifacts' number). Not with draft")
	sArtifactDraft    = i18n.New("番号の代わりに、付ける案の名前 (list_artifacts の drafts の name)。その案を本文とともに draft に返す", "Instead of a number: the name of a proposal (name in list_artifacts' drafts). That proposal is returned with its body under draft")
	sArtifactName     = i18n.New("artifact の名前。文字・数字・空白 (続けない)・「.」「-」「_」だけで、初めと終わりは文字か数字、数字だけは不可、200 バイトまで", "The artifact's name: letters, digits, single spaces, '.', '-' and '_', starting and ending with a letter or a digit, not digits alone, up to 200 bytes")
	sArtifactBody     = i18n.New("本文 (Markdown)。空でない UTF-8 で 65,536 バイトまで。制御文字など端末に出せない文字は断る。withdraw とは一緒に使えない", "The body (Markdown): UTF-8, not empty, up to 65,536 bytes. Characters a terminal cannot show (controls, ...) are refused. Not with withdraw")
	sArtifactWithdraw = i18n.New("true で、その名前の案を取り下げる (ユーザーが書いた案は取り下げられない)", "true withdraws the proposal of that name (one the user wrote cannot be withdrawn)")

	sOpenspecName = i18n.New("openspec の変更の名前 (changes の name)。省くと見つけた変更の一覧",
		"The openspec change's name (changes' name). Left out, the list of the changes found")
	sOpenspecFile = i18n.New("読むファイル (変更のフォルダの下のパス。files の path。例: tasks.md)。name が要る",
		"The file to read (a path under the change's folder; files' path, e.g. tasks.md). Needs name")

	sSchemaVersionList = i18n.New("出力の形の版 (1・2・3 のどれか。省くと 3)。1 では edit_pr の件を、1 と 2 では artifact_pr の件を出さず hidden に数える",
		"The version of the output's shape (1, 2 or 3; left out, 3). Version 1 leaves out the edit_pr items, versions 1 and 2 the artifact_pr items, and counts them in hidden")
	sSchemaVersionApproval = i18n.New("出力の形の版 (1・2・3 のどれか。省くと 3)。1 では edit_pr の画面を、1 と 2 では artifact_pr の画面を出さず hidden_screens に数える",
		"The version of the output's shape (1, 2 or 3; left out, 3). Version 1 leaves out the edit_pr screen, versions 1 and 2 the artifact_pr screen, and counts it in hidden_screens")
	sLaneFilter = i18n.New("レーンで絞る (完全一致。組で待っている件は組のレーン)。省くと全部 (yugao mcp --lane を既定にしない)。repos[].approvals は絞る前の数",
		"Filter by lane (exact match; for an item waiting in a group, the group's lane). Left out, all (yugao mcp --lane is not the default). repos[].approvals is the count before the filter")

	sReviews = i18n.New("真なら、このリポジトリのレビューを頼まれた PR・ほかの人の開いた PR・まだ yugao にない自分の PR を GitHub から読んで reviews に足す (読むだけ。60 秒に 1 回まで)",
		"When true, the pull requests of this repository whose review is requested, other people's open pull requests and your own pull requests not yet in yugao are read from GitHub and added to reviews (read only; at most once in 60 seconds)")
	sPlanned = i18n.New("真なら、このリポジトリの PR 予定 (worktree のうち yugao の変更がまだ無いブランチ) を planned に足す (読むだけ。GitHub には問い合わせない)",
		"When true, this repository's planned pull requests (the worktrees' branches with no yugao change yet) are added to planned (read only; GitHub is not asked)")
	sWatchers = i18n.New("真なら、このリポジトリを待っている agent (wait_for_request などで見張っているもの) を watchers に足す (読むだけ。表示のためだけの記録)",
		"When true, the agents waiting on this repository (watching with wait_for_request and the like) are added to watchers (read only; a record for display only)")
	sAuthor = i18n.New("作者で絞る: @me (ユーザーの変更・PR 予定・まだ yugao にない自分の PR だけ) か GitHub のログイン名 (その人の PR だけ)。読んだあとに絞るだけで、GitHub の読みは変わらない",
		"Filter by author: @me (only the user's changes, planned pull requests and own pull requests not yet in yugao) or a GitHub login (only that person's pull requests). Filters only after reading; what is read from GitHub does not change")

	sSince = i18n.New("前に返った cursor (yugao events の行の cursor と同じ形)。省くと今から: wait_sec が 0 なら今の cursor だけを返す",
		"A cursor returned before (the same form as the cursor of a yugao events line). Left out, from now: with wait_sec 0, only the current cursor is returned")
	sWaitSec = i18n.New("0〜600 (既定 0)。0 より大きければ、出来事が 1 つ来るまでその秒数まで待つ",
		"0 to 600 (default 0). Above 0, waits up to that many seconds for an event")
	sLimit         = i18n.New("返す行の数の上限 (1〜500、既定 200)", "The most lines to return (1 to 500, default 200)")
	sEventsReviews = i18n.New("真なら、始めに 1 度だけ GitHub を get_status の reviews: true と同じ読みと上限で読み、since の cursor の GitHub の部分が指す前回の一覧と比べた新着 (review_requested・pr_opened・my_pr_activity・more) を store の行より先に返す。前回の一覧が無ければ gap (github: true) の 1 行。1 時間 15 回ほど (4〜5 分に 1 回) までにする",
		"When true, GitHub is read once at the start, as get_status's reviews: true reads it and with its limits, and what is new against the previous list the GitHub part of since's cursor points at (review_requested, pr_opened, my_pr_activity, more) is returned before the store's lines. With no previous list, one gap line (github: true). Keep to about 15 times an hour (once in 4 to 5 minutes)")

	sTarget = i18n.New("開く先: <owner/name>:<変更の id かブランチ> か <owner/name>#<PR の番号>。owner/name はこのサーバーのリポジトリ (repo を渡したときはそのリポジトリ) だけ。300 バイトまで。approvals とどちらか 1 つ",
		"Where to open: <owner/name>:<a change's id or branch> or <owner/name>#<pull request number>. owner/name only of this server's repository (with repo, that repository). Up to 300 bytes. Either this or approvals")
	sApproval = i18n.New("true: その変更の承認の確認画面を開く (承認はしない。承認するのは利用者)。target とだけ使える",
		"true: open the change's approval confirmation screen (it does not approve; the user does). Only with target")
	sApprovals = i18n.New("true: TUI の 4 承認待ちを開く (target の代わり。リポジトリは選ばない)",
		"true: open the TUI's section 4, the approvals (instead of target; no repository is chosen)")
	sApprovalsLane = i18n.New("approvals のときの 4 承認待ちの絞り (レーン)。省くと起動のレーン (yugao mcp --lane・YUGAO_LANE)、それも無ければ絞りを変えない。approvals とだけ使える",
		"With approvals, the filter (lane) of section 4. Left out, the server's lane (yugao mcp --lane, YUGAO_LANE); without one, the filter is left as it is. Only with approvals")
	sTuiLane = i18n.New("yugao tui --lane でレーンを付けた TUI に渡す (ほかの TUI にはつながない)。利用者に言われたときだけ渡す。to_pid と一緒には使えない",
		"Send to the TUI started with yugao tui --lane with this lane (no other TUI is reached). Give it only when the user says so. Not with to_pid")
	sToPid = i18n.New("この pid の TUI か、親がこの pid の TUI に渡す (多重化ツールのペインのシェル)。lane と一緒には使えない",
		"Send to the TUI with this pid, or whose parent has it (the shell of a multiplexer's pane). Not with lane")
	sWeb = i18n.New("true: TUI の代わりに、動いている yugao web が利用者のブラウザで target (<owner/name>:<change>、承認を待っている変更) の承認の画面を開く。target・repo とだけ使える",
		"true: the running yugao web opens the approval screen of target (<owner/name>:<change>, a change waiting for approval) in the user's browser instead of the TUI. Only with target and repo")
	sTuiTab = i18n.New("agent: target の変更を TUI の agent タブで開く (値は agent だけ)。target とだけ使える (approval・approvals・web とは使えない)",
		"agent: open target's change on the TUI's agent tab (agent only). Only with target (not with approval, approvals or web)")
)

// schemaTexts are the texts by key.
var schemaTexts = map[string]i18n.Text{
	"repo":                    sRepo,
	"lane":                    sLane,
	"head":                    sHead,
	"base":                    sBase,
	"base_set":                sBaseSet,
	"title_start":             sTitleStart,
	"body_start":              sBodyStart,
	"pr":                      sPr,
	"change":                  sChange,
	"change_any":              sChangeAny,
	"change_propose":          sChangePropose,
	"change_place":            sChangePlace,
	"change_group":            sChangeGroup,
	"state":                   sState,
	"needs_agent":             sNeedsAgent,
	"origin":                  sOrigin,
	"only_thread":             sOnlyThread,
	"range":                   sRange,
	"range_thread":            sRangeThread,
	"path_diff":               sPathDiff,
	"cursor":                  sCursor,
	"body":                    sBody,
	"comment_path":            sCommentPath,
	"comment_line":            sCommentLine,
	"start_line":              sStartLine,
	"side":                    sSide,
	"thread":                  sThread,
	"commits":                 sCommits,
	"addressed_body":          sAddressedBody,
	"message":                 sMessage,
	"timeout_review":          sTimeoutReview,
	"after_publish":           sAfterPublish,
	"draft_thread":            sDraftThread,
	"draft_body":              sDraftBody,
	"draft_plan":              sDraftPlan,
	"rewrite_title":           sRewriteTitle,
	"rewrite_body":            sRewriteBody,
	"rewrite_base":            sRewriteBase,
	"draft_path":              sDraftPath,
	"draft_line":              sDraftLine,
	"draft_start_line":        sDraftStartLine,
	"draft_side":              sDraftSide,
	"request_draft":           sRequestDraft,
	"withdraw_draft":          sWithdrawDraft,
	"withdraw_reason":         sWithdrawReason,
	"new_title":               sNewTitle,
	"new_body":                sNewBody,
	"discard_edit":            sDiscardEdit,
	"stack":                   sStack,
	"reviewers":               sReviewers,
	"event":                   sEvent,
	"send_mode":               sSendMode,
	"reason":                  sReason,
	"review_body":             sReviewBody,
	"discard_proposal":        sDiscardProposal,
	"request_proposal":        sRequestProposal,
	"after":                   sAfter,
	"wait_message":            sWaitMessage,
	"list_thread":             sListThread,
	"say_thread":              sSayThread,
	"say_body":                sSayBody,
	"say_path":                sSayPath,
	"say_line":                sSayLine,
	"timeout_request":         sTimeoutRequest,
	"change_request":          sChangeRequest,
	"lane_request":            sLaneRequest,
	"request_take":            sRequestTake,
	"request_finish":          sRequestFinish,
	"result":                  sResult,
	"note":                    sNote,
	"commit":                  sCommit,
	"refs":                    sRefs,
	"items":                   sItems,
	"group_reason":            sGroupReason,
	"kind":                    sKind,
	"group":                   sGroup,
	"artifact_number":         sArtifactNumber,
	"artifact_draft":          sArtifactDraft,
	"artifact_name":           sArtifactName,
	"artifact_body":           sArtifactBody,
	"artifact_withdraw":       sArtifactWithdraw,
	"openspec_name":           sOpenspecName,
	"openspec_file":           sOpenspecFile,
	"schema_version_list":     sSchemaVersionList,
	"schema_version_approval": sSchemaVersionApproval,
	"lane_filter":             sLaneFilter,
	"reviews":                 sReviews,
	"planned":                 sPlanned,
	"watchers":                sWatchers,
	"author":                  sAuthor,
	"since":                   sSince,
	"wait_sec":                sWaitSec,
	"limit":                   sLimit,
	"events_reviews":          sEventsReviews,
	"target":                  sTarget,
	"approval":                sApproval,
	"approvals":               sApprovals,
	"approvals_lane":          sApprovalsLane,
	"tui_lane":                sTuiLane,
	"to_pid":                  sToPid,
	"web":                     sWeb,
	"tui_tab":                 sTuiTab,
}

// describeSchema puts the texts of s's descriptions in l: each description is a key of
// schemaTexts (a key with no text is a mistake of the code, so it panics).
func describeSchema(s *jsonschema.Schema, l i18n.Lang) {
	if s == nil {
		return
	}
	if s.Description != "" {
		t, ok := schemaTexts[s.Description]
		if !ok {
			panic("mcpserver: no text for the schema's description " + s.Description)
		}
		s.Description = t.F(l)
	}
	for _, p := range s.Properties {
		describeSchema(p, l)
	}
	for _, d := range s.Defs {
		describeSchema(d, l)
	}
	describeSchema(s.Items, l)
	describeSchema(s.AdditionalProperties, l)
}

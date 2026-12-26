package main

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
)

// The help of the commands cmd/yugao makes (the root, version, tui, tui open, mcp, web,
// web open: Short, Long and the flags' usage) is in both languages, like internal/cli's
// (Issue #46, openspec/changes/archive/2026-12-20-i18n/design.md 4.7). The Examples' command lines are
// shared. The language is the default one, which decideLang sets before the commands are
// made.

// help is a command's Short and Long.
type help struct{ short, long i18n.Text }

// set puts h on cmd in the default language.
func (h help) set(cmd *cobra.Command) *cobra.Command {
	l := i18n.Default()
	cmd.Short, cmd.Long = h.short.In(l), h.long.In(l)
	return cmd
}

// hl is t in the default language: a flag's usage.
func hl(t i18n.Text) string { return t.In(i18n.Default()) }

var (
	hRoot    = help{hRootShort, hRootLong}
	hVersion = help{hVersionShort, hVersionLong}
	hTUI     = help{hTUIShort, hTUILong}
	hTUIOpen = help{hTUIOpenShort, hTUIOpenLong}
	hTUIQuit = help{hTUIQuitShort, hTUIQuitLong}
	hMCP     = help{hMCPShort, hMCPLong}
	hWeb     = help{hWebShort, hWebLong}
	hWebOpen = help{hWebOpenShort, hWebOpenLong}
)

var (
	hRootShort = i18n.New("GitHub の PR を、まずローカルでレビューする", "Review GitHub pull requests locally first")
	hRootLong  = i18n.New(`yugao は、エージェントとあなたが、まずこのコンピューターの上で PR をレビューするための
ものです。GitHub に送られるのは、TUI であなたが承認したもの (push、PR、返信、スレッドの
解決、マージ) だけです。

コマンドなしで yugao を動かすと、今のディレクトリのリポジトリで TUI を開きます
(リポジトリでないフォルダでは、横断の画面)。

エージェントは review・thread・diff のコマンドか、MCP サーバー (yugao mcp) を使います。
CLI は常に agent:cli として書き、GitHub には何も送れません。--json を付けると MCP の
道具と同じ JSON を出し、その next_action が次にすることを書きます。出力の文字列からは、
端末の制御文字を取り除きます。

終了コード: 0 済んだ、1 失敗した (メッセージが理由とすることを書く)、3 review wait が
時間切れになった。`,
		`yugao lets an agent and you review a pull request on this computer first. Only what
you approve in the TUI is sent to GitHub: the push, the pull request, replies,
resolving threads and the merge.

Run yugao with no command to open the TUI on the repository of the current directory
(in a folder that is not a repository, the cross-repo view).

Agents use the commands review, thread and diff, or the MCP server (yugao mcp). The
CLI always writes as agent:cli and cannot send anything to GitHub. Add --json to get
the same JSON as the MCP tools; its next_action says what to do next. Strings in the
output have the terminal's control characters removed.

Exit codes: 0 done, 1 failed (the message says why and what to do), 3 review wait ran
out of time.`)

	hVersionShort = i18n.New("版を出す", "Print the version")
	hVersionLong  = i18n.New(`yugao の版を、分かるときはビルドのコミットと日付と一緒に出します (yugao --version と
同じ)。`,
		`Print the version of yugao, with the commit and the date of the build when they are
known (the same as yugao --version).`)

	hTUIShort = i18n.New("このリポジトリのレビューを TUI で開く (コマンドなしの yugao と同じ)",
		"Open the review of this repository in the TUI (same as running yugao with no command)")
	hTUILong = i18n.New(`TUI (ユーザーの画面) を開きます: 変更、その差分とスレッド、そして GitHub に送るもの
(push・PR・返信など) を S で、マージを M で承認する画面です。user:tui として書きます。どの画面でも ? でキーの
一覧を出します。

リポジトリでないフォルダでは、その下の登録したリポジトリの横断の画面を開きます。端末が
要ります: エージェントは代わりに yugao review・yugao thread・yugao diff (か yugao mcp)
を使います。

引数を 1 つ付けると、ダッシュボードを開き、その上で引数の指すものを、その行で enter を
押したように開きます (H か esc でダッシュボードに戻る):

  <change>               このリポジトリの変更 (id かブランチ)。リポジトリの中でだけ
  <owner/name>:<change>  登録したリポジトリの変更。どこからでも
  <owner/name>#<number>  登録したリポジトリの PR: yugao にあればその変更、なければ
                         ダッシュボードの GitHub の一覧の行 (GitHub に新しく問い合わせ
                         ない。ほかの人の PR は、取ってくる前に聞く)

--approvals は、ダッシュボードの 4 の欄 (承認) を開きます。指したものが見つからない
ときは、ダッシュボードの最後の行に理由を出します。形の違う引数は、TUI を開く前に終了
コード 2 で終わります。

動いている TUI は、yugao tui open から開く場所を受け取ります (そちらを見てください)。
--lane (root のもの) は TUI にレーンを持たせます: yugao tui open --lane でこの TUI が
見つかり、4 の欄は lane:<lane> で絞って始まり、その中で承認待ちにしたものは、変更に
レーンがなければそのレーンを持ちます。レーンは英数字で始まり、英数字と - _ . の 64 字
までです (ほかの形は終了コード 2)。ほかの動いている TUI が持つレーンは、端末を取る前に
終了コード 4 で、ソケットを作れなかったレーンは 1 で終わります。YUGAO_LANE は読みません。
書きかけが無ければ、yugao tui quit で外から閉じられます (そちらを見てください)。
open・quit という名前の変更は <owner/name>:open・<owner/name>:quit で指します。`,
		`Open the TUI, the user's screen: the changes, their diffs and threads, and the
screens where what to send to GitHub (the push, the pull request, replies and so on; S)
and merges (M) are approved. It writes as user:tui. Press ? on any screen for its keys.

In a folder that is not a repository, it opens the cross-repo view of the repositories
under it that are registered. It needs a terminal: agents use yugao review, yugao
thread and yugao diff (or yugao mcp) instead.

With one argument it opens the dashboard, then on it what the argument points at, as
enter on its row would (H or esc goes back to the dashboard):

  <change>               a change of this repository (its id or its branch), inside one
  <owner/name>:<change>  a change of a registered repository, from anywhere
  <owner/name>#<number>  a pull request of a registered repository: its change in yugao,
                         else its row of the dashboard's GitHub list (no new query to
                         GitHub; another person's pull request asks before fetching it)

--approvals opens the dashboard's section 4, the approvals. When what is pointed at is
not found, the dashboard says why on its bottom line. An argument of a wrong form ends
with exit code 2 before the TUI opens.

A running TUI takes places to open from yugao tui open (see it). --lane (the root's) gives
it a lane: yugao tui open --lane finds this one, its section 4 starts narrowed to
lane:<lane>, and what you make wait for approval in it gets the lane when its change has
none. A lane is a letter or digit first, then letters, digits and - _ . up to 64 (another
form ends with exit code 2); a lane another running TUI has ends with exit code 4 before
the terminal is taken, and a lane with no socket made ends with 1. YUGAO_LANE is not read.
With nothing being written in it, yugao tui quit closes it from outside (see it).
A change named open or quit is pointed at as <owner/name>:open or <owner/name>:quit.`)
	hTUIApprovals = i18n.New("ダッシュボードの 4 の欄 (承認) を開く", "open the dashboard's section 4, the approvals")

	hTUIOpenShort = i18n.New("動いている yugao tui に開く場所 (変更、PR、承認) を渡す",
		"Give a running yugao tui a place to open (a change, a pull request or the approvals)")
	hTUIOpenLong = i18n.New(`動いている yugao tui に、そのソケットから開く場所を渡します: 登録したリポジトリの
<owner/name>:<change> か <owner/name>#<number>、または --approvals (ダッシュボードの 4 の
欄。--approvals-lane で lane:<lane> に絞る。--approvals-lane だけでも --approvals の意味に
なる。付けなければ TUI の絞り込みはそのまま)。TUI はそこへ移るか、ユーザーが手を動かして
いる (入力中、最後の 2 秒にキーを押した) ときは、取っておいてあとで聞きます。

TUI の選び方: --lane (root のもの: yugao tui --lane で始めたもの。YUGAO_LANE は読まない)、
--to (その pid の TUI か、親がその pid の TUI: ペインのシェル)、どちらもなければ、レーンが
なく、ほかのリポジトリで始めていない TUI (--approvals ではどれでも) のうち、1 つだけなら
それ、なければ場所のリポジトリで始めたもののうち最後に使ったもの、なければ最後に使った
もの。--lane は TUI を選び、--approvals-lane はその 4 の欄を絞ります: 同じではありません。
--approval は変更の確認の画面を開きます (yugao tui --approvals とも、ここの --approvals
とも違う)。--tab agent は場所の変更を agent タブで開きます (--approval・--approvals とは
使えない。--tab を知らない古い TUI は断り、detail は old_tui)。--list は動いている TUI を
一覧にし、何も渡しません。--list --json は、それぞれの版 (version) と様子 (activity:
idle 閉じても失うものが無い・writing 書きかけ・busy 処理中) も出します (答えない TUI と
古い TUI では出ません)。

標準エラーに 1 行を出します。--json では標準出力に JSON を 1 行出します (held_reason の
ほかは MCP の open_in_tui と同じ): v、delivered、state、held_reason、reason、detail、pid、
lane、scope、chosen_by、candidates、tui。held_reason は取っておかれた (held) わけです:
approval・unfinished・busy・recent_key・just_moved (古い TUI では出ません)。

終了コード: 0 開いた・渡した (取っておかれた、並んだ)。2 TUI が断った (切ってある、多すぎる、
指すものが悪い、ほかのリポジトリ、登録されていない、--tab を知らない)、レーンの TUI が答えない、
形の誤り (300 バイトを超える場所、レーンも)、--lane と --to を一緒に、--approvals
(--approvals-lane) と場所か --approval を一緒に、--tab に agent 以外か、--approval・
--approvals を一緒に。3 TUI が動いていない (レーンの、または --to の。Windows でも)。
1 そのほか (形の違う答え、5 秒たっても答えがない)。`,
		`Give a running yugao tui a place to open, through its socket: <owner/name>:<change> or
<owner/name>#<number> of a registered repository, or --approvals (the dashboard's
section 4, narrowed to lane:<lane> with --approvals-lane, which alone means --approvals
too; without it the TUI's filter stays). The TUI goes there, or only keeps it when the
user is busy (typing, a key in the last 2 seconds) and asks later.

The TUI is chosen: --lane (the root's: one started with yugao tui --lane; YUGAO_LANE is
not read), --to (the TUI of that pid, or whose parent is that pid: the shell of a pane),
else among the TUIs with no lane that did not start in another repository (any, for
--approvals), the only one, else the last used of those started in the place's
repository, else the last used. --lane chooses the TUI, --approvals-lane narrows its
section 4: they are not the same. --approval opens the change's confirmation screen (not
the same as yugao tui --approvals, nor --approvals here). --tab agent opens the place's
change on its agent tab (not with --approval or --approvals; a TUI too old to know --tab
refuses, detail old_tui). --list lists the running TUIs and gives nothing;
with --json also each one's version and activity (idle: closing it loses nothing,
writing, busy), left out for a TUI that does not answer or is too old.

One line goes to the standard error; with --json one line of JSON to the standard
output (but for held_reason, the same as MCP's open_in_tui): v, delivered, state,
held_reason, reason, detail, pid, lane, scope, chosen_by, candidates, tui. held_reason is
why the TUI only kept the place (held): approval, unfinished, busy, recent_key or
just_moved (an older TUI does not say).

Exit codes: 0 opened or given (held, queued); 2 refused by the TUI (off, too many, bad
target, other repo, not registered, not knowing --tab), the TUI of the lane not
answering, a wrong form (a place over 300 bytes, a lane too), --lane with --to,
--approvals (--approvals-lane) with a place or --approval, or --tab other than agent or
with --approval or --approvals; 3 no TUI runs (of the lane, or of --to; also on Windows); 1
otherwise (an answer of a wrong form, no answer in 5 seconds).`)
	hTUIOpenTo            = i18n.New("この pid の TUI か、親がこの pid の TUI", "the TUI of this pid, or whose parent is this pid")
	hTUIOpenApproval      = i18n.New("変更の確認の画面を開く", "open the change's confirmation screen")
	hTUIOpenApprovals     = i18n.New("ダッシュボードの 4 の欄 (承認) を開く (場所なし)", "open the dashboard's section 4, the approvals (no place)")
	hTUIOpenApprovalsLane = i18n.New("--approvals と一緒に (これだけでもその意味になる): 4 の欄を lane:<lane> に絞る",
		"with --approvals (alone, it means it too): narrow section 4 to lane:<lane>")
	hTUIOpenTab  = i18n.New("開く先の変更を開くタブ (agent だけ)", "the tab to open the place's change on (agent only)")
	hTUIOpenJSON = i18n.New("標準出力に JSON を 1 行出す", "one line of JSON on the standard output")
	hTUIOpenList = i18n.New("動いている TUI を一覧にする (何も渡さない)", "list the running TUIs, give nothing")

	hTUIQuitShort = i18n.New("動いている yugao tui を、書きかけが無ければ閉じる",
		"Close a running yugao tui when nothing is being written in it")
	hTUIQuitLong = i18n.New(`動いている yugao tui を、その画面で q を押したのと同じに閉じ、プロセスが終わるのを
待ちます。書きかけ・問い・選びかけ・確認画面があるとき、送信・取り込み・書き込みの途中の
とき、最後の操作から 2 秒たっていないときは閉じません: TUI は何も変わらず、あとで閉じる
こともありません。無理に閉じる方法はありません。

TUI の選び方: --lane (root のもの: yugao tui --lane で始めたもの。YUGAO_LANE は読まない)、
--to (その pid の TUI か、親がその pid の TUI: ペインのシェル)、どちらもなければ、レーンの
ない TUI が 1 つだけのときにそれ。2 つ以上ならどれも閉じません (ambiguous)。

標準エラーに 1 行を出します。--json では標準出力に JSON を 1 行出します: v、state (closed・
kept・closing・not_running)、reason、pid、lane、candidates。kept の reason は writing・busy・
recent_input・off ([ui] remote_open = false)・not_answering・old_tui (外から閉じられない
古い版)・ambiguous です。同じレーンで起こし直してよいのは closed のときだけです。

終了コード: 0 閉じた (プロセスが終わり、レーンも空いた)。2 閉じなかった (kept)、形の誤り
(引数、--lane と --to を一緒に、正でない --to)。3 TUI が動いていない (Windows でも)。1 終わる
途中のまま 10 秒たった (closing)、そのほか (形の違う答え)。`,
		`Close a running yugao tui as pressing q in it does, and wait for its process to end. It
stays when something is being written, asked, chosen or confirmed in it, when it is
sending, syncing or writing, and within 2 seconds of its last use: nothing of it changes
then, and it does not close later. There is no way to force it.

The TUI is chosen: --lane (the root's: one started with yugao tui --lane; YUGAO_LANE is
not read), --to (the TUI of that pid, or whose parent is that pid: the shell of a pane),
else the TUI with no lane when only one runs. With more than one, none is closed
(ambiguous).

One line goes to the standard error; with --json one line of JSON to the standard
output: v, state (closed, kept, closing, not_running), reason, pid, lane, candidates. The
reason of kept is writing, busy, recent_input, off ([ui] remote_open = false),
not_answering, old_tui (an older version that cannot be closed from outside) or
ambiguous. Start a TUI again on the same lane after closed only.

Exit codes: 0 closed (its process ended and its lane is free); 2 it stayed (kept), or a
wrong form (an argument, --lane with --to, a --to not positive); 3 no TUI runs (also on
Windows); 1 still closing after 10 seconds (closing), or otherwise (an answer of a wrong
form).`)

	hMCPShort = i18n.New("エージェントのための MCP サーバーを動かす (stdio)", "Run the MCP server for agents (stdio)")
	hMCPLong  = i18n.New(`今のディレクトリのリポジトリで、標準入力と標準出力の上に MCP サーバーを動かします。
config.toml に [mcp] repos (登録したリポジトリの owner/name を 1 つずつ) があると、道具は
repo も受け取ってそれらのリポジトリでも働き、list_repos がそれらを出します。そのときは
リポジトリの外でも始まります。[mcp] repos を足したら、サーバーを始め直す必要があります。
道具は CLI のすることをします (start_review、get_review、list_threads、get_diff、
add_comment、reply、mark_addressed、request_review、wait_for_review、…)。返す JSON の
形も同じです。agent:mcp:<クライアントの名前> として書きます。CLI と同じく、ユーザーが TUI
で承認しないものは GitHub に何も送りません。

道具は組に分かれ、既定で出すのは core・review・approval・request・conversation です。
watch (list_events・get_status) と openspec (get_openspec) は、--tools default,watch のように
足すか、config.toml の [mcp] tools に書きます (--tools があれば、それだけを使います)。
--tools all ですべてを出します。出していない道具を呼ぶと、その組を足すよう案内して断ります。
組は一覧を短くするためのもので、守りではありません。

--tool-prefix P を付けると、どの道具とプロンプトの名前も P + 名前 (例: yugao_start_review)
で出し、その名前で呼びます。説明・instructions・エラー・結果の案内の中の道具の名前も
それに合わせます。P のない名前は、知らない道具として断ります。ゲートウェイがいくつかの
サーバーの道具をまとめて並べるときに使います (Docker Sandboxes: sbx mcp add yugao
--command <yugao のパス> --args "mcp,--tool-prefix,yugao_" ...)。クライアントの道具ごとの
許可の決まり (deny を先に) と、フックの matcher を新しい名前に書き直してください。書き手・
上限・記録は、P のない名前のままです。

エージェントの MCP クライアントに登録します。手で動かすものではありません。`,
		`Run the MCP server on stdin and stdout, on the repository of the current directory.
With [mcp] repos in config.toml (owner/name of registered repositories, one by one), its
tools also take repo, to work on those repositories, and list_repos shows them; it then
starts outside a repository too. Adding [mcp] repos needs the server to be restarted.
Its tools do what the CLI does (start_review, get_review, list_threads, get_diff,
add_comment, reply, mark_addressed, request_review, wait_for_review, ...) and return
the same JSON shapes; it writes as agent:mcp:<client name>. Like the CLI, it never
sends anything to GitHub without the user's approval in the TUI.

The tools are in groups; core, review, approval, request and conversation are listed by
default. Add watch (list_events, get_status) and openspec (get_openspec) as in --tools
default,watch, or write them in [mcp] tools of config.toml (with --tools, only it is
used). --tools all lists every tool. A tool not listed is refused when called, with the
group to add. The groups only make the list short; they are no guard.

With --tool-prefix P, every tool's and prompt's name is shown and called as P + name
(e.g. yugao_start_review), and the tool names in descriptions, instructions, errors and
results' guides follow; a name without P is refused as an unknown tool. Use it when a
gateway lists the tools of several servers together (Docker Sandboxes: sbx mcp add
yugao --command <path to yugao> --args "mcp,--tool-prefix,yugao_" ...). Rewrite the
client's per-tool permission rules (deny first) and hooks' matchers for the new names.
The author, the limits and the records keep the names without P.

Register it with the agent's MCP client; it is not meant to be run by hand.`)
	hMCPTools = i18n.New("出す道具の組か道具の名前 (既定: default = core,review,approval,request,conversation)。all ですべて。watch (list_events・get_status)・openspec (get_openspec) は既定で出ない。出していない道具は呼ぶと断られる。config.toml の [mcp] tools より勝つ",
		"the groups or tools to list (default: default = core,review,approval,request,conversation). all lists every tool. watch (list_events, get_status) and openspec (get_openspec) are not listed by default. A tool not listed is refused when called. Wins over [mcp] tools in config.toml")
	hMCPToolPrefix = i18n.New("どの道具とプロンプトの名前の前にも、これを付ける (a-z、0-9、_ の 16 字まで。例: yugao_)",
		"put this before every tool's and prompt's name (a-z, 0-9 and _, at most 16 characters; e.g. yugao_)")

	hWebShort = i18n.New("確認の画面を、ブラウザで Touch ID を使って承認する", "Approve the confirmation screens in the browser, with Touch ID")
	hWebLong  = i18n.New(`確認の画面を、このコンピューターだけのサーバー (http://localhost:<port>) でブラウザに
開きます。リポジトリの中ではそのリポジトリのもの、外では登録したどのリポジトリも 1 つの
欄で、ページで開いたときに開きます (git を動かし、その web.lock を取る)。画面を選んで
承認するときは、TUI の W で登録したパスキー (Touch ID) を求めます (いくつかのリポジトリの
画面でも 1 回)。承認したものは、そのあと GitHub に送ります。user:web として書きます。

始まるのは、config.toml に [web_approval] enabled = true があり、パスキーが登録してあり、
承認の鍵が確かめを通るときだけです (リポジトリの外では、登録したどのリポジトリの外でも
あり、ほかのそういう yugao web が動いていないことも要る)。そうでなければ終了コード 2 です。
ctrl+c で、15 分なにもしなければ、また (リポジトリの中では) ほかの yugao がリポジトリの
store を移したときに止まります。URL は 1 回きりのトークンを持ちます: 出すのは
--print-url のときだけです (そのときはブラウザを開かない)。

リポジトリの外で、そういう yugao web がもう動いていれば、代わりにそれを開きます
(--print-url ではその URL を出す)。yugao web open は、その中に 1 つの画面を開きます。`,
		`Open the confirmation screens in the browser, on a server of this computer only
(http://localhost:<port>). Inside a repository, they are that repository's; outside
one, every registered repository is a section, opened (git run, its web.lock taken)
when you open it in the page. Choosing screens and approving them asks for the passkey
registered with the TUI's W (Touch ID), once for screens of several repositories; what
is approved is then sent to GitHub. It writes as user:web.

It starts only when config.toml has [web_approval] enabled = true, a passkey is
registered and the approval key passes its checks (outside a repository, it must also
be outside every registered repository, and no other such yugao web may run): exit
code 2 otherwise. It stops on ctrl+c, when nothing was done for 15 minutes, or (inside
a repository) when another yugao migrated the repository's store. The URL holds a
one-time token: it is printed only with --print-url (then the browser is not opened).

Outside a repository, when such a yugao web runs already, it is opened (its URL printed
with --print-url) instead. yugao web open opens one screen in it.`)
	hWebPrintURL = i18n.New("ブラウザを開く代わりに、URL (1 回きりのトークン付き) を出す",
		"print the URL (with its one-time token) instead of opening the browser")
	hWebServe = i18n.New("yugao web open のために、横断の web を裏で動かす", "run the cross-repo web in the background for yugao web open")

	hWebOpenShort = i18n.New("動いている横断の yugao web に画面を開く (動いていなければ始める)",
		"Open a screen in the running cross-repo yugao web (started when none runs)")
	hWebOpenLong = i18n.New(`横断の yugao web (リポジトリの外で始めたもの) に確認の画面を開きます: <scope>:<change>
(owner/name:変更の id) か、yugao approval list の web_path (/c/...)。引数なしでは一覧を
開きます。--lane <lane> はそのレーンに絞った一覧 (/l/<lane>) を開き、引数とは一緒に
使えません。そういう web が動いていなければ、裏で始めます (15 分使わなければ止まる)。

ブラウザは web のプロセスが自分で開きます。--print-url では、URL (60 秒だけ使える 1 回
きりのトークン付き) を標準出力のただ 1 行として出し、ブラウザは開きません。断ったときは
標準出力に何も出さず、標準エラーに "<code>: <words>" の 1 行を出します。

終了コード: 0 開いた (出した)、2 断った (設定、登録されていないリポジトリ、その欄の状態、
Windows、ソケットの確かめ)、1 そのほか。`,
		`Open a confirmation screen in the cross-repo yugao web (the one started outside a
repository): <scope>:<change> (owner/name:change id) or a web_path of yugao approval
list (/c/...). No argument opens the list; --lane <lane> opens the list narrowed to that
lane (/l/<lane>), and is not given with an argument. When no such web runs, it is
started in the background (it stops after 15 minutes of no use).

The web's process opens the browser itself. With --print-url, the URL (with a one-time
token, good for 60 seconds) is printed as the only line of the standard output, and
the browser is not opened. On a refusal nothing is printed on the standard output and
one line "<code>: <words>" on the standard error.

Exit codes: 0 opened (printed), 2 refused (the settings, a repository not registered,
its section's state, Windows, the socket's checks), 1 otherwise.`)
)

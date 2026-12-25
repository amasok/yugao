package cli

import "github.com/amasok/yugao/internal/i18n"

// The help of yugao repos and yugao openspec (repos.go, openspec.go; Issue #46,
// openspec/changes/archive/2026-12-20-i18n/design.md 4.7).
var (
	hReposShort = i18n.New("リポジトリの全体の登録 (repos.toml) を読む・変える", "Read and change the global registration of repositories (repos.toml)")
	hReposLong  = i18n.New(`横断の画面と (リポジトリの外の) yugao status が読む、リポジトリの全体の登録を読み・
変えます ($XDG_CONFIG_HOME/yugao/repos.toml。無い間は folders.toml を読む)。

list と search は読むだけで、どこでも動きます。add・remove・set-worktrees・get は登録を
変えるか、リポジトリを取ってきます: 端末 (標準入力と標準出力) でだけ動き、することを
見せて y を待ちます。ほかでは終了コード 2 で止まり、何も変えません。確かめを飛ばす
フラグはありません。migrate は版の古い store を移します: 端末で y を待つか、設定
[store] migrate = "auto" で許してあるときだけ動きます (終了コードは migrate のヘルプ)。

終了コード: 0 済んだ (か取りやめた)、1 失敗した (GitHub・ghq・ファイル)、2 引数の誤り・
知らないか紛れのあるリポジトリ・端末でない。`,
		`Read and change the global registration of repositories that the cross-repo view
and yugao status (outside a repository) read ($XDG_CONFIG_HOME/yugao/repos.toml; while it
does not exist, folders.toml is read).

list and search only read and run anywhere. add, remove, set-worktrees and get change
the registration or fetch a repository: they run only on a terminal (standard input and
output), show what they would do and wait for y. Elsewhere they stop with exit code 2
and change nothing. No flag skips the confirmation. migrate migrates the stores of an
older yugao: it runs only when y is typed on a terminal, or when the setting [store]
migrate = "auto" allows it (its exit codes are in its own help).

Exit codes: 0 done (or cancelled), 1 failed (GitHub, ghq, the files), 2 a wrong
argument, an unknown or ambiguous repository, or not a terminal.`)

	hReposListShort = i18n.New("登録したリポジトリを出す (読むだけ)", "Show the registered repositories (read only)")
	hReposListLong  = i18n.New(`登録したリポジトリを 1 行に 1 つずつ出します: 名前・owner/name・状態・形。何も書かず、
GitHub に問い合わせません。リポジトリごとの store は、yugao status と同じに読むだけです。
この計算機のパスは出しません (repos.toml にある)。

--json は {"schema_version": 1, "source" (repos.toml か folders.toml), "repos":
[{key, github, name, status, bare, form, reason, worktrees, worktrees_absolute}],
"skipped", "refused", "unmovable", "unmovable_reason"} を出します。status は yugao
status --json の repos[].status と同じ (ok・nodata・older・newer・missing・unreadable)、
form は normal・bare1・bare2・bare3・"" (この計算機にない) のどれかです。key は
owner/name (なければ名前) で、remove と set-worktrees が受けます。`,
		`Show the registered repositories, one per line: name, owner/name, state and form.
It writes nothing and does not ask GitHub; each repository's store is only read, as
yugao status reads it. No path of this computer is printed (they are in repos.toml).

--json prints {"schema_version": 1, "source" (repos.toml or folders.toml), "repos":
[{key, github, name, status, bare, form, reason, worktrees, worktrees_absolute}],
"skipped", "refused", "unmovable", "unmovable_reason"}. status is the same as yugao
status --json's repos[].status (ok, nodata, older, newer, missing, unreadable); form is
normal, bare1, bare2, bare3 or "" (not on this computer); key is the owner/name (or the
name without one), which remove and set-worktrees take.`)
	hfReposListJSON = i18n.New("登録を JSON で出す", "print the registration as JSON")

	hReposSearchShort = i18n.New("持ち主のリポジトリを GitHub から読む (読むだけ)", "Read an owner's repositories from GitHub (read only)")
	hReposSearchLong  = i18n.New(`持ち主 (組織か利用者) のリポジトリを、最近 push した順に GitHub から読みます (1,000 まで、
1 回の問い合わせで 100 ずつ)。owner/name なら 1 つです。それぞれに、この計算機にあるか
(ghq の root の下で探す) と、登録したかの印を付けます。読むだけで (gh auth token)、同じ
持ち主は 1 分に 1 回まで (時刻は $XDG_STATE_HOME/yugao/repos-read.json に置く。持ち主の
名前と時刻だけ)、GitHub の上限を待つ間は読みません。GraphQL の問い合わせは、どれも
$XDG_STATE_HOME/yugao/agent-sync.json の、1 時間のエージェントの読みの上限に数えます。
アーカイブしたリポジトリは --archived がなければ隠して数え、無効にした・ロックした
ものは出しません。

--json は {"owner", "total", "read", "more", "hidden_archived", "read_at", "repos":
[{github, private, visibility, archived, fork, disk_kib, pushed_at, default_branch,
local (ok・bare・missing・unreadable), registered}]} を出します。名前は GitHub の文です。`,
		`Read the repositories an owner (an organization or a user) owns from GitHub, the
most recently pushed first (up to 1,000, a hundred per query), or one owner/name. Each
is marked with whether it is on this computer (looked up under ghq's roots) and whether
it is registered. It only reads (gh auth token): the same owner at most once a minute
(the times are kept in $XDG_STATE_HOME/yugao/repos-read.json, owners' names and times
only), not while GitHub's limit is waited out, and each GraphQL query counts toward the
hourly agent read limit in $XDG_STATE_HOME/yugao/agent-sync.json. Archived repositories
are hidden (and counted) unless --archived; disabled and locked ones are not shown.

--json prints {"owner", "total", "read", "more", "hidden_archived", "read_at", "repos":
[{github, private, visibility, archived, fork, disk_kib, pushed_at, default_branch,
local (ok, bare, missing, unreadable), registered}]}. Names are GitHub's text.`)
	hfReposSearchJSON = i18n.New("リポジトリを JSON で出す", "print the repositories as JSON")
	hfReposArchived   = i18n.New("アーカイブしたリポジトリも出す", "also show the archived repositories")

	hReposAddShort = i18n.New("リポジトリを登録する (端末で、確かめてから)", "Register repositories (on a terminal, after you confirm)")
	hReposAddLong  = i18n.New(`GitHub のリポジトリを owner/name で登録します。それぞれを ghq の root (ghq root の
すべての root か、GHQ_ROOT・git config ghq.root・~/ghq) の下で探します: あればその
フォルダを、なければフォルダなしで登録します (yugao repos get で取ってくる)。2 か所に
あるときは --path で 1 つを選びます (owner/name が 1 つのときだけ)。GitHub には問い合わせ
ません。端末でだけ動き、先に登録するものを見せます。y を打ちます。`,
		`Register GitHub repositories by owner/name. Each is looked up under ghq's roots
(all of ghq root's roots, or GHQ_ROOT, git config ghq.root, ~/ghq): when it is there its folder
is registered, when not it is registered without a folder (yugao repos get fetches it).
When it is in two places, pick one with --path (with one owner/name only). GitHub is not
asked. It runs only on a terminal and shows what it would register first; type y.`)
	hfReposAddPath = i18n.New("1 つの owner/name にこのフォルダを登録する (2 か所にあるとき、か ghq の外のとき)", "register this folder for the one owner/name (when it is in two places, or outside ghq)")

	hReposRemoveShort = i18n.New("リポジトリを登録から外す (端末で、確かめてから)", "Take a repository out of the registration (on a terminal, after you confirm)")
	hReposRemoveLong  = i18n.New(`登録したリポジトリを登録から外します。フォルダと store はそのままです。owner/name か、
名前 (owner/name のないもの) か、2 つの clone が同じ owner/name を持つときはフォルダの
パスで名指します。端末でだけ動き、先に外すものを見せます。y を打ちます。`,
		`Take a registered repository out of the registration. Its folder and its store are
left as they are. Name it by owner/name, by its name (one without an owner/name), or by
its folder's path when two clones share an owner/name. It runs only on a terminal and
shows what it would take out first; type y.`)

	hReposSetWorktreesShort = i18n.New("PR 予定の worktree の場所を決める (端末で、確かめてから)", "Set where the planned worktrees are (on a terminal, after you confirm)")
	hReposSetWorktreesLong  = i18n.New(`横断の画面の p と P と同じく、PR 予定の worktree の場所を決めます: 登録の既定 ([planned]
worktrees。それぞれのリポジトリからの相対のパス 1 つ。例: .worktrees)、か --repo で
そのリポジトリだけの場所です。ふつうのリポジトリは相対のパス 1 つを受けます。.git か
.bare を持つ bare のリポジトリは 8 か所まで (「.」・相対・絶対) を受け、フォルダ自身の
あとに探します。name.git の bare のリポジトリは絶対のフォルダを 8 か所まで受けます。
--add は、置き換えずに今の場所のあとに足します。"" だけなら、どこも決めません。端末で
だけ動き、先に今とあとの場所を見せます。y を打ちます。`,
		`Set where the worktrees of planned pull requests are, as p and P of the cross-repo
view do: the registration's default ([planned] worktrees, one path relative to each
repository such as .worktrees), or with --repo that repository's own places. A normal
repository takes one relative path; a bare repository with .git or .bare takes up to 8
places (".", relative or absolute), looked in after the folder itself; a name.git bare
repository takes up to 8 absolute folders. --add puts the places after those set now
instead of replacing them. "" alone sets none. It runs only on a terminal and shows the
places now and after first; type y.`)
	hfSetWorktreesRepo = i18n.New("既定の代わりに、この登録したリポジトリ (owner/name・名前・パス) の場所を決める", "set the places of this registered repository (owner/name, name or path) instead of the default")
	hfSetWorktreesAdd  = i18n.New("--repo と一緒に: 今の場所のあとに足す", "with --repo: put the places after those set now")

	hReposGetShort = i18n.New("GitHub のリポジトリを登録して ghq get で取ってくる (端末で、確かめてから)", "Register a GitHub repository and fetch it with ghq get (on a terminal, after you confirm)")
	hReposGetLong  = i18n.New(`GitHub のリポジトリを登録して ghq get で取ってきて、取ってきたフォルダを登録します。
置く場所、コマンド (submodule なしの ghq get と、yugao が組む URL: https か、[ghq]
protocol = "ssh" のときは ssh。[ghq] bare = true のときは bare の clone)、GitHub が言う
大きさ (LFS のファイルは数えない) を見せて、y を待ちます。1 GiB を超えるともう一度
聞きます。ghq は空の一時フォルダで、git をほかのリポジトリや設定に向ける変数を外して
動かします。yugao はトークンを渡しません (あなたの git の資格情報を使う)。置く場所に
もう何かあれば断ります。ghq get が失敗したときは、登録を残し、何も消しません。端末で
だけ動きます。`,
		`Register a GitHub repository and fetch it with ghq get, then register the folder it
was fetched to. It shows where it would go, the command (ghq get without submodules and
the URL yugao builds: https, or ssh with [ghq] protocol = "ssh"; a bare clone with [ghq]
bare = true) and the size GitHub gives (LFS files not counted), and waits for y; beyond 1 GiB it
asks again. ghq runs in an empty temporary folder, without the variables that point git
at another repository or settings; yugao gives it no token (your git's own credentials
are used). Something already where it would go is refused. When ghq get fails, the
registration is kept and nothing is removed. It runs only on a terminal.`)

	hReposMigrateShort = i18n.New("登録したリポジトリの、版の古い store を全部移す (確かめてから、か設定で許してから)",
		"Migrate the stores of an older yugao of all the registered repositories (after you confirm, or allow it in the settings)")
	hReposMigrateLong = i18n.New(`yugao の版を上げたあとに、登録したリポジトリの版の古い store を、まとめて新しい版に
移します (横断の画面で 1 つずつ enter → y とするのと同じ移し方)。移す前に、store の隣の
backups/ に写しを作ります。git は動かさず、store には移行のほかに何も書きません。

config.toml の [store] migrate = "auto" が効いていれば、聞かずに移します (端末でなくても
よい)。効いていなければ、端末でだけ動き、移すリポジトリと版を見せて y を待ちます。
どちらでもなければ、終了コード 2 で止まり、何も変えません。確かめを飛ばすフラグは
ありません。設定が効くのは、リリース版の yugao で、config.toml を自分だけが書けて、
そこまでの道筋が登録したリポジトリの中に無いときだけです。

bare のリポジトリと、同じ版の写しがもう backups/ にある store は移しません (横断の
画面で worktree を選んで・enter で確かめて移します)。--all が要ります (1 つだけ移す形は
ありません)。

--json は {"schema_version": 1, "version" (この yugao の store の版), "repos": [{scope,
name, result, from, backup, reason, detail}]} を標準出力に出します (確かめは標準エラー)。
result は migrated・current・not_migrated のどれか。reason は busy・backup_failed・
backup_exists・bare・newer・no_store・missing・duplicate・version_changed・
migration_failed・refused のどれかで、detail は人向けの文です。

終了コード: 0 版の古い store が残っていない (移すものが無いときも)、1 残っている (か、
版を読めない store がある・取りやめた)、2 --all が無い・設定も端末も無い。`,
		`After upgrading yugao, migrate the stores of an older yugao of all the registered
repositories to the new version at once (as enter then y does for one on the cross-repo
view). A copy is made in backups/ beside the store first. No git runs, and nothing but
the migration is written to a store.

When [store] migrate = "auto" of config.toml is used, nothing is asked (a terminal is
not needed). When it is not, it runs only on a terminal, shows the repositories and the
versions and waits for y. With neither it stops with exit code 2 and changes nothing.
No flag skips the confirmation. The setting is used only by a release of yugao, with a
config.toml only you can write, the way to which is inside no registered repository.

A bare repository's store, and one with a copy of the same version in backups/ already,
are not migrated (on the cross-repo view, pick a worktree, or confirm with enter).
--all is required (there is no form that migrates one).

--json prints {"schema_version": 1, "version" (this yugao's version of the store),
"repos": [{scope, name, result, from, backup, reason, detail}]} on the standard output
(the confirmation goes to the standard error). result is migrated, current or
not_migrated; reason is one of busy, backup_failed, backup_exists, bare, newer,
no_store, missing, duplicate, version_changed, migration_failed, refused; detail is
text for people.

Exit codes: 0 no store of an older yugao is left (also when there was none), 1 one is
left (or a store whose version could not be read, or you cancelled), 2 no --all, or
neither the setting nor a terminal.`)
	hfReposMigrateAll  = i18n.New("登録したリポジトリの全部を移す (必ず付ける)", "migrate the stores of all the registered repositories (required)")
	hfReposMigrateJSON = i18n.New("結果を JSON で出す (確かめは標準エラーに出す)", "print how it went as JSON (the confirmation goes to the standard error)")

	hOpenspecShort = i18n.New("レビューの説明・コメント・差分にある openspec の変更を読む", "Read the openspec changes in the review's description, comments and diff")
	hOpenspecLong  = i18n.New(`PR の説明と GitHub のコメントが名指す openspec の変更 (openspec/changes/<名前>、
openspec/changes/archive/<名前>、またはリポジトリにあるバッククォートの中の名前) と、
PR の差分にファイルがある openspec の変更を読みます。ファイルは git のオブジェクトから
だけ読みます: PR の差分にあるファイルは head から (消したものは merge-base から)、ほかは
既定のブランチの remote-tracking の ref から読みます。シンボリックリンクと submodule は
一覧に出すだけで、読みません。8 つの変更、1 つの変更に 64 ファイル、1 つのファイルに
256 KiB までです。`,
		`Read the openspec changes named in the pull request's description and its GitHub
comments (openspec/changes/<name>, openspec/changes/archive/<name>, or a name in
backquotes that the repository has), and those its diff has files of. Files are read from git's
objects only: a file the pull request's diff has from its head (a deleted one from the
merge-base), the others from the default branch's remote-tracking ref. Symbolic links
and submodules are listed, not read. Up to 8 changes, 64 files a change, 256 KiB a file.`)

	hOpenspecListShort = i18n.New("見つけた openspec の変更を、ファイルとともに出す", "List the openspec changes found, with their files")
	hOpenspecListLong  = i18n.New(`見つけた openspec の変更を、ファイルとともに出します。

%s

--json は、name なしの MCP の道具 get_openspec と同じ形を出します。`,
		`List the openspec changes found, with their files.

%s

--json prints the same shape as the MCP tool get_openspec without name.`)

	hOpenspecShowShort = i18n.New("1 つの openspec の変更か、そのファイルの 1 つを出す", "Show one openspec change, or one of its files")
	hOpenspecShowLong  = i18n.New(`見つけた openspec の変更の 1 つ (ファイルと、見つけた所) を出します。--file を渡すと、
そのファイルの 1 つ (変更のフォルダの下のパス。list が出すもの) を出します。

%s

--json は、name (と file) 付きの MCP の道具 get_openspec と同じ形を出します。`,
		`Show one openspec change found (its files and where it was found), or with --file
one of its files (a path under the change's folder, as list prints it).

%s

--json prints the same shape as the MCP tool get_openspec with name (and file).`)
	hfOpenspecFile = i18n.New("出すファイル。変更のフォルダの下 (例: tasks.md、specs/auth/spec.md)", "the file to print, under the change's folder (e.g. tasks.md, specs/auth/spec.md)")
)

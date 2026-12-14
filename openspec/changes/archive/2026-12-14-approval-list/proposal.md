# 承認待ちを横断で読む一覧 (`yugao approval list`・MCP の `list_approvals`)

振る舞いを足す変更。Issue #167 の前半 (本文の案 1 と、Issue のコメントで決まった質問 1・2・11) に応える。後半の横断の `yugao web` と直リンク (`yugao web open`) は、別の変更 `web-anywhere` で書く。読むだけの状態 (`status`、`openspec/changes/archive/2026-12-05-status-json/`)・承認の中身 (`approval show`、`openspec/changes/archive/2026-12-07-approval-show/`)・全体の登録 (`openspec/changes/ghq-anywhere/`、ADR 0113) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

- エージェントは複数のリポジトリで並行して作業し、承認待ちが同時にいくつものリポジトリにたまる。外の画面 (同じホストで動く自作のダッシュボード) は、`status --json` で「誰の番か」は読めるが、「どの確認の画面が開けるか・開けないならなぜか」は、リポジトリの中で `approval show` を変更ごとに呼ぶしかない。
- `approval show` は git も読むので、リポジトリの外から登録のすべてに呼ぶと、sandbox が書き換えうる `.git/config` で git を何度も動かすことになる (ADR 0111 の「開いていないリポジトリで git を動かさない」に反する)。
- 兄弟の asagao も承認待ちの一覧 (amasok/asagao#246) を作る。ダッシュボードが 2 つを同じ形で並べられるよう、今のうちに鍵の名前をそろえたい。
- 後半 (`web-anywhere`) の `web_path` と、#170 の `list_repos`・ghq-anywhere の段 6 の `repos list` が使う「外に出すリポジトリの鍵」を、先に 1 か所で決めておきたい。登録の鍵 `workspace.Entry.Key()` は手元の絶対パスなので、URL・JSON・MCP に出せない。

## 何を変えるか

1. **外に出すリポジトリの鍵 `scope` を `owner/name` に決める** (spec `repo-scope`、新しい): 鍵は全体の登録 (`repos.toml`) の `github` だけから作り、store・`.git/config` からは作らない。同じ `owner/name` の項目が 2 つ以上あれば、どれも出さずに「登録が重なっています」とだけ出す。`owner/name` のない項目は数だけを出す。手元のパスは JSON・URL・MCP に出さない。`web_path` の形 `/c/<scope をエスケープ>/<change_id>` もここで決める。#170 と `repos list` はこの spec を指す。
2. **`yugao approval list [--json] [--repo <鍵>]` を足す** (spec `approval-report` に足す): リポジトリの外では登録のすべて、中ではそのリポジトリの、TUI で承認が要る変更 (自分の変更は横断の画面の ● あなたの番・⏸ 保留・✗ 失敗の行、ほかの人の変更は開いていてユーザーの番か保留・失敗のあるもの) について、確認の画面ごとに 1 件を出す。新しい出力なので `schema_version` 1 から。
3. **store だけを読む**: リポジトリの外でも中でも、起動したフォルダで場所を決める git (`Locate`) のほかに git を動かさず、store を読むだけで開く。1 つの store の読みに締め切りと件数の上限を置き、1 つが壊れていても全体は止めない。store の送り先 (`repo_meta`) が登録の `owner/name` と違うリポジトリは出さない。画面が開くかは「store から分かる範囲」で、`approval show` と同じ判定の関数の store の部分だけを使い、各件に `checked_git: false` を付ける。正しい判定は、TUI (と後の web) が画面を開くときに行う。書き込み・移行・store を作ること・GitHub への問い合わせ・`approval.key` の読み込みをしない。
4. **asagao と鍵をそろえる**: 1 件に、asagao と共通の `tool` (`"yugao"`)・`scope`・`id` (`<change_id>/<kind>`)・`kind`・`summary`・`created_by`・`created_at`・`state` (`awaiting_approval` か `blocked`)・`web_path` と、yugao だけの `change_id`・`opens`・`why_not`・`as_of`・`checked_git` を置く。`fingerprint` は出さない (yugao では承認の前に決まらない)。外側も asagao と同じく `schema_version`・`read_at`・`approvals`。
5. **MCP に `list_approvals` を足す** (spec `agent-interface` の道具の一覧を 16 にする): CLI のリポジトリの中の `--json` と同じ型で、サーバーのリポジトリだけを読む。書き込みの回数に数えない。#170 が入れば、許したリポジトリも読む。
6. **TUI は変えない**: 一覧に出る変更は、横断の画面の ●・⏸・✗ の行と同じ (design.md 6 章)。

詳しくは design.md (鍵・読み方・判定・上限・TUI・決めること) と design-output.md (出力の形・文の表・例・テスト)。

## やらないこと

- 横断の `yugao web`・`/c/<scope>/<change>` の道・`yugao web open`・ソケット (`web-anywhere`)。この変更は `web_path` の形を決めるだけで、それを開くサーバーはまだ無い。
- 承認・却下・捨てる・送り直す口を、このコマンドと道具に置くこと。承認は今までどおり TUI と `yugao web` だけ。
- 画面が開くかを git で確かめること (`approval show` を使う)。GitHub を読むこと。
- ほかのリポジトリを MCP に見せること (#170 で決める)。
- 横断の画面 (TUI) の見た目を変えること。
- マイグレーション。

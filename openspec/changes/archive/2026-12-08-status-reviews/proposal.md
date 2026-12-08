# 頼まれたレビューとほかの人の PR を、読むだけの状態の JSON に出す (`yugao status --reviews`)

振る舞いを足す変更。Issue #66 に応える。横断の画面 (#15、`openspec/changes/archive/2026-12-05-cross-repo-view/`) と読むだけの状態のコマンド (#30、`openspec/changes/archive/2026-12-05-status-json/`) の上に作り、今の振る舞いは `openspec/specs/` にある。

## なぜ

`yugao status --json` (MCP の `get_status`) は store を読むだけなので、自分の変更と PR の状態は出るが、ほかの人から頼まれたレビューとほかの人の PR は出ない。それは横断の画面 (と、リポジトリの画面の `O`) が GitHub から読むだけで、どこにも保存しないから。#30 の「横断の画面のデータの口にもなる」がまだ満たされておらず、手元のダッシュボードなどで「レビューを頼まれている PR」を自分の変更と並べて見られない。

## 何を変えるか

1. **`yugao status --reviews` を足す** (spec `status-report`): 付けたときだけ、横断の画面と同じ読み方 (`app.Cross.Others` と `ghsync` の query) で、ほかの人の開いている PR を「あなたに依頼」「チームに依頼」「指定なし」に分けて、今の JSON に `reviews` のキーとして足す。付けないときの出力と振る舞い (GitHub に問い合わせない) は今のまま。`schema_version` は 1 のまま (キーを足すだけ)。
2. **各行**: リポジトリ・番号・題・作者・更新日時・下書きか・指定されたチーム・`team_unsure` (「チーム?」)・自分のレビュー中の変更 (`▸ レビュー中`、その store の `theirs` の変更の id) と返事のあるスレッドの数。
3. **読む先は登録した `owner/name` だけ**: フォルダでは登録したリポジトリ、リポジトリの中ではそのリポジトリの登録 (`folders.toml`、sandbox が書けない)。`.git/config` や store の `repo_meta` は使わない (#50 と同じ)。
4. **問い合わせの上限を TUI と同じにし、プロセスをまたいで守る**: 同じ範囲は 60 秒に 1 回まで、GitHub の上限で休む間と残りが 2 割を切った間は読まない、20 秒で打ち切る。CLI は 1 回ごとに終わるので、最後に読んだ時刻と休む時刻だけを XDG の state のフォルダの小さなファイル (`others-read.json`) に持つ。読んだ結果は書かない。
5. **MCP の `get_status` に引数 `reviews` を足す** (spec `agent-interface`): その MCP サーバーのリポジトリの分だけを、CLI と同じ形で返す。登録がなければ GitHub に問い合わせずに `unavailable`。エージェントの GitHub の読み (1 時間に 30 回、`agent-sync.json`) に数える。題は他者の文なので `external: true` を付ける。
6. **信用できない入力として扱う**: 題・login・チーム・わけは termsafe を通し長さを切る (今の `readmodel.OtherPROf` を使う)。行は 200 まで。チームを確かめられないときは、TUI と同じ「チーム?」の印 (`team_unsure`) とわけ (`team_note`) を返す。

詳しくは design.md。「決めること」は design.md 11 章。

## やらないこと

- 承認・却下・レビューの開始・取り込みの入り口にすること。`reviews` は読むだけで、行から何かを始める道具は足さない (始めるのは TUI か、今の `start_review` の `pr`)。
- 読んだ PR の一覧を store・設定・state のファイルに保存すること (state のファイルに持つのは時刻と GitHub の残りだけ)。
- PR の本文・コメント・差分・URL を出すこと。
- TUI の振る舞いを変えること (横断の画面と `O` の間隔はメモリのまま。state のファイルとは分け合わない)。
- 待ち受け (`--watch`) や、変わったときの知らせ。
- MCP で、サーバーのリポジトリのほかのリポジトリの PR を返すこと。

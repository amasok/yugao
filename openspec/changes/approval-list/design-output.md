# 設計: `approval list` の出力の形と例、テスト

design.md の 4・5 章の出力。キーの集合と値の集合は `schema_version` 1 の約束で、テストで固定する。

## 1. JSON の形 (約束する形)

```
{
  "schema_version": 1,
  "mode": "folder" | "repo",
  "read_at": "<RFC 3339, UTC>",
  "note": "<登録の注意。無ければ空>",
  "approvals": [ ApprovalItem... ],      // design.md 4.4 の並び。無ければ []
  "more": 0,                             // 500 件を超えた数
  "repos": [ ApprovalListRepo... ],      // 登録の並び (scope の順)。無ければ []
  "unscoped": 0                          // owner/name のない登録の数 (folder のときだけ数える)
}

ApprovalItem {
  "tool": "yugao", "scope": "acme/api", "id": "c_8h2kq9/publish_pr", "kind": "publish_pr",
  "summary": "...", "created_by": "agent:mcp:claude-code", "created_at": "...",
  "state": "awaiting_approval" | "blocked",
  "web_path": "/c/acme%2Fapi/c_8h2kq9",   // scope が空なら無い
  "change_id": "c_8h2kq9", "opens": true, "why_not": ["..."],   // why_not は opens が偽のときだけ
  "as_of": "...",                         // respond_pr・merge_pr・review_pr だけ
  "checked_git": false
}

ApprovalListRepo {
  "scope": "acme/api",                    // repo のとき登録に当たらなければ ""
  "status": "ok" | "nodata" | "older" | "newer" | "missing" | "unreadable" | "duplicate",
  "reason": "...",                        // ok でないときだけ。決まった文 (3 章)
  "bare": false,
  "approvals": 2,                         // この repo の件数 (more に回したものを含む)
  "more": 0                               // 変更 200 件を超えた数
}
```

- `status` の値は `yugao status --json` の `repos[].status` と同じ集合に `duplicate` を足したもの。
- `mode: "repo"` のとき `repos` はいつも 1 つ。
- 文字列はすべて termsafe を通す (`summary` は `termsafe.Text`、id と鍵は `termsafe.Visible`)。

## 2. 例

### 2.1 リポジトリの外 (`yugao approval list --json`)

```json
{"schema_version": 1, "mode": "folder", "read_at": "2026-12-14T10:31:02Z", "note": "",
 "approvals": [
  {"tool": "yugao", "scope": "acme/web", "id": "c_3m1x7p/review_pr", "kind": "review_pr",
   "summary": "依存の更新", "created_by": "user:tui", "created_at": "2026-12-13T09:20:00Z",
   "state": "awaiting_approval", "web_path": "/c/acme%2Fweb/c_3m1x7p", "change_id": "c_3m1x7p",
   "opens": true, "as_of": "2026-12-14T10:20:11Z", "checked_git": false},
  {"tool": "yugao", "scope": "acme/api", "id": "c_8h2kq9/publish_pr", "kind": "publish_pr",
   "summary": "ログインの不具合を直す", "created_by": "agent:mcp:claude-code",
   "created_at": "2026-12-14T10:02:11Z", "state": "awaiting_approval",
   "web_path": "/c/acme%2Fapi/c_8h2kq9", "change_id": "c_8h2kq9", "opens": true, "checked_git": false},
  {"tool": "yugao", "scope": "acme/api", "id": "c_k4w2n8/respond_pr", "kind": "respond_pr",
   "summary": "retry の上限を設定にする", "created_by": "agent:cli",
   "created_at": "2026-12-14T09:40:00Z", "state": "blocked",
   "web_path": "/c/acme%2Fapi/c_k4w2n8", "change_id": "c_k4w2n8", "opens": false,
   "why_not": ["まだ PR を取り込んでいません。TUI で g を押して取り込んでください"], "checked_git": false}
 ],
 "more": 0,
 "repos": [
  {"scope": "acme/api", "status": "ok", "bare": false, "approvals": 2, "more": 0},
  {"scope": "acme/old", "status": "older", "reason": "版が違います (古い yugao のデータ)。TUI で開いてください", "bare": false, "approvals": 0, "more": 0},
  {"scope": "acme/tools", "status": "duplicate", "reason": "登録が重なっています", "bare": false, "approvals": 0, "more": 0},
  {"scope": "acme/web", "status": "ok", "bare": true, "approvals": 1, "more": 0}
 ],
 "unscoped": 1}
```

- 例の `why_not` の文は形の例。実際は `approval show` と同じ組 (表示の言語) の文。
- `acme/tools` は 2 つの項目が同じ `owner/name` で登録されている。どちらの store も読まず、パスも出さない。

### 2.2 MCP の `list_approvals` (登録していないリポジトリ)

```json
{"schema_version": 1, "mode": "repo", "read_at": "2026-12-14T10:40:00Z",
 "note": "登録していないリポジトリです。登録すると web_path が付きます",
 "approvals": [
  {"tool": "yugao", "scope": "", "id": "c_8h2kq9/publish_pr", "kind": "publish_pr",
   "summary": "ログインの不具合を直す", "created_by": "agent:mcp:claude-code",
   "created_at": "2026-12-14T10:02:11Z", "state": "awaiting_approval",
   "change_id": "c_8h2kq9", "opens": true, "checked_git": false}],
 "more": 0,
 "repos": [{"scope": "", "status": "ok", "bare": false, "approvals": 1, "more": 0}],
 "unscoped": 0}
```

## 3. `reason` と `note` の文 (決まった文だけ)

| 場合 | 文 (日本語の組。英語も組で持つ) |
|---|---|
| `nodata` | まだ yugao のデータがありません |
| `older` | 版が違います (古い yugao のデータ)。TUI で開いてください |
| `newer` | 版が違います (新しい yugao のデータ)。yugao を新しくしてください |
| `missing` | 手元にありません |
| `unreadable` (大きすぎる値) | データが大きすぎて読めません。TUI で開いてください |
| `unreadable` (忙しい・時間切れ) | ほかの yugao が書いています。少し待って読み直してください |
| `unreadable` (そのほか) | 読めませんでした。TUI で開いてください |
| `duplicate` | 登録が重なっています |
| `note` (登録を使えない) | 今の `status` の `note` と同じ文 (`Refused` の理由の組) |
| `note` (repo で登録に当たらない・重なる) | 登録していないリポジトリです。登録すると web_path が付きます / 登録が重なっています |

- 今の `wire.unreadable(err)` はエラーの文を中に入れるので使わない。エラーの中身 (パスを含みうる) は捨て、エラーの種類 (sentinel・型) で上の表の文を選ぶ。`nodata`・`older`・`newer` は今の組 (`tNoData`・`tOlderOpenYugao`・`tNewer`) をそのまま使う。

## 4. `--json` なしの文

```
$ yugao approval list
承認待ち 2 件・開けないもの 1 件 (登録 6 件。git と GitHub は開くときに確かめます)

acme/web  (bare)
  S  レビューを送る  依存の更新                user:tui               12/13 09:20
acme/api
  P  PR を出す       ログインの不具合を直す    agent:mcp:claude-code  12/14 10:02
  S  返信を送る      retry の上限を設定にする  agent:cli              12/14 09:40
     開けません: まだ PR を取り込んでいません。TUI で g を押して取り込んでください

読まなかった登録
  acme/old    版が違います (古い yugao のデータ)。TUI で開いてください
  acme/tools  登録が重なっています
  owner/name のない登録 1 件

TUI で行に入り、P・S・M で開きます。中身は yugao approval show <change_id> で読めます
```

- 1 列目は TUI のキー (`readmodel.ScreenKey`)。題は 60 文字まで。時刻は手元の時刻で `月/日 時:分`。
- 件数のない repo (`ok` で 0 件) は出さない。0 件のときは「承認待ちはありません (登録 6 件)」の 1 行と、読まなかった登録だけ。
- 文はすべて i18n の組で、英語でも同じ並び。

## 5. テスト

- **鍵 (workspace)**: `Scopes` が、大文字と小文字だけ違う 2 項目を重なりにし、3 項目の重なりも 1 つの `duplicate` にし、`github` のない項目を数だけにする。`Entry.Duplicate` の 2 項目を `duplicate` にする。
- **出さない**: 一時のホーム (`testenv`) の下に登録した 3 つのリポジトリ (ふつう・bare・重なり) で `approval list --json` と text を動かし、出力のどこにもホームのパス・登録のパス・共通ディレクトリ・フォルダの名前が出ない。store を読めない権限・壊れた store・パスに改行や制御文字を含むフォルダでも同じ。
- **書かない・動かさない**: 動かす前後で各リポジトリの `.git` の下のファイルの一覧と中身 (`-shm`・`-wal` を除く) と、`$XDG_CONFIG_HOME/yugao`・state のフォルダが変わらない。store のないリポジトリに `.git/yugao` ができない。古い版の store を移さない。PATH の先頭に置いた偽の `git` と `gh` が (外のとき) 一度も呼ばれない。`approval.key` のフォルダを読めない権限にしても動く。偽の GitHub に何も届かない。
- **判定が `approval show` と合う**: 4 つの画面それぞれで、開かない場合 (保留のあとのエージェントの番・取り込み前・ほかの人が push した。一覧に出ない変更 (送り出し中など) は `gatesOf` を直接呼んで) と開く場合の store を作り、`opens` が偽なら `approval show` の同じ画面も偽で `why_not[0]` が同じ。一覧が真で `approval show` が偽になる例 (送るものがない) は、`approval show` の `why_not` が git の分の文であることを確かめる。
- **変更の選び**: ●・⏸・✗ の行だけが出て、⇡・◆・PR 閉じた・閉じた変更が出ない。`approval list` の `change_id` の数が同じ登録の `status --json` の `totals.needs_you` と同じ。
- **形の約束**: 1 章のキーの集合 (入れ子を含む) と `mode`・`state`・`kind`・`status` の値の集合の表。`checked_git` がいつも偽。`fingerprint` のキーが無い。`id` が出力の中で重ならない。`web_path` が `/c/acme%2Fapi/<id>` で、`url.PathUnescape` で `scope` と `change_id` に戻る。
- **信用しない**: 題に制御文字・向きを変える文字・改行・4 KiB の文、`created_by` に 1 KiB の名前、`kind` に知らない値、変更 300 件を書いた store で、洗われ・切られ・`repos[].more` が 100 になる。登録 3 リポジトリ × 200 件で `more` が 100 になり、JSON の全体が 512 KiB 以下。
- **MCP**: `tools/list` が 16 個で `list_approvals` が読むだけの注釈を持つ。`list_approvals` の結果が同じリポジトリの `yugao approval list --json` と `read_at` のほかは同じ。登録したほかのリポジトリの `scope`・変更が出ない。700 回呼んでも書き込みの上限に当たらない。
- **入口にならない**: archtest で `wire/approval_list.go` が `github`・`ghsync`・`approvalkey`・`gitrepo` と store の書く口を import しない。`cli`・`mcpserver` の一覧の分が `Approve*`・`Prepare*` を呼ばない。

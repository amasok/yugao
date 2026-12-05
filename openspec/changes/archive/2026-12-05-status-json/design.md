# 設計: `yugao status` (変更と送り出しの状態を読むだけで出す)

Issue #30。proposal.md の「何を変えるか」の詳しい形。横断の画面 (`openspec/changes/archive/2026-12-05-cross-repo-view/design.md`、以下「#15 の design」) の読むだけの開き方と行の型を使い回す。「決めること」は 9 章。

## 1. 入り口

```
yugao status [--json]
```

- 引数とほかのフラグは持たない。`--json` なしは 5 章の文、`--json` は 4 章の JSON を標準出力に出す。どちらも `termsafe.Writer` / `termsafe.JSON` を通す (今の CLI と同じ `writeJSON`)。
- **書き手を持たない**: 何も書かないので、`agent:cli` などの書き手を決めない。ユーザーの端末・エージェント・外の画面のどれから動かしても、同じ store からは同じ結果になる (下書きの数のように、見る人で変わる数は出さない)。
- **今の CLI の開き方 (`wire.Open`) を通らない**: `wire.Open` は store を作り、マイグレーションする。`status` はそれを避けるため、`internal/cli` の `Commands` (`review`・`thread`・`diff`) とは別に、読むだけの組み立て (`wire.OpenStatus`、6 章) を使う別のコマンドとしてルートに足す。

## 2. 対象の決め方 (TUI と同じ分かれ道)

store に触る前に、TUI と同じ `wire.Locate` で起動したフォルダの場所を決める (#15 の design 2 章)。

| 場所 | 対象 | `mode` |
|---|---|---|
| リポジトリの中 (worktree の中を含む) | そのリポジトリの store 1 つ | `repo` |
| リポジトリでないフォルダ、または上のフォルダがリポジトリでも直下にリポジトリがあるフォルダ | そのフォルダについて横断の画面で登録したリポジトリ (`folders.toml`) | `folder` |
| git の失敗 (`safe.directory` で断られた・git がない・時間切れなど) | なし。わけを出して止まる (終了コード 1) | - |

- `repo` のとき、リポジトリの名前は共通ディレクトリの親フォルダの名前 (`termsafe.Visible` を通す)。store は git の共通ディレクトリの `yugao/yugao.db`。
- `folder` のとき、登録の読み方は #15 の design 3.2 と同じ (`workspace.Folder.Load`)。登録がなければ `repos` は空で、`note` に「このフォルダには、まだ登録したリポジトリがありません」を入れ、終了コード 0。登録を使えないとき (`Refused`) は、そのわけを `note` に入れ、`repos` は空で終了コード 0。
- 行き先を決める `wire.Locate` (リポジトリの下のフォルダで直下を見る) のほかに、直下のリポジトリを探すこと (`Scan`) はしない。登録したものだけを読む。

## 3. 読み方 (何も書かない)

リポジトリごとに、#15 の design 5.1・5.2 の読み方をそのまま使う (`store.OpenReadOnly` と `ReadOnly.CrossSummary`)。`wire` の `peeker` (今は横断の画面だけが使う) を、`repo` のときは 1 つの共通ディレクトリについて動かせるように分ける。

- 作らない・移さない・直さない。フォルダがなければ `missing`、store がなければ `status: "nodata"` (`.git/yugao` を作らない)。版が違えば `older` / `newer` (移さない)。確かめに通らなければ `unreadable` とわけ。1 つのリポジトリが読めなくても、ほかは続けて読む。
- 1 つの store は 2 秒で打ち切る (#15 の design 5.2)。`folder` のときは横断の画面と同じく 4 つまで同時に読む (`app.CrossPeekers`)。全体で 30 秒を超えたら、読めていないリポジトリを `unreadable` (「時間切れ」) にして出す。
- `reason` の文は status 用に決める (横断の画面の「enter で移して開けます」は出さない)。`older` は「版が違います (古い yugao のデータ)。yugao で開くと移せます」、`newer` は「版が違います (新しい yugao のデータ)」。
- 読み直し・前の読みの保持 (`stale`) はしない。1 回動いて終わるので、読めなければその回は `unreadable`。
- GitHub に問い合わせない。PR の様子は、最後に取り込んだときの値 (`pr_snapshots`) だけ。
- 承認の鍵・登録の鍵 (`approvalkey`) を読まない。git は `repo` のときの `wire.Locate` (`rev-parse`) のほかに動かさない。

## 4. JSON の形 (約束する形)

```json
{
  "schema_version": 1,
  "mode": "folder",
  "read_at": "2026-12-05T09:30:00Z",
  "note": "",
  "totals": {
    "changes": 3,
    "needs_you": 2,
    "user": 1,
    "agent": 1,
    "sending": 0,
    "held": 1,
    "failed": 0,
    "pr_closed": 0,
    "awaiting": 2,
    "more": 0,
    "repos_unread": 1
  },
  "repos": [
    {
      "name": "api",
      "status": "ok",
      "read_at": "2026-12-05T09:30:00Z",
      "rows": [
        {
          "repo": "api", "change_id": "c_7Kx…", "head": "feat/login", "base": "main",
          "title": "ログインの画面", "turn": "user", "state": "published", "round": 2,
          "pr_number": 41, "updated_at": "2026-12-05T09:12:00Z",
          "unresolved": 1, "awaiting": 2,
          "approval": "respond_pr", "ops_pending": 0, "ops_held": 1, "ops_failed": 0,
          "pr_state": "OPEN", "review_decision": "CHANGES_REQUESTED", "checks": "SUCCESS",
          "synced_at": "2026-12-05T09:10:00Z",
          "mark": "held"
        }
      ]
    },
    { "name": "web", "status": "older", "version": 9, "reason": "版が違います (古い yugao のデータ)", "read_at": "…", "rows": [] }
  ]
}
```

- `repos[]` は `readmodel.CrossRepo`、`rows[]` は `readmodel.CrossRow` をそのまま使う (キーも値の集合も横断の画面と同じ)。`stale` は出さない (3 章)。値の決まりは #15 の design 5.2 のとおり: 文字列は termsafe と `termsafe.Visible` を通して 256 文字まで、数は 0〜9,999 (超えたら 10,000)、決まった集合の値でなければ `"?"`。
- 新しく作る型は外側の `readmodel.Status` (`schema_version`・`mode`・`read_at`・`note`・`totals`・`repos`) と `readmodel.StatusTotals` だけ。
- `status` の値の集合は `ok`・`missing`・`nodata`・`unreadable`・`older`・`newer`。
- `totals` は、読めたリポジトリの `rows` を印 (`mark`) ごとに数えたもの。`changes` は `rows` の数の和で、`more` を含まない。`needs_you` は「あなたが TUI で開いて承認・承認し直す・確かめる必要がある」数で、`user`・`held`・`failed` の和 (Issue の「承認待ちの件数」)。`awaiting` は `rows` の `awaiting` の和。`more` は 50 件を超えて行にしなかった変更の数の和 (印ごとには数えない)。`repos_unread` は `status` が `ok` でないリポジトリの数。
- 終了コード: JSON (または文) を出せたら 0。`repo` で store が読めなかった (`unreadable` など) ときも 0 で、`repos[0].status` で分かる。1 は 2 章の git の失敗と、出力を作れなかったときだけ。
- 時刻は RFC 3339 (UTC)。`omitempty` / `omitzero` の付いたキーは、値がないときに出ない (今の型のまま)。
- **約束**: `schema_version` が同じあいだは、この章のキーを消さない・名前を変えない・意味と値の集合を変えない。足すことはある (外の画面は知らないキーを無視する)。消す・変えるときは `schema_version` を上げる。キーの一覧は `docs/cli.md` に書く。
- **約束を Go のテストで固定する**: `repos[]`・`rows[]` は横断の画面と同じ型なので、TUI の都合で型を変えると約束が破れうる。`internal/readmodel` に、`status` の出力のキーの集合 (入れ子を含む) と、`mode`・`status`・`turn`・`state`・`mark`・`approval`・`pr_state`・`review_decision`・`checks` の値の集合を表で固定したテストを置き、`CrossRepo`・`CrossRow` を変えたら落ちるようにする (落ちたら、約束を守るか `schema_version` を上げるかを決める)。
- PR の URL・変更の説明・コメントの本文・差分は出さない (#15 の design 5.2 の 3 と同じ。store の中の URL は sandbox から書き換えられるので、外の画面が開く URL を作らない)。

### 4.1 大きさ

`folder` のとき、登録は 100 リポジトリまで (`workspace.MaxRepos`)、行は 1 つのリポジトリで 50 件まで。1 行の文字列は 4 つの 256 文字で頭打ちなので、出力は最大でもおよそ 100 × 50 × 4 KiB = 20 MiB に収まる。ふつうは数十 KiB。

## 5. `--json` なしの文

```
$ yugao status
api   ⏸ 保留     feat/login  ログインの画面            返事がまだ 2・未解決 1
api   ● あなたの番 fix/typo    誤字を直す
web   版が違います (古い yugao のデータ)。yugao で開くと移せます

あなたの番・保留・失敗 2 件 (エージェント 1・送り出し中 0)。承認は yugao (TUI) で開きます
```

- 行の並びと印の文字は横断の画面 (#15 の design 8.1) と同じ。`repo` のときは先頭のリポジトリの名前の列を出さない。
- 変更がなければ「変更はありません」。

## 6. 組み立て (層)

- `internal/readmodel`: `Status`・`StatusTotals` と、`[]CrossRepo` から `totals` を作る関数。
- `internal/app`: `Status` (ユースケース、読むだけ)。ポートは #15 の `Folders` の `Load` と `Peeker`。`repo` のときは登録の代わりに 1 つの名前を渡す。
- `internal/wire`: `OpenStatus(ctx, dir)`。`Locate` で分け (`wire.Place` は共通ディレクトリを持たないので、`repo` のときは `gitrepo.Locate` の `Common` を使う)、`repo` は共通ディレクトリの `peeker`、`folder` は `workspace.Folder` と `peeker`。GitHub の client・`approvalkey`・`ghsync` を作らない。
- `internal/cli`: `StatusCommand(open StatusOpener)`。`cmd/yugao` がルートに足す。
- `internal/mcpserver`: `get_status` (6a 章)。
- archtest: `wire.OpenStatus` は `internal/store` の書く口 (`Open`・`OpenInRepo`・`OpenExisting`) と `internal/github`・`ghsync`・`approvalkey` を使わない。`internal/cli` は今までどおり `internal/store` を import しない。

## 6a. MCP の道具 `get_status`

利用者の方針 (TUI・CLI・MCP でできることをなるべくそろえる) により、MCP にも読むだけの道具を足す。

- 名前は `get_status`。引数は持たない (`change`・パス・フォルダを受け取らない)。道具は 13 個になり、spec `agent-interface` の「MCP の道具の一覧」を書き換える。
- **範囲はその MCP サーバーが受け持つリポジトリだけ**: `yugao mcp` を起動したリポジトリの共通ディレクトリについて、`repo` のときの読み方 (3 章) をそのまま使う。`mode` は常に `repo`。起動した場所がリポジトリでないフォルダのときは、今までどおり MCP サーバーそのものが動かない (横断の口にしない)。`folders.toml` を読まず、`workspace` を使わない。sandbox のエージェントに、横断で登録したほかのリポジトリの名前・変更・状態を渡さないため。
- 返すのは CLI の `yugao status --json` と同じ型 (`readmodel.Status`、`schema_version` つき) を termsafe の JSON で。今の MCP の道具と同じく 512 KiB の上限の中 (1 つのリポジトリは 50 行までなので、ふつうは数 KiB)。
- MCP サーバーは起動するときに今までどおり store を開いて移す (`wire.Open`) ので、`get_status` のときの store はいつも今の版で、`status` は `ok` か `unreadable` だけになる (`nodata`・`older`・`newer` は CLI でだけ起こる)。
- 何も書かない: 書き込みの回数の上限 (1 時間に 600 回) に数えない。書き手 (`agent:mcp:<名前>`) を使う場所がない。GitHub に問い合わせない (`sync` を含まない名前で、spec の「`sync` を含むのは `sync_reviews` だけ」も守る)。
- store は、MCP サーバーがほかの道具のために開いている書き込みの接続ではなく、CLI と同じ読むだけの開き方 (`OpenReadOnly`) で開く。CLI と MCP で出力を同じにするため (spec「MCP と CLI の出力の形をそろえる」)。
- 組み立て: `internal/mcpserver` は `app.Status` だけを受け取り、`wire` が MCP サーバーのリポジトリの共通ディレクトリで `repo` の `Status` を作って渡す (`wire.OpenStatus` に「リポジトリだけ」の作り方を足す。`mcpserver` には `workspace`・`Folders` を渡さない)。archtest で、`mcpserver` の組み立てが `workspace` を使わないことを確かめる。
- エージェントへの案内 (`next_action`) は持たない。`get_review` の `next_action` は今のまま。
- **CLI との関係 (前提)**: CLI の `yugao status` は、リポジトリでないフォルダでは `folders.toml` に登録したリポジトリを読む (2 章)。エージェントが親のフォルダに移って CLI を動かせば、ほかのリポジトリを読めるように見えるが、CLI は呼んだプロセスの権限で、そのプロセスがもう読めるファイル (`$XDG_CONFIG_HOME/yugao/folders.toml` と各リポジトリの `.git/yugao/yugao.db`) を読むだけで、新しく見えるようになるものはない。sandbox からそれらが見えなければ、CLI も読めない。だから、ほかのリポジトリをエージェントから隠すのは sandbox の役目 (どのフォルダと設定を見せるか) とし、MCP の `get_status` がほかのリポジトリを読まないのは、sandbox の外で動く MCP サーバー (ホストの権限で動かすことがある) から渡さないための守りと位置づける。`docs/mcp.md` と `docs/cli.md` にこの前提を書く。

## 7. 中身を信用しない

各リポジトリの `.git/yugao/yugao.db` は sandbox から書き換えられる前提 (#15 の design 5.1・5.2 と同じ)。

- 開く前後の確かめ (シンボリックリンク・持ち主・権限・ハードリンク・256 MiB・すり替え) は `OpenReadOnly` のまま。
- 文字列は driver の包みと `CrossRowOf` で洗い、出力でもう一度 `termsafe.JSON` を通す。外の画面が HTML に出すときのエスケープは外の画面の役目 (`docs/cli.md` に書く)。
- `folders.toml` は利用者のホストの設定で、#15 の design 3.2 の確かめ (設定のフォルダが開いたフォルダの中にあれば使わない、など) をそのまま使う。

## 8. テスト

- `repo`: store のないリポジトリで動かしても `.git/yugao` ができない。版の古い store を移さない (`user_version` が変わらない、`backups/` ができない)。`--json` の出力が 4 章のキーを持ち、`schema_version` が 1。
- `folder`: 登録した 3 つ (ok・nodata・older) を読み、1 つが読めなくても残りを出す。登録のないフォルダで `repos` が空で終了コード 0。
- 中身を信用しない: 題に制御文字・向きを変える文字、`turn` に知らない値、数に負と巨大な値を入れた store で、出力が洗われる (`?`・0・10,000)。`yugao.db` をシンボリックリンクにした store を読まない。
- 何も書かない: 動かす前後で、各リポジトリの `.git` の下のファイルの一覧と中身 (SQLite が既にある `.git/yugao` の中に作ることのある `-shm`・`-wal` を除く) と `folders.toml` が変わらない。偽の GitHub に何も届かない。
- `totals` の数え方 (`needs_you` が `user`・`held`・`failed` の和、`changes` が `more` を含まない)。
- 約束の固定: 4 章のキーの集合と値の集合の表のテスト。
- 書き手を持たない: `status` の組み立てに `actor` の値が渡らない (archtest か、型で)。
- MCP (`get_status`): `tools/list` が 13 個で、`get_status` の結果が同じリポジトリでの `yugao status --json` とキーも値も同じ (`read_at` を除く)。`folders.toml` にほかのリポジトリを登録した状態でも、結果は MCP サーバーのリポジトリだけで、ほかのリポジトリの名前が出力のどこにも出ない。起動して store ができたあと 700 回呼んでも書き込みの回数の上限に当たらず、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身が変わらず、偽の GitHub に何も届かない。

## 9. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | 対象をどこまでにするか | **起動した場所で決める** (リポジトリの中はそのリポジトリ、フォルダは登録したリポジトリ)。TUI と同じ分かれ道で、Issue の「横断の画面のデータの口」にもなる。読み方は #15 のものをそのまま使うので足す量は少ない | 今のリポジトリだけ (横断はあとで)。横断の spec の「CLI はリポジトリの外で止まる」を変えずに済むが、ダッシュボードはリポジトリごとに呼ぶことになる |
| 2 | MCP の道具にも出すか | **利用者の判断で「出す」**: `get_status` を足す (6a 章)。範囲はその MCP サーバーのリポジトリだけ | (最初のおすすめは「出さない」だった) |
| 3 | JSON の形をどこまで約束するか | **`schema_version` を付け、4 章のキーと値の集合を約束する** (足すのは版を上げずに、消す・変えるは版を上げる) | 約束しない (内部の型のまま、版で変わりうると書く)。外の画面が壊れやすい |
| 4 | 「承認待ち」の数え方 | **`needs_you` = あなたの番 + 保留 + 失敗** (どれも TUI で開いて承認・承認し直す・確かめる必要がある)。それぞれの数も別に出す | あなたの番だけ |
| 5 | `--json` なしの文を出すか | **出す** (5 章、短い一覧)。ほかのコマンドと同じく `--json` は付けたときだけ | `--json` だけ (なしは使い方を出す) |

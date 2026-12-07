# 設計: `approval show` の出力の形と例、テスト

design.md の続き。1 章が約束する JSON の形、2 章が例、3 章が `--json` なしの文と TUI の概要、4 章がテスト。

## 1. JSON の形 (約束する形)

外側:

| キー | 値 |
|---|---|
| `schema_version` | 1 |
| `read_at` | 読んだ時刻 (RFC 3339、UTC) |
| `status` | `ok`・`nodata`・`older`・`newer`・`unreadable` (#30 と同じ集合。`missing` はない) |
| `reason` | `ok` でないときのわけ |
| `change` | `change_id`・`role` (`mine`・`theirs`)・`head`・`base`・`turn`・`state`・`pr_number` (CrossRow と同じ洗い方) |
| `screens` | 画面ごとの配列 (下)。開ける画面がなければ空 |
| `recorded` | 記録された最後の承認 (なければ出さない) |

`screens[]`:

| キー | 値 |
|---|---|
| `kind` | `publish_pr`・`respond_pr`・`merge_pr`・`review_pr` |
| `tui_key` | TUI で開くキー (`P`・`S`・`M`) |
| `opens` | 手元の確かめで開けるか。`false` なら `why_not` (文の配列) だけで、下のキーは出さない |
| `reapprove` | 保留・失敗のあとの承認し直しか。`publish_pr` で真なら `changed` (承認したときから変わったもの。viewer は比べない) |
| `as_of` | 最後に取り込んだときの値を使った画面のとき、その時刻 (1.1 の表) |
| `checked_on_github` | 常に `false` (GitHub の段を通していない) |
| `left_to_tui` | TUI が開くときに GitHub で確かめるもの: `viewer`・`remote_branch`・`reviewer_ids`・`pr_link_signature`・`threads_on_github`・`merge_conditions`・`pending_review` |
| `repo` | 宛先のリポジトリ (`owner/name`) |
| `pr_number` | 宛先の PR (`publish_pr` にはない) |
| `push` | push するときだけ: `remote`・`push_url` (userinfo を伏せる)・`head`・`head_oid`・`base`・`base_ref`・`base_oid`・`estimated` (返信の画面で、GitHub のブランチの代わりに remote 追跡の ref で見積もったとき真)・`commits` (`oid`・`subject`・`unreviewed`)・`more_commits`・`unreviewed`・`push_runs`・`more_push_runs` |
| `push_runs[]` | 設定: `kind`・`name` (URL の userinfo を伏せる)・`has_value`・`scope`・`origin`・`in_repo`・`command`・`usual`。値は出さない (design.md 4.3)。フック: `path`・`size`・`sha256`・`in_repo` |
| `sends` | 送る操作の一覧 (下)。TUI が初めに選ぶもの (`selected`) と選べないもの (`can_send: false`・`why`) を含む |
| `more_items` | 50 を超えて出さなかった項目の数 |
| `hidden_items` | エージェントに見えないので出さなかった項目の数 (design.md 4.1) |
| `warnings` | 画面の注意 (未解決のスレッド・未レビューのコミット・base の先・後ろ、など) |

`sends[]` (1 つの送る操作):

| キー | 値 |
|---|---|
| `op` | 操作の種類 (outbox の `kind` と同じ名前): `push_branch`・`create_pr`・`reply_thread`・`comment_pr`・`resolve_thread`・`request_reviews`・`merge_pr`・`submit_review`・`review_thread`・`review_body`・`pending_review` |
| `label` | 画面のラベル (`a.go:12 (RIGHT)`・`会話`) |
| `text` | 文の項目のとき: `title` (`create_pr` だけ)・`body`・`truncated`・`bytes`・`body_omitted`・`hidden` (GitHub の画面で見えない部分の印、今の `Hidden`) |
| `author`・`author_kind`・`external`・`label_external` | 文の項目のとき必ず (design.md 4.2) |
| `selected`・`can_send`・`why`・`resolve` | 画面の初めの選び (返信・解決・頼む人) |
| `draft` | `create_pr` の draft (画面の初めの値) |
| `task_link` | `create_pr` の本文の末尾に入れる Asana のタスクのリンク (画面に出すものと同じ) |
| `reviewers` | `request_reviews` の名前と出どころ (`agent`・`settings`・`earlier`)。id は GitHub の段で決まるので出さない |
| `event`・`send_mode` | `submit_review` の種類 (`COMMENT` など、画面の初めの値) と送り方 (`submit`・`pending`) |
| `method` | `merge_pr` の方法 (設定の初めの値) |
| `path`・`side`・`start_line`・`line` | `review_thread` の位置 |

`recorded`: `kind`・`approved_at`・`signature_checked` (常に `false`)・`fingerprint` (承認全体、design.md 5 章)・`hidden_ops` (見えないスレッドへの操作の数)・`ops[]` (`op`・`state`・`verify`・`attempts`・`message`・`warning`・`draft`・`reviewers`・`fingerprint`。見えない操作は入れない)。PR の URL は出さない。

### 1.1 欄の出どころ

| 出どころ | 欄 |
|---|---|
| git (手元) | `head_oid`・`base_oid`・`commits`・`push_runs`・`push_url`・`unreviewed`、返信の画面の push の見積もり (`estimated`) |
| store (ローカルで書いたもの) | 題・本文・返信とレビューの下書き・行の位置・頼む人の案・`recorded` |
| store (最後に取り込んだ GitHub の値、`as_of`) | 返信の画面のスレッドの絞り・`can_send`・`can_resolve`・`selected`・解決だけの項目・前に頼んだ人、merge の判定・CI・方法の候補、ほかの人の PR の題・作者・head |
| 設定 (`config.toml`) | 頼む人の候補・送り方 (`send_mode`)・merge の方法の初めの値 |
| GitHub の段 (出さない、`left_to_tui`) | viewer・リポジトリの id・GitHub のブランチ・レビュアーの id・PR の結び付きの署名・スレッドが PR のものか・merge できるか・pending review |

**約束**: `schema_version` が同じあいだは、この章のキーを消さない・名前を変えない・意味と値の集合を変えない。足すことはある (外の画面は知らないキーを無視する)。`omitempty` のキーは値がないときに出ない。キーの一覧は `docs/cli.md` に書き、Go のテストで固定する (4 章)。

## 2. 例

### 2.1 PR を出す前 (`yugao approval show feat/login --json`)

```json
{
  "schema_version": 1,
  "read_at": "2026-12-07T09:30:00Z",
  "status": "ok",
  "change": { "change_id": "c_7Kx2", "role": "mine", "head": "feat/login", "base": "main",
              "turn": "user", "state": "open" },
  "screens": [
    {
      "kind": "publish_pr", "tui_key": "P", "opens": true, "reapprove": false,
      "checked_on_github": false,
      "left_to_tui": ["viewer", "remote_branch", "reviewer_ids"],
      "repo": "octo/api",
      "push": {
        "remote": "origin", "push_url": "git@github.com:octo/api.git",
        "head": "feat/login", "head_oid": "9f2c1e0…", "base": "main",
        "base_ref": "origin/main", "base_oid": "41aa03b…",
        "commits": [
          { "oid": "9f2c1e0…", "subject": "ログインの画面を足す", "unreviewed": false }
        ],
        "unreviewed": 0,
        "push_runs": []
      },
      "sends": [
        { "op": "push_branch", "label": "feat/login → origin" },
        { "op": "create_pr", "label": "PR",
          "text": { "title": "ログインの画面", "body": "## 何を\n…", "truncated": false, "bytes": 812 },
          "author_kind": "unknown", "external": false, "label_external": false,
          "draft": false, "task_link": "https://app.asana.com/0/0/120000000000/f" },
        { "op": "request_reviews", "label": "レビューを頼む",
          "reviewers": [ { "name": "octocat", "source": "agent", "selected": true } ] }
      ],
      "hidden_items": 0,
      "warnings": ["未解決のスレッドが 1 件あります (ローカルにだけ残り、PR には載りません)"]
    }
  ]
}
```

### 2.2 返信が保留になったとき (MCP の `get_approval`、`change: "feat/login"`)

```json
{
  "schema_version": 1, "status": "ok",
  "change": { "change_id": "c_7Kx2", "role": "mine", "turn": "user", "state": "published", "pr_number": 41 },
  "screens": [
    { "kind": "respond_pr", "tui_key": "S", "opens": true, "reapprove": true,
      "checked_on_github": false, "as_of": "2026-12-07T08:55:00Z",
      "left_to_tui": ["viewer", "remote_branch", "pr_link_signature", "threads_on_github"],
      "repo": "octo/api", "pr_number": 41,
      "sends": [
        { "op": "reply_thread", "label": "a.go:12 (octocat)",
          "text": { "body": "直しました (9f2c1e0)", "truncated": false, "bytes": 26 },
          "author": "agent:mcp:claude-code", "author_kind": "agent",
          "external": false, "label_external": true,
          "selected": true, "can_send": true, "resolve": false }
      ],
      "hidden_items": 1, "warnings": [] },
    { "kind": "merge_pr", "tui_key": "M", "opens": false,
      "why_not": ["送り出しが保留になっています。先に S で承認し直すか、捨ててください"] }
  ],
  "recorded": {
    "kind": "respond_pr", "approved_at": "2026-12-07T09:01:00Z",
    "signature_checked": false,
    "fingerprint": "a81f04c3e29b…(64 桁)",
    "hidden_ops": 0,
    "ops": [
      { "op": "reply_thread", "state": "held", "attempts": 0,
        "message": "承認したあとに内容が変わりました",
        "fingerprint": "5b0e7c2d9a41f3e8…(64 桁)" }
    ]
  }
}
```

`label` の `octocat` は渡したスレッドの GitHub の書き手なので `label_external: true`。本文はエージェントの返信なので `external: false`。渡していないスレッドへのユーザーの下書きは `hidden_items` に数えるだけ。

## 3. `--json` なしの文と TUI の概要

```
$ yugao approval show feat/login
feat/login → main (octo/api)  PR #41

S 返信を送る (承認し直す。08:55 に取り込んだ値で)
  返信  a.go:12 (octocat)  [agent:mcp:claude-code]  直しました (9f2c1e0)
  ほかに TUI でだけ見える項目 1 件
M merge  開けません: 送り出しが保留になっています。先に S で承認し直すか、捨ててください

最後の承認 (返信を送る、09:01)  保留 1  指紋 a81f04c3e29b (署名は TUI が確かめます)
承認は yugao (TUI) で開きます。GitHub の値は開くときに確かめ、TUI の画面が正です
```

- 本文は 1 行目だけを 60 字まで。書き手の印は記録から (`[...]`)。
- TUI の概要の送り出しの行に、記録された承認全体の指紋の先頭 12 桁を足す (design.md 7 章の 2):

```
送り出し  返信を送る  ⏸ 保留 1  承認 09:01  指紋 a81f04c3e29b
```

## 4. テスト

- **同じものから作る** (design.md 3.2): 4 つの画面のデータの型の欄を表で分けたテスト。TUI のテストで、同じ手元の段の結果から描いた画面と `ApprovalOf` の出力に、題・本文・返信・ラベル・head・base・push 先が両方出る。手元の段を分けたあとも、今の `Prepare*` のテスト (画面・承認・指紋) が変えずに通る。
- **何も書かない**: 動かす前後で `.git` の下のファイルの一覧と中身 (`-shm`・`-wal` を除く) が変わらない。store のないリポジトリで `.git/yugao` ができない。古い版の store を移さない。偽の GitHub に何も届かず、`gh` も呼ばれない。`approval.key` を読まない (鍵のフォルダを読めない権限にしても動く)。MCP で 700 回呼んでも書き込みの上限に当たらない。
- **見せる範囲**: ユーザーの渡していない下書き・渡していない GitHub のスレッドの文と login が、出力のどこにも出ず、`hidden_items` に数えられる。
- **中身を信用しない**: 本文に制御文字・向きを変える文字、`kind` に知らない値、900 KiB の本文、`<` だけの 4 KiB の本文 50 個、項目 300 を書き込んだ store で、洗われ (`?`)・切られ (`truncated`)・`more_items`・`body_omitted` になり、JSON にした全体が 512 KiB 以下。1 MiB を超える値のある store は `status: unreadable`。`author_kind` は store の列から作られ、本文の「ユーザー:」で変わらない。
- **指紋**: `recorded.ops[].fingerprint` が store の digest と同じで、`recorded.fingerprint` が決めた計算の値。`signature_checked` が常に偽。署名の合わない行を書き足した store でも出力は同じ形で、偽の行が `signature_checked: false` で出る。出力に署名・鍵の値が出ない。承認前の画面には指紋のキーがない。見えないスレッドへの操作は `ops[]` に出ず `hidden_ops` に数える。
- **秘密を出さない**: `http.proxy=http://u:pass@proxy:8080`、pushurl を別にした `remote.origin.url=https://x:ghp_x@github.com/o/r`、`credential.helper=!f(){ echo password=ghp_x; }; f`、`url.https://u:TOKEN@github.com/.insteadOf` を設定したリポジトリで、出力のどこにも `pass`・`ghp_x`・`TOKEN` が出ず、設定の行に値も値の hash も出ない (`has_value` だけ)。
- **refresh を書かない**: 修正コミットを積んだあと (まだ結び付けていない) に動かすと、返信の本文に「直しました (oid)」が TUI と同じく入り、store の結び付けの表は変わらない。
- **入口にならない**: archtest で `internal/cli`・`internal/mcpserver` が `Approve*`・`Prepare*`・GitHub の段を呼ばない。`tools/list` が 15 個で、`get_approval` の結果が同じ変更の `yugao approval show --json` と `read_at` のほかは同じ。
- **約束の固定**: 1 章のキーの集合 (入れ子を含む) と、`status`・`kind`・`op`・`author_kind`・`state` の値の集合の表のテスト。

# 設計: ユーザーの発言と対応案の受け入れを出来事に出す (`user-message-event`)

Issue #263。画面は変わらないので、モックの代わりに行の例を載せる。

## 決めたこと (2026-12-22、Issue #263 の返事)

Q1 はおすすめ、**Q2 は別案** (`plan_accepted` の行を出す。返信案の受け入れは要らない)。

| 番号 | 何を | おすすめ | 別案 | 理由 |
|---|---|---|---|---|
| Q1 | リポジトリの外から本文を読む道 | 今の道を使う: MCP の `list_messages` に行の `repo`・`change` を渡す (`[mcp] repos` で許したもの)。CLI はリポジトリの中で読む | `yugao agent messages --repo <owner/name>` を足す | 起こされたエージェントが自分の作業フォルダで読むなら足りる。見回りが CLI だけで本文まで読むなら別案が要る |
| Q2 | 対応案の受け入れでも出来事を出すか | 出さない (発言だけ) | 別の種類の行を出す | `list_messages` の `wait_sec` は受け入れでも返る。受け入れ後の修正も見回りが起こすなら要る。後から足すと表をもう一度作り直す |

## 1. 行の形

```json
{"v":1,"kind":"user_message","cursor":"e1_a1b2c3d4.3f9a0c1b2d4e.124","at":"2026-12-22T09:00:00Z","repo":"acme/api","change":"add-limiter","number":42,"message":"msg_01J00000000000000000000000","by":"user","refs":{"prj":"prj-a"},"lane":"prj-a","summary":"ユーザーが会話に書きました"}
```

- `message` (新): 発言の id。`list_messages` の `messages[].id` と同じ。`user_message` と `plan_accepted` の行だけにある。
- `by` はいつも `user`。`count` は出さない (1 つの発言で 1 行)。
- **対応案の受け入れ**は `kind` が `plan_accepted`、`summary` が「対応案が受け入れられました」で、ほかの欄は同じ。`message` は受け入れの記録の id (`list_messages` では `kind: "accepted"` か `"edited"`・`proposal_kind: "plan"`)。版は記録の `proposal_version` で分かるので、行には出さない。
- `v`・`cursor`・`at`・`repo`・`change`・`number`・`refs`・`lane`・`summary` はほかの出来事と同じ。
- **`thread` は出さない。** スレッドの中の発言も同じ形で、どのスレッドかは `list_messages` の `messages[].thread` で分かる。行に残すと、後で届かなくなったスレッドの id が見え、「届かないスレッドは無いものと同じ答え」の決まりと合わない。

## 2. いつ出すか

### 2.1 出す・出さない

| 操作 | 行 |
|---|---|
| agent タブの `i`、差分の行を指した発言 | `user_message` |
| スレッドの中の発言 (ローカルの `r`・`i`、GitHub の `i`) | `user_message` |
| 新しい会話のスレッド (差分の行の `c`、全体の `C`) | `user_message` (初めの発言) |
| `@` の頼みごと | `agent_request` だけ (会話に残る発言は種類 `request`) |
| 対応案の受け入れ、直して受け入れ | `plan_accepted` |
| 返信案の受け入れ、直して受け入れ | なし (記録は `accepted`・`edited`) |
| 返信案・対応案を捨てる | なし (記録は `discarded`) |
| エージェントの発言、設定のコマンドの答え (`agent:ask`) | なし |
| 下書き・GitHub への返信・送らないメモ | なし (会話ではない) |

`user_message` の決まりは 1 つ: **ユーザー (`user:*`) が種類 `say` の発言を書いたとき。** 書く所は `Review.Say`・`Review.sayOnThread`・`Review.StartThread` の 3 つ (`StartThread` は `Say` を通らない)。発言と同じ Tx で書くので、発言が断られれば行も残らない。

`plan_accepted` は `Review.AcceptPlan` と `Review.EditPlan` が、受け入れの記録と同じ Tx で書く。案が書き直されていて断られた (`ErrProposalMoved`) ときは残らない。受け入れた案を捨てて次の案を受け入れれば、もう 1 行出る。

### 2.2 agent に渡していないスレッド

- **書く時点では起きない。** 届かないスレッドへのユーザーの発言は、今の `Say` が断る。「見せて書きますか」に `y` のときだけ、見せるのと発言を同じ Tx で書く。だから行の出る発言は、書いた時点で agent に見える。
- **後で届かなくなったとき**は、行は残り、`list_messages` はその発言を `hidden` に数える。行で分かるのは、その時刻に話したことと id だけで、中身もスレッドも分からない。受け手は、id が見つからなければ飛ばす。

### 2.3 レーン

今の `say` はレーンを付けないので、レーンの無い変更にレーン付きの TUI から話すと、行に `lane` が無く、見回りは誰を起こすか決められない。`@` の頼みごとと同じく、変更のレーンが空のときだけ TUI のレーンを同じ Tx で付ける。渡すのは TUI だけで、ユーザーでない書き手の `Lane` は `Show` と同じく断る。付いたレーンは承認待ちの `lane:` の絞りにも効く。対応案の受け入れでも同じに付ける (付けないと、修正を始める相手を決められない)。

## 3. 行から本文まで

`after` は「その id より後」を返すので、**行の `message` をそのまま `after` に渡すと、その発言は返らない。**

1. 見回りは `yugao events` をリポジトリの外で読み (登録したすべて)、行の `repo`・`change`・`lane` で起こす相手を決める。作業フォルダは要らない。
2. 起こされたエージェントは、前に読んだ最後の id を `after` に渡して読む。`more: true` なら続きを読む。見回りが覚えるなら、その変更の 1 つ前の行の `message` でもよい (ユーザーの発言は上限で消えない)。
3. 渡す id が無いか、消えていて断られたら (エージェントの古い発言は上限で消える) `after: "start"`。**省かない**: 待つ呼び方 (`wait_sec`・`--wait`) で省くと「今から」になり、起こされた発言が返らない。

| 読む所 | 道 |
|---|---|
| リポジトリの中 | `yugao agent messages <change> --after <id> --json`、MCP の `list_messages` |
| 外 (MCP) | `list_messages` に `repo`・`change` (`[mcp] repos` で許したもの。bare の登録はその枝の worktree が要る) |
| 外 (CLI) | 無い (Q1)。行の出たリポジトリの場所だけを引いて、そこで読む |

Issue の「作業フォルダも探すことになる」は、気づくまでは要らなくなり、本文も MCP なら要らない。

### 3.1 受け入れた案を読む

- 記録の本文は**受け入れる前の** agent の文。直して受け入れた (`edited`) ときは、ユーザーの直した文と違う。
- 直すときに従う文は、今の案: 記録の `thread` を `get_thread` に渡した `plan`、または `list_drafts` の `kind: "plan"` (`proposal: "accepted"`)。
- 読んだときに案が無いか `accepted` でなければ、そのあとユーザーが捨てている。修正を始めない。

## 4. store

種類は CHECK の値だけなので、表 `events` を作り直す (マイグレーション 28。`pr-followup` より先に入れる)。

- `kind` に `user_message` と `plan_accepted`、列 `message TEXT CHECK (message IS NULL OR (length(message) <= 64 AND substr(message,1,4) = 'msg_'))` を足す。
- 手順は 26 と同じ (列を名指しして写し、`sqlite_sequence` を引き継ぐ)。`seq` と epoch が変わらず、前のカーソルが使える。
- `ValidEvent`: `user_message` と `plan_accepted` は `message` が正しい id・`by` が `user`・ほかの欄は空。ほかの種類の `message` は空。合わない行は今と同じく読まない。
- **`pr-followup` の段 4** も `events` を作り直す (`merged`)。後に入る方が、先に入った種類と列を引き継ぐ。

## 5. 影響

- **行の読み手**: `v` は 1 のまま、知らない種類の行が増える。`kind` で選ぶ読み手は変わらない。「知らない `kind` は飛ばし、`cursor` は残す」を文書に書く。`list_events` の `wait_sec` は発言でも返る。
- **古い版の yugao**: 版の違う store は今と同じく読まない。動かしたままの `events --follow` と `yugao mcp` は、上げたら起動し直す。新しい版の `events` も、store が移るまで (TUI で開くなど) そのリポジトリを読まないが、位置は運ぶので取りこぼさない。
- **上限 10,000 行**: 増えるのは人が打つ分だけ (1 日 100 件で 100 日分)。上限は変えない。エージェントの発言では書かないので、発言をくり返して古い行を押し出すことはできない。

## 6. テスト

- 2.1 の表の各行。`@` は `agent_request` の 1 行だけ。CLI と MCP で同じ形。行と表に本文・パス・スレッドの id が無い。
- 断られた発言 (閉じた変更・届かないスレッド・下書きあり・2,000 件の上限) では行もレーンも残らない。見せて書くと 1 行で、`thread_handed` は出ない。
- 前の行の `message` を `after` に渡すと、次の発言が読める。起こされた後に `after: "start"` と `wait_sec` で呼ぶと、その発言がすぐ返る。
- レーン: 空なら付く・あれば変わらない・レーンの無い TUI では付かない・エージェントの `Lane` は断る。
- 対応案: `a` と `e` で `plan_accepted` が 1 行ずつ、`message` は記録の id。`user_message` は出ない。返信案の受け入れ・捨てる・版が動いて断られた受け入れでは出ない。`e` のあと `get_thread` の `plan` がユーザーの文。レーンの付き方は発言と同じ。
- 27 の store を上げる: 行・`seq`・次の `seq`・epoch が同じ。形の違う `message` を断る。

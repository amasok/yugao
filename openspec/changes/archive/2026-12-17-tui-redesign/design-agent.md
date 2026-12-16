# 設計: agent の会話・提案・頼みごと (R3-5・R5・R8・R8-2)・`@f` の worktree

全体は design.md (store は 5 章、CLI と MCP は 6 章、守りは 7.3・7.4、決めることは 8 章)。

大前提: agent は store に「会話」「提案」「頼みごとの結果」を置けるだけ。受け入れ・承認・送信・push は人だけ。

## 1. 会話

### 1.1 持ち方

- `agent_messages` に、変更ごとに時刻の順で持つ。書き手は入り口が決める (人 `user:tui`、agent `agent:mcp:<名前>`・`agent:cli`、設定のコマンドの答え `agent:ask`)。
- 行を指す発言は `path`・`line` (差分の中の行だけ。`anchor` で確かめる)。
- 頼みごと (3 章) の発言は `request_id` で結ぶ。頼んだことと一言は、会話の頭に人の発言として残る。
- 会話は GitHub に送らない (送る前の確認の「送らないもの」に数だけ出す)。

### 1.2 agent のタブ (R3-5)

```
 agent との会話 (claude-code ・ MCP)                  │ 提案 (3 ・ 受け入れ待ち 1)
 あなた 10:00  @v PR 全体のレビュー                     │ ▸ 1 limiter.go:40 上限の 5 は config…  ✓ 受け入れた
   一言「store が落ちたときを重く見て」                 │ ▸ 2 limiter_test.go 境目のテスト…      ✗ 捨てた
 ◆ agent 10:03  4 点を見ました。一番重いのは…          │ ▶ 3 limiter.go:30-32 止める側に倒し…  受け入れ待ち
   limiter.go:30 を指す                                │ ▸ 案 レビュー全体のコメント          受け入れ待ち
 あなた 10:05  2 は要らないです                         │ ▸ 種類の案 COMMENT
 ◆ agent 10:05  分かりました。提案 2 を取り下げます。   │ ── 選んだ提案 ── limiter.go:30-32
 ▏ (i で書く)                                          │  store のエラーのときは止める側 (false) に…
 i 聞く  a 受け入れる  e 直す  x 捨てる  d 差分のその行へ  m 原文  ]/[ 次・前の提案
```

- 左は会話、右は提案の一覧と選んだ提案の全文と指す行。
- `i` で聞く (入力欄)。送り先は決めること 1 (A なら store に置き、MCP の agent が `list_messages`・`wait_for_request` で読む。B なら今の `agentask` を動かし、答えを `agent:ask` の発言として残す)。`agent:ask` の答えは、渡していない他者の文を含みうるので、MCP・CLI の `list_messages` には出さない (TUI にだけ出す)。
- 今の相談 (`A` の `askView`) は、この会話に置き換える。答えは閉じても残る。

### 1.3 差分の横の欄 (R5)

- 差分のタブの `A` で、差分の右に会話の欄を出す (幅 120 未満では下)。中身は agent のタブと同じ会話で、今見ているファイルの発言と提案を先に出す。
- agent が行を指した発言と提案は、差分の中でその行を紫の地にする。
- `i` で聞くと、今の行 (か範囲) を指した発言になる。`a`・`e`・`x` は提案に効く。

## 2. 提案

| 提案 | 置き場所 | 置く道具 |
|---|---|---|
| 行のコメント・スレッドへの返事 | `gh_replies` (`written_by = agent:…`、`picked = 0`) | 今の `draft_reply` (`path`・`line` あり / なし) |
| レビュー全体のコメント | 会話のスレッドの `gh_replies` | 今の `draft_reply` (会話のスレッド) と、`propose_review` の `body` (足す) |
| レビューの種類・送り方 | `review_proposals` (今のまま。APPROVE は初めの値にしない) | 今の `propose_review` |
| 修正 (`@f`) | `agent_requests.result_oid` と worktree | `finish_request` (5 章) |

- 受け入れ待ち = agent が書き、`accepted_at` が無い。人がそのスレッドで `r` を押すと、`e` と同じく直して受け入れることになる。
- `a` 受け入れる: `accepted_at` を今にし、`picked = 1`。書き手の記録 (`written_by`) は agent のまま残し、画面では「◆ agent → あなた」と出す。
- `e` 直す: 入力欄で直して保存すると受け入れたことにし、`written_by` を人に替える (前の書き手は会話に「提案を直して受け入れた」として残す)。
- `x` 捨てる: 文を会話 (`agent_messages` の `kind = discarded`) に写してから `gh_replies` の行を消す (スレッドの下書きの枠を空ける。design-store.md 3 章)。承認待ちには「捨てた」として会話から出し、送る前の確認には出さない。
- 今の決まり (agent はユーザーの下書きを置き換えない、agent が書き換えると選びを外す) はそのまま。受け入れたあとに agent が書き換えようとすると「受け入れた下書きは書き換えられません」で断る。

## 3. agent に頼む (R8、`@`)

```
 ┌ agent に頼む ・ acme/api #61 (あなたの PR) ・ 頼む先 claude-code (MCP) ──────────┐
 │ 何を頼むか                                                                     │
 │ ▶ (●) r 返信案を作る     未返信 2 ・ 新しい返事 1                               │
 │   ( ) f 指摘を直す       変更を求む 2 (bob) ・ worktree の中で直す               │
 │ 対象のスレッド (space で入れる / 外す)                                         │
 │   [✓] webhook/sender.go:42       bob  !自分の返事待ち                           │
 │   [ ] webhook/sender.go:57       carol …相手の返事待ち                          │
 │ 一言 (なくてもよい)                                                            │
 │ ┌──────────────────────────────────────────────────────────────────────┐    │
 │ │ 上限は 5 分で入れた、と答えて。▏                                        │    │
 │ └──────────────────────────────────────────────────────────────────────┘    │
 │ 結果は 4 承認待ちと agent のタブに出ます。agent は GitHub に送れません。          │
 │ ctrl+s 頼む   esc やめる                                                       │
 └────────────────────────────────────────────────────────────────────────────────┘
```

- `@` で開く。`@r`・`@f`・`@v` は操作を選んだ状態で開く。出す操作は PR で変える: 自分の PR は `r`・`f`、他人の PR は `v`。PR の前の自分の変更では出さない (今の「渡す」を使う)。
- 対象のスレッド: `r`・`f` は初めに「自分の返事待ち」と「変更を求む」のスレッドを入れる。`v` は対象なし (PR 全体)。
- 一言は 2 KiB まで。`ctrl+s` で `agent_requests` に `queued` で積み、会話に人の発言として残す。
- 対象のスレッドは、今の「渡す」と同じく agent に見せる印 (`agent_visible`) を付ける。今の決まり「エージェントに見せる他者の文はユーザーが渡したものだけ」を守る。`v` は PR の説明と差分と、GitHub のスレッドのうち渡したものだけを見せる。
- 1 つの変更に開いた頼みごと (`queued`・`taken`) は 3 つまで。同じ種類が開いていれば「前に頼んだものが終わっていません (c で取り消す)」と出す。
- `@f` は頼んだときに worktree を作る (5 章)。作れなければ頼まない。

### 3.1 agent の側 (MCP の道具)

| 道具 | 入力 | すること |
|---|---|---|
| `wait_for_request` | `timeout` (秒、600 まで) | `queued` の頼みごとが来るまで待ち、一覧 (id・種類・PR・一言・対象のスレッドの数) を返す |
| `take_request` | `request` | `queued` のときだけ `taken` にし (2 つの agent が同時に呼んでも 1 つだけが受け取る)、材料 (一言・対象のスレッドと渡したコメント・`@f` は worktree のパスとブランチ・頼んだときの head) を返す |
| `finish_request` | `request`・`result` (`done`・`failed`・`withdraw`)・`note` (4 KiB)・`commit` (`@f` だけ) | 受け取った書き手だけが、`taken` のときだけ終わったことを書く (`withdraw` は `withdrawn`、取り消したあとは断る)。`@f` は 5.2 の確かめをしてから `result_oid` に書く |
| `post_message` | `change`・`body`・`path`・`line`・`request` | 会話に発言する |
| `list_messages` | `change`・`after` | 会話を読む (渡していない他者の文は含まない) |
| `list_drafts` | `change` | 下書きと提案と状態を読む |

- 返信案・レビューの提案は、今の `draft_reply`・`propose_review` で置き、`request` を付けると `gh_replies.request_id` に結ぶ (引数 `request` を足す)。
- CLI は同じものを `yugao agent wait|requests|take|finish|messages|say` と `yugao draft list` で出す (書き手 `agent:cli`。`agent wait` は `wait_for_request` と同じ待ち方で、終了コードは `review wait` と同じ)。

## 4. 承認待ち (R8-2、ダッシュボードの 4)

```
 agent に頼んだことの結果。どれも store の中だけにあり、まだ GitHub には何も送っていない。
 ── ◆ 返信案 acme/api #61 ・ 10:20 ・ 一言「上限は 5 分で…」 ・ 終わった ・ スレッド 2 ──
  ▶ webhook/sender.go:42 bob「backoff の上限がありません…」
    ┃ ✎ 返信案 上限を 5 分にしました (a1c9e02)…                受け入れ待ち
 ── ◆ 修正 acme/api #61 ・ 10:22 ・ .worktrees/yugao-fix-acme-api-61 ・ まだ push していない ・ +15 −2 ──
    コミットの案 a1c9e02 Cap webhook retry backoff ・ テスト: agent の申告「通った」  受け入れ待ち
 ── ◆ レビュー acme/api #52 (alice) ・ 10:00 ・ 行の提案 3 ・ 種類の案 COMMENT ──
    ▸ 提案 3 limiter.go:30-32 store のエラーのときは…           受け入れ待ち
 ── 送り出し acme/web #318 ・ 承認待ち (今の approval list の行) ──
 j/k 選ぶ  }/{ 次・前の頼んだこと  a 受け入れる  e 直す  x 捨てる  enter PR のその場所へ  S 送る前の確認
```

- 頼みごとごとに段を作り、中に結果を並べる。段の状態: 待っている (`queued`)・agent が作業中 (`taken`)・終わった・できなかった (`failed`、agent の `note`)・取り下げた (`withdrawn`)・取り消した (`canceled`)。
- `taken` のまま 30 分動きがなければ「止まっているかもしれません (c で取り消す)」と出す。取り消すと `canceled` にし、`@f` の worktree は残す (消すのは `x`)。
- 今の承認待ちの一覧 (`approval list` の行) も同じセクションの下に並べ、`enter` で今の確認の画面を開く。
- `a`・`e`・`x` は 2 章と同じ。修正の `a` は「受け入れた」の印を付けるだけ (push は送る前の確認で)。修正の `e` は一言を足して `@f` を頼み直す。

## 5. `@f` の worktree

### 5.1 作る

1. 対象: 自分の PR (`mine` の `published`) で、PR の head のリポジトリがこのリポジトリと同じ (`changes.head_repo` が空か同じ)。fork なら「fork の PR は直せません」。
2. 場所: `<メインの作業ツリー>/.worktrees/yugao-fix-<owner>-<name>-<PR 番号>` (`owner`・`name` は `repo_meta` の値を `[a-z0-9-]` に直したもの)。bare の形の登録では、登録の worktree の置き場所 (`Places`) の先頭 (ほかのリポジトリと共有していてもぶつからないよう、名前にリポジトリを入れる)。ブランチは `yugao/fix-<PR 番号>`。このブランチは「PR 予定」(セクション 3) に出さない (`yugao/fix-` で始まるブランチを PR 予定の読みから外す)、始まりは PR の今の head の oid (手元に無ければ取り込みを先に勧めて断る)。
3. 作り方 (`gitrepo.AddFixWorktree`、新): `git worktree add -b <ブランチ> <場所> <oid>` を、`core.hooksPath` を空の一時フォルダにして動かす。global・system・リポジトリ (`.git/config`)・`config.worktree` の設定のどこかに、外のコマンドを動かす設定 (`filter.*.smudge`・`filter.*.process`・`core.fsmonitor` など。早送りの `ffConfig` と同じ表と範囲。`git lfs install` で global に入る `filter.lfs.*` も含む) があれば作らずに断る。`.gitattributes` の filter は、設定に filter が無ければ動かない。
4. 既に場所があるとき: yugao が作ったもの (`agent_requests.worktree` に記録があり、`.git` のファイルの gitdir がこのリポジトリの `worktrees/<worktree のフォルダ名>` で、シンボリックリンクでない) なら使い回す。違えば断る。ブランチ `yugao/fix-<PR>` が別の oid を指していれば、頼み直しのときだけ使い回し、そうでなければ断る。
5. 記録: `agent_requests.worktree` (絶対パス) と `head_oid`。
6. `.worktrees/` が利用者の `.gitignore` に無ければ、頼む画面に「.worktrees/ を .gitignore に足してください (git add -A で巻き込みます)」と出す (足すのは利用者)。

### 5.2 agent が終えたとき (`finish_request` の `commit`)

yugao が確かめてから `result_oid` に書く。確かめられなければ `failed` にし、わけを会話に残す。

- `commit` がブランチ `yugao/fix-<PR>` の先と同じ。
- `head_oid` (頼んだときの head) の子孫で、間のコミットは 20 まで。
- 差分 (`head_oid..commit`) は 200 ファイル・2 MiB まで。git のオブジェクトを読むだけ (作業ツリーを信用しない)。
- worktree に書きかけがあれば、受け入れのときに「書きかけがあります (コミットしたものだけを使います)」と出す。確かめの `git status --porcelain` は worktree で動かすので、その前に毎回 5.1 の 3 の設定の確かめをし直し、合わなければ動かさずに「worktree の設定が変わりました」と出す。

### 5.3 受け入れて push する

- 承認待ちで `a` (受け入れる) すると、送る前の確認 (R6-1c) に push の行が出る。
- push の前に、もう一度 5.2 を確かめ、PR の head が `head_oid` から動いていないことを GitHub から読み直して確かめる (動いていれば「PR が先に進みました。@f を頼み直してください」で止める)。
- push は今の `push_branch`: 承認した oid を、`refs/heads/<PR の head のブランチ>` へ fast-forward だけで。force はしない。push のときに動くもの (pre-push のフックなど) を見せて承認に含める今の決まり (`PushRuns`) もそのまま。
- 送ったあと、worktree とブランチは残す (次の `@f` で使い回す)。`x` で捨てると、5.1 の 4 の確かめのあとでディレクトリを yugao が消し (シンボリックリンクをたどらない)、`core.hooksPath` を空のフォルダにし、共通ディレクトリの設定を 5.1 の 3 と同じ表で確かめてから、メインの共通ディレクトリで `git worktree prune` とブランチの削除をする (worktree の中で git を動かさない)。

### 5.4 ⚠ の印 (確認の画面の先頭に出す)

`.github/` の下・`.gitmodules`・`.gitattributes`・`.gitignore` の変更、シンボリックリンクの追加・変更、実行の印の変化、2 進のファイル、1 ファイル 1 MiB 超。どれも止めはせず、確認の画面に理由と一緒に先頭に出す。

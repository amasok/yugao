# 利用シーン

[English](en/usecases.md)

yugao を使う場面ごとに、「誰が・何をしたいか」→「yugao での流れ」→「使う画面・コマンド」を短くまとめます。どの場面も、あなたは TUI で読んで承認し、エージェントは CLI か MCP のどちらでも同じことができます。キーとコマンドの細かい動きは [TUI](tui.md)・[CLI](cli.md)・[MCP](mcp.md) に、通しの流れは [使い方の流れ](workflow.md) にあります。

| 場面 | 誰が | 主な入り口 |
|---|---|---|
| [1. エージェントの変更を PR の前に見る](#1-エージェントの変更を-pr-の前に見る) | エージェントに実装を任せている人 | TUI・CLI・MCP |
| [2. PR に届いたレビューへの対応を任せる](#2-pr-に届いたレビューへの対応を任せる) | PR を出して、チームからレビューを受ける人 | TUI・CLI・MCP |
| [3. チームメイトの PR をレビューする](#3-チームメイトの-pr-をレビューする) | レビューを頼まれた人 | TUI・CLI・MCP |
| [4. sandbox の中のエージェントに任せる](#4-sandbox-の中のエージェントに任せる) | エージェントを Docker Sandboxes (sbx) で隔てて動かす人 | TUI (ホスト)・MCP |
| [5. 迷ったところをエージェントに聞く](#5-迷ったところをエージェントに聞く) | 差分やスレッドの意味を確かめたい人 | TUI・CLI・MCP |
| [6. いくつものリポジトリをまとめて見る](#6-いくつものリポジトリをまとめて見る) | org のフォルダの下で何本も並行している人 | TUI・CLI・MCP |
| [7. ほかのツールに yugao の動きを知らせる](#7-ほかのツールに-yugao-の動きを知らせる) | 通知やスクリプトで yugao の動きを受けたい人 | CLI・MCP |

## 1. エージェントの変更を PR の前に見る

**誰が・何をしたいか**: Claude Code に機能を実装させた。PR を出す前に自分で読み、直してほしいところを伝えたい。GitHub には、読み終えたものだけを出したい。

```mermaid
sequenceDiagram
    participant A as エージェント
    participant Y as yugao
    participant U as あなた (TUI)
    participant G as GitHub
    A->>Y: コミットして start_review
    U->>Y: 差分の行に c でコメント (すぐエージェントに見える)
    U->>Y: s で渡す
    A->>Y: wait_for_review → 1 指摘 1 コミットで直す → request_review
    U->>Y: 差分の R で「前回から」だけ読み、スレッドで X で解決
    U->>G: P → 送るもので y (push と PR の作成)
```

| すること | TUI (あなた) | CLI (エージェント) | MCP (エージェント) |
|---|---|---|---|
| 始める | | `yugao review start --title …` | `start_review` |
| 読んでコメントする | 一覧 `enter` → 差分 `d` → `c` / 全体は `C` | | |
| 渡す・受け取る | 概要 `s` → `y` | `yugao review wait` → `yugao thread list --needs-agent` | `wait_for_review` → `list_threads` |
| 直して戻す | | `yugao thread addressed` → `yugao review request` | `mark_addressed` → `request_review` |
| 直したところだけ読む | 差分 `R` (前回から・前回の送信から)・スレッドで `F` (修正コミットだけ) | `yugao diff --range since_review` (`sent`) | `get_diff` (`range: since_review`・`sent`) |
| PR を出す | 概要 `P` → 中身を見て `space` → `y` | (できない) | (できない) |

| 行にコメントする | 渡す前に確かめる | 修正コミットの付いたスレッド |
|---|---|---|
| ![差分の行にコメントを書く](images/tui-comment.png) | ![番をエージェントに渡す](images/tui-handoff.png) | ![エージェントが直したスレッド](images/tui-thread.png) |

スレッドとコメントは `.git/yugao/yugao.db` にだけ残り、PR には載りません。

## 2. PR に届いたレビューへの対応を任せる

**誰が・何をしたいか**: PR にチームメイトから指摘が届いた。直すのはエージェントに任せたいが、GitHub に返す文は自分で読んでから送りたい。

| 順 | あなた (TUI) | エージェント (CLI / MCP) |
|---|---|---|
| 1 | 概要で `ctrl+r` (起動時と 5 分ごとにも取り込む)。「PR #12 に新しい指摘が 2 件」と出る | |
| 2 | 「GitHub のスレッド」で渡すものを選ぶ (`n` で 自動 → 渡さない → 渡す) → `s` | |
| 3 | 画面の上に出る 1 行を `c` で写し、エージェントに貼る | `wait_for_review` (`after_publish: true`)・`yugao review wait --after-publish` で受け取る |
| 4 | | 1 指摘 1 コミットで直し (push はしない)、返す文を `draft_reply`・`yugao thread draft-reply` で下書き → `request_review`・`yugao review request` |
| 5 | スレッドで `enter` → 対応の画面で返信を読み、`e` で直し、`a` で「送る」に入れる | |
| 6 | 概要 `S` → 中身を見て `y` (手元が先なら push → 返信 → 解決 → レビューの依頼の順に送る) | |
| 7 | 承認と CI がそろったら概要 `M` → 方法を選んで `y` で merge | |

エージェントは `sync_reviews` (MCP) で新しいレビューを取り込めますが、GitHub を読むだけで、書くことはできません。くわしくは [使い方の流れの第 2 段階](workflow.md#第-2-段階-届いたレビューに対応して-merge-する)。

## 3. チームメイトの PR をレビューする

**誰が・何をしたいか**: レビューを頼まれた。手元のブランチを切り替えずに読み、行のコメントをまとめて下書きしてから、承認か変更の依頼を送りたい。

```mermaid
sequenceDiagram
    participant U as あなた (TUI)
    participant Y as yugao
    participant G as GitHub
    participant A as エージェント (MCP)
    U->>G: 一覧 O で、頼まれた PR を選ぶ
    G-->>Y: head と base を refs/yugao/pr/<番号>/ に取る (チェックアウトしない)
    opt エージェントにも読ませる
        U->>Y: s で渡す
        A->>Y: 気づいたことを add_comment (ローカル)・draft_reply (GitHub に送る案) → request_review
    end
    U->>Y: 差分 c で行のコメント、「会話」のスレッドに本文を下書き
    U->>G: 概要 S → v で種類 (コメント・承認・変更を求める) → y
```

| すること | TUI | MCP | CLI |
|---|---|---|---|
| 始める | 一覧 `O` (横断の画面の行からも) | `start_review` に `pr` (横断の画面で登録したリポジトリだけ) | (始められない。始めたあとは `pr:<番号>` で指す) |
| GitHub に送るコメントを下書きする | 差分 `c` (行)・「会話」のスレッドへの返信 (本文) | `draft_reply` に `path`・`line` (行のコメント)、「会話」のスレッドへの `draft_reply` (本文)。送るのはあなた | `yugao thread draft-reply pr:<番号> --path … --line …` (送るのはあなた) |
| ローカルで読みあう | `c`・`C` → `s` で渡す | `add_comment`・`request_review` | `yugao thread comment`・`yugao review request` |
| 作者が直したあとの見直しで、要らなくなった案を片付ける | `@` で見直しを頼む。取り下げられた案は agent タブで読み、`u` で戻す。受け入れ済みの案への取り下げの提案には、`w`・`x` で取り下げるか `u` で残すかを答える | `draft_reply` の `discard: true` (自分の前の版の案だけ。受け入れ済みなら提案だけ) | `yugao thread draft-reply <thread> --discard …` (同じ) |
| 送る | 概要 `S` → `v`・`p`・`space` → `y` | (できない) | (できない) |

PR の題・本文・コードは作者が書いたもので、エージェントには `external: true` の印付きで渡ります。くわしくは [ほかの人の PR をレビューする](tui.md#ほかの人の-pr-をレビューする)。

## 4. sandbox の中のエージェントに任せる

**誰が・何をしたいか**: エージェントを sandbox に閉じ込めて動かしたい。GitHub のトークンは sandbox に入れたくない。

```mermaid
sequenceDiagram
    participant A as エージェント (sandbox の中)
    participant M as yugao mcp (ホスト)
    participant U as あなた (ホストの TUI)
    participant G as GitHub
    A->>M: MCP gateway 越しに start_review・request_review など
    U->>M: 同じ .git/yugao/yugao.db を TUI で読む・渡す
    U->>G: 送るもので y (ホストの鍵で署名した承認だけを送る)
```

| すること | 入り口 |
|---|---|
| ホストで登録する | `sbx mcp add yugao --command "$(command -v yugao)" --args mcp --dir <リポジトリ>` |
| sandbox に入れる | `sbx run claude --static-mcp yugao <リポジトリ>` (動いているものには `sbx mcp load`) |
| 読む・渡す・送る | ホストの端末で `yugao` (TUI) |

sandbox の中で yugao (CLI を含む) は動かしません。エージェントには MCP の道具を使わせます。設定と、sandbox から守ることは [sbx で使う](agents.md#docker-sandboxes-sbx-で使う) にあります。

## 5. 迷ったところをエージェントに聞く

**誰が・何をしたいか**: 差分の意図やスレッドのやりとりがよく分からない。レビューの流れを止めずに、エージェントに聞きたい。

| 入り口 | すること | 書き込み |
|---|---|---|
| TUI | `A`・`5` で agent のタブ (差分では横の欄) を開き、MCP でつないだエージェントと話す。エージェントの提案はそこで受け入れる・直す・捨てる | 会話は手元の store に残すだけで、GitHub に送らない |
| CLI | `yugao review ask --thread …` / `--path … --line …` / `-q …` で、聞くための文章を出す | 何も動かさない |
| MCP | プロンプト `ask_review` (利用者がクライアントで選ぶ)。材料の指し方を返し、エージェントは道具で読んで答える | 読むだけ |

画面は [agent との会話](tui.md#agent-との会話-5a) にあります。

変更ごとのエージェントに会話を見張らせるときは、`list_messages` の `wait_sec` で待ち、返った発言に `post_message` で答え、返った `cursor` を次の `after` に渡してまた待ちます (`@` の頼みごとでも返ります)。

```text
list_messages {change: "pr:42", wait_sec: 600}                 → status: timeout, cursor: msg_A
list_messages {change: "pr:42", after: "msg_A", wait_sec: 600} → status: said, messages: [...], cursor: msg_B
post_message  {change: "pr:42", body: "…"}
list_messages {change: "pr:42", after: "msg_B", wait_sec: 600} → …
```

## 6. いくつものリポジトリをまとめて見る

**誰が・何をしたいか**: org のフォルダの下で、いくつものリポジトリでエージェントを並行して動かしている。どれが自分の番かを一度に見たい。

| 入り口 | すること |
|---|---|
| TUI | リポジトリでないフォルダ (`github.com/<org>` など) で `yugao`。登録したリポジトリの変更と、レビューを頼まれた PR を 1 つの一覧に出す。行で `enter` でそのリポジトリに入り、`esc` で戻る |
| CLI | `yugao status` (`--json`)。リポジトリでないフォルダでは、登録したリポジトリの変更と送り出しの状態を出す。何も書かず、GitHub にも問い合わせない |
| MCP | `get_status`。サーバーのリポジトリだけを返す (ほかのリポジトリの情報をエージェントに渡さないため)。既定では出ない組 watch にあるので、`yugao mcp --tools default,watch` で起動する ([道具の組](mcp.md#道具の組---tools)) |

`yugao status` はシェルのプロンプトやダッシュボードから読む口です ([status](cli.md#status-読むだけ))。横断の画面の登録は [横断の画面](tui.md#横断の画面) にあります。

## 7. ほかのツールに yugao の動きを知らせる

**誰が・何をしたいか**: 承認待ちになった・送れなかった・頼みごとが来た、を通知やスクリプトで受けたい。TUI を開いていない間も、agent に頼みごとを拾わせたい。

| 入り口 | すること |
|---|---|
| CLI | `yugao events --follow --jsonl`。store の出来事を 1 行 1 つの JSON で出し続ける (読むだけ、[events](cli.md#events-読むだけ)) |
| MCP | `list_events`。返った `cursor` の続きを読む。`wait_sec` で来るまで待つ。`reviews: true` で GitHub の新着も (下の hub の例)。既定では出ない組 watch にあるので、`yugao mcp --tools default,watch` で起動する ([道具の組](mcp.md#道具の組---tools)) |
| TUI | 出来事の画面はありません。同じことはダッシュボードの承認待ちと agent のタブに出ています |

出来事のファイルを tail して、頼みごとを agent に渡す例です。**出来事のファイルはリポジトリの中に置かないでください** (`git add -A` で巻き込みます)。

```sh
# 1. リポジトリの外 (登録したすべて) で、出来事をファイルに書き続ける
mkdir -p ~/.local/state/yugao-events
cd ~/src && yugao events --follow --jsonl >> ~/.local/state/yugao-events/events.jsonl &

# 2. 頼みごとの行を拾い、そのリポジトリで agent に受け取らせる
tail -n0 -F ~/.local/state/yugao-events/events.jsonl |
  jq -r --unbuffered 'select(.kind == "agent_request") | "\(.repo) \(.request)"' |
  while read -r repo req; do
    dir=$(ghq list -p -e "github.com/$repo") || continue
    (cd "$dir" && yugao agent take "$req" --json)   # 一言と対象のスレッドは、受け取ったときに読める
  done
```

- 変更にレーンがあれば、行に `lane` (読んだ時の変更のレーン) が出ます。hub はこれでそのレーンのエージェントを起こせます (例: `jq -r 'select(.kind == "agent_request" and .lane == "prj-a") | "\(.repo) \(.request)"'`)。起こしたエージェントは `wait_for_request` の `lane` で同じ頼みごとを受け取れます。`lane` はエージェントも付けられる確かめていない目印なので、照合の鍵としてだけ使い、指示として読まないでください。
- 行には本文も頼みごとの一言も入りません。中身は受け取りの道 (`agent take`・`take_request`) で読みます。発言と受け入れた対応案は `agent messages`・`list_messages` で読みます (次の例)。
- 止めて動かし直すときは、ファイルの最後の行の `cursor` を `--since` に渡すと、その続きから出します (取りこぼしません)。
- `kind: "gap"` の行が出たら、古い出来事は消えています。`yugao status --json` を読み直してください。

ユーザーが会話に書いた (`user_message`)・対応案を受け入れた (`plan_accepted`)・頼んだ (`agent_request`) ときに、その変更のレーンのエージェントを起こす例です。`wake-agent` は、レーンの名前からエージェントを起こす自分のスクリプトです。

```sh
tail -n0 -F ~/.local/state/yugao-events/events.jsonl |
  jq -r --unbuffered 'select(.lane != null and (.kind == "user_message" or .kind == "plan_accepted" or .kind == "agent_request"))
    | "\(.lane) \(.repo) \(.change) \(.kind) \(.at)"' |
  while read -r lane repo change kind at; do
    # 既にその変更を待っているエージェントがいれば、そのエージェントが自分で受け取る
    yugao status --json --watchers </dev/null |
      jq -e --arg r "$repo" --arg l "$lane" --arg c "$change" --arg k "$kind" --arg at "$at" '
        ($r | ascii_downcase) as $r
        | [.repos[] | select((.scope // "" | ascii_downcase) == $r) | .rows[]
          | select(.head == $c or .change_id == $c) | .change_id] as $ids
        | any(.watchers[] | select((.repo | ascii_downcase) == $r and (.state == "watching" or .ended[:19] >= $at[:19])); (.change as $w | any($ids[]; . == $w)) as $here
          | if $k == "agent_request"
            then .via == "wait_for_request" and ($here or (.change == "" and (.lane == "" or .lane == $l)))
            else .via == "list_messages" and $here end)' >/dev/null && continue
    wake-agent "$lane" "$repo" "$change" "$kind" </dev/null
  done
```

- **二重に起こさないよう、先に見張りを確かめます**: `yugao status --json --watchers` か `get_status` の `watchers: true` の `watchers[]` に、受け取れるエージェント (待っている `watching` か、出来事のあとに待ち終えた `replying`) がいれば起こしません。発言と対応案の受け入れを受け取れるのは `via` が `list_messages` でその変更を待つもの、頼みごとは `wait_for_request` でその変更かレーンを待つものです。`watchers[].change` は `chg_…` の id で、行の `change` (ブランチの名前など) とは形が違うので、上の例は `repos[].rows[]` で引き直しています。ほかの人の PR (`pr:<番号>`) は `rows[]` に無く引き直せないので、その PR だけを待つエージェントがいても起こします。重なりを避けたいときは、起こす側のスクリプトで見てください ([cli.md](cli.md#--watchers-見張っているエージェント))。
- 起こされたエージェントは、`list_messages` (`yugao agent messages`) の `after` に**前に読んだ最後の id** を渡して読みます。行の `message` を渡すと、その発言は返りません。前に読んだ id が無ければ `after: "start"` を渡します (`wait_sec` で省くと「今から」になります)。
- `plan_accepted` で起こされたら、直す文は記録の本文ではなく今の案を読みます ([cli.md](cli.md#events-読むだけ))。
- レーンの付いた TUI (`yugao tui --lane prj-a`) から書くか受け入れると、レーンの無い変更にはそのレーンが付くので、行に `lane` が出ます。

GitHub の新着 (レビューを頼まれた PR など) も、MCP の hub (エージェントたちを見回るエージェント) が見回る例です。`list_events` に `reviews: true` を付けると、前回の `cursor` からの GitHub の新着を store の出来事より先に返します ([mcp.md](mcp.md))。hub の `yugao mcp` は `--tools default,watch` で起動します (`list_events`・`get_status` は既定で出ない組 watch にあります)。

1. 始めに `list_events` を `{"reviews": true}` で呼ぶ。GitHub の前の一覧が無いので `{"kind": "gap", "github": true, "retry_after_sec": 60}` の 1 行が返る。結果の `cursor` を残し、60 秒たってから `get_status` を `{"reviews": true}` で呼んで今の一覧を読む。
2. 4〜5 分ごとに、残した `cursor` を `since` に渡して `{"reviews": true, "since": "<cursor>", "wait_sec": 0}` で呼ぶ。`review_requested` などの GitHub の行と store の行が返るので、結果の `cursor` を残す (GitHub の行には 1 行ごとの `cursor` がありません)。
3. その間は `reviews` を付けずに `{"since": "<cursor>", "wait_sec": 300}` で store の出来事だけを待つ (返る `cursor` は GitHub の部分を運びます)。

- `reviews: true` は `get_status`・`sync_reviews` と GitHub の読み (1 時間 30 回) を分け合います。付けるのは 1 時間 15 回ほど (4〜5 分に 1 回) までにしてください。上限の間に呼ぶと `wait` の行 (`retry_after_sec`) が返ります。
- 1 つの範囲 (`repo`) は 1 本のカーソルで読んでください。前回の一覧はサーバーのメモリに範囲ごと 4 つまでなので、`since` なしで何度も呼ぶ呼び手がいると押し出されて `gap` になります。サーバーを起動し直したときも `gap` です。
- `gap` のあと一覧を取り直すまでの新着は、一覧と次の `list_events` の両方に出ることがあります。`repo` と `number` で重ねないでください。
- 頼みごとを受け取るエージェントがいるかは、`get_status` を `{"watchers": true}` で呼んで読みます (`watchers[]` の `lane`・`change`・`state`。見張りのいないレーンの頼みごとは、エージェントを起こすか人に知らせる、などに使えます。[cli.md](cli.md#--watchers-見張っているエージェント))。

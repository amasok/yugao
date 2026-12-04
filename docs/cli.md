# CLI (エージェント向け)

エージェントが使うコマンドです。書き手は常に `agent:cli` です。どのコマンドも `--json` で readmodel の JSON を出します (文字列は端末の制御文字を取り除いたもの)。くわしい旗は `yugao <コマンド> --help` を見てください。

`<change>` は変更の id (末尾の 6 字でもよい) か、ブランチの名前。省くと今のブランチの変更 (開いたものか、PR を出したもの) です。

## review

| コマンド | すること |
|---|---|
| `yugao review start` | ブランチのレビューを始める (head の既定は今のブランチ、`--title`・`--body`) |
| `yugao review list` | このリポジトリの変更の一覧 |
| `yugao review show [<change>]` | 変更の概要と、次にすること |
| `yugao review describe [<change>]` | 題と説明を直す (PR を出したあとは断る) |
| `yugao review request [<change>]` | 直し終えて、ユーザーにレビューを頼む (エージェントの番のときだけ) |
| `yugao review wait [<change>] [--timeout <秒>] [--after-publish]` | エージェントの番になるまで待つ。`--after-publish` は、PR を出した変更でもユーザーが指摘を渡すまで待つ |

## thread

| コマンド | すること |
|---|---|
| `yugao thread list [<change>] [--origin all|local|github]` | スレッド (既定は未解決と対応済み)。`needs_agent: true` があなたの対応を待つもの。`github` は GitHub のレビューの写し (ユーザーが渡したものだけ) |
| `yugao thread comment` | 行 (`--path` を付けたとき) か変更の全体にスレッドを作る |
| `yugao thread reply <thread>` | 返信する |
| `yugao thread addressed <thread>` | 対応済みにする (修正コミットか説明のどちらかが要る) |
| `yugao thread draft-reply <thread> (--body B \| --body-file F)` | GitHub のスレッド (と会話のスレッド) に返信を下書きする。渡されたスレッドだけ。送るのはユーザーが承認したとき。ユーザーが書いた返信の下書きは置き換えられない |

## diff

`yugao diff [<change>] [--range all|since_review|thread] [--thread <id>] [--path P]`

- `all`: merge-base から head まで (既定)
- `since_review`: ユーザーが前回見た head から
- `thread`: スレッドの修正コミットごと

## GitHub の取り込み

CLI からは GitHub を取り込めません (「CLI からは GitHub を取り込めません (TUI か MCP の sync_reviews を使ってください)」)。sbx では CLI が sandbox の中で動き、トークンがないためです。取り込みは TUI と MCP の `sync_reviews` ([mcp.md](mcp.md#sync_reviews)) で行います。

`--json` の出力に PR を出したあとに足した欄 (コメントの `external`・`github`、スレッドの `origin`・`github`・`reply_draft`、`review show` の `pr`) は、MCP と同じです ([mcp.md](mcp.md#pr-を出したあとに足した欄))。

## 終了コード

| コード | わけ |
|---|---|
| 0 | できた |
| 1 | できなかった (メッセージに、わけとすることが出ます) |
| 3 | `review wait` の時間切れ |

## PR を出すこと

エージェントは PR を出せず、GitHub に書けません。push・PR の作成・返信・解決・merge は、ユーザーが TUI の確認の画面で承認したときだけです ([github.md](github.md))。PR を出した変更は `review show` で `state: published` と PR の番号・URL が見えます。

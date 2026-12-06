# CLI (エージェント向け)

[English](en/cli.md)

エージェントが使うコマンドです。書き手は常に `agent:cli` です。どのコマンドも `--json` で readmodel の JSON を出します (文字列は端末の制御文字を取り除いたもの)。くわしい旗・`--json` の主な欄・使い方の例は `yugao <コマンド> --help` (英語) にあります。エージェントに渡す進め方は [agents.md](agents.md)、通しの流れは [使い方の流れ](workflow.md) にあります。

`<change>` は変更の id (末尾の 6 字でもよい) か、ブランチの名前か、`pr:<番号>` (ほかの人の PR の開いた変更)。省くと今のブランチの変更 (開いたものか、PR を出したもの。ほかの人の PR の変更は選ばれない) です。

## review

| コマンド | すること |
|---|---|
| `yugao review start` | ブランチのレビューを始める (head の既定は今のブランチ、`--title`・`--body`)。`--pr` (ほかの人の PR) は「GitHub から取ってくるのは TUI か MCP で」で断る (CLI は sandbox で動き、GitHub に届かない) |
| `yugao review list` | このリポジトリの変更の一覧 |
| `yugao review show [<change>]` | 変更の概要と、次にすること |
| `yugao review describe [<change>]` | 題と説明を直す (PR を出したあとは断る) |
| `yugao review reviewers [<change>] (--reviewer <名前>... \| --clear)` | GitHub でレビューを頼みたい人 (`octocat`) かチーム (`<組織>/<チーム>`) の案を置く。15 まで、今の案を丸ごと置き換え、`--clear` で消す。送らない (頼むのは、ユーザーが TUI の確認の画面で選んで承認したとき)。形の違う名前・16 以上・ほかの組織のチーム・閉じた変更は全部断り、何も書かない |
| `yugao review request [<change>]` | 直し終えて、ユーザーにレビューを頼む (エージェントの番のときだけ) |
| `yugao review wait [<change>] [--timeout <秒>] [--after-publish]` | エージェントの番になるまで待つ。`--after-publish` は、PR を出した変更でもユーザーが指摘を渡すまで待つ |
| `yugao review ask [<change>] [--thread <id> \| --path P --line N [--start-line M] [--side LEFT\|RIGHT]] [-q Q]` | エージェントに聞く文章 (質問と材料) を出す。設定のコマンドは動かさない (下の「review ask」) |

### review ask (まとめた文章を出す)

`yugao review ask` は、TUI の `A` がエージェントに渡すのと同じ形の文章 (前置き・印で囲んだ材料・質問) を標準出力に出します。**設定 `[agent]` のコマンドは動かしません** (`[agent]` がなくても使えます)。CLI はエージェントの入り口なので、ここから別のエージェントを動かすと、エージェントがエージェントを呼ぶ輪になり、時間と費用が見えなくなるためです。何も書きません。

- 材料は `--thread` (スレッド)・`--path`/`--line` (差分の範囲、今の head) のどちらか 1 つ。どちらもなければ変更全体。`--thread` と `--path` を一緒に渡すと断ります。
- 質問は `--question` (`-q`) か、標準入力 (端末でないとき)。2,000 文字まで。
- 読み手は `agent:cli` です。**エージェントに見えるもの (ユーザーが渡したコメント) だけを出します。** 人が使っても、渡していない下書きは入りません。すべてを材料にするなら TUI の `A` を使います。
- 人が端末から聞くときは、エージェントをリポジトリの外で、道具なしで動かしてください:

```sh
yugao review ask --thread K7W2QX -q "返し方の案は？" | (cd "$(mktemp -d)" && claude -p --tools "" --strict-mcp-config)
```

道具を持つ `claude -p` をリポジトリの中で動かすと、TUI が付けている守り (空の一時フォルダ・道具なし・トークンを外した環境) を自分で外すことになります。材料にはほかの人の PR の文章が入ります。

## thread

| コマンド | すること |
|---|---|
| `yugao thread list [<change>] [--state open\|addressed\|resolved\|all] [--needs-agent] [--origin all\|local\|github]` | スレッド (既定の `--state open` は未解決と対応済み)。`needs_agent: true` があなたの対応を待つもので、`--needs-agent` でそれだけにする。`github` は GitHub のレビューの写し (ユーザーが渡したものだけ) |
| `yugao thread comment [<change>] [--path P --line N [--start-line M] [--side LEFT\|RIGHT]] (--body B \| --body-file F)` | 行 (`--path` を付けたとき) か変更の全体にスレッドを作る (GitHub には送らない) |
| `yugao thread reply <thread> (--body B \| --body-file F)` | yugao の中のスレッドに返信する (GitHub には送らない。GitHub のスレッドへの返信は `draft-reply`) |
| `yugao thread addressed <thread> [--commit <oid>]... [--body B \| --body-file F]` | 対応済みにする (修正コミットか説明のどちらかが要る。trailer `Yugao-Thread:` を書いたコミットは `review request` のときに結び付くので、`--commit` は要らない) |
| `yugao thread draft-reply <thread> (--body B \| --body-file F)` | GitHub のスレッド (と会話のスレッド) に返信を下書きする。渡されたスレッドだけ。送るのはユーザーが承認したとき。ユーザーが書いた返信の下書きは置き換えられない。開いたスレッドは対応済みになる |
| `yugao thread draft-reply pr:<番号> --path P --line N [--start-line M] [--side LEFT\|RIGHT] (--body B \| --body-file F)` | ほかの人の PR の差分の行に、レビューの行のコメントを下書きする。`pr:<番号>` (か変更の id) を渡す (省くと今のブランチの自分の変更になる)。行は差分の hunk の中だけ。送るのはユーザーが承認したとき |

## diff

`yugao diff [<change>] [--range all|since_review|thread] [--thread <id>] [--path P]`

- `all`: merge-base から head まで (既定)
- `since_review`: ユーザーが前回見た head から
- `thread`: `--thread` のスレッドの修正コミットをまとめた差分 (いちばん古いものの最初の親から、いちばん新しいものまで)。ほかの人の PR の GitHub のスレッドでは、立てたあとのそのファイルの差分

## status (読むだけ)

`yugao status [--json]` は、変更と送り出しの状態を出します。何も書きません (store を作らない・移さない、GitHub に問い合わせない、書き手を持たない)。ダッシュボードなどの外の画面から読むための口です。承認は TUI (`yugao`) で開きます。

- リポジトリの中では、そのリポジトリ (`mode: "repo"`)。リポジトリでないフォルダでは、横断の画面で登録したリポジトリ (`mode: "folder"`)。TUI と同じ分かれ道です。
- 終了コードは、出せたら 0 です (読めないリポジトリがあっても、その `status` で分かります)。git が失敗したときだけ 1。
- CLI は、呼んだプロセスがもう読めるファイル (`$XDG_CONFIG_HOME/yugao/folders.toml` と各リポジトリの `.git/yugao/yugao.db`) を読むだけです。ほかのリポジトリをエージェントから隠すのは sandbox の役目です。MCP の `get_status` は、サーバーのリポジトリだけを返します。

### `--json` の形 (約束)

`schema_version` (今は 1) が同じあいだは、下のキーを消さない・名前を変えない・意味と値の集合を変えません。キーを足すことはあります (知らないキーは無視してください)。消す・変えるときは `schema_version` を上げます。

| キー | 値 |
|---|---|
| `schema_version` | 1 |
| `mode` | `repo`・`folder` |
| `read_at` | 読んだ時刻 (RFC 3339、UTC) |
| `note` | 登録がない・登録を使えないときのわけ (なければ `""`) |
| `totals` | `changes` (行の数。`more` を含まない)・`needs_you` (`user` + `held` + `failed`: TUI で開いて承認などをするもの)・`user`・`agent`・`sending`・`held`・`failed`・`pr_closed`・`awaiting` (返事がまだの GitHub のスレッドの数の和)・`more` (50 件を超えて行にしなかった変更の数)・`repos_unread` (`status` が `ok` でないリポジトリの数) |
| `repos[]` | `name`・`status` (`ok`・`missing`・`nodata`・`unreadable`・`older`・`newer`)・`reason` (`ok` でないときのわけ)・`version` (`older`・`newer` の store の版)・`rows`・`more`・`read_at` |
| `repos[].rows[]` | `repo`・`change_id`・`head`・`base`・`title`・`turn` (`user`・`agent`・`?`)・`state` (`open`・`published`・`?`)・`round`・`pr_number`・`updated_at`・`unresolved`・`awaiting`・`approval` (`publish_pr`・`respond_pr`・`merge_pr`・`?`)・`ops_pending`・`ops_held`・`ops_failed`・`pr_state` (`OPEN`・`CLOSED`・`MERGED`・`?`)・`review_decision` (`APPROVED`・`CHANGES_REQUESTED`・`REVIEW_REQUIRED`・`?`)・`checks` (`SUCCESS`・`FAILURE`・`ERROR`・`PENDING`・`EXPECTED`・`?`)・`synced_at`・`handed_off_at`・`mark` (`failed`・`held`・`sending`・`user`・`agent`・`pr_closed`) |

- 値がないときに出ないキーがあります (`reason`・`version`・`more`・`pr_number`・`approval`・`pr_state`・`review_decision`・`checks`・`synced_at`・`handed_off_at`)。
- 文字列は端末の制御文字を取り除き、256 文字までにしています。数は 0〜9,999 で、超えたら 10,000 です。決まった集合にない値は `?` です。各 store は sandbox から書き換えられる前提で読んでいます。HTML に出すときのエスケープは、外の画面で行ってください。
- PR の URL・説明・コメントの本文・差分は出しません。

## GitHub の取り込み

CLI には GitHub を取り込むコマンドはありません。sbx では CLI が sandbox の中で動き、トークンがないためです。取り込みは TUI と MCP の `sync_reviews` ([mcp.md](mcp.md#sync_reviews)) で行います。

`--json` の出力に PR を出したあとに足した欄 (コメントの `external`・`github`、スレッドの `origin`・`github`・`reply_draft`、`review show` の `pr`) は、MCP と同じです ([mcp.md](mcp.md#pr-を出したあとに足した欄))。

## 終了コード

| コード | わけ |
|---|---|
| 0 | できた |
| 1 | できなかった (メッセージに、わけとすることが出ます) |
| 3 | `review wait` の時間切れ |

## PR を出すこと

エージェントは PR を出せず、GitHub に書けません。push・PR の作成・返信・解決・merge は、ユーザーが TUI の確認の画面で承認したときだけです ([github.md](github.md))。PR を出した変更は `review show` で `state: published` と PR の番号・URL が見えます。

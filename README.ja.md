# yugao

[![Go](https://img.shields.io/github/go-mod/go-version/amasok/yugao)](go.mod)

> GitHub の PR レビューを、まずローカルで。エージェントの書いた変更を手元でやりとりして直し、あなたが承認したものだけを GitHub に出す TUI・CLI・MCP サーバー。

[English](README.md)

**使い方のサイト** (検索・手引き・キーの早見表): https://amasok.github.io/yugao/

![yugao の TUI: エージェントが直して戻した変更の概要を開き、差分の行にコメントを書き、「前回から」の差分で直したところだけを読み、エージェントに渡す](docs/images/demo.gif)

<sub>録画のリポジトリ・ブランチ・コメントは架空のものです ([scripts/demodata](scripts/demodata/try.sh))。</sub>

> [!NOTE]
> TUI・CLI (ヘルプも)・MCP サーバー・Web の承認の画面は、日本語か英語で出ます。ロケールが日本語なら日本語、ほかは英語です。選ぶときは設定ファイルに `[ui] language = "ja"` (か `"en"`) と書くか、`YUGAO_LANG` を渡します ([表示の言語](docs/getting-started.md#表示の言語))。

Claude Code などのエージェントに実装を任せると、PR を出してから GitHub の上で何往復もすることになりがちです。yugao は、その往復を手元の端末に移します。GitHub には、あなたが中身を見て承認したものだけを送ります。

## できること

| したいこと | yugao では | 入り口 |
|---|---|---|
| エージェントの変更を PR の前に読む | 差分の行にコメントして `s` で渡す。エージェントが直したら「前回から」の差分だけを読む。スレッドは `.git/yugao/yugao.db` にだけ残り、PR には載らない | TUI (あなた)・CLI / MCP (エージェント) |
| 承認したものだけを GitHub に出す | push・PR の作成・返信・解決・レビューの依頼・merge は、「送るもの」(`S`) と merge の画面で中身 (push するコミット、push のときに動くフックと git の設定、本文の全文) を見て `y` を押したときだけ送る | TUI だけ (エージェントの道具は GitHub に書けない) |
| 送れたか分からなくても二度送らない | 応答が切れたら GitHub を見て照合し、確かめられなければ保留にして次に確かめ直す ([照合](docs/github.md#送れたか分からないとき-照合)) | (自動) |
| 届いたレビューに対応して merge する | PR の指摘を取り込み、渡すスレッドを選び、エージェントが下書きした返信を読んでから送る。CI と承認がそろったら merge | TUI・CLI `thread draft-reply`・MCP `draft_reply` / `sync_reviews` |
| ほかの人の PR を読む | head をチェックアウトせずに取ってきて、行のコメントと本文を下書きし、承認・変更の依頼をまとめて送る | TUI `O`・MCP `start_review` の `pr` |
| sandbox の中のエージェントと使う | Docker Sandboxes (sbx) の中のエージェントに、ホストの yugao を MCP gateway 越しに見せる。トークンは sandbox に入らず、承認にはホストだけが持つ鍵の署名を付ける | MCP |
| いくつものリポジトリをまとめて見る | リポジトリでないフォルダで開くと、登録したリポジトリの変更と、レビューを頼まれた PR を 1 つの一覧に出す。状態は `status` でも読める | TUI・CLI `yugao status`・MCP `get_status` (そのリポジトリだけ。組 watch を `--tools` で足したとき) |

場面ごとの流れは [利用シーン](docs/usecases.md) にあります。

## しくみ

```mermaid
sequenceDiagram
    participant A as エージェント (CLI・MCP)
    participant Y as yugao (.git/yugao/yugao.db)
    participant U as あなた (TUI)
    participant G as GitHub
    A->>Y: ブランチでコミットして start_review
    U->>Y: 差分にコメント (すぐ見える) → s で渡す
    A->>Y: wait_for_review で受け取り、直して request_review
    U->>Y: 「前回から」の差分を読んで解決
    U->>G: P → 送るもので y (push と PR の作成)
    G-->>Y: 届いたレビューを取り込む (読むだけ)
    U->>G: 返信は S、merge は M の画面で y
```

書き手は入り口で決まります (TUI は `user:tui`、CLI は `agent:cli`、MCP は `agent:mcp:<クライアントの名前>`)。エージェントの入り口からは GitHub に書けず、あなたの下書きも見えません。

| 一覧 | 概要 | 前回からの差分 |
|---|---|---|
| ![変更の一覧](docs/images/tui-list.png) | ![変更の概要](docs/images/tui-overview.png) | ![前回からの差分](docs/images/tui-diff.png) |

## インストール

macOS と Linux (amd64・arm64) で動く、Go の 1 つのバイナリです。

```sh
brew install --cask amasok/tap/yugao                  # Homebrew (macOS・Linux)
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.5 以上
```

Homebrew が tap を信用していないと断るときは、`brew trust --cask amasok/tap/yugao` をしてから入れ直します。リリースのバイナリと、その確かめ方は [入れ方](docs/install.md) にあります。PR を出す・レビューを取り込むには [`gh`](https://cli.github.com/) でログインしておきます (yugao は `gh auth token` のトークンを借ります)。

## はじめる (最初の 1 回)

```sh
gh auth login                                  # PR を出すときに要る
claude mcp add yugao -- yugao mcp              # Claude Code に道具を見せる (CLI だけなら要らない)

# エージェントがブランチで作業し、コミットしてからレビューを始める
yugao review start --title "あいさつを出す" --body "main で hello を出します"

# あなたはリポジトリで TUI を開く (迷ったら ? を押す。q で戻る・終わる)
yugao
```

| あなた (TUI) | エージェント (CLI / MCP) |
|---|---|
| 一覧で `enter` → `d` で差分 → 行で `c`、`ctrl+s` で保存 (すぐ見える) | |
| 概要で `s` → `y` で渡す | `yugao review wait` (`wait_for_review`) で受け取り、直して `yugao review request` (`request_review`) |
| 差分の `R` で「前回から」を読み、良ければ概要で `P` → 中身を見て `space` → `y` | |

一時フォルダのリポジトリで試す手順は [はじめる](docs/getting-started.md) に、PR を出したあとの対応と merge までは [使い方の流れ](docs/workflow.md) にあります。

## 3 つの入り口

| | 使う人 | 向いていること | 始め方 | 文書 |
|---|---|---|---|---|
| TUI | あなた | 差分を読む・コメントする・エージェントに渡す・「送るもの」で承認して GitHub に送る | `yugao` | [docs/tui.md](docs/tui.md) |
| CLI | エージェント (と、スクリプト) | レビューを始める・待つ・スレッドに答える・`--json`・読むだけの `status`・承認の中身の `approval show` | `yugao --help` | [docs/cli.md](docs/cli.md) |
| MCP | Claude Code などのエージェント | CLI と同じことを道具で (18 個)・取り込み (`sync_reviews`)・ほかの人の PR を始める | `claude mcp add yugao -- yugao mcp` | [docs/mcp.md](docs/mcp.md) |
| Web | あなた | 送るものの中身を手元のブラウザで見て、Touch ID で承認する (既定は無効) | `yugao web` | [docs/web.md](docs/web.md) |

## 文書

目次は [docs/README.md](docs/README.md) にあります (はじめる、利用シーン、使い方の流れ、入り口ごと、エージェントに渡す進め方、GitHub とのやりとり、困ったとき)。設計は [openspec/](openspec/) と [docs/design/](docs/design/) にあります。

## ライセンス

[MIT](LICENSE)

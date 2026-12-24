# yugao の文書

English: [en/README.md](en/README.md) (getting started, install, use cases, workflow, TUI, CLI, MCP, working with agents, GitHub, troubleshooting)

最初の 1 回の通し方 → 利用シーン → 流れ → 入り口ごと → しくみ → 困ったとき、の順に並べています。初めてなら [はじめて使う (5 分)](guide/start.md) から読んでください。

## 手引き

- [手引き](guide/README.md): はじめて使う (5 分)・したいことごとの手順・[キーの早見表](guide/keys.md)・[用語集](guide/glossary.md)。[使い方のサイト](https://amasok.github.io/yugao/)では検索できます

## はじめる

- [はじめる](getting-started.md): 入れる → `gh` でログイン → 一時フォルダのリポジトリで最初のセルフレビュー → PR を出す
- [入れ方](install.md): リリースのバイナリ・`go install`・版を上げるとき (store の形)・横断の画面の登録ファイル

## 利用シーン

- [利用シーン](usecases.md): 場面ごとに、誰が何をしたいか → yugao での流れ → 使う画面・コマンド (エージェントの変更を PR の前に見る、届いたレビューへの対応、チームメイトの PR、sandbox、エージェントに聞く、いくつものリポジトリ)

## 使い方の流れ

- [使い方の流れ](workflow.md): 自分のエージェントの変更をセルフレビューして PR を出す (第 1 段階) → 届いたレビューに対応して merge する (第 2 段階) → ほかの人の PR をレビューする (第 3 段階)

## 入り口ごと

- [TUI](tui.md): 横断の画面、ほかの人の PR、キーの一覧、agent との会話 (`5`・`A`)、差分の範囲と修正コミット、確認の画面 (PR を出す・返信を送る・merge・早送り)
- [CLI (エージェント向け)](cli.md): `review`・`thread`・`diff`・`status --json`・`approval show`・`approval list`、終了コード
- [MCP サーバー](mcp.md): 道具 18 個 (`[mcp] repos` で許したほかのリポジトリを扱うときは 19 個) とプロンプト `ask_review`、`[mcp] repos`、ほかの人の PR、`sync_reviews`、上限、Docker Sandboxes (sbx)
- [ブラウザで承認する](web.md): `yugao web` の有効にし方、TUI の `W` での鍵 (passkey) の登録、使い方、守り、ブラウザ
- [Chrome から agent に聞く](chrome.md): `yugao chrome install`、行の下での聞き方、サイドパネル、表示の切り替え、GitHub の画面が変わったとき、版を上げるとき、守り
- [エージェントに渡す進め方](agents.md): CLAUDE.md に貼るブロック、PR を出したあとの対応、ほかの人の PR、許可の設定、sbx で使う、レビューについてエージェントに聞く (`[agent]`)

## しくみ

- [GitHub とのやりとり](github.md): トークン、取り込み、PR を出す流れ、返信を送る、送れたか分からないとき (照合)、merge、送り出しの状態、sandbox の中のエージェントから守ること、早送り

## 困ったとき

- [困ったとき](troubleshooting.md): よくある問い、データの置き場所・消し方・やり直し方、送れたか分からない・保留になったときの見方

## 開発者向け

- [設計](design/README.md)・[要件](requirements.md)・[openspec](../openspec/)
- 開発の決まりと確認コマンドは [CLAUDE.md](../CLAUDE.md) (日本語) にあります

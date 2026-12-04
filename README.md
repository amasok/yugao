# yugao

GitHub の PR レビューを、まずローカルで行うツールです。エージェント (Claude Code など) が書いた変更を、あなたとエージェントが手元でやりとりしながら直し、あなたが承認したものだけを GitHub に PR として出します。

- **TUI** (`yugao`): あなたが差分を読み、コメントし、エージェントに渡し、PR を出す画面
- **CLI** (`yugao review`・`yugao thread`・`yugao diff`): エージェントが使うコマンド
- **MCP サーバー** (`yugao mcp`): CLI と同じことを MCP の道具で

レビューの中身 (スレッド・コメント) は、リポジトリの `.git/yugao/yugao.db` にだけ残ります。GitHub に送るのは、確認の画面であなたが承認した push と PR の作成だけです。

## 始め方

1. 入れる

   ```sh
   go install github.com/amasok/yugao/cmd/yugao@latest
   ```

   ほかの入れ方 (リリースのバイナリなど) は [docs/install.md](docs/install.md) にあります。

2. PR を出すなら、`gh` でログインしておく (yugao は `gh auth token` のトークンを借ります)

   ```sh
   gh auth login
   ```

3. エージェントにつなぐ (Claude Code の例。CLI だけで使うなら要りません)

   ```sh
   claude mcp add yugao -- yugao mcp
   ```

   Docker Sandboxes (sbx) の中のエージェントから使うときは、yugao をホストで動かして MCP gateway 越しに見せます ([docs/mcp.md](docs/mcp.md#docker-sandboxes-sbx-の中の-claude-code-から使う))。

4. エージェントにブランチで作業させ、レビューを始めてもらう

   ```sh
   yugao review start --title "…" --body "…"   # エージェントが動かす
   ```

5. あなたはリポジトリで `yugao` を開き、差分を読んでコメントし、`s` でエージェントに渡す。エージェントが直して頼み直したら、また読む。

6. 良ければ概要で `P`。確認の画面で中身を見て `y` で承認すると、ブランチを push して PR を作ります。

## 文書

- [docs/tui.md](docs/tui.md): TUI の画面とキー
- [docs/cli.md](docs/cli.md): エージェント向けの CLI
- [docs/mcp.md](docs/mcp.md): MCP サーバーの道具
- [docs/agents.md](docs/agents.md): エージェントに渡す進め方
- [docs/github.md](docs/github.md): GitHub とのやりとり (トークン・push・PR の作成・照合)
- 設計: [openspec/](openspec/)・[docs/design/](docs/design/)

# Claude Code につなぐ

[English](../en/guide/claude-code.md)

**できること**: Claude Code が自分でレビューを始め、あなたのコメントを読んで直し、番を戻すようになります。エージェントは GitHub に送れません。

**要るもの**: [yugao](start.md#1-入れる) と Claude Code。

## 1. MCP サーバーを登録する

使うリポジトリのフォルダで、次を打ちます。

```sh
claude mcp add yugao -- yugao mcp
```

Claude Code を起こし直し、`/mcp` で `yugao` がつながっていれば済みです。

## 2. 進め方を教える

リポジトリの `CLAUDE.md` に、[CLAUDE.md に貼るブロック](../agents.md#claudemd-に貼るブロック)をそのまま貼ります。Claude Code でないエージェントなら、`AGENTS.md` などに貼ります。

これで、エージェントは PR を作る代わりに yugao でレビューを始めます。

## 3. 毎回の確認を減らす

yugao の道具は GitHub に書かないので、まとめて許せます。代わりに、yugao を通らない道は確認つきにします。`.claude/settings.json` に書きます。

```json
{
  "permissions": {
    "allow": ["mcp__yugao"],
    "ask": ["Bash(git push:*)", "Bash(gh:*)", "Bash(sqlite3:*)"],
    "deny": ["Edit(.git/yugao/**)", "Write(.git/yugao/**)"]
  }
}
```

これは守りの境界ではありません。しっかり隔離したいときは [sandbox で使います](sandbox.md)。

## 4. 頼んでみる

> 〜を実装して。終わったら yugao でレビューを始めて、待って

`yugao` の「3 ローカルの変更」に変更が出たら、つながっています。続きは[PR の前に変更を読む](self-review.md)です。

## 画面からエージェントに頼む・聞く

- **聞く**: スレッドか差分の行の上で `@`。質問が選ばれているので、書いて `ctrl+s`。
- **頼む**: 同じ `@` の窓で、レビュー・修正・返信案・一言から選び、`ctrl+s`。どの画面でも開きます。
- **待っているものを見る**: `!`。`esc` で元の場所に戻ります。

どちらも、エージェントが待っているときに届きます。頼む前に「yugao でわたしの頼みごとを待って」と伝えておきます。

## うまくいかないとき

- **`/mcp` で失敗と出る**: `yugao mcp` は git のリポジトリの中で動きます。Claude Code をリポジトリの中で起こします。`yugao` が `PATH` にあるかも確かめます。
- **PR を勝手に作ろうとする**: `CLAUDE.md` のブロックを貼ったかを確かめます。
- **版を上げたら動かない**: 前の版の MCP サーバーが残っています。Claude Code を起こし直します。
- **MCP を使わない**: `CLAUDE.md` のブロックは、コマンド (CLI) の使い方も教えます。登録しなくても使えます。

くわしい説明: [エージェントに渡す進め方](../agents.md)・[MCP サーバー](../mcp.md)・[CLI](../cli.md)

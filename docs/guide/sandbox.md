# sandbox で使う

[English](../en/guide/sandbox.md)

**できること**: [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) (`sbx`) の中に隔離したエージェントに、yugao を使わせます。GitHub のトークンは sandbox に入りません。

**要るもの**: `sbx`。sandbox の外 (ホスト) に入れた yugao。

yugao はホストで動き、sandbox の中のエージェントには道具だけが見えます。

## 1. ホストで登録する

ホストの端末で打ちます。`--dir` は、レビューするリポジトリのフォルダです。

```sh
sbx mcp add yugao --command "$(command -v yugao)" --args mcp --dir ~/src/myrepo
```

## 2. sandbox に入れる

新しく作るとき:

```sh
sbx run claude --static-mcp yugao ~/src/myrepo
```

もう動いている sandbox に足すとき:

```sh
sbx mcp load yugao --sandbox <sandbox の名前>
```

リポジトリの `CLAUDE.md` には、[進め方のブロック](claude-code.md#2-進め方を教える)を貼っておきます。

## 3. ホストで読む・承認する

```sh
cd ~/src/myrepo && yugao
```

あとは [PR の前に変更を読む](self-review.md) と同じです。GitHub に送れるのは、ホストの画面で承認したものだけです。

## 守ってほしいこと

**sandbox の中で yugao を動かさないでください。** 中に入れた別の版が手元のデータを書き換えると、ホストの yugao で開けなくなります。

## うまくいかないとき

- **道具の名前がぶつかると出る**: ほかの MCP サーバーと同じ名前の道具があります。`--args "mcp,--tool-prefix,yugao_"` を付けて登録し直します。
- **別のブランチの変更が出る**: yugao は `--dir` のフォルダのブランチを見ます。エージェントに、レビューを始めるときブランチの名前 (`head`) を渡すよう頼みます。
- **「新しい版で作られています」と出る**: sandbox の中で別の版が動いています。上の「守ってほしいこと」を見てください。

くわしい説明: [Docker Sandboxes (sbx) で使う](../agents.md#docker-sandboxes-sbx-で使う)・[sandbox から守ること](../agents.md#sandbox-から守ること)

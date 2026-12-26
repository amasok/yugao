# はじめる

[English](en/getting-started.md)

入れてから、一時フォルダのリポジトリで最初のセルフレビューを 1 周し、自分のリポジトリで PR を出すまでの 1 本道です。分かれ道 (リリースのバイナリ・版を上げるとき) は [入れ方](install.md) に、PR を出したあとの流れは [使い方の流れ](workflow.md) にあります。

## 1. 入れる

macOS と Linux (amd64・arm64) で動きます。

```sh
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.5 以上
yugao version
```

`go install` の先 (ふつうは `~/go/bin`) に `PATH` を通しておきます。リリースのバイナリを使うときは [入れ方](install.md#リリースから落とす) を見てください。

### 表示の言語

TUI・CLI の出力とヘルプ・MCP の道具の説明と結果・Web の承認の画面は、日本語か英語で出ます。次の順に、最初に決まったもので決めます。

1. 環境変数 `YUGAO_LANG`: `ja` か `en` (`ja_JP.UTF-8` のようなロケールの形も読みます。ほかの値は無視します)
2. 設定ファイル (`$XDG_CONFIG_HOME/yugao/config.toml`) の `[ui] language`: `"ja"`・`"en"`・`"auto"` (書かなければ `"auto"`)
3. `"auto"` のときはロケール: `LC_ALL`・`LC_MESSAGES`・`LANG` のうち空でない最初の 1 つの言語の部分 (`_`・`.`・`@` の前) が `ja` なら日本語、ほかと、どれもないときは英語

ロケールが日本語でない端末や、`LANG` を持たないアプリから起こす MCP でも日本語で使うなら、設定ファイルに書きます。

```toml
[ui]
language = "ja"
```

一度だけ変えるときは `YUGAO_LANG=en yugao status` のように環境変数で渡します。

## 2. `gh` でログインする

yugao は自分ではトークンを持たず、PR を出す・レビューを取り込むときに `gh auth token` のトークンを借ります。

```sh
gh auth login
gh auth status
```

- このあとの 3〜4 のローカルの往復には、ログインは要りません。要るのは 5 (PR を出す) からです。
- リポジトリを [ghq](https://github.com/x-motemen/ghq) で置いているなら、`yugao repos search <owner>` で GitHub のリポジトリを探し、`yugao repos add <owner/name>` で横断の画面に登録し、手元に無いものは `yugao repos get <owner/name>` で取ってこられます (端末で確かめてから動きます。[cli.md](cli.md#repos-全体の登録)・[入れ方](install.md#一緒に使うもの-gh-と-ghq))。
- トークンは `https://api.github.com/graphql` にだけ送ります。push は git に任せ、git の認証 (credential helper・SSH の鍵) をそのまま使います ([トークン](github.md#トークン))。

## 3. 一時フォルダのリポジトリで試す

まず、消してよいリポジトリで 1 周します。yugao のデータ (store) は、そのリポジトリの `.git/yugao/yugao.db` にだけできるので、フォルダを消せば何も残りません。

```sh
cd "$(mktemp -d)"
git init -b main hello && cd hello
printf 'package main\n\nfunc main() {}\n' > main.go
git add . && git commit -m init

# ここからはエージェントの役 (ふだんは Claude Code などがする)
git switch -c feat/greet
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello") }\n' > main.go
git commit -am "Print hello"
yugao review start --title "あいさつを出す" --body "main で hello を出します"
```

`yugao review start` は今のブランチ (`feat/greet`) を、既定のブランチ (`main`) と比べるレビューにして、番をあなたに移します。

```text
レビューを始めました: chg_01M95E3RDDVH4E6D29WRN41GYM (feat/greet → main)
ユーザーの番
次に: ユーザーがレビューしています。yugao review wait で待ってください。…
```

## 4. TUI でレビューして、エージェントに渡す

同じフォルダで TUI を開きます。リポジトリの中で開くと、そのリポジトリだけのダッシュボードから始まります。上に「登録していません」と出ますが、このまま使えます (`a` で登録すると、リポジトリの外で開いたときにも出ます。[tui.md](tui.md))。

```sh
yugao
```

| キー | すること |
|---|---|
| `enter` | 変更の行で、概要を開く |
| `d` | 概要で、差分を開く |
| `j`/`k` | 行を動く |
| `c` | 差分の行にコメントを書く (`ctrl+s` で保存。自分の変更ではすぐエージェントに見える。`ctrl+e` で `$EDITOR`) |
| `q` | 前の画面に戻る (ダッシュボードでは終わる) |
| `s` | 概要で、番をエージェントに渡す (`y` で確かめる) |
| `?` | その画面のキーの一覧 |

1. `3` でセクション `3 ローカルの変更` を出し、`feat/greet` の変更の行で `enter`、概要で `d`。
2. `+ func main() …` の行で `c` を押し、「感嘆符も付けて」などと書いて `ctrl+s`。書いた文はエージェントとの会話になり、保存するとすぐエージェントに見えます。
3. `1` で概要に戻り、`s` → `y` でエージェントに渡します。番がエージェントに移ります。

別の端末で、エージェントの役をします。

```sh
yugao review wait            # エージェントの番になるまで待つ (時間切れは終了コード 3)
yugao thread list --needs-agent
```

```text
th_01M95E414DCM96H7M52Q521MJ2  [未解決]  main.go:5 (RIGHT)  ← エージェントの対応待ち
  ── ユーザー (user:tui)  cm_01M95E414D8C80XR4RTDHZ3KFB
     感嘆符も付けて
```

直して、コミットの trailer にスレッドの id を書き、対応済みにしてから頼み直します。trailer には id を全部 (`th_` から) 書きます (末尾の 6 字では結ばれません)。下では、上の出力の id を変数に受けています (`jq` がなければ、出力の id を全部写して `TH=th_…` とします)。`thread addressed` には、直したことの説明 (`--body`) か、trailer を書けなかった修正コミットの oid (`--commit`) のどちらかが要ります。trailer のコミットは、`review request` のときに修正コミットとして結ばれます。

```sh
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello!") }\n' > main.go
TH=$(yugao thread list --needs-agent --json | jq -r '.threads[0].id')
git commit -am "Add an exclamation mark" -m "Yugao-Thread: $TH"
yugao thread addressed "$TH" --body "感嘆符を足しました"
yugao review request --message "感嘆符を足しました"
```

TUI の概要には、エージェントのまとめと、修正コミット (`→ th_521MJ2` のように、id の末尾 6 字) が出ます。差分の画面の `R` で「前回から」の範囲にすると、渡したあとの変更だけを読めます。スレッドを開いて (`t` → `enter`) 良ければ `X` で解決します。

## 5. PR を出す

3〜4 の一時フォルダのリポジトリには GitHub の remote がないので、概要の `P` は「GitHub のリポジトリではありません」と断ります。PR は、GitHub に remote のある自分のリポジトリで、同じ手順のあとに出します。

1. 概要で `P`。yugao は GitHub にあなたとリポジトリを問い合わせ、[送るもの](tui.md#送るもの-s)の一覧を「PR を出す」の行で開きます。
2. push (送り先・コミットの差分・push のときに動くフックと git の設定) と、題と本文を `enter` で開き、終わりまで見て `space` で入れます。`e` で題と本文を直せます。`D` で draft にできます。
3. `y` で承認すると、ブランチを push して PR を作ります。概要に `push ✓ → PR の作成 ✓ #13 https://github.com/…` と出ます。`esc` でやめれば何も送りません。

画面の全体とキーは [TUI の送るもの](tui.md#送るもの-s) に、送り方は [GitHub とのやりとり](github.md#pr-を出す流れ) にあります。

## 6. エージェントにつなぐ

ふだんは、3〜4 のエージェントの役を Claude Code などに任せます。

```sh
claude mcp add yugao -- yugao mcp    # MCP の道具で使わせる (CLI だけでもよい)
```

リポジトリの `CLAUDE.md` (や `AGENTS.md`) に、進め方のブロックを貼ります ([CLAUDE.md に貼るブロック](agents.md#claudemd-に貼るブロック))。Docker Sandboxes (sbx) の中のエージェントから使うときは [sbx で使う](agents.md#docker-sandboxes-sbx-で使う) を見てください。

## 7. 次に読むもの

- PR を出したあと (届いたレビューへの対応・merge)・ほかの人の PR: [使い方の流れ](workflow.md)
- 画面とキー: [TUI](tui.md)
- エージェントの道具とコマンド: [MCP サーバー](mcp.md)・[CLI](cli.md)・[エージェントに渡す進め方](agents.md)
- うまくいかない: [困ったとき](troubleshooting.md)

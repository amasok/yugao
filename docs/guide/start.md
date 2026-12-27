# はじめて使う (5 分)

[English](../en/guide/start.md)

練習用のフォルダで、レビューを 1 周します。エージェントの役も自分でするので、Claude Code も GitHub のログインも要りません。

**できること**: 変更を読む → コメントする → 直してもらう → 直ったところだけを読む、の流れが分かります。

**要るもの**: macOS か Linux、git、[Homebrew](https://brew.sh/) (か Go 1.27.5 以上)。

## 1. 入れる

```sh
brew install --cask amasok/tap/yugao
yugao version
```

版の番号が出れば、入っています。

- Homebrew が「信用していない」と断るときは、`brew trust --cask amasok/tap/yugao` をしてから入れ直します。
- Go で入れるなら `go install github.com/amasok/yugao/cmd/yugao@latest` です。ほかの入れ方は[入れ方](../install.md)にあります。

## 2. 練習用の変更を作る

端末に、次をそのまま貼ります。一時フォルダにリポジトリを作り、変更を 1 つ入れて、レビューを始めます。

```sh
cd "$(mktemp -d)"
git init -b main hello && cd hello
printf 'package main\n\nfunc main() {}\n' > main.go
git add . && git commit -m init

git switch -c feat/greet
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello") }\n' > main.go
git commit -am "Print hello"
yugao review start --title "あいさつを出す" --body "main で hello を出します"
pwd
```

「レビューを始めました」「ユーザーの番」と出ます。これで、あなたが読む[番](glossary.md#番)です。

`pwd` で出たフォルダは、4 で使います。

## 3. 読んで、コメントして、渡す

同じフォルダで開きます。

```sh
yugao
```

1. `3` を押して「3 ローカルの変更」を出します。
2. `feat/greet` の行で `enter`。変更の[概要](glossary.md#概要)が開きます。
3. `d` で差分を開きます。
4. `j` で `+ func main() …` の行まで下り、`c` を押します。入力欄が開きます。

   ![差分の行にコメントを書く入力欄](../images/tui-comment.png)

   (画像は別のリポジトリの例です)
5. 「感嘆符も付けて」と書いて、`ctrl+s` で保存します。
6. `1` で概要に戻り、`s`、続けて `y`。エージェントに番が渡ります。

画面のキーに迷ったら `?` を押します。一覧が 1 画面に収まらないときは `j`/`k` で送り、`q` で戻ります。

## 4. エージェントの役をする

yugao は開いたまま、**別の端末**を開きます。2 の `pwd` で出たフォルダに `cd` してから、次を貼ります。

```sh
yugao thread list --needs-agent
```

書いたコメントが、`th_` で始まる id と一緒に出ます。直してコミットし、番を戻します。`TH=` のあとは、出た id に書き換えてください (全部の文字が要ります)。

```sh
TH=th_ここを書き換える
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello!") }\n' > main.go
git commit -am "Add an exclamation mark" -m "Yugao-Thread: $TH"
yugao thread addressed "$TH" --body "感嘆符を足しました"
yugao review request --message "感嘆符を足しました"
```

ふだんは、ここを Claude Code などがします。

## 5. 直ったところだけを読む

yugao の端末に戻ります。概要に、エージェントのまとめと直したコミットが出ています。

1. `d` で差分を開き、`R` を、上の「範囲」が `[前回から]` になるまで押します。渡したあとに変わったところだけになります。

   ![「前回から」に絞った差分](../images/tui-diff.png)
2. `2` でコメントのタブを開き、スレッドの行で `enter`。
3. 良ければ `X` で[解決](glossary.md#解決)にします。直っていなければ `r` で返事を書き、もう一度渡します。

これで 1 周です。`q` を何回か押すと終わります。一時フォルダなので、片付けは要りません。

## 6. 自分のリポジトリで使う

1. PR を出すときのために、GitHub にログインします。

   ```sh
   gh auth login
   ```

   `gh` は [GitHub CLI](https://cli.github.com/) です。
2. [Claude Code につなぎます](claude-code.md)。
3. エージェントの変更を[読んで](self-review.md)、[PR を出します](open-pr.md)。

## うまくいかないとき

- **`yugao` が見つからない**: 新しい端末を開き直します。`go install` で入れたなら、`~/go/bin` を `PATH` に足します。
- **英語で出る**: `YUGAO_LANG=ja yugao` で日本語になります。いつも日本語にするには[表示の言語](../getting-started.md#表示の言語)を見てください。
- **`git commit` が名前を聞く**: git の `user.name` と `user.email` を決めてから、2 を最初からやり直します。
- **`P` で「GitHub のリポジトリではありません」と出る**: 練習用のフォルダは GitHub とつながっていないためです。PR は自分のリポジトリで出します。

くわしい説明: [はじめる](../getting-started.md)

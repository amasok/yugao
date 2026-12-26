# ADR 0004: 外部ライブラリは adapter と入り口と組み立てにだけ置き、ドメインとアプリは標準ライブラリだけにする

- 状態: 採用
- 日付: 2026-12-04

## 背景

外部ライブラリ (SQLite のドライバー、TOML、cobra、Bubble Tea、MCP の SDK など) がドメインやアプリに入ると、ライブラリを替えるたびに決まりのコードを直すことになり、テストもライブラリの内部の型に依存する。あとから分け直すのは、最初に分けるより高くつく。

## 決めたこと

1. **ドメインとアプリは、外部ライブラリを間接にも使わない。** 標準ライブラリと、ドメイン・共有の型・共通 (`termsafe`・`xdg`) だけ。たどった先に外部のモジュールがあればテストが落ちる。
2. **外部ライブラリごとに、直接 import してよいパッケージを決める** (`internal/archtest/rules_test.go` の `external`)。今の表:

   | ライブラリ | パッケージ |
   |---|---|
   | modernc.org/sqlite | `internal/store` |
   | golang.org/x/sys | `internal/store` (Linux でファイルが作られた時刻を読む `statx`)、`internal/workspace` (Windows でファイルをロックする `LockFileEx`) |
   | github.com/pelletier/go-toml/v2 | `internal/config` |
   | github.com/spf13/cobra | `cmd/yugao`、`internal/cli` |
   | charm.land/glamour/v2・github.com/yuin/goldmark | `internal/mdrender` |
   | github.com/yuin/goldmark-emoji (GitHub の絵文字の名前の表。glamour が既に使っている) | `internal/mdrender` |
   | github.com/alecthomas/chroma/v2 (差分のコードの字句分け。glamour が既に使っている) | `internal/codelex` |
   | github.com/charmbracelet/colorprofile (端末の色の数の型。bubbletea が知らせる) | `internal/tui` |
   | github.com/charmbracelet/x/ansi (桁の数え方) | `internal/tui`、`internal/cli`、`internal/mdrender` |

   表に載せられるのは adapter と入り口 (入り口の共通を含む) と組み立てだけ。新しいライブラリは、使うパッケージと一緒に表に足す。もう使っていない行があるとテストが落ちる。
3. **GitHub の API には、外部のクライアントライブラリを使わず、標準ライブラリの `net/http` で話す** (`internal/github`)。トークンを送る先 (api.github.com)、リダイレクトを断ること、応答の大きさの上限、エラーに入れる文字列の扱い (termsafe を通し、トークンを伏せ、短く切る) を、自分のコードで守るため。トークンは `gh auth token` を借りる (`gh.go`)。シェルを通さずに動かし、時間と出力の大きさに上限を付ける。
4. 時刻・乱数・ファイル・ネットワーク・プロセスも外部とみなす。ドメインは `os`・`net`・`database/sql`・`syscall`・`crypto/rand`・`math/rand` を import しない (テストで確かめる)。時刻は引数で受ける。

## 結果

- SQLite のドライバーや TOML のライブラリを替えるときに、触るのは adapter だけになる。
- Bubble Tea・MCP の SDK などを足すときは、入り口のパッケージを作るときに表に足す。

## 選ばなかった案

- **GitHub のクライアントライブラリ (go-github など) を使う**: 型はそろっているが、リダイレクトの扱いやトークンの送り先を自分で確かめにくく、依存も大きい。読む・書く API は限られるので、必要なものだけを書く。
- **ドメインに外部ライブラリを許す**: ドメインのテストがライブラリの内部に依存し続ける。

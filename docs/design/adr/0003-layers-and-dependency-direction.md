# ADR 0003: 入り口・アプリ・ドメイン・adapter の 4 層にし、依存の向きは go list のテストで守る

- 状態: 採用
- 日付: 2026-12-04

## 背景

yugao は TUI・CLI・MCP の 3 つの入り口を持つ。層を決めずに作ると、入り口ごとに同じ組み立て (入力の解釈、名前の解決、store の書き込み) が重複し、あとから層を分け直すのは大きな作業になる。yugao は最初から層を決め、テストで守る。

## 決めたこと

1. 層を 4 つにする。ほかに、どこからでも使える **共通** と **共有の型**、**組み立て**、**テスト用** を置く。

   | 層 | パッケージ (今あるもの・予定) | import してよいもの |
   |---|---|---|
   | ドメイン | `internal/domain/...`・`internal/i18n` (日本語と英語の文言の組。#46) | 標準ライブラリ (ファイル・ネットワーク・プロセス・乱数を除く)、ほかのドメイン |
   | アプリ | `internal/app` | ドメイン、共有の型、共通 |
   | adapter | `internal/store`・`internal/github`・`internal/gitrepo`・`internal/browser`・`internal/config` | ドメイン、共有の型、共通、自分に許された外部ライブラリ (ADR 0004) |
   | 入り口 | `internal/tui`・`internal/cli`・`internal/mcpserver` | アプリ、ドメイン、共有の型、共通、入り口の共通、`browser` だけの adapter |
   | 入り口の共通 | `internal/mdrender`、`internal/codelex` | ドメイン、共有の型、共通、自分に許された外部ライブラリ (ADR 0004)。入り口と組み立てだけが import する |
   | 共有の型 | `internal/settings` | ドメイン、ほかの共有の型、共通 |
   | 共通 | `internal/termsafe`・`internal/xdg` | 標準ライブラリだけ |
   | 組み立て | `cmd/yugao`・`internal/wire` | テスト用を除くすべて |
   | テスト用 | `internal/testguard`・`internal/testsupport/...`・`internal/archtest` | 標準ライブラリとほかのテスト用。テスト以外からは import しない |

2. 依存してよい向きは、入り口 → アプリ → ドメイン、adapter → ドメイン。アプリが使う外部のもの (ローカルの store、GitHub、git、時計) は、**アプリの側で定義したインターフェース (ポート)** で受ける (ADR 0005)。Go の習慣どおり、インターフェースは使う側に置く。
3. 入り口は store・github・gitrepo・config を import しない。組み立て (`internal/wire`、`cmd/yugao`) が adapter を作り、ユースケースに渡したものを入り口に渡す。入り口はコマンドを `os/exec` で直に動かさない (git は `gitrepo`、ブラウザは `browser` を通す)。
4. 入り口同士は import しない。共通の処理はアプリか共有の型、表示の部品 (Markdown の描き方など) は入り口の共通に置く。
5. 層の表と決まりは `internal/archtest/rules_test.go` に置き、`go test ./...` の中で確かめる。方法は `docs/design/dependency-rules.md`。新しいパッケージを作ったら表に足す。表にないパッケージがあるとテストが落ちる。

## 結果

- 層はディレクトリの名前からは分からない。`rules_test.go` の表が層の定義になる。
- 決まりを破る import は、許可リストに足さず、コードを移して直す (yugao は最初から決まりどおりなので、許可リストを持たない)。
- まだないパッケージ (`internal/app`・`internal/domain/...`・入り口・`internal/wire`) も表に入れてあり、作ったときに正しい層に入る。

## 選ばなかった案

- **ディレクトリを層の名前で作る** (`internal/adapter/...` など): 見た目で層が分かるが、import のパスが長くなる。asagao と同じ名前の付け方にそろえる。
- **depguard (golangci-lint) で守る**: 道具が増え、間接の依存 (アプリ → 共有の型 → 外部) は見られない。
- **レビューで見るだけ**: 3 つの入り口で並行して作業が進むので、見落とす。

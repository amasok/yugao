# 依存の向きを守らせる方法

ADR 0003・0004 の決まりを、人の目ではなくテストで守る。置き場所は `internal/archtest` (テストのファイルだけのパッケージ。だれも import できない)。

## 方針

- **`go test ./...` の中で確かめる。** CI に新しい道具を足さない。開発者も手元の `go test` で気づける。`go list` で足りるので、depguard などは使わない。
- **許可リストを持たない。** yugao は最初から決まりどおりに作る。決まりを破る import は、コードを移して直す。
- **外部ライブラリは、間接の依存まで見る。** ドメイン・アプリ・共有の型・共通のパッケージから import をたどり、外部のモジュールに着いたら落ちる。

## テストの形

| ファイル | 中身 |
|---|---|
| `rules_test.go` | 表。`layers` (パッケージ → 層)、`entryAdapters` (入り口が直に import してよい adapter)、`external` (外部モジュール → 直接 import してよいパッケージ)、`domainForbidden`・`entryForbidden` (標準ライブラリのうち、ドメイン・入り口が使えないもの) |
| `deps_test.go` | 確かめる処理。`TestDependencyDirection` と `TestTablesFollowTheRules` |
| `checker_test.go` | 作り物の import で、それぞれの確かめ方が落ちるべきときに落ちることを確かめる |
| `guard_test.go` | テストのあるすべてのフォルダに、最初の文で `testguard.Main` か `testguard.Run` を呼ぶ `TestMain` があることを確かめる (テストが本物の store や設定に触らないように) |

`TestDependencyDirection` は、`go list -deps -json ./...` をモジュールのルートで `GOOS` = linux・darwin・windows の 3 回 (並行して、`GOWORK=off`) 実行し、import を合わせてから、次を確かめる。

1. **層**: モジュールのパッケージに、層が決まっていないものがない。`/...` で終わるものは、その下をまとめて指す。
2. **import**: パッケージ同士の import (ADR 0003 の表)、外部モジュールの直接の import (`external` にない場所で使っていないか)、ドメインと入り口が使えない標準ライブラリ。テスト用のパッケージを、テスト以外が import していないか。
3. **間接の依存**: ドメイン・アプリ・共有の型・共通のパッケージが、たどった先で外部のモジュールに着いていないか。
4. **使っていない外部の許可**: `external` の行のうち、そのパッケージがもうそのモジュールを import していないもの。

`TestTablesFollowTheRules` は、表そのものが決まりを緩めていないことを確かめる (`external` に出てくるのは adapter・入り口・入り口の共通・組み立てだけ、`entryAdapters` に store・github・gitrepo・config がない)。

- テストのファイル (`_test.go`) の import は見ない (`go list` の `Imports` だけを見る)。テストは偽サーバーなどを使ってよい。
- `go` が見つからないときは `t.Skip` する。
- GOOS 以外のビルドタグの付いたプロダクトのファイルを足すときは、`go list` に `-tags` を足す。
- 落ちたときは、1 行に 1 つ、「どのパッケージが、何を import していて、どの決まりに反しているか」を出す。

## これから足すもの

- ドメインのパッケージができたら、`time.Now` などの時計を読む関数を使っていないことを `go/parser` で確かめるテストを足す (ADR 0004 の 4)。
- 入り口ができたら、入り口が呼んではいけない関数 (store の書き込みなど、import だけでは分からないもの) を名前で確かめるテストを足す。

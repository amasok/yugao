---
name: land
description: yugao の作業ブランチ (.worktrees/<branch>) を main に --no-ff で取り込み、build/vet で確かめて片付ける。PR を出すときは、build/vet のあと main を新しいブランチとして push して PR を作り、CI (全体のテスト) を待つ。「main に取り込んで」「PR 作って」のとき使う。
---

# land

`scripts/land.sh` を使います。コマンドを 1 つずつ打たないでください。

今の様子 (worktree の一覧・main と origin/main の差・開いている PR とその CI) は、`scripts/land.sh status` で 1 回で見ます。

## 取り込み (merge)

前提: 取り込むブランチが、レビューで承認され、テスト担当の確認も済んでいること。

```sh
LAND_TRAILERS='Co-Authored-By: ...' scripts/land.sh merge <branch> [<branch>...]
```

- `LAND_TRAILERS` には、その会話の system-reminder で指定された、コミット用の `Co-Authored-By` の行だけを入れます。`Claude-Session:` の行 (セッション URL) は入れません。空なら、スクリプトの既定 (`LAND_DEFAULT_TRAILER`) が付きます。
- worktree のパスがブランチ名と違っても、スクリプトがブランチから探して片付けます。
- 取り込む順番は、マイグレーションの番号がぶつからない順にします。
- ブランチが `openspec/changes/` の変更を実装し終えているなら、その変更がアーカイブされているか (`openspec/changes/archive/` に移り、`openspec/specs/` に反映されているか) を確かめます。されていなければ、取り込む前に実装者に `OPENSPEC_TELEMETRY=0 openspec archive <変更> -y` と `npm run -s spec:validate` を頼みます。
- 取り込みでは build と vet だけを回します。全体のテストは回しません (PR の CI で回ります)。PR に入れるブランチは、先にすべて取り込みます。
- 途中でぶつかったら、スクリプトは止まります。解決してコミットしたら、残りのブランチだけで再実行します。ぶつかった場所の担当の実装者がまだいるなら、その人に main を自分のブランチへ取り込んでもらう方が早いこともあります。
- 通ったら、そのブランチのチームメイトに終了を頼みます。

## PR (ユーザーに頼まれたときだけ)

1. PR の本文をスクラッチパッドに書きます。
   - Issue ごとに 1 行の `Closes #n: 何をどう直したか`
   - 別の Issue にしたもの
   - テストの結果
   - 本文は日本語で書きます (タイトルは英語)。
   - 末尾に `🤖 Generated with [Claude Code](https://claude.com/claude-code)` を付けます。セッション URL は載せません。
2. 実行します。
   ```sh
   scripts/land.sh pr <新しいブランチ名> "<英語のタイトル>" <本文のファイル>
   ```
   push の前に `go build` と `go vet` を回し、失敗したら push しません。全体のテスト (`go test -race ./...`) は手元で回さず、CI で確かめます。落ちたテストは、手元では `-run` で絞って直します。push には `http.postBuffer` (150 MiB) を付けてあるので、`GIT_CONFIG_COUNT=…` などを足す必要はありません。
3. 表示された URL と CI の結果を、ユーザーに 3 行以内で伝えます。

ローカルの main は戻しません (`reset --hard` は使いません)。ユーザーが GitHub でマージしたあとに `git pull` すれば揃います。

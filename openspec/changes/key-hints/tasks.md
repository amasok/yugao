# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。2 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。順番と前提は design.md 7 章。`internal/tui` だけを変える。`go test -race ./internal/tui/...` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 仕組みと、差分・スレッド・agent の画面 (design.md 1〜5 章、design-screens.md 1 章)

review-layout の段 3 より前に入れる。

- [x] 1.1 `internal/tui/hints.go` (新): `fitKeys(keys, w, all, lang)` (2 つの空白で項目に分ける・6 個目以降を捨てる・`all` なら `tKeysAll` を足す・右から落とす・`? すべて` だけが入らなければ切る) と `hintKeys(line)` (項目の頭の語)。文 `tKeysAll` (`? すべて` / `? all keys`)
- [x] 1.2 `internal/tui/render.go`: `keyLines` を `fitKeys` の 1 行に (折り返さない)。`Model.helpReachable` (新、design.md 5 章: `input`・y/N の確かめ・`gh.pick`・`others`・`wk` が無く、`grabView` なら `grabbing()` が false)。`internal/tui/view.go` の既存の `grabView.grabbing()` を使う (`askView`・`refsView`・`pubView`・`sendAllView`・`listView` が名前・文字を打っている間に true を返すことを確かめる)
- [x] 1.3 `internal/tui/cross_render.go`: `CrossModel.keyLines` を `fitKeys` に。`CrossModel.helpReachable` (新、design.md 5 章の条件) (段 1 では今の文のまま右から落ちる。6 個への絞りは段 2)
- [x] 1.4 `internal/tui/help_text.go`: `helpSections` の節の順を「この画面・どこでも・vim」に (ダッシュボード・リポジトリの管理のヘルプにも効く)。一覧の先頭に `tHelpHintNote` (新)
- [x] 1.5 `internal/tui/diff.go`: `diffView.keys`・`diffKeysBody` を design-screens.md 1.1〜1.4 の表に (カーソルの行の種類・範囲・`rng.mode`・`treeFocus`・`convPane`・送る前の確認から・Markdown で選ぶ)。`filesView.keys`。`internal/tui/preview.go` の `keys`。`internal/tui/agent.go` の `askThenBack` を消す (呼ぶ側も)
- [x] 1.6 `internal/tui/comments.go` の `keys` (1.5)、`internal/tui/response.go` の `keys` (1.6、830 行あたりの組み立て)、`internal/tui/thread.go` の `threadKeys` (1.7)、`internal/tui/agent.go` の `agentTab.keys` (1.8)
- [x] 1.7 文: `text_read.go` (`tDiffKeys`・`tDiffKeysFix`・`tDiffKeysSend`・`tPrevKeys`・`tFilesKeys`・`tThKey*` を項目の組に分ける。`R 前回から`/`R 全体に` など新しい項目)、`tabs_text.go` の `tTreeKeys`、`comments_text.go` の `tComKeys` (`tComKeysShort` を消す)、`text_respond.go` の `tRespKeys*`、`agent.go` の `tConvKeys`・`tConvPaneKeys`。`help_screens_text.go` に今どちらにも無いキー (コメントのタブの `m` など、1.9 の T4 が並べるもの) を足す
- [x] 1.8 文書: `docs/tui.md` に「下のキーの案内」(1 行・6 個・`? すべて`・狭いと右から落ちる・`?` は今の画面が先) と `docs/en/tui.md`
- [x] 1.9 テスト (design.md 4 章): `hints_test.go` (T1・T2、design-screens.md 1 章の各行、幅 80×24・100×30、日本語と英語)、`hints_help_test.go` (T3、この変更の前の案内の文を写した表)、`keys_ast_test.go` (T4、`allow` に段 2 の画面)。`fitKeys` の単体 (6 個を超える・幅 20・`? すべて` だけが入らない・空の項目)。行数を前提にした既存のテストを直す。ヘルプの節の順をリポジトリの画面・ダッシュボード・リポジトリの管理で確かめる
- [x] 1.10 `docs/images/` の差分・スレッドの画面の絵を撮り直す (下の案内が写っているもの)

## 2. ほかの画面 (design-screens.md 2 章)

段 1 と agent-watch の段 3 (`ask_agent.go`・`dash_approvals.go`) の後に始める。#252 を閉じる。

- [ ] 2.1 `internal/tui/dash_approvals.go` の `dashKeys`、`internal/tui/cross_render.go` の `viewKeys` (2.1・2.2)。頼める行の判定は `dashAsk` と同じものを使う
- [ ] 2.2 `internal/tui/list.go` の `keys` (2.3)、`internal/tui/overview.go` の `overviewKeys`・`overviewKeysBody` (2.4)、`internal/tui/openspec.go` の `keys` (2.5)
- [ ] 2.3 `internal/tui/publish.go`・`sendall.go`・`edit.go`・`link.go`・`merge.go`・`fastforward.go` の `keys`、Web の鍵の画面 (2.6)、`group.go` の `keys` (2.7)、`history.go` (2.8)、`ask_agent.go` の `keys` (2.9)
- [ ] 2.4 `internal/tui/cross_register.go` の `ghKeys` と見出しの行、`dash_filter.go` の選ぶ窓 (2.10)
- [ ] 2.5 文: `dash.go`・`dash_approvals.go` (`tDashKeys`・`tDashKeys4`・`tDashKeys4Group`)、`cross_repos_text.go` (`tReposKeys`)、`text_read.go` (`tListKeys*`・`tOvKeys*`・`tKey*`)、`openspec_text.go` (`tSpecKeysShort` を消す)、`text_publish.go`・`text_respond.go` (`tSendKeys*`)・`text_edit.go`・`group.go`・`ask_agent.go`・`cross_registry_text.go`・`dash_filter.go`。`?` に無いキーを `help_screens_text.go`・`dash.go` の `tDashHelp*`・`cross_repos_text.go` の `tReposHelp*` に足す
- [ ] 2.6 テスト: T1・T2 に design-screens.md 2 章の各行。T3 の表に段 2 の画面。T4 の `allow` を別名と理由のあるものだけに
- [ ] 2.7 文書: `docs/tui.md` のキーの表で、案内の説明が変わるところと `docs/en/tui.md`。`docs/images/` のほかの絵と `demo.gif` を撮り直す

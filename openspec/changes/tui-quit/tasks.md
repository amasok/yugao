# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。2 段を 1 つの PR に入れる。文書は日本語版と英語版を同じコミットで。

## 1. 版と様子を読む (#309。design.md 1.2・2・3.1・3.2 章)

- [x] 1.1 `internal/tui/remote_activity.go` (新): `CrossModel.activity`・`writing`・`underway`・`track` と `crossTrackedMsg`。`typing()`・`remoteHeldFor()` は変えない
- [x] 1.2 `CrossModel.track` で包む: `cross_keys.go` の `askUnregister`、`cross_here.go` の `registerHere`、`cross_pick.go` の `pickKey`、`cross_planned.go` の `writeRepoPlace`・`writePlace`、`cross_register.go` の `writeRegister`・`setFound`、`dash_approvals.go` の頼みの取り消し、`merge_cleanup.go` の `moveDue`・`goOn`
- [x] 1.3 `rangeview.go` の `refreshThen`: `Model.refreshing`。`internal/tui/remote.go`: `Remote.Activity`・`setActivity`。`cross.go`: `Update` のたびに書く、`RunCross` の終わりで `busy` に戻す
- [x] 1.4 `internal/tuiopen`: `op: "status"` (`tuiopen.go`・`server.go` の `decodeRequest`・`handle`)、`client.go` の `Statuses` と `exchange` の知らないキーの選び、`version`・`activity` の検査、`tuiopen_other.go`
- [x] 1.5 `internal/readmodel/tuitarget.go` の `TUIInfo`、`cmd/yugao/tui.go` (`remoteDesk`・`serveRemote` の `Self.Version`)、`tui_open.go` の `list` (`--json` だけ)、`text_help.go` の `tui open` の説明
- [x] 1.6 テスト
  - `internal/tui` `-run TestActivity`: 3.1 の表の行ごとに `activity()` の値。裏の `here` の送信、組の画面、`sendKept`、書き込みの数が終わりで戻ること (画面を移って `gen` が変わっても)、両方なら `writing`、数えないものは `idle`。今の `typing()` の表のテストの欄はどれも `idle` にならない
  - `internal/tuiopen` `-run TestStatus`: `status` の答え、回数に数えない、`off` でも答える、余分なキーは `bad request`、版の制御文字・65 字・知らない `activity` は欄だけ捨てる、答えない TUI も一覧に残る、知らないキーのある `status` の答えは読める
  - `internal/tuiopen` `-run TestInfoAnswerUnchanged`: 新しい TUI の `info` の答えのキーが今のものだけ (前の版の CLI が読める)
  - `cmd/yugao` `-run TestTUIOpenList`: `--json` の 2 つの欄、`status` を断る前の版の TUI では欄が無い、`tui open --json` の `tui` には出ない
- [x] 1.7 文書: `docs/cli.md` の `tui open` (`--list --json` の 2 つの欄と、無いときの扱い)、`docs/tui.md`、`docs/en/` の同じ所

## 2. 書きかけが無ければ閉じる (#308。design.md 1・2・3.3〜6 章)

- [x] 2.1 `internal/tui/remote.go`: `quits`・`Remote.Quit` (先に「決めた」の印を見て、あれば `closing`。次に、書いてある値が `idle` でなければすぐ答える)・`next`・`quitMsg` (取った・取り下げたの印)。`cross.go` の `Update`: 頭で受けて決める、閉じないときは必ず `remoteWait()` を返す、`quitting` のあとは捨てる。`noteInput`: `lastUse`
- [x] 2.2 `internal/tuiopen/tuiopen.go`・`server.go`: `op: "quit"`、`until` の検査、`off`、`closing` のつなぎを持ち続ける
- [x] 2.3 `internal/tuiopen/client.go` の `Quit` (`PeerPID` の比べ、答え、答えの前に切れたときの 1 回のつなぎ直し、切れるまでとロックの待ち)・`Silent`、`choose.go` の `ChooseQuit`、`text.go`、`tuiopen_other.go`
- [x] 2.4 `internal/readmodel/tuitarget.go` の `TUIQuit`、`cmd/yugao/tui_quit.go` (新)、`tui.go` の `AddCommand` と `remoteDesk.Quit`、`text_help.go` (`tui quit` の説明と、`tui` の説明の `quit` という名前の変更)。`--lane` を受けるコマンドの文と表があれば足す
- [x] 2.5 テスト
  - `internal/tui` `-run TestQuit`: `idle` で閉じる、`writing`・`busy`・`recent_input` (キー・貼り付け・クリック・ホイール) で画面も下の行も印も変わらない。`quitMsg` のあとのキーと貼り付けが入力欄を開かない、`moveOut` があっても `ErrMove` にならない。取り下げた頼みと `until` を過ぎた頼みは、あとで届いても閉じない (`-race`)。残した・取り下げ済み・期限切れのそれぞれのあとで、`open` と 2 回目の `quit` が画面に届く。`quits` を誰も受け取らないとき (`$EDITOR` の間)、書いてある値が `writing`・`busy` ならすぐその語が返る。決めたあとの 2 つ目の頼みも `closing` (値が `busy` に戻ったあとも)
  - `internal/tuiopen` `-run TestQuit`: 要求の形 (`until` なし・5 秒より先・`target` 付き)、`off`、知らない `why`、答えの形の誤り、答えないとき、答えの前に切れたとき、答えない `<pid>.sock` を数えること、入れ替わった相手には送らない。テストのバイナリを子のプロセスで動かし、`closing` のあと終わるまで返らない・レーンのロックが空いている・すぐ同じレーンで `Serve` できる・終わらなければ `closing`
  - `cmd/yugao` `-run TestTUIQuit`: 1.1 の表の `state`・`reason`・終了コード・JSON、1.3 の文 (日英)、`old_tui` (知らない `op` を `bad request` で断る偽の TUI)、`ambiguous`、`--to`、`--lane` と `--to` の両方、`YUGAO_LANE` を読まない
- [x] 2.6 文書: `docs/cli.md` (`tui quit` の章、`--lane` の表、終了コードの表、前の版の CLI の注意)、`docs/tui.md` (外から閉じる・打ち始めた字がシェルに入りうること・送り待ちは起こし直すまで送られないこと・`quit` という名前の変更・`remote_open`)、`docs/mcp.md` (道具は無い)、`docs/en/` の同じ所、`CLAUDE.md` の `internal/cli`・`internal/tuiopen` の行
- [ ] 2.7 仕上げ: archive と `npm run -s spec:validate`

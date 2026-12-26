# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。段は 2 つ、1 段 = 1 PR。Issue #413 の 2 つ目 (出した直後の一覧の線) の PR が main に入ってから始める (同じ `internal/app/publish_stack.go` に触るため)。文言は `internal/i18n` の組 (日本語と英語)、文書は日本語版と英語版を同じコミットで。マイグレーションは無い。テストは一時のフォルダと偽の GitHub だけで行い、sleep を使わない。

## 1. 「送るもの」の `stack` の行・承認・残りのやり直し (design.md 2〜5 章。中)

- [ ] 1.1 `internal/app/publish_stack.go`: `layersUnder` に、いちばん上の段が下の PR の上に載っているか (`StackLayer.Stale`) を足す (比べている下の head が何かを先に確かめる)。`prepareLayers` は 1 段のとき、`stackWith` のエラーを画面のエラーにせず `Why` にし、選べないときも行のための `PublishPreview.Stack` を返す。初めの値 (足すなら入れる・新しく作るなら外す・承認し直しなら前の選び。止まったのが `publish_pr` なら外す)。すぐ下がほかの人の PR なら、注意を増やさない
- [ ] 1.2 `internal/app/send_list.go` の `sendList`、`internal/app/send_list_scenes.go` の `listScene`: 下に PR のある段があれば 1 段でも `prepareLayers` を通す。`ErrSeveralLayers` は 2 段以上だけ。**ブラウザも使う `internal/app/publish.go` の `Prepare` の条件は段 1 では変えない** (「1 段も含める」を内部の引数にし、`listScene` だけが渡す)。ブラウザの組と、ブラウザで残り 1 枚を stack に入れる今の道を壊さないため
- [ ] 1.3 `internal/readmodel/send.go`: `SendRowStack`、`Goes` (「PR を出す」と一緒のときだけ)、`publish()` (行の選びを `Stack` に写し、`Stack.Layers[0]` を今の選びで作り直す。外れていれば `Stack` を nil)。PR ができたあとの `stack` の行は、`Kind` でどの種類にも数えない (「返信」にしない)。`stack` の行の `Digest` は足す先 (`AddTo`・`With`・枚数) から作る。`SendOp` は、`Result.Made` から「PR を出す」と `stack` の 2 つに分ける
- [ ] 1.4 `internal/app/send_list_scenes.go` の `listing.publish`・`pickScene` (行と初めのチェック)、`internal/app/send_list.go` の `sendRowOrder`・`ops`・`opKeys`・`sendOpOf`・`stuckOps`・`sendProgress`・`StopSending`・`sendCount`: `publish_stack` を行に結ぶ (PR がまだなら「PR を出す」、できていれば `stack`)。`OpsOfChange` は全部の段に同じ操作を返すので、操作の `ChangeID` が自分のものだけに絞る。タブの数 (`sendCount`) には残ったときだけ入れ、`SendList.Count` とそろえる。`outbox.InOrder` は送る順にも使うので変えず、一覧のための見分けを別に置く
- [ ] 1.5 承認: `internal/app/approval_kinds.go` の `opIn` と `internal/app/approve_all.go` の `ApproveAll`・`seeing.of` が 1 段の `publish_stack` を通す (push と PR の「見た」を求める。2 段以上は断る)。`layersPlan.alone` は 2 段以上だけ。TUI の専用の画面の口 `ApproveLayers` は 1 段を必ず断る (`internal/app/seen_proof.go` の `onOwnScreen` が `lastLayer` で「見た」を飛ばさないように)
- [ ] 1.6 残り: `RetryStack` (新しい。画面に出した操作の id を受け取り、`stack` だけ残った `failed` のものなら同じ署名のまま送り直す。違えば断る)。「全部の段の PR ができた `publish_stack`」を見分ける関数を 1 つ作り、`internal/app/approval_gate.go` の `opsState.together`・`againOf`、`internal/app/respond.go` の `canRespond`・`respondPlan.build` で除く (捨てない)。除くのは `failed`・`held` のものだけ (送っている途中・やり直し待ちのものまで除くと、「送っている途中は新しい承認を作らない」が破れる)。merge と base を合わせる操作の決まりは変えない
- [ ] 1.7 `internal/tui`: `send_scenes.go` (`wish`・`publishBody`・`withPair`)、`send_progress.go` (`sendKindWord`・`what`・`rowLines`・`opLines`・merge の行)、`send_item.go` (右の欄)、`send.go` (`y` で `ApproveAll` のあとに `RetryStack`。`RetryStack` だけ失敗したら「ほかは承認しました」とわけ。`showsList` で足す先・下の PR・枚数・足せるかを比べる)、`text_send.go`、ポートと偽 (`fake_test.go`)。`publish_stack.go` の「残りの 1 枚」の表示を消し、1 段になったら「送るもの」へ移す。概要の送信の欄は、1 段なら「PR を出す」と出す (`respond.go`)
- [ ] 1.8 テスト: `internal/readmodel` (行と `publish()`)、`internal/app` (2.3 の表の全部・初めの値・`StackPulls` の失敗でも PR は出せる・「見ていない」で断る・返信の承認が残りを捨てない (TUI・ブラウザ・下の段の変更)・外して承認したあとの開き直し・`ApproveLayers` が 1 段を断る・ブラウザの組と残り 1 枚が今のまま・返信の組と `stack` の残り・画面のあとに下の PR や stack が変わる)、`internal/wire` (偽の GitHub: 足す・新しく作る・外す・送る前に下が merge・上に別の PR・応答が切れる・`y` のやり直しで PR が 1 つのまま・前の版の `publish_pr`)、`internal/tui` (幅 80 と 120、design.md の絵)
- [ ] 1.9 文書: `docs/tui.md` (「送るもの」「積んだ PR を下からまとめて出す」)・`docs/github.md`・`docs/guide/stacked-prs.md`・`docs/guide/open-pr.md`・`docs/troubleshooting.md` (残りがあると merge と base を合わせる操作が始められないこと) と英語版

## 2. ブラウザ・組・`approval show` (design.md 4 章の 6・6 章。小)

段 1 だけが main に入った間、ブラウザは今のまま動く (1.2)。

- [ ] 2.1 `internal/app/publish.go` の `Prepare` を、ブラウザでも 1 段で `prepareLayers` に通す。`internal/app/webpicks.go` (`applyPublishStack`)・`internal/app/webapprove.go` (`ApproveInputOf` の `lastLayer`)・`internal/webui/approve.go` (組から外すのは 2 段以上だけ)・`internal/webui/assets/app.js` (1 段の並び・選べないわけ・確認の一覧)
- [ ] 2.2 `internal/app/approval_show.go` の `publish`: 注意を 1 行足す (JSON のキーは増やさない)
- [ ] 2.3 テスト: `internal/webui` (選ぶ・外す・組・選べないとき)、`internal/app` (`approval show` の注意。GitHub に問い合わせない)
- [ ] 2.4 文書 `docs/web.md`・`docs/cli.md`・`docs/mcp.md` と英語版。archive と `npm run -s spec:validate`

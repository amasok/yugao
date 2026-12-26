# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。段は 3 つ、1 段 = 1 PR。Issue #413 の 2 つ目 (出した直後の一覧の線) は main に入っている (`keepStack` が、送ったあとに読んだ stack の並びを手元に書く。1 段でもそのまま使い、変えない)。文言は `internal/i18n` の組 (日本語と英語)、文書は日本語版と英語版を同じコミットで。マイグレーションは段 2 の 1 つだけ。テストは一時のフォルダと偽の GitHub だけで行い、sleep を使わない。

## 1. 「送るもの」の `stack` の行・承認・残りのやり直し (design.md 2〜5 章。中)

- [x] 1.1 `internal/app/publish_stack.go`: `layersUnder` に、いちばん上の段が下の PR の上に載っているか (`StackLayer.Stale`) を足す (比べている下の head が何かを先に確かめる)。`prepareLayers` は 1 段のとき、`stackWith` のエラーを画面のエラーにせず `Why` にし、選べないときも行のための `PublishPreview.Stack` を返す。初めの値 (足すなら入れる・新しく作るなら外す・承認し直しなら前の選び。止まったのが `publish_pr` なら外す)。すぐ下がほかの人の PR なら、注意を増やさない
- [x] 1.2 `internal/app/send_list.go` の `sendList`、`internal/app/send_list_scenes.go` の `listScene`: 下に PR のある段があれば 1 段でも `prepareLayers` を通す。`ErrSeveralLayers` は 2 段以上だけ。**ブラウザも使う `internal/app/publish.go` の `Prepare` の条件は段 1 では変えない** (「1 段も含める」を内部の引数にし、`listScene` だけが渡す)。ブラウザの組と、ブラウザで残り 1 枚を stack に入れる今の道を壊さないため
- [x] 1.3 `internal/readmodel/send.go`: `SendRowStack`、`Goes` (「PR を出す」と一緒のときだけ)、`publish()` (行の選びを `Stack` に写し、`Stack.Layers[0]` を今の選びで作り直す。外れていれば `Stack` を nil)。PR ができたあとの `stack` の行は、`Kind` でどの種類にも数えない (「返信」にしない)。`stack` の行の `Digest` は足す先 (`AddTo`・`With`・枚数) から作る。`SendOp` は、`Result.Made` から「PR を出す」と `stack` の 2 つに分ける
- [x] 1.4 `internal/app/send_list_scenes.go` の `listing.publish`・`pickScene` (行と初めのチェック)、`internal/app/send_list.go` の `sendRowOrder`・`ops`・`opKeys`・`sendOpOf`・`stuckOps`・`sendProgress`・`StopSending`・`sendCount`: `publish_stack` を行に結ぶ (PR がまだなら「PR を出す」、できていれば `stack`)。`OpsOfChange` は全部の段に同じ操作を返すので、操作の `ChangeID` が自分のものだけに絞る。タブの数 (`sendCount`) には残ったときだけ入れ、`SendList.Count` とそろえる。`outbox.InOrder` は送る順にも使うので変えず、一覧のための見分けを別に置く
- [x] 1.5 承認: `internal/app/approval_kinds.go` の `opIn` と `internal/app/approve_all.go` の `ApproveAll`・`seeing.of` が 1 段の `publish_stack` を通す (push と PR の「見た」を求める。2 段以上は断る)。`layersPlan.alone` は 2 段以上だけ。TUI の専用の画面の口 `ApproveLayers` は 1 段を必ず断る (`internal/app/seen_proof.go` の `onOwnScreen` が `lastLayer` で「見た」を飛ばさないように)
- [x] 1.6 残り: `RetryStack` (新しい。画面に出した操作の id を受け取り、`stack` だけ残った `failed` のものなら同じ署名のまま送り直す。違えば断る)。「全部の段の PR ができた `publish_stack`」を見分ける関数を 1 つ作り、`internal/app/approval_gate.go` の `opsState.together`・`againOf`、`internal/app/respond.go` の `canRespond`・`respondPlan.build` で除く (捨てない)。除くのは `failed`・`held` のものだけ (送っている途中・やり直し待ちのものまで除くと、「送っている途中は新しい承認を作らない」が破れる)。merge と base を合わせる操作の決まりは変えない
- [x] 1.7 `internal/tui`: `send_scenes.go` (`wish`・`publishBody`・`withPair`)、`send_progress.go` (`sendKindWord`・`what`・`rowLines`・`opLines`・merge の行)、`send_item.go` (右の欄)、`send.go` (`y` で `ApproveAll` のあとに `RetryStack`。`RetryStack` だけ失敗したら「ほかは承認しました」とわけ。`showsList` で足す先・下の PR・枚数・足せるかを比べる)、`text_send.go`、ポートと偽 (`fake_test.go`)。`publish_stack.go` の「残りの 1 枚」の表示を消し、1 段になったら「送るもの」へ移す。概要の送信の欄は、1 段なら「PR を出す」と出す (`respond.go`)
- [x] 1.8 テスト: `internal/readmodel` (行と `publish()`)、`internal/app` (2.3 の表の全部。もっと下だけが stack に入っている場面も・初めの値・`StackPulls` の失敗でも PR は出せる・「見ていない」で断る・返信の承認が残りを捨てない (TUI・ブラウザ・下の段の変更)・外して承認したあとの開き直し・`ApproveLayers` が 1 段を断る・ブラウザの組と残り 1 枚が今のまま・返信の組と `stack` の残り・画面のあとに下の PR や stack が変わる)、`internal/wire` (偽の GitHub: 足す・新しく作る・外す・送る前に下が merge・上に別の PR・応答が切れる・`y` のやり直しで PR が 1 つのまま・前の版の `publish_pr`)、`internal/tui` (幅 80 と 120、design.md の絵)
- [x] 1.9 文書: `docs/tui.md` (「送るもの」「積んだ PR を下からまとめて出す」)・`docs/github.md`・`docs/guide/stacked-prs.md`・`docs/guide/open-pr.md`・`docs/troubleshooting.md` (残りがあると merge と base を合わせる操作が始められないこと) と英語版

## 2. エージェントの案 (design-agent.md。中)

段 1 だけが main に入った間、案は無く、初めの値は design.md 2.3 の表のまま。

- [x] 2.1 `internal/store/schema.go`: 47 番 `stack_proposals` (番号は取り込むときにリーダーが決める)。`internal/store` に読み書き (知らない値・形の違う行は「案なし」。長さの上限と termsafe)、変更が PR に結ばれるとき (`SetPublished` と、今ある PR に結ぶ道) に同じ取引で消す。`internal/domain/review` に型 `StackProposal` と検査、`internal/domain/actor/actor.go` に `OpProposeStack` (エージェントだけ・自分の変更だけ (`mineOnly`))
- [x] 2.2 `internal/app/review.go`: `ProposeStack` と、題・本文と一緒に 1 つの取引で書く道 (`describe`)。断る条件は design-agent.md 2.2 (`checkTalked` は題・本文を渡したときだけ。下の変更の探し方は `layersUnder` とそろえる)。`internal/app/agent.go` の面に足す。`internal/app/query.go`・`internal/readmodel/readmodel.go` に `proposed_stack`
- [x] 2.3 `internal/mcpserver/tools.go` の `UpdateDescriptionInput`・`updateDescription`、`text_schema.go`・`text_tools.go`、流れは道具の説明 (`update_description`・`set_base`) に書く (`server.go` の案内の文は英語が上限の 3,000 字いっぱいなので足さない)、`testdata/*.golden.json`。`internal/cli/review.go` の `review describe --stack`、`text_help_review.go`
- [x] 2.4 初めの値: `internal/app/publish_stack.go` の `prepareLayers` (前の承認の選び → 合う案 → 表の値。合うかは `stackWith` の `AddTo` と `With` の数で決める。2 段以上は `none` だけを見る)、`internal/app/send_list_scenes.go` の `listing.publish` (下が main などで段が無いときも、使えない案の選べない行を出す)・`pickScene`、`internal/readmodel/send.go` (行の `Agent`・案のわけ。`Digest` には案を入れず、足す先だけ)、`internal/tui/send_progress.go`・`send_item.go`・`send.go` (`showsList` で案も比べる)・`publish_stack.go` (2 段以上の画面の「agent の案」)
- [x] 2.5 テスト: 案の 3 つの値・消す・知らない値・長い値・断る条件・題と一緒のときに片方だけ書かれない・表の行を直に書き換えたとき・合わない案 (base が違う・もう stack にある・まだ無い・途中・もっと下だけが入っている・base が main)・2 段以上の画面の `none`・未解決のスレッドがあるときの `stack` だけと題も一緒・PR ができたら消える・人が外したあとに案が変わる・案だけでは何も送られない・`set_base` のあと「見ていない」に戻る・CLI と MCP が同じ形
- [x] 2.6 文書 `docs/mcp.md`・`docs/cli.md` (積む先は `set_base`、stack は `update_description` の `stack` という流れ)・`docs/tui.md`・`docs/guide/stacked-prs.md` と英語版

## 3. ブラウザ・`approval show` (design.md 4 章の 6・6 章。小)

段 2 までの間、ブラウザは今のまま動く (1.2)。

- [x] 3.1 `internal/app/approval_kinds.go` の `screenFlow` (ブラウザの画面を作る口) を、1 段でも `prepareLayers` に通す (`Prepare` は TUI の専用の画面と `PrepareTogether` も使うので変えない)。stack を GitHub から読めないわけは、ブラウザでは決まった文にする (承認の前に画面を作り直して比べるので、毎回違う文だと承認できない)。`internal/app/webpicks.go` (`applyPublishStack`)・`internal/app/webapprove.go` (`ApproveInputOf` の `lastLayer`)・`internal/webui/approve.go` (組から外すのは 2 段以上だけ)・`internal/webui/assets/app.js` (1 段の並び・選べないわけ・確認の一覧)
- [x] 3.2 `internal/app/approval_show.go` の `publish`: 注意を 1 行足す (案があれば案も。JSON のキーは増やさない)。ブラウザのチェックに「agent の案」を出す
- [x] 3.3 テスト: `internal/webui` (選ぶ・外す・組・選べないとき)、`internal/app` (`approval show` の注意。GitHub に問い合わせない)
- [x] 3.4 文書 `docs/web.md`・`docs/cli.md`・`docs/mcp.md` と英語版。`npm run -s spec:validate`
- [x] 3.5 archive

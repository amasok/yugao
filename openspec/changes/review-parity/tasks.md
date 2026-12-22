# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に、**`pr-followup` の全段を取り込み、archive したあとで**始める (specs の「対応の画面の案のキー」の MODIFIED は、`pr-followup` の archive で `openspec/specs/` に入った要件を直すため。先に archive しようとすると断られる)。3 つの段に分け、1 段 1 PR にする。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. キーをそろえる (#277、design.md 1・2 章)

- [x] 1.1 `internal/tui/response.go` の `key`: `x` → 案を捨てる、`t` → 今の `x` (`SetResolveOnSend`)、`d` → `diffAtThread` (どの段でも)、`Q` → 案内だけ、`D` → 自分の下書きだけ (案の上では案内)。`respKeys` の案内 (design.md 1.1)
- [x] 1.2 `internal/tui/response_proposal.go`: `dropProposal`・`planKey` を `x` に。受け入れ待ちの対応案も y/N で確かめる。問いに「送るときに解決は t」。受け入れた対応案は対応の画面用の問いを別に作る (共用の `tConvDropPlanAsk` は変えない)。捨てる案が無いときの 2 つの文 (design.md 2.1 の表)。`footer`
- [x] 1.3 `internal/tui/thread.go` の `key`・`keys`: 解決は `X` だけ、`x` は案内だけ。`internal/tui/comments.go` の `key`: `C` → `openWholeComment`、`c` は案内だけ
- [x] 1.4 `internal/tui/sendall.go` の `key`: `t` → 返信の行の「解決も」、`x` は案内だけ (ほかの人の PR)。`confirmHeld` の並びの `x` を `t` に
- [x] 1.5 文: `text_respond.go`・`text_read.go`・`comments_text.go`・`help_screens_text.go` のキーの語と `?` の一覧 (`tRespNoLocal` の `Q`、`tComHelp` の「`c` レビュー全体のコメント」は「`C` 全体のコメント」に)。前のキーの案内の文
- [x] 1.6 文書: `docs/tui.md` (`tui open --approval` の段落・ほかの人の PR のレビューの節・キーの表のコメントのタブ/スレッド/送る前の確認/対応の画面・「対応の画面」の節)・`docs/getting-started.md`・`docs/workflow.md`・`docs/usecases.md` (スレッドの `x` で解決) と英語版
- [x] 1.7 (design.md の Q1。2026-12-22 に「そろえる」と決定) `internal/tui/publish.go` の `key`・`revKey`: レビュアーを足すのを `a` に、`+` は案内だけ。`confirmHeld` の並び・`tPubHelp`・`docs/tui.md` の確認の画面の行と英語版。この変更の specs に、pr-publish の「PR を出す確認の画面でレビュアーを選ぶ」と「レビュアーの名前を確かめて id に直す」の MODIFIED (`+` → `a`) を足す
- [x] 1.8 テスト: design.md 6 章の段 1

## 2. 送ったあとの表示 (#278 の 1〜3、design.md 3.1〜3.4)

- [x] 2.1 `internal/app/query.go`: `changeView.sentLine` と、`visible` の人が見るときだけの分け (design.md 3.2 の 4 つの条件)。`visibleToAnyAgent` は変えない。残したスレッドの印を `internal/readmodel` のスレッドに足し (`json:"-"`)、TUI の語「送った」(`internal/tui/render.go` の `stateWord`) にする。取り込めたかを数えるのは、yugao の印が付いたコメントだけにする (ブラウザで書いた同じ文のコメントで、先に外れないように)。テストも足す
- [x] 2.2 `internal/tui/github.go`・`overview.go`: `listsThreads(ov)`。`published` だけを見ている `ghThreadLines`・`selectable`・`ghOverviewKey` (`enter`/`n` の条件も)・`filesAndThreads`・`overviewLines`・`overviewView.lines`・概要の案内と `?` の文を `theirs` でも。選びは見えている行だけ (design.md 3.3)。見出しの数と「相手の返事待ち」
- [x] 2.3 `internal/readmodel` の `PublishOp`・`FromOps`: `Event`・`Lines`・`HasBody` (`json:"-"`)。`internal/tui/respond.go` の `opName`・`publish.go` の `overviewOutbox`: 種類と件数。`tOpBody` を「レビュー全体のコメント」に
- [x] 2.4 `internal/readmodel` の `SendResult.Review` (`json:"-"`) と `internal/app/sender.go` の `finishReview` (下書きのレビューに積んだときの終わりの処理も): 種類と件数。`internal/tui/publish.go` の `gotSend` (2 つ以上なら今の文)
- [x] 2.5 文書: `docs/tui.md` の概要とほかの人の PR のレビューの節・`docs/github.md` と英語版
- [x] 2.6 テスト: design.md 6 章の段 2

## 3. 前の head への agent の全体コメント (#278 の 4、design.md 3.5)

- [x] 3.1 `internal/store/schema.go` の末尾: `gh_replies` に `head_oid TEXT` (NULL 可)。番号は `pr-followup` 段 4 のマイグレーションの次。`internal/store/reply.go`: `replyCols`・`scanReply`・`InsertReply`・`UpdateReply`
- [x] 3.2 `internal/domain/review/reply.go`: `GHReply.HeadOID`。`WriteDraft` が書くとき・書き直すときに変更の head を入れる。受け入れ・選び・メモの操作では変えない
- [x] 3.3 `internal/app/review_send.go` の `localReview`: 受け入れ待ちの前の head の案を一覧から外し、⚠ を足す。人の文は残して ⚠。oid は形を確かめて 7 字だけ出す
- [x] 3.4 `internal/tui/review_proposal_text.go` の `proposalNote`: 全体のコメントの ⚠ があるときは重ねない (値で分ける)。`internal/webui/approve.go` と `approval show` でも同じ
- [x] 3.5 文書: `docs/tui.md`・`docs/github.md`・`docs/agents.md` (前の head の全体コメントは書き直す) と英語版
- [x] 3.6 テスト: design.md 6 章の段 3
- [ ] 3.7 仕上げ: `openspec validate review-parity --strict` で「Archive would refuse」が出ないことを確かめて archive

デザインカンプ (リポジトリの外) は、段 1・2 を取り込んだあとにリーダーが直す。

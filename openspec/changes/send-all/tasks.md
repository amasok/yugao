# 作業: 送るものを 1 つの画面でまとめて承認する (`send-all`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。ブランチは `send-all-<段>`。順に取り込む。段 1〜3 は画面を変えない。段 4〜6 は同じリリースに入れる (入り口が混ざった版を出さない)。`stacked-prs` と `pr-artifacts` の残りの段と同じファイルを触るので、始める前に main を取り込む。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- 偽の GitHub と `gitfixture` だけを使い、sleep を使わない。承認の指紋と署名の golden を変えない。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。文書は日本語版と英語版を同じコミットで。

## 1. 見た記録 (design-approve.md 1 章。中)

- [ ] 1.1 `internal/domain/review/send_seen.go`: item の名前・`SeenDigest`・署名のメッセージ (`SeenMessage`)
- [ ] 1.2 `internal/store/schema.go` の末尾に `send_seen`、`internal/store/send_seen.go`: 読み・置き換え・消す
- [ ] 1.3 `internal/domain/actor`: `OpMarkSendSeen` (`user:tui` だけ)。専用の鍵 (`SignLink` と同じ作り方)。`internal/app/send_seen.go`: `MarkSendSeen`・`sendSeenOf` (署名と指紋を確かめて item ごとに返す)
- [ ] 1.4 `internal/app/converse.go` の `AcceptSeen`・`rewrite.go` の `AcceptRewrite`・TUI から下書きを保存する口で、同じ Tx に記録する
- [ ] 1.5 テスト: design-approve.md 6 章の「見た記録」と「権限」

終わり: 記録が書かれ、書き換えると外れる。画面と承認は変わらない。

## 2. まとめての承認 (design-approve.md 2・3 章。大)

- [ ] 2.1 `internal/app/approval_core.go`: `queueAll` (全部 build → 照合 → 捨てる → settle → 署名)。`queue`・`queueGroup` をその上に載せる
- [ ] 2.2 `internal/app/approve_all.go`: `SendSelection`・`ApproveAll`・`ErrStillSending`・`ErrNotSeen`・`ErrLabelSplit`。`internal/domain/actor` の表
- [ ] 2.3 `internal/app/approval_kinds.go`: 種類ごとに見た記録の item を返す欄。`SeenProof` を求めるのは `ApproveAll` だけ (今の TUI の確認の画面は、段 4〜6 で置き換わるまでそのまま)
- [ ] 2.4 `internal/app/approval_gate.go`・`respond.go` (`canRespond`・`planRespond`)・`edit.go` (`planEdit`)・`artifact_send.go` (`planArtifact`): 互いの止め合いを design-approve.md 3 章に直す。artifact は push のあとの head で組み立てる。push を外せるようにする (GitHub に無い修正コミットが付く返信があれば断る)。全部の plan に 1 つの時刻を渡す
- [ ] 2.5 `internal/archtest`: 承認の種類は見た記録の item を持つ
- [ ] 2.6 テスト: design-approve.md 6 章の「承認」

終わり: 1 回の呼び出しで 3 種類の承認が入り、1 つでも断られれば何も入らない。

## 3. 送る順と独立した保留 (design-approve.md 4.1・4.2。中)

- [ ] 3.1 `internal/domain/outbox/order.go`: 順・待つ相手・`NextOf` (今回は飛ばす集合を取る)。`outbox.Next` を使う所を置き換えて消す
- [ ] 3.2 `internal/app/sender.go`: `drain` を変更ごとに選ぶ形へ。待つものを保留にする。API の不通・認証・回数の制限は全部を、git の不通は push を待つものだけを止める。上限を件数に合わせる
- [ ] 3.3 テスト: design-approve.md 6 章の「送り出し」

終わり: 返信の 1 つが断られても、ほかの返信と題と本文は届く。落ちて起動し直しても 1 つずつ。

## 4. 画面: 自分の PR (design.md 2・3 章、design-entry.md 1・2・4 章。大)

- [ ] 4.1 `internal/readmodel/send.go`: `SendList`・`SendItem` (種類・何・書き手・状態・中身・注意・選べないわけ)。`internal/app/send_list.go`: 種類ごとの Prepare から 1 つの一覧を作る (GitHub の読みは 1 回にまとめる)
- [ ] 4.2 `internal/tui/send.go` (一覧)・`send_item.go` (中身)・`send_progress.go` (進み具合と残り)・`send_keys.go`・`text_send.go`。`confirm_flow.go` の 1 秒・貼り付け・busy の守りを使う
- [ ] 4.3 どこからでも `S`: `publish.go` の `publishOverviewKey` から `openSend` を出し、`tabs.go` の `tabsView.key`・`thread.go`・`bodyview.go`・`artifacts.go` から呼ぶ。`esc` で元の場所 (`motion.go` の履歴)。`E` と artifacts の `enter` の近道
- [ ] 4.3b タブの右の数: `tabs.go` の `bar`・`tabCounts`、縮め方 (design-entry.md 2 章)
- [ ] 4.4 `pr-artifacts` の仕様 (「artifact を付ける確かめの画面」「…開かないとき」) が取り込まれていれば、この変更の `specs/` に MODIFIED で足す (まだなら、取り込みを先にする)。自分の PR から `sendall.go`・`edit.go`・`artifact_confirm.go` の確認の画面を外す
- [ ] 4.5 `p` の見せ方 (design.md 2.6)、注意 (3.4)、`moved_keys.go`・`key_table.go`・`help_text.go`
- [ ] 4.6 テスト: design-approve.md 6 章の「画面」。5 つのタブとスレッドで `S` → `esc` で同じ行に戻る、入力欄では字になる、数が 0・見ていない・保留・幅 60/80/120 の描画

終わり: 自分の PR の全部が `S` → `y` 1 回で送れる。`E` は同じ画面を開く。

## 5. 画面: PR を出す前・ほかの人の PR・merge (design.md 2.2・2.7。中)

- [ ] 5.1 `internal/app/send_list.go`: `PublishPreview`・`ReviewPreview` の行。`internal/tui/send.go`: `D`・`v`・`l`・`a`
- [ ] 5.2 `P` の近道。`publish.go`・`review_send.go`・`sendall.go`・`body_confirm.go` の確認の画面を消す。APPROVE の案の守りは「レビュー」の行に移す
- [ ] 5.3 `internal/tui/merge.go`: まだできないときも画面を開き、足りないものを並べる。`M` をどのタブからでも (決めることの 7 が A のとき)
- [ ] 5.4 テスト: 2 つの場面の描画と、取り下げの提案・未解決のスレッドの注意

終わり: 3 つの場面が同じ画面とキー。`y` のあとの問いが無い。

## 6. 組とダッシュボード (design-entry.md 3 章、design-approve.md 5 章。中)

- [ ] 6.1 `internal/app/send_list.go`: 組の PR を並べる。`approve_all.go`: 組の一部の承認・一緒の印。TUI の `ApproveGroup`・外す/戻すの口を消す (ブラウザの口は残す)
- [ ] 6.2 `internal/tui/dash_approvals.go`・`dash_groups.go`・`dash_reviews.go`・`dash_results.go`: 1 行 1 PR、数、`enter`・`S`。`dash.go`: 「1」「2」「3」の行の `S`。`group.go` を消す
- [ ] 6.3 テスト: 2 つの PR の一部だけの承認、一緒の印、merge の件、頼んだことの結果

終わり: 「4 承認待ち」のどの行からも同じ画面が開く。組の画面が無い。

## 7. ブラウザ・agent・文書・後片付け (design-approve.md 4.3・4.4。中)

- [ ] 7.1 `internal/webui/approve.go`: 開いた中身の指紋をつなぎごとに持ち、begin と finish で確かめる
- [ ] 7.2 `internal/cli`・`internal/mcpserver`: 案内の文を「S で送るもの」に
- [ ] 7.2b 「PR をつなぐ」の文 (design-entry.md 5 章)
- [ ] 7.3 使わなくなった文・キー・承認の口 (TUI の種類ごとの Approve) を消し、残る口 (ブラウザ) も `SeenProof` 無しでは積めないようにする。`internal/archtest` で確かめる。`docs/design/tui-views.md`
- [ ] 7.4 `docs/tui.md`・`docs/guide/` (早見表は `go run -C scripts/helpkeys .`)・`docs/cli.md`・`docs/mcp.md`・ADR 0100 と英語版。版を上げた直後に下書きが 1 回「見ていない」になることを書く
- [ ] 7.5 全体のセキュリティの見直しを 1 回

終わり: 文書と画面の言葉がそろい、開いていない画面はブラウザでも承認できない。

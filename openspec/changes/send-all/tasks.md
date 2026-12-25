# 作業: 送るものを 1 つの画面でまとめて承認する (`send-all`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。ブランチは `send-all-<段>`。順に取り込む。段 1〜3 は画面を変えない。段 4〜6 は同じリリースに入れる (入り口が混ざった版を出さない)。`stacked-prs` と `pr-artifacts` の残りの段と同じファイルを触るので、始める前に main を取り込む。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- 偽の GitHub と `gitfixture` だけを使い、sleep を使わない。承認の指紋と署名の golden を変えない。
- 人に見せる文は `internal/i18n` の組 (日本語と英語)。文書は日本語版と英語版を同じコミットで。

## 1. 見た記録 (design-approve.md 1 章。中)

- [x] 1.1 `internal/domain/review/send_seen.go`: item の名前・`SeenDigest`・署名のメッセージ (`SeenMessage`)
- [x] 1.2 `internal/store/schema.go` の末尾に `send_seen`、`internal/store/send_seen.go`: 読み・置き換え・消す
- [x] 1.3 `internal/domain/actor`: `OpMarkSendSeen` (`user:tui` だけ)。専用の鍵 (`SignLink` と同じ作り方)。`internal/app/send_seen.go`: `MarkSendSeen`・`sendSeenOf` (署名と指紋を確かめて item ごとに返す)
- [x] 1.4 `internal/app/converse.go` の `AcceptSeen`・`rewrite.go` の `AcceptRewrite`・TUI から下書きを保存する口で、同じ Tx に記録する
- [x] 1.5 テスト: design-approve.md 6 章の「見た記録」と「権限」

終わり: 記録が書かれ、書き換えると外れる。画面と承認は変わらない。

## 2. まとめての承認 (design-approve.md 2・3 章。大)

- [x] 2.1 `internal/app/approval_core.go`: `queueAll` (全部 build → 照合 → 捨てる → settle → 署名)。`queue`・`queueGroup` をその上に載せる
- [x] 2.2 `internal/app/approve_all.go`: `SendSelection`・`ApproveAll`・`ErrStillSending`・`ErrNotSeen`・`ErrLabelSplit`。`internal/domain/actor` の表
- [x] 2.3 `internal/app/approval_kinds.go`: 種類ごとに見た記録の item を返す欄。`SeenProof` を求めるのは `ApproveAll` だけ (今の TUI の確認の画面は、段 4〜6 で置き換わるまでそのまま)。push の指紋の「GitHub の今の oid」は、PR を出す前は空にする (`SeenPushItem`。記録の側と同じ決まり)
- [x] 2.4 `internal/app/approval_gate.go`・`respond.go` (`canRespond`・`planRespond`)・`edit.go` (`planEdit`)・`artifact_send.go` (`planArtifact`): 互いの止め合いを design-approve.md 3 章に直す。artifact は push のあとの head で組み立てる。push を外せるようにする (GitHub に無い修正コミットが付く返信があれば断る)。全部の plan に 1 つの時刻を渡す
- [x] 2.5 `internal/archtest`: 承認の種類は見た記録の item を持つ
- [x] 2.6 テスト: design-approve.md 6 章の「承認」

終わり: 1 回の呼び出しで 3 種類の承認が入り、1 つでも断られれば何も入らない。

## 3. 送る順と独立した保留 (design-approve.md 4.1・4.2。中)

- [x] 3.1 `internal/domain/outbox/order.go`: 順・待つ相手・`NextOf` (今回は飛ばす集合を取る)。`outbox.Next` を使う所を置き換えて消す
- [x] 3.2 `internal/app/sender.go`: `drain` を変更ごとに選ぶ形へ。待つものを保留にする。API の不通・認証・回数の制限は全部を、git の不通は push を待つものだけを止める。上限を件数に合わせる
- [x] 3.3 テスト: design-approve.md 6 章の「送り出し」

終わり: 返信の 1 つが断られても、ほかの返信と題と本文は届く。落ちて起動し直しても 1 つずつ。

## 4. 画面: 自分の PR (design.md 2・3 章、design-entry.md 1・2・4 章。大)

- [x] 4.1 `internal/readmodel/send.go`: `SendList`・`SendItem` (実装の名前は `SendRow`。種類・何・書き手・状態・中身・注意・選べないわけ)。`internal/app/send_list.go`: 種類ごとの Prepare から 1 つの一覧を作る (GitHub の読みは 1 回にまとめる)
- [x] 4.2 `internal/tui/send.go` (一覧)・`send_item.go` (中身)・`send_progress.go` (進み具合と残り)・`send_keys.go`・`text_send.go`。`confirm_flow.go` の 1 秒・貼り付け・busy の守りを使う
- [x] 4.3 どこからでも `S`: `publish.go` の `publishOverviewKey` から `openSend` を出し、`tabs.go` の `tabsView.key`・`thread.go`・`bodyview.go`・`artifacts.go` から呼ぶ。`esc` で元の場所 (`motion.go` の履歴)。`E` と artifacts の `enter` の近道
- [x] 4.3b タブの右の数: `tabs.go` の `bar`・`tabCounts`、縮め方 (design-entry.md 2 章)
- [x] 4.4 `pr-artifacts` の仕様 (「artifact を付ける確かめの画面」「…開かないとき」) が取り込まれていれば、この変更の `specs/` に MODIFIED で足す (まだなら、取り込みを先にする)。自分の PR から `sendall.go`・`edit.go`・`artifact_confirm.go` の確認の画面を外す
- [x] 4.5 `p` の見せ方 (design.md 2.6)、注意 (3.4)、`moved_keys.go`・`key_table.go`・`help_text.go`
- [x] 4.6 テスト: design-approve.md 6 章の「画面」。5 つのタブとスレッドで `S` → `esc` で同じ行に戻る、入力欄では字になる、数が 0・見ていない・保留・幅 60/80/120 の描画。勧められたレビュアーの初めのチェック (GitHub で draft・draft でない・開いている間に変わったとき)

終わり: 自分の PR の全部が `S` → `y` 1 回で送れる。`E` は同じ画面を開く。

## 5. 画面: PR を出す前・ほかの人の PR・merge (design.md 2.2・2.7。中)

- [x] 5.1 `internal/app/send_list.go`: `PublishPreview`・`ReviewPreview` の行。`internal/tui/send.go`: `D`・`v`・`l`・`a`。`D` で、人が触っていない agent の勧めのチェックだけを合わせる (design.md 3.3)
- [x] 5.2 `P` の近道。`publish.go`・`review_send.go`・`sendall.go`・`body_confirm.go` の確認の画面を消す。APPROVE の案の守りは「レビュー」の行に移す
- [x] 5.3 `internal/tui/merge.go`: まだできないときも画面を開き、足りないものを並べる。`M` をどのタブからでも
- [x] 5.4 テスト: agent が勧めるレビュアーの初めのチェック (draft・draft でない・`D` で切り替え・人が触ったあとの切り替え・未対応が残る人・頼み済みの人・設定の候補)、2 つの場面の描画と、取り下げの提案・未解決のスレッドの注意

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

## 8. 自分の PR に自動でつなぐ (design-link.md。中。ほかの段と独立)

段 1〜7 のどこに入れてもよい。「送るもの」の見出しと「PR を出す」の行 (5.1・5.3) は、段 4・5 が先なら新しい画面に、後なら今の `P`・`S` の画面に付け、段 4・5 で移す。

- [x] 8.1 `internal/domain/review/link.go`: 条件の判定 (純粋な関数。足りないものを全部返す)。`internal/domain/actor`: `OpAutoLink`・`OpUnlinkPR`
- [x] 8.2 `internal/store/schema.go` の末尾に `auto_links`、`internal/store/github.go`: 書く・読む・外す (`SetPRLink` の逆と、写しを消す)
- [x] 8.3 `internal/github`: 同じ head の開いた PR を base を問わず読む。`PullRequestsOfHead` の形で fork の同名のブランチを混ぜず、読み切れたか (`Complete`) を返す。読み切れなければ自動にしない。`internal/testsupport/fakegithub`
- [x] 8.4 `internal/app/auto_link.go`: `AutoLink`・`UnlinkPR`。`sync_link.go` の `link` を使う。`internal/archtest/linksign_test.go` の表
- [x] 8.5 きっかけ (TUI だけ): `internal/app/sync.go` (変更を開いた・`ctrl+r`)・横断の自分の PR の一覧・案の行を見つけたとき。間隔。MCP の配線と `internal/approvalkey` は変えない
- [x] 8.6 `internal/tui/link.go`: 選ぶ画面・つないでいる PR の画面・`u`。`overview.go`・`dash.go` の一言。`internal/mcpserver` の案内の文
- [x] 8.7 テスト: design-link.md 6 章。文書 (`docs/tui.md`・`docs/mcp.md`・手引き) と英語版、ADR 0101・0108 の 7・0117 の改訂
- [x] 8.8 この段だけのセキュリティのレビュー (違う PR に送る道が無いか)

終わり: ブラウザで出した PR が、変更を開くだけでつながる。GitHub には何も書かない。外したものはつながらない。

## 9a. base が変わったら自動で合わせる (design-follow.md 1・2・4〜6 章。中。`stacked-prs` の段 2 のあと)

「送るもの」の段とは独立。段 8 とも前後を問わない。

- [x] 9a.1 `internal/app/align_base.go`: `openAlign` と承認を、捨てる承認が 0 件のときだけ通す `AutoAlign` にも使わせる。Tx の中で 0 件を確かめ直す。`internal/domain/actor`: `OpAutoFollow` (`user:tui` だけ)。`internal/archtest` の署名の口の表
- [x] 9a.2 `internal/store/schema.go` の末尾に `auto_follows`、書く・読む・50 件に切る
- [x] 9a.3 `internal/app/auto_follow.go`: TUI の取り込みのあとに下の段から順に動かす。止まったわけ・メモリの控え
- [x] 9a.4 `internal/tui`: 一言・概要の「yugao が合わせたもの」・確認の画面の間は始めない・merge の画面の base の注意
- [x] 9a.5 base の先頭を取ってくる: 早送りと同じ一時のリポジトリと `ffRun.updateRef`。リポジトリの中の通信の設定があれば取りに行かない
- [x] 9a.6 テスト: design-follow.md 8 章の base と重なり
- [x] 9a.7 ADR 0108 の 7 (署名する場面) を改める。`stacked-prs` を archive したあと、`pr-sync` の「base を合わせるのはユーザーの承認」をこの変更の MODIFIED にして、送っていない承認が無いときの自動の例外を本文に入れる (それまでは ADDED の要件が例外を言う)

終わり: 下の PR が merge されて base が変わっても、開くだけで合い、続けて送れる。

## 9b. Update branch に手元を追従させる (design-follow.md 3・7 章。中〜大。9a のあと)

- [ ] 9b.1 `internal/gitrepo`: 一時のリポジトリに head も取ってくる。`base を取り込んだ merge だけ` の判定。追跡の ref を早送りだけで進める
- [ ] 9b.2 `internal/app/fastforward.go`: 自動の早送りの口 (3.1 の条件をロックの中で確かめ直す)。`git status` を新しいファイルも見る形で
- [ ] 9b.3 `internal/config`: `[github] follow_branch`
- [ ] 9b.4 `internal/tui`: 変更を開いた・`ctrl+r` のときだけ動かす。一言・動かせないときの案内・`@` の下書き・終わるときに待つ (`FastForward.Stop`)
- [ ] 9b.5 テスト: design-follow.md 8 章の残り。文書 (`docs/tui.md`・`docs/github.md`・手引き) と英語版、ADR 0110 の 1・5
- [ ] 9b.6 この段だけのセキュリティのレビュー (作業中のものを失わないか・リポジトリの中のコマンドが動かないか・知らないコミットが入らないか)

終わり: きれいな手元は、変更を開くだけで GitHub に追いつく。作業中の手元は動かない。

## 10. asagao とそろえるキー (design-entry.md 6 章。小。ほかの段と独立)

段 4〜6 のあとに入れると、`S` の戻り方の作りをそのまま使える。先に入れるときは、今の移動の履歴 (`motion.go`) に積む。

- [ ] 10.1 `!`: `internal/tui/tabs.go`・`thread.go`・`bodyview.go`・`artifacts.go`・`dash.go`・一覧と管理の画面から「4 承認待ち」を開き、`esc`・`H` で元の場所に戻る
- [ ] 10.2 `@`: `internal/tui/ask_agent.go` の窓に `i 質問する` と対象を足す。`diff.go`・`thread.go`・`agent.go`・`response.go`・`bodyview.go`・コメントと openspec のタブから、カーソルの場所を渡して開く。質問を送る口は今の `i` と同じ (`threadtalk.go` の `writeOn`・`input.go` の `openLineQuestion`・`agent.go` の `openSay`) で、文を窓から渡せる形に分ける
- [ ] 10.3 足もとと `?` の文・`key_table.go`・`docs/tui.md`・手引き (早見表は `go run -C scripts/helpkeys .`) と英語版
- [ ] 10.4 テスト: `!` → `esc` で同じタブと行に戻る・入力欄と「送るもの」では動かない、`@` がどの場所でも同じ窓を開く・スレッドと行の上では質問が選ばれて文の欄にいる・質問の行き先が 4 つの場所で正しい・選びを変えても文が残る・確かめの問いと断るわけが `i` と同じ・対象が消えたら送らない

終わり: 待っているものは `!`、agent に聞くのは `@` で、どの画面でも通じる。前のキーも動く。

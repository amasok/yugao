# 設計: 承認待ちの一覧に、案と下書きの時刻を出す

Issue #374。1 段 (1 PR) で入れる。大きさは小。

## 1. 今の動き (コードで確かめたこと)

Issue の読みは合っていた。違いは 1 つだけ (下の 4)。

1. 件の時刻は `created_at` だけ。`review` は `proposed_event`・`proposal_old`・`drafts` (`waiting`・`accepted`・`hidden`) で、時刻は無い (`internal/readmodel/approval_list.go` の `ReviewMarks`)。
2. `created_at` は、変更の開いている回 (`rounds` の `closed_by` が空の行) の `handed_off_at`、無ければ変更の `created_at` (`internal/app/approval_list.go` の `approvalItems`、`internal/store/readonly_approval.go`)。回は、利用者がエージェントに番を渡すと開き、番が戻ると閉じる。だから、利用者の番で待っている件では、変更を作った時刻 (ほかの人の PR なら、レビューを始めた時刻) になる。案や下書きを置き直しても変わらない。
3. `docs/cli.md` の「承認を待ちはじめた時刻」は、上と合っていない。
4. **Issue に書かれていない点**: `edit_pr` の件の `created_at` は書き換えの案を最後に書いた時刻、`link_pr` の件は取り込みの案を置いた時刻で、この 2 つはもう「案の時刻」になっている。足りないのは `review_pr` だけ。
5. 時刻は store にある。`review_proposals.proposed_at` は置き直しで上書きされる (`PutReviewProposal`)。下書き (`gh_replies` の `state = 'draft'` の行) は `updated_at` を持ち、本文の書き換え・選び直し・受け入れのどれでも進む (`accepted_at` を入れる道は、同じ時刻で `updated_at` も進める)。
6. **下書きを捨てると行が消える** (`DeleteReply`)。捨てた時刻は、どこにもまとまっては残らない。エージェントの案を利用者が捨てたときは会話の記録 (`agent_messages` の `discarded`) に、エージェントが取り下げたときは `withdrawn_drafts` に時刻があるが、利用者が自分の下書きを消したときは何も残らない。

## 2. 出す欄

`review_pr` の件の `review` に、次の 2 つを足す。どちらも UTC の RFC 3339 で、無いときは欄ごと出さない (今の時刻の欄と同じ `omitzero`)。欄を足すだけなので `schema_version` は変えず、版 1 でも出す (`proposed_event` を足したときと同じ扱い)。

| 欄 | 値 | 出さないとき |
|---|---|---|
| `proposed_at` | store の案 (`review_proposals`) の `proposed_at` | 案が無い・形が違う・案のあとにレビューを承認した (`proposed_event` を `""` にするのと同じ条件)・時刻の形が違う |
| `drafts_updated_at` | `drafts.waiting` と `drafts.accepted` に数えた下書きのうち、最後に変わったものの時刻 (`updated_at` の最大) | 数えた下書きが 0・時刻の形が違う |

- `proposed_at` は、送り方だけの案 (種類が空で `proposed_event` が `""`) でも、案が生きていれば出す。置き直せば進むので、「置き直したか」が分かる。`proposal_old` が真でも出す。
- `drafts_updated_at` に入るのは、置く・直す・選び直す・受け入れる。**捨てる・取り下げるは入らない** (行が消えるため)。一番新しい下書きを捨てると、時刻は前の値に戻ることがある。だから「前より新しいか」ではなく、「前に読んだ値と違うか」を `drafts` の数と一緒に見る。このことを `docs/cli.md`・`docs/mcp.md` に書く。
- **画面と `--json` なしの表示では、種類が `案なし` のときは案の時刻を付けない** (`案なし (5 分前)` とは出さない)。JSON では、送り方だけの案のときに `proposed_event: ""` と `proposed_at` が一緒に出ることがある。
- **渡していないスレッドの下書き (`drafts.hidden`) の時刻は入れない。** 利用者が渡していない下書きをいつ触ったかを、エージェントに知らせないため。数だけは今までどおり `hidden` に出る。
- 確認の画面が外す下書き・ローカルのメモ・対応案は、数と同じく入れない (数える行と時刻を取る行を同じにする)。

例:

```json
"review": {
  "proposed_event": "REQUEST_CHANGES",
  "proposal_old": false,
  "proposed_at": "2026-12-25T05:03:11Z",
  "drafts": {"waiting": 3, "accepted": 1},
  "drafts_updated_at": "2026-12-25T05:10:42Z"
}
```

## 3. 読み方

マイグレーションは無い。今ある読み (`approvalReviews`、3 つの問い合わせ) に欄を足すだけで、問い合わせの数は増やさない。

- 案: `scanProposal` がもう `proposed_at` を読んでいる。`reviewMarks` (app) が、種類を出すのと同じ条件 (`HasProposal` で `sentAfter` でない) のときに時刻を渡す。
- 下書き: `reviewDraftsSQL` の最後の集計に、時刻を 2 つ足す。エージェントに見える行 (`seen`) だけの最大と、全部の最大。前者を CLI・MCP に、後者を TUI に使う (数の `WaitingSeen` と `Waiting` の使い分けと同じ)。`review.ReviewDrafts` に `UpdatedAt`・`UpdatedAtSeen` を足す。
- 時刻の列は、今の `approved_at` と同じく `sqlTime` で形を確かめてから比べ、合わない値は無いものとして扱う (store は sandbox から書けるフォルダにあるため)。本文は今までどおり読まない。
- 読む列が増えるので、`approvalColumns` (列があるかの確かめ) の `gh_replies` に `updated_at` を足す。

## 4. 画面

### 4.1 `--json` なしの `approval list`

`review_pr` の件の 2 行目 (`reviewMarksLine`) に足す。時刻の形は、同じ表の `created_at` と同じ (`01/02 15:04`、端末の時間帯)。

```
acme/api
  S  レビューを送る  #90  Fix date parsing in importer  agent:mcp:claude  12/24 09:12
     案: 変更の依頼 (12/25 14:03) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 12/25 14:10
  S  レビューを送る  #84  Add retry to uploader          agent:mcp:claude  12/23 18:40
     案なし ・ 受け入れ待ち 0 ・ 済み 2 ・ 下書き 12/24 11:26
```

### 4.2 TUI の `4 承認待ち` (カンプに無い表示)

今の 2 行目は `案: 変更の依頼 ・ 受け入れ待ち 3 ・ 済み 1` (古い案なら `⚠ 案が古い` も)。ここに、今の画面のほかの時刻と同じ言い方 (`5 分前`・`3 時間前`・`昨日`、`render.go` の `ago`) で足す。組の件の 2 行目も同じ。

```
 4 承認待ち
▌ #90  Fix date parsing in importer
▌ acme/api ・ 案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 2 分前
  #84  Add retry to uploader
  acme/web ・ 案なし ・ 受け入れ待ち 0 ・ 済み 2 ・ 下書き 昨日
  #77  Rename flags
  acme/api ・ 案: 承認 (3 時間前) ・ 受け入れ待ち 0 ・ 済み 0 ・ ⚠ 案が古い
```

- 色: 時刻は薄い色 (`stDim`)。種類・件数の色は今のまま。
- 利用者の画面なので、下書きの時刻は渡していないスレッドの分も含める (件数も今そうしている)。
- 幅が足りないときに落とす順: `下書き n 分前` → 案の `(5 分前)` → 今の順 (`済み` → `受け入れ待ち`)。種類と `⚠ 案が古い` は残す。
- 高さが足りない端末 (1 行の表) では、今も 2 行目を出さないので、時刻も出ない。
- `1 レビュー待ち` の 2 行目の頭の `案: 承認` には足さない (Issue が求めているのは 4。1 の 2 行目は作成者・更新・CI で詰まっている)。
- 時刻は 2 秒ごとの読みで進む。行の並びは変えない。
- デザインカンプ (リポジトリの外) の 4 承認待ちの 2 行目は、取り込んだあとにリーダーが直す。

## 5. `created_at` の説明

値も並びも変えない。`docs/cli.md` (と英語版) の説明を、次の意味に直す。

> `created_at`: 番が戻るのを待っている回があればそれを渡した時刻、無ければ変更を作った時刻 (ほかの人の PR では、レビューを始めた時刻)。`edit_pr` は書き換えの案を最後に書いた時刻、`link_pr` は取り込みの案を置いた時刻。レビューの案や下書きを置き直しても変わらない (`review.proposed_at`・`review.drafts_updated_at` を見る)。

並びの説明 (`created_at` の古い順) はそのまま。`docs/mcp.md` の `list_approvals` の行にも 2 つの欄を書く。

## 6. 安全性

- 新しく出すのは時刻 2 つだけ。本文・書き手・スレッドの id・場所は出さない。
- エージェントに見せる時刻は、エージェントがもう数として知っている下書きのものに限る (2 章)。渡していない下書きの時刻は、TUI にだけ出す。
- store の値は形を確かめる (3 章)。形の合わない値・先の日付は、止まらずに無いものか、そのままの値として出すだけで、並びや画面の開き方には使わない。
- git も GitHub も読まない (今までどおり `checked_git: false`)。書き込みは無い。

## 7. テスト

- store: 案を置き直すと `proposed_at` だけが進む。下書きを直すと `drafts_updated_at` が進む。受け入れだけでも進む。一番新しい下書きを捨てると前の値に戻る。送り方だけの案は、JSON に `proposed_at` が出て、画面は `案なし` のまま時刻を付けない。渡していないスレッドの下書きを直しても、エージェント向けの時刻は進まず、TUI 向けは進む。数えない下書き (メモ・解決済みの行) は時刻にも入らない。形の違う時刻は無いものになる。
- app・readmodel: 案のあとにレビューを承認したら `proposed_at` が消える。下書き 0 なら欄が無い。`created_at` と並びは前と同じ (今のテストがそのまま通る)。
- CLI・MCP: `--json` と `list_approvals` が同じ値。版 1 でも出る。`--json` なしの 2 行目。
- TUI: 2 行目の文、幅を狭めたときに落とす順、組の件。時計は偽の時計で進める (sleep しない)。
- Issue の「確かめ方」の 3 つを、そのままシナリオにする。

## 8. 段

1 段 (1 PR)・小。store の読み・app・readmodel・CLI・MCP・TUI・文書を一緒に入れる (欄が 2 つで、分けると文書と仕様が半端になるため)。データの読みを変えるので、テストとレビューの両方を呼ぶ。

## 9. 決めてほしいこと

1. **「捨てた」を `drafts_updated_at` に入れるか**
   - A (おすすめ): 入れない。今ある下書きの「置く・直す・受け入れる」の最新だけ。捨てたことは件数が減ることで分かる。マイグレーション無し・小。
   - B: 変更ごとに「下書きを最後に変えた時刻」の列を足し、置く・直す・捨てる・取り下げるのすべてで進める。マイグレーションが 1 つ増え、下書きを書く所すべてに手が入る (中)。番号は並行の作業と取り合いになる。
   - C: 残っている記録 (会話の `discarded`・`withdrawn_drafts`) から引く。利用者が自分の下書きを消した分は引けず、半端になる。
2. **TUI の `4 承認待ち` にも出すか**
   - A (おすすめ): 出す (4.2 のモック)。TUI・CLI・MCP でできることがそろう。
   - B: CLI と MCP だけ。TUI はあとで。
3. **ほかの種類の件にも同じ欄を足すか**
   - A (おすすめ): `review_pr` だけ (Issue のとおり)。`edit_pr`・`link_pr` は `created_at` がもう案の時刻。`respond_pr` は、要望が出てから。
   - B: `respond_pr` にも下書きの時刻を足す (`review` にあたる入れ物を新しく作ることになる)。

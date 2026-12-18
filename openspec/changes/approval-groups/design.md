# 設計: 承認の組と理由 (Issue #213)

設計は 4 つのファイルに分ける。

- design.md (この文書): 決めたこと・今の仕組み・安全・段階・受け入れ条件・既知の限り。
- design-store.md: データ (マイグレーション 23)・中身の指紋・組を作る口・理由。
- design-approve.md: 外す・戻す・捨てる・まとめての承認・単独の承認を止めること・送った数。
- design-ui.md: 画面のモック (TUI・web・CLI)・読む口の JSON・MCP の説明。

決めることは、asagao #294 (`approval-edit-batch`) に答えがあるものはそれにそろえ、無いものは推し案で決めた (1 章の表の「出どころ」)。

## 1. 決めたこと

| 問い | 決めたこと | 出どころ・理由 |
|---|---|---|
| 組の表し方 | **1 回の呼び出しで組を作る** (MCP `group_approvals`・CLI `yugao approval group --file`)。`items: [{change, kind, group?}]` は 1〜10 件、1 つのリポジトリ (1 つの store) の中、1 つの変更から 1 件。答えは組の id `grp_…` | Issue の合意 1-A。asagao の `write_batch` と同じ形 (閉じ忘れが無い、作りかけが見えない)。1 つの変更の 2 つの画面は同じ Tx で承認できないので 1 件 (web の「1 つの変更から 1 画面」と同じ) |
| 組と画面の結び付き | 各件を、作ったときの**中身の指紋** (store と git だけで作る、design-store.md 2 章) に結ぶ。中身が変わった件は組から外れ、単独で出る | asagao は承認の指紋に結ぶ。yugao の承認の指紋は GitHub を読まないと作れないので、エージェントが変えられる中身だけの指紋にした (推し案で決めた) |
| 一部を外す | 承認の前に、人が件を**外せる・戻せる** (TUI と web だけ)。外した件は単独の承認待ちに戻る。承認は残りをまとめて 1 回 | 合意 2-B。asagao と同じ |
| 外せない組 | 各件に任意の `group` (1〜64 文字の英数字と `-` `_` `.`)。同じ `group` の件は一緒に外れ、一緒に戻る。中身が変わった件の仲間も承認に入らない | asagao と同じ (外す・戻すは組ごと) |
| まとめての承認 | 残りの件を **1 つの store の Tx** で全部承認するか、何も承認しない | asagao と同じ (まとまりごとの承認) |
| 組に入った画面の単独の承認 | 組で待っている (`waiting`) 間は、単独では承認できない。外した件・中身が変わった件・承認したあとの承認し直しはできる | asagao ではまとめの行は 1 つの承認で、外さないと別に承認できない。それにそろえた |
| 承認の前に見せるもの | 組の画面に、カーソルの件の送る中身のプレビューを出し、`y` の確かめに件ごとの要点を並べる。web も確かめに同じ要点を並べる | asagao のまとめの画面は全部の行の中身を 1 画面に出す。それに近づけた |
| 送る途中の失敗 | **今のまま** 変更ごと。送れなかった件は `failed`・`held` で残り、人が単独で承認し直すか捨てる。組の見出しに「送った 1/2」 | 合意 3-A。asagao も「今のまま」で「送った 2/5」 |
| 理由 | 組に 1 つ、任意。**500 文字・20 行まで**、超えたら断る (切らない)。C0 (改行・タブを除く)・DEL・C1・正しくない UTF-8 は断る。作ったあとは変えない | asagao と同じ |
| 理由の欄の名前 | 引数は `reason`、出す欄は `rationale`・`has_rationale`、答えに `reason_kept` | asagao と同じ名前。hub が 2 つを同じ読み方で並べられる |
| 理由を出す所 | TUI・web の確認の画面と組の画面 (全文)、TUI・web の一覧 (1 行目だけ、120 文字まで)、`approval show`・`get_approval` (全文)。`approval list --json`・`list_approvals` には `has_rationale` だけ。出来事・承認の記録・GitHub には出さない | asagao と同じ。「events は文を持たない」という今の決まりのまま |
| 理由の見える形 | 書く前に、向きを変える文字・見えない文字を `⟨U+202E⟩` の形にして書く。`get_approval` の `rationale` もその形 | yugao の store は読むときに見えない文字を消すので、書く前に替える (asagao は出すときに替える。違いを docs/agents.md に書く) |
| 人の操作の入り口 | 外す・戻す・承認する・捨てるは TUI と web だけ。MCP・CLI は作るのと読むだけ | asagao と同じ (承認の道は人の入り口だけ、ADR 0101) |
| TUI のキー | 組の画面で `x` 外す・`u` 戻す・`d` 組を捨てる・`y` まとめて承認。確認の画面に `O` 組の画面。Ctrl+s は使わない (herdr の prefix) | `x`・`u`・`d` は asagao と同じ。承認は yugao の確認の画面のキー `y` (asagao の `a` と違えた) |
| 組を捨てる | 組を閉じ、`waiting` の件のエージェントの案 (`edit_pr`・`link_pr` の案、`review_pr` の種類と送り方の案) を捨てる。ほかの件は単独の承認待ちに戻る。下書きは捨てない | asagao の「捨てる」は積んだ書き込みを消す。yugao で消せるエージェントのものは案だけなので、その形 (推し案で決めた) |
| 一覧の JSON の版 | 版 2 のまま欄を足す (`omitempty`) | asagao も一覧に `has_rationale` を足しただけ |

## 2. 今の仕組み (調べたこと)

- **承認待ちは、積んだ行ではなく画面**。`approval list` の件は、変更の状態から決まる確認の画面 (`publish_pr`・`respond_pr`・`merge_pr`・`review_pr`・`edit_pr`・`link_pr`、`readmodel.Screen*`) で、`app.approvalItems` が store だけで判じる (`checked_git: false`)。エージェントは下書き・案を置くだけで、承認の行は人が承認したときに初めて `approvalCore.queue` が書く。
- **画面の既定の値**は `Publish.Prepare*` が作る。GitHub を読み (viewer・リポジトリ・PR)、store に書くこともあり、最初に人の書き手かを確かめる。承認の指紋 (`readmodel.ApprovalFingerprint`) は build した操作の digest で、viewer の id を含む。だから組の結び付きには使わない (design-store.md 2 章)。
- **web のまとめての承認**: 選んだ画面をリポジトリごとの部分にして 1 回の passkey で確かめ、画面ごとに `ApproveVerified` (画面ごとに 1 つの Tx)。1 つの変更から選べるのは 1 画面だけ。
- **TUI**: ダッシュボードの 4 承認待ち (`dash_approvals.go`・`dash_results.go`) に頼みごとの段と結果の行、その下に `approval list` の承認待ちの行。`S` で変更の確認の画面を開き、`y` で承認する。
- **理由**: 今は `propose_review` の `reason` (1,024 バイト、`review.MaxProposalReason`) だけ。
- **store は 1 リポジトリに 1 つ**。最後のマイグレーションは 22 (`change_refs`)。読んだ TEXT はすべて `termsafe.String` を通る。読むだけの `ReadOnly` は、版が今の版とちょうど同じでないと「古い版」として出す。

## 3. 安全

信用できない入力は、エージェントの引数 (理由・`group`・件) と、書き換えられうる store の行。

- **大きさ**: 件 10、理由 500 文字・20 行、`group` 64 字、CLI の入力 64 KiB、生きている組 50。超えたら断り、何も書かない。
- **GitHub を読まない**: 組を作る口・中身の指紋・単独の承認を止める確かめは store と git (ネットに出ない読み) だけ。エージェントの呼び出しで `Prepare*` を動かさない (GitHub の読みの上限・人の書き手の確かめを迂回しない)。
- **書き手の詐称**: `created_by` は入り口が決める (`agent:mcp:<名前>`・`agent:cli`)。CHECK で `agent:` で始まるものだけ。外す・戻す・捨てる・承認は `actor.Can` の表で人だけ (`user:tui`・`user:web`)。MCP・CLI に口を置かない。web の外す・戻す・捨てるは今の `/api/` の守り (`gate`) を通り、passkey は求めない (承認の範囲を狭めるか戻すだけで、承認には passkey が要る)。
- **中身のすり替え**: 組は中身の指紋に結ぶ。まとめての承認は Tx の中で中身の指紋を作り直して比べる。送る中身そのものは、今のとおり承認の build・指紋・署名が守る。
- **全部か無しか**: 作るのも承認するのも捨てるのも 1 つの Tx。途中で断られたら何も残らない。
- **端末の制御文字**: 理由は積む前に断り、見える形で書く。出すときは行ごとの `│` と書き手の名前の付いた枠。CLI は termsafe の writer、web は `textContent`、MCP の答えは termsafe の JSON。
- **store を書き換えられたとき** (sandbox は `.git` を書ける): 組の行を足されても、承認は人の操作で、各件の中身の指紋は作り直して比べ、承認の操作は今のとおり署名と取り消しで守られる。足された理由は「確かめていない」枠に入り、名義は `agent:` に限られ、制御文字は driver が消す。外した印を書き足されても、承認される範囲が狭まるだけ。
- **出さない所**: 理由は events・`list_events`・承認の記録・GitHub に出さない。

## 4. 段階

6 つの段に分け、段ごとに 1 つのブランチ (`approval-groups-<段>`)・担当を替える (tasks.md)。1a → 1b → 1c の順に取り込み、2・3・4 は 1c のあとならどの順でもよい (文書は段ごとに別の節)。

1. **段 1a — 型と store と読み**: マイグレーション 23、`review` の理由・`group`・id の確かめ、store の読み書き、readmodel の型、`ApprovalList`・`ApprovalShow` に組を載せる。
2. **段 1b — 中身の指紋と組の操作**: `app.GroupDigest` (design-store.md 2 章)、組を作る・外す・戻す・捨てる、組の画面の状態、actor の表。
3. **段 1c — 承認**: `approvalCore.queueGroup`・`Publish.ApproveGroup`・`ApproveVerifiedGroup`、単独の承認の `ErrInGroup` (`queue`・`ApproveVerified`・`ApproveLink`・web の link の承認)、link の承認の分け直し、承認し直しの `approval_id`。
4. **段 2 — MCP と CLI**: `group_approvals`、`yugao approval group`、`approval list`・`approval show` の文、道具の一覧・golden・案内、文書。
5. **段 3 — TUI**: ダッシュボードの 4 の組の帯と件、組の画面、確認の画面の組の帯と理由の枠、ヘルプ、文書。
6. **段 4 — web**: 一覧の組、外す・戻す・捨てるの口、組のまとめての承認、画面の理由の枠、文書。

## 5. 受け入れ条件 (テスト)

1. `group_approvals` に 2 つの変更の `respond_pr` (同じ `group`) と 3 つ目の変更の `edit_pr` と理由を渡すと、組が 1 つでき、`list_approvals` の 3 件に同じ `group_id`・`has_rationale: true` が付き、`groups[0].waiting` が 3。偽の GitHub には何も届かず (読みも無い)、承認の行は書かれない。
2. 3 件目の画面が開かない (エージェントの番など) と、何も書かず、`items[3]` とわけを返す。11 件・同じ変更 2 回・`kind` の誤り・`group` に `/`・65 字は断る。
3. 理由が 501 文字・21 行 (U+2028 で数えても)・ESC・`\r`・U+0085・正しくない UTF-8 を含むと断り、誤りの文に理由が写らない。U+202E・タグ文字を含む理由は積まれ、`get_approval` と TUI に `⟨U+202E⟩` で出て、TUI では各行の頭に `│` が付く。
4. 理由は `approval show --json`・`get_approval` に出て、`approval list --json`・`list_approvals`・`events`・`list_events`・承認の記録には出ない。
5. 組を作ったあとにエージェントが 1 件目の下書きを書き換えると、組の画面でその件は `changed` になり、同じ `group` の 2 件目もまとめての承認に入らない。3 件目だけを承認できる。viewer の変化や GitHub の PR の状態の変化だけでは `changed` にならない。
6. TUI の組の画面で `x` を 1 件目に押すと、確かめのあと 2 件目も外れ、`u` で両方戻る。外した件は単独の承認待ちとして一覧に出て、単独で承認できる。Ctrl+s では何も起きない。
7. `y` (2 回) で残りをまとめて承認すると、1 つの Tx で入る。Tx の中で 2 件目が断られる (その間にほかが変えた) と、1 件目も承認されない。1 回目の `y` の確かめに件ごとの要点が並ぶ。
8. 送る途中で 2 件目が GitHub に断られると、1 件目は送れたまま、組の見出しに「送った 1/2 ・ 失敗 1」が出る。2 件目を単独で承認し直して送れると「送った 2/2」になり、組は一覧から消える。
9. MCP・CLI から外す・戻す・捨てる・組の承認はできない (口が無い、actor の表で断る)。web は守り (CSRF の違い・Origin の違い) を通らない要求で何も変えない。
10. web で組を passkey 1 回で承認できる。begin のあとに TUI が 1 件を外す・戻すと、finish は何も承認しない。begin で組の承認に入る件の一部だけを選ぶか、組とほかの画面を混ぜると断る。
11. 組で待っている画面を、TUI の確認の画面の `y`・web の 1 画面の承認・link の承認で単独に承認しようとすると `ErrInGroup` で断り、何も承認しない。
12. 組を捨てると、`waiting` の `edit_pr` の案が消え、`changed` の件の案は残り、`respond_pr` の件は単独の承認待ちに戻り、下書きは残る。組は一覧から消える。
13. マイグレーション 23 の前の store は、`approval list`・TUI の横断に今のとおり「古い版」と出て、移さない。移したあと `foreign_key_check` が空。
14. 捨てた組と終わった組は生きている組の上限 (50) に数えず、7 日で消える。

## 6. 既知の限り

- 移行の前のバイナリで動き続けている TUI は組を知らないので、組で待っている画面を単独で承認できる (web は store の版が変わると止まるが、TUI は止まらない)。新しいバイナリにすれば止まる。
- 一覧 (`approval list`・`list_approvals`・ダッシュボードの件の行) は store だけで判じ、head と案の更新時刻で `changed` を出す。中身の指紋での確かな状態は `approval show`・`get_approval`・組の画面にある。docs/agents.md に「確かな状態は `get_approval`」と書く。

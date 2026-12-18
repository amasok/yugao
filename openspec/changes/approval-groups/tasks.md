# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`approval-groups-<段階>`)・担当を替える。段階 1a → 1b → 1c の順に取り込み、段階 2・3・4 は 1c のあとならどの順でもよい (触るファイルが重ならない。文書は段階ごとに別の節)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ。新しい文は組 (`i18n.New`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。どの段階もエージェントの入力か承認を扱うので tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 3 章: 大きさ、GitHub を読まないこと、書き手の詐称、指紋とすり替え、全部か無しか、制御文字、書き換えた store) を入れる。

## 1a. 型と store と読み (段階 1a)

- [x] 1a.1 `internal/domain/review/group.go` (新): `GroupID` (`grp_` + 20 字の base32 小文字、`NewGroupID`)・`ValidGroupLabel` (`^[A-Za-z0-9._-]{1,64}$`)・`CheckRationale(s) (string, error)` (design-store.md 4 章: 前後の空白を落とす、バイトの先見、500 rune・20 行、C0 (改行・タブを除く)・DEL・C1・正しくない UTF-8 を何文字目の何で断る `ErrBadRationale`、U+2028/2029 を `\n` に、各行を `termsafe.Visible` に通した見える形を返す)・`GroupItemIn{Change, Kind, Label}`・`MaxGroupItems = 10`・`MaxLiveGroups = 50`・`GroupItemState` の値 (design-approve.md 1 章)。誤り `ErrGroupTooMany`・`ErrGroupDupChange`・`ErrBadGroupLabel`・`ErrInGroup`・`ErrGroupChanged`・`ErrGroupApproved`・`ErrGroupNothing`・`ErrGroupFull` (`i18n.Errorf`、文は `internal/domain/review/text.go`)
- [x] 1a.2 `internal/store/schema.go`: マイグレーション 23 (design-store.md 1 章の 2 つの表)。`internal/store/group.go` (新): `Tx.InsertGroup`・`Tx.Group(id)`・`Tx.GroupItems(id)`・`Tx.SetGroupItemsExcluded(id, ns, by, at, on)`・`Tx.DiscardGroup(id, by, at)`・`Tx.BumpGroupRev(id)`・`Tx.MarkGroupItemsApproved(id, ns, approvalIDs, at)`・`Tx.ReapproveGroupItem(change, kind, approvalID)`・`Tx.LiveGroupItemsFor(change)`・`Tx.PruneGroups(now)`・`Tx.CountLiveGroups`。`internal/app/app.go` の `ReadTx`・`Tx` に足す
- [x] 1a.3 `internal/store/readonly_approval.go`: `approvalColumns` に 2 つの表。`ApprovalCandidates` が生きている組と件 (`head_oid` と今の head の比べ、`approval_id` の操作の状態の数) を `review.ApprovalCandidates.Groups` に入れる (50 組まで、`GroupsMore`)
- [x] 1a.4 `internal/readmodel/group.go` (新): `GroupCreated`・`GroupScreen`・`GroupItemView`・`ApprovalGroupSummary` (`ReasonLine termsafe.Text \`json:"-"\`` は TUI と web の一覧のため)・`ApprovalScreenGroup` (design-ui.md 4.2、欄 `approval_group`)。`approval_list.go` の `ApprovalItem` に `GroupID`・`Group`・`HasRationale` (`omitempty`)、`ApprovalList` に `Groups`・`GroupsMore`。`approval.go` の `ApprovalScreen` に `ApprovalGroup *ApprovalScreenGroup`
- [x] 1a.5 `internal/app/approval_list.go`・`approval_show.go`: 件と画面に組を載せる (この段では一覧と同じ store の判じ。中身の指紋での判じは 1b で足す)
- [x] 1a.6 テスト: 理由の境 (500・501 文字、20・21 行、U+2028、ESC・`\r`・U+0085・DEL・壊れた UTF-8 で断り文に写らない、U+202E・タグ文字・U+FE0F の見える形)、id と label の形、CHECK (`created_by` が `agent:` 以外・同じ変更の 2 件目)、移行 (`foreign_key_check`、前の版の store は今のとおり「古い版」)、書き換えた store (形の違う行・ESC の入った理由) を読んでも壊れない、一覧の欄 (版 1 でも欄が足されるだけ)。`internal/tui/cross_test.go` の `undoLastMigration` を `DROP TABLE approval_group_items; DROP TABLE approval_groups` に、`undoneMigration = 23` に、`internal/wire/enter_attack_test.go` の `oldStore` も

## 1b. 中身の指紋と組の操作 (段階 1a のあと)

- [x] 1b.1 `internal/app/group_digest.go` (新): `GroupDigest(ctx, tx ReadTx, git GroupGit, c review.Change, kind string) (string, error)` と `GroupGit` (head の枝の oid を読むだけのポート。`PublishGit` の一部) (design-store.md 2 章の表)。種類ごとの材料は、`Publish.Prepare`・`PrepareRespond`・`PrepareMerge`・`PrepareReview`・`PrepareEdit`・`link_approve.go` が既定の値に読む store の行と比べて決める
- [x] 1b.2 `internal/domain/actor/actor.go`: `OpGroupApprovals` (`KindAgent` だけ)・`OpExcludeGroupItem`・`OpDiscardGroup` (`KindUser` だけ。`user:tui`・`user:web`) を表と `allOps` に足す。`actor_test.go` の表
- [x] 1b.3 `internal/app/groups.go` (新): `Groups` (store・`GroupGit`・時計・`Review`・`Sync` の案を捨てる部分を持つ)。`Create(ctx, by, in GroupInput)` (design-store.md 3.2: store の段の判じ、Tx の中で指紋・重なり・2 のあとの承認・片付け・上限)、`Exclude`・`Restore` (同じ label を一緒に、`rev`)、`Discard` (`waiting` の件の案だけ、`rev`。`Review.DiscardEdit`・`Sync.DiscardLinkProposal`・`Review.DiscardReviewProposal` の中身を Tx の中で呼べる関数に分ける)、`Screen(ctx, id) (readmodel.GroupScreen, error)` (design-approve.md 1 章の状態、承認に入る件と入らないわけ)。`approval_show.go` の画面の組の状態を中身の指紋で判じる
- [x] 1b.4 `internal/app/agent.go`: `AgentReview` に `GroupApprovals` (`Review` が `Groups` を持つ形にし、`internal/wire` で渡す)。`archtest/agentface_test.go` の面の固定
- [x] 1b.5 テスト: 指紋 (種類ごとに材料を 1 つずつ変えると変わる、同じ中身で同じ、時刻・viewer・GitHub の PR の状態だけでは変わらない)、作る (3 件・1 件・理由なし、開かない件で何も書かない、形の誤りの表、同じ変更 2 回、重なり、生きている組 50 と片付け 7 日・30 日、作る途中で承認が入ったとき、GitHub の偽に読みが届かない)、外す・戻すの label と `rev`、捨てる (`waiting` の案だけ消え `changed` の案と下書きが残る、`rev` 違いで何もしない)、actor の表 (エージェントは外せない・人は作れない)

## 1c. 承認 (段階 1b のあと)

- [x] 1c.1 `internal/app/approval_core.go`: `queueGroup(ctx, by, groupID, rev, plans []groupPlan)` (design-approve.md 2.2)。`approvalCore` に `GroupGit` を持たせ (`Publish.core()` で `p.git` から渡す)、`queue` の Tx の中で `Tx.LiveGroupItemsFor` と `GroupDigest` を見て、組で待っている画面を `ErrInGroup` で断る。承認し直しの `Tx.ReapproveGroupItem` (design-approve.md 4 章)
- [x] 1c.2 `internal/app/publish.go`: `Publish.ApproveGroup(ctx, by, groupID, rev, previews []any)`。`webapprove.go`: `ApproveVerifiedGroup(ctx, by, groupID, rev, previews, proof)` (各件を `proof.take`) と、`ApproveVerified` の `ErrInGroup`
- [x] 1c.3 `internal/app/link_approve.go`: 承認の store の部分を Tx の中で呼べる形に分け、`queueGroup` から使う。`link_pr` の件は Tx のあとで `SyncLinked`。単独の `Sync.ApproveLink` と web の link の承認 (`approveLinkVerified` の道) も `ErrInGroup` を見る
- [x] 1c.4 テスト: 全部か無しか (2 件目で断ると 1 件目も無い)、`rev` 違い・集まりの違い (減る・増える)、指紋が変わった件と label の仲間が入らない、選び (picks・画面の値) を変えても組から外れない、単独の承認の `ErrInGroup` (`queue`・`ApproveVerified`・`ApproveLink`) と外したあと・`changed` のあとは通る、`link_pr` の件、承認し直して送れると状態が `sent`、承認を捨てると `gone`、組が一覧から消える条件

## 2. MCP と CLI (段階 1c のあと)

- [ ] 2.1 `internal/mcpserver/tools.go`: `group_approvals` (`GroupApprovalsInput{Repo string; Items []GroupItemInput; Reason string}`。write。`s.face(ctx, in.Repo, Target{Change: in.Items[0].Change}, true)` で書く道具として開く (bare の形では、ほかの件もその面で引けなければ何件目かを言って断る。design-store.md 3.1)。答えは `readmodel.GroupCreated`)。説明は design-ui.md 5 章。`ToolNames`・`ToolNamesFor`・`guides.go`・instructions、`testdata/repos_off.golden.json`・`names_off.golden.json`、道具の数を見るテスト
- [ ] 2.2 `internal/cli/approval.go`: `approval group --file <path|-> [--json]` (`io.LimitReader` 64 KiB、パスは `safefile.Read`、`-` は標準入力。終了コード 2・1)。`writeApprovalList`・`writeApproval` に組の文 (design-ui.md 3.2。一覧は理由を出さない、show は `│` 付きの全文)。`internal/wire` で `Groups` を CLI に渡す
- [ ] 2.3 文書: `docs/mcp.md`・`docs/cli.md`・`docs/agents.md` (組の作り方、理由の上限と役目、`group`、承認は人だけ、確かな状態は `get_approval`、`rationale` は見える形 (`⟨U+202E⟩`) で asagao と違う) と英語版。`CLAUDE.md` の `internal/mcpserver` の行 (道具 29、`repos` があれば 30)
- [ ] 2.4 テスト: CLI と MCP で同じ答え・同じ誤り、`--file` の 64 KiB 超・FIFO・シンボリックリンク、書き込みの回数に数える、`--tool-prefix` の名前、`repos` のときの `repo` と bare の形、`list_approvals`・`get_approval` の欄 (版 1 でも欄が足されるだけで壊れない)

## 3. TUI (段階 1c のあと)

- [x] 3.1 `internal/readmodel/dash.go`: `DashGroup`・`DashGroupItem` の行の種類。組の行は `dash.go` の `peekKey` に渡さない (`x`・`a`・`e` が効かない)。`internal/tui/dash_results.go` (または新しい `dash_groups.go`): 組の帯と件の行 (design-ui.md 1.1)、組の件を下の承認待ちの行から外す、`enter` で組の画面
- [x] 3.2 `internal/tui/group.go` (新): `groupView` (`view` を満たす。ダッシュボード (`CrossModel`) からは `dashSendFrom` と同じ道 (`enterThen`) でリポジトリに入ってから積む。design-ui.md 1.2 の描画とカーソルの件のプレビュー、1 回目の `y` で件ごとに `Prepare*` して要点を並べる、`x`・`u`・`y`・`d` の足もとの確かめ、`enter` で件の確認の画面を積み、戻ったときの選びを持つ、`esc`)。`ports.go` に `Groups` のポート、`fake_test.go` の偽 (`fake_wire_test.go` のずれの確かめも)
- [x] 3.3 `internal/tui/sendall.go` と概要の `S`・`E`・`B`・`M` の画面: 組の帯と理由の枠 (1.3・1.4)、`O` で組の画面、`waiting` の件の `y` を断る案内
- [x] 3.4 `internal/tui/help_screens_text.go`・`dash_approvals.go` のヘルプ (1.5)。文書 `docs/tui.md` と英語版
- [x] 3.5 テスト: 帯の数と「送った 1/2 ・ 失敗 1」、理由の 1 行目 (120 文字・幅で切る・無ければ出ない)、`x` の label の確かめと `u`、`y` 2 回で承認・断られたら何件目、`d` の確かめ、Ctrl+s で何も起きない、理由の `│` と `⟨U+202E⟩`、確認の画面の帯と `y` を断る、外した件は単独で承認できる

## 4. web (段階 1c のあと)

- [ ] 4.1 `internal/webui/repos.go` の `Repo`・`Publisher` のポートと `internal/wire/web_cross.go` に組の読みと操作を足す。`internal/webui/screens.go`: 段ごとの組 (`screensJSON` に `groups`)、組の `waiting` の件をチェックボックスの並びから外す。`internal/webui/groups.go` (新): `POST /api/groups/exclude`・`/api/groups/discard` (`gate` を通る、`rev` の比べ、進んでいる session を捨てる)
- [ ] 4.2 `internal/webui/approve.go`: `beginRequest` に `group`・`rev`。組とほかの画面を混ぜると断る、組の承認に入る件とちょうど同じかを確かめる、確かめのダイアログの要点、finish で `ApproveVerifiedGroup`。1 画面の承認が `ErrInGroup` で断られたときの文
- [ ] 4.3 `internal/webui/assets/app.js`・`index.html`・`app.css`: 組の段、理由の枠 (`textContent`、全文を見る)、外す・戻す・捨てるの確かめ、[この組を承認]、画面の帯 (design-ui.md 2 章)
- [ ] 4.4 文書 `docs/web.md` と英語版
- [ ] 4.5 テスト: 守り (CSRF の違い・Origin の違い・cookie 無し) で外す・捨てるが何も変えない、begin の範囲の確かめ、begin のあとに TUI で外すと finish が何も承認しない、passkey 1 回でまとめて承認、理由の HTML が描かれない
- [ ] 4.6 archive (`yugao-coder.md` の 6.)。最後に取り込む段階で行う

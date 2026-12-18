# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`approval-groups-<段階>`)・担当を替える。段階 1 を先に取り込み、段階 2・3・4 は段階 1 のあとならどの順でもよい (触るファイルが重ならない。文書は段階ごとに別の節)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ。新しい文は組 (`i18n.New`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。どの段階もエージェントの入力か承認を扱うので tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 9 章: 大きさ、書き手の詐称、指紋とすり替え、全部か無しか、制御文字、書き換えた store) を入れる。

## 1. store と app (段階 1)

- [ ] 1.1 `internal/domain/review/group.go` (新): `GroupID` (`grp_` + 20 字の base32 小文字、`NewGroupID`)・`ValidGroupLabel` (`^[A-Za-z0-9._-]{1,64}$`)・`CheckRationale(s) (string, error)` (design.md 5 章: 前後の空白を落とす、バイトの先見、500 rune・20 行、C0 (改行・タブを除く)・DEL・C1・正しくない UTF-8 を何文字目の何で断る `ErrBadRationale`、U+2028/2029 を `\n` に、各行を `termsafe.Visible` に通した見える形を返す)・`GroupItemIn{Change, Kind, Label}`・`MaxGroupItems = 10`・`MaxGroups = 200`。誤り `ErrGroupTooMany`・`ErrGroupDup`・`ErrBadGroupLabel`・`ErrInGroup`・`ErrGroupChanged`・`ErrGroupNothing`・`ErrGroupFull` (`i18n.Errorf`、文は `internal/domain/review/text.go`)。`GroupItemState` の値 (`waiting`・`excluded`・`changed`・`blocked`・`sending`・`sent`・`held`・`failed`・`gone`)
- [ ] 1.2 `internal/domain/actor/actor.go`: `OpGroupApprovals` (`KindAgent` だけ)・`OpExcludeGroupItem`・`OpDiscardGroup` (`KindUser` だけ。`user:tui`・`user:web`) を表と `allOps` に足す。`actor_test.go` の表
- [ ] 1.3 `internal/store/schema.go`: マイグレーション 23 (design.md 3 章の 2 つの表)。`internal/store/group.go` (新): `Tx.InsertGroup`・`Tx.Group(id)`・`Tx.GroupItems(id)`・`Tx.ExcludeGroupItems(id, ns, by, at, on bool)`・`Tx.DiscardGroup(id, by, at)`・`Tx.MarkGroupItemsApproved(id, ns, approvalIDs, at)`・`Tx.WaitingGroupItem(change, kind) (GroupItem, bool, error)`・`Tx.GroupItemsFor(change)`・`Tx.PruneGroups(before)`・`Tx.CountGroups`。`internal/app/app.go` の `ReadTx`・`Tx` に足す
- [ ] 1.4 `internal/store/readonly_approval.go`: `approvalColumns` に 2 つの表 (無い版は空として読む)。`ApprovalCandidates` が組と件 (`head_oid` と今の head の比べ、`approval_id` の操作の状態の数) を `review.ApprovalCandidates.Groups` に入れる (50 組まで、`GroupsMore`)
- [ ] 1.5 `internal/app/webapprove.go`: `Publish.ScreenFingerprint(ctx, id, kind) (string, error)` (`webScreen` で画面を作り、`ApproveInputOf` の既定の値で `planOf` → `build` → `readmodel.ApprovalFingerprint`。`link_pr` は `LinkPreview.Fingerprint`。書き手の確かめなし、何も書かない)。同じ画面で 2 回作った値が同じ・時刻で変わらないことのテスト
- [ ] 1.6 `internal/app/groups.go` (新): `Groups` (`Create(ctx, by, in GroupInput) (readmodel.GroupCreated, error)` design.md 4.2、`Exclude`・`Restore` (同じ label を一緒に) 6 章、`Discard` (`DiscardEdit`・`DiscardLinkProposal`・`DiscardReviewProposal` の中身を 1 つの Tx で呼べる形に分けて使う) 6 章、`Screen(ctx, id) (readmodel.GroupScreen, error)` (各件の画面を作り直し、指紋で状態を決め、まとめての承認に入る件と入らないわけを出す) 7.1)。`internal/app/agent.go` の `AgentReview` に `GroupApprovals` を足す (`archtest/agentface_test.go` の面の固定も)
- [ ] 1.7 `internal/app/approval_core.go`: `queueGroup(ctx, by, groupID, plans []groupPlan)` (design.md 7.2: 1 つの `store.Update` で、組と件の読み直し・既定の値の指紋の比べ・画面の値で build・前の操作を捨てる・下書きを決める・署名・入れる・件に印)。`queue` の中で `Tx.WaitingGroupItem` を見て、組で待っている画面を `ErrInGroup` で断る (7.3)。`internal/app/publish.go` に `Publish.ApproveGroup(ctx, by, groupID, previews)` (TUI)、`webapprove.go` に `ApproveVerifiedGroup(ctx, by, groupID, previews, proof)` (各件を `proof.take`)。`link_approve.go` の承認の store の部分を Tx の中で呼べる形に分け、`link_pr` の件は Tx のあとで `SyncLinked`。単独の `ApproveLink` も `ErrInGroup` を見る
- [ ] 1.8 `internal/readmodel/group.go` (新): `GroupCreated`・`GroupScreen`・`GroupItemView`・`ApprovalGroupSummary` (`ReasonLine termsafe.Text \`json:"-"\`` は TUI と web の一覧のため)・`ApprovalScreenGroup` (design-ui.md 4.2)。`approval_list.go` の `ApprovalItem` に `GroupID`・`Group`・`HasRationale` (`omitempty`)、`ApprovalList` に `Groups`・`GroupsMore`。`approval.go` の `ApprovalScreen` に `Group *ApprovalScreenGroup`
- [ ] 1.9 `internal/app/approval_list.go`・`approval_show.go`: 件と画面に組を載せる (design-ui.md 4 章)
- [ ] 1.10 テスト: 作る (3 件・1 件・理由なし、開かない件で何も書かない、形の誤りの表、重なり、200 組、30 日の片付け)、理由の境 (500・501 文字、20・21 行、U+2028、ESC・`\r`・U+0085・DEL・壊れた UTF-8 で断り文に写らない、U+202E・タグ文字・U+FE0F の見える形)、外す・戻すの label、捨てる (案が消え下書きが残る)、`queueGroup` の全部か無しか (2 件目で断ると 1 件目も無い)・指紋が変わった件・label の仲間が入らない、単独の承認の `ErrInGroup` と外したあとは通る、`link_pr` の件、送った数の読み、actor の表 (エージェントは外せない・人は作れない)、移行 (`foreign_key_check`、前の版の store を `ReadOnly` で読む)、書き換えた store (形の違う行・ESC の入った理由) を読んでも壊れない。`internal/tui/cross_test.go` の `undoLastMigration` を `DROP TABLE approval_group_items; DROP TABLE approval_groups` に、`undoneMigration = 23` に、`internal/wire/enter_attack_test.go` の `oldStore` も

## 2. MCP と CLI (段階 1 のあと)

- [ ] 2.1 `internal/mcpserver/tools.go`: `group_approvals` (`GroupApprovalsInput{Repo string; Items []GroupItemInput; Reason string}`。write。`s.face(ctx, in.Repo, ...)` で書く道具として開く。答えは `readmodel.GroupCreated`)。説明は design-ui.md 5 章。`ToolNames`・`ToolNamesFor`・`guides.go`・instructions、`testdata/repos_off.golden.json`・`names_off.golden.json`、道具の数を見るテスト
- [ ] 2.2 `internal/cli/approval.go`: `approval group --file <path|-> [--json]` (`io.LimitReader` 64 KiB、パスは `safefile.Read`、`-` は標準入力。終了コード 2・1)。`writeApprovalList`・`writeApproval` に組の文 (design-ui.md 3.2。一覧は理由を出さない、show は `│` 付きの全文)。`internal/wire` で `Groups` を CLI に渡す
- [ ] 2.3 文書: `docs/mcp.md`・`docs/cli.md`・`docs/agents.md` (組の作り方、理由の上限と役目、`group`、承認は人だけ) と英語版。`CLAUDE.md` の `internal/mcpserver` の行 (道具 29、`repos` があれば 30)
- [ ] 2.4 テスト: CLI と MCP で同じ答え・同じ誤り、`--file` の 64 KiB 超・FIFO・シンボリックリンク、書き込みの回数に数える、`--tool-prefix` の名前、`repos` のときの `repo` と bare の形、`list_approvals`・`get_approval` の欄 (版 1 でも欄が足されるだけで壊れない)

## 3. TUI (段階 1 のあと)

- [ ] 3.1 `internal/readmodel/dash.go`: `DashGroup`・`DashGroupItem` の行の種類。`internal/tui/dash_results.go` (または新しい `dash_groups.go`): 組の帯と件の行 (design-ui.md 1.1)、組の件を下の承認待ちの行から外す、`enter` で組の画面
- [ ] 3.2 `internal/tui/group.go` (新): `groupView` (`view` を満たす。design-ui.md 1.2 の描画、`x`・`u`・`y`・`d` の足もとの確かめ、`enter` で件の確認の画面を積み、戻ったときの選びを持つ、`esc`)。`ports.go` に `Groups` のポート、`fake_test.go` の偽 (`fake_wire_test.go` のずれの確かめも)
- [ ] 3.3 `internal/tui/sendall.go` と概要の `S`・`E`・`B`・`M` の画面: 組の帯と理由の枠 (1.3・1.4)、`O` で組の画面、`waiting` の件の `y` を断る案内
- [ ] 3.4 `internal/tui/help_screens_text.go`・`dash_approvals.go` のヘルプ (1.5)。文書 `docs/tui.md` と英語版
- [ ] 3.5 テスト: 帯の数と「送った 1/2 ・ 失敗 1」、理由の 1 行目 (120 文字・幅で切る・無ければ出ない)、`x` の label の確かめと `u`、`y` 2 回で承認・断られたら何件目、`d` の確かめ、Ctrl+s で何も起きない、理由の `│` と `⟨U+202E⟩`、確認の画面の帯と `y` を断る、外した件は単独で承認できる

## 4. web (段階 1 のあと)

- [ ] 4.1 `internal/webui/screens.go`: 段ごとの組 (`screensJSON` に `groups`)、組の `waiting` の件をチェックボックスの並びから外す。`internal/webui/groups.go` (新): `POST /api/groups/exclude`・`/api/groups/discard` (`gate` を通る、`rev` の比べ、進んでいる session を捨てる)
- [ ] 4.2 `internal/webui/approve.go`: `beginRequest` に `group`。組の承認に入る件とちょうど同じかを確かめ、finish で `ApproveVerifiedGroup`。1 画面の承認が `ErrInGroup` で断られたときの文
- [ ] 4.3 `internal/webui/assets/app.js`・`index.html`・`app.css`: 組の段、理由の枠 (`textContent`、全文を見る)、外す・戻す・捨てるの確かめ、[この組を承認]、画面の帯 (design-ui.md 2 章)
- [ ] 4.4 文書 `docs/web.md` と英語版
- [ ] 4.5 テスト: 守り (CSRF の違い・Origin の違い・cookie 無し) で外す・捨てるが何も変えない、begin の範囲の確かめ、begin のあとに TUI で外すと finish が何も承認しない、passkey 1 回でまとめて承認、理由の HTML が描かれない
- [ ] 4.6 archive (`yugao-coder.md` の 6.)。最後に取り込む段階で行う

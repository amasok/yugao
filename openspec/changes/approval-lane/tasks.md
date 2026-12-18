# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。3 つの段に分ける (段ごとに担当を替える。段 2 は段 1 の `review.ValidLane` を使う)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。store のテストは `storefile`。文書は日本語版と `docs/en/` を同じコミットで。マイグレーションの番号はリーダーに確かめる。

## 1. 記録・書く道・読む道 (design.md 3〜5・6 章)

- [ ] 1.1 `internal/domain/review/lane.go` (新): `Lane`・`ValidLane`・`ErrBadLane`。`review.Change`・`ApprovalCandidate`・`Group` に `Lane`
- [ ] 1.2 `internal/store/schema.go`: マイグレーション 24 (`changes.lane`・`approval_groups.lane`、CHECK つき)
- [ ] 1.3 `internal/store/readonly.go` の `CrossSummary` の自分の変更・ほかの人の変更・組の SELECT と `crossColumns` に `lane`、`review.CrossChange`・組の読みに `Lane` (TUI の 4 の材料。design.md 4.3)。`internal/store/review.go`: `scanChange` で `lane` を読み `ValidLane` に合わなければ `""`、`UpdateChange` は `lane` を書かない、新しい `Tx.SetChangeLane` (確かめ直して `ErrBadLane`)。`internal/store/group.go` の `InsertGroup` に `lane`。`internal/store/readonly_approval.go` の `approvalCandidates`・`approvalGroups` で `lane` を読む。`app` の `Tx` のポートに `SetChangeLane`
- [ ] 1.4 `internal/app/events_write.go`: `approvalQueued(tx, by, lane, now, id, kind)`、空でないとき、エージェントなら `SetChangeLane`、人なら変更のレーンが空のときだけ (design.md 3.4・4.2)。呼び出し 5 か所と公開の関数に `lane review.Lane`: `review.go` の `RequestReview`・`proposeEdit` (と呼ぶ側の `UpdateDescription` 相当)、`review_proposal.go` の `ProposeReview`、`theirs.go` の `StartTheirs`・`StartTheirsOf`・`startTheirs`、`link_propose.go` の `proposeLink`。`groups.go` の組を作る口に `lane`。`agent.go` の面と `internal/archtest/agentface_test.go`
- [ ] 1.5 `internal/domain/review`: `ItemLane` (design.md 5.1)。`internal/app/approval_list.go`: `approvalItems`・`listedGroups` で `Lane` を入れる、`List`・`ListAt` にレーンの絞り (件は見えるレーン、組は組のレーン。`repos[].approvals` は絞る前)。`approval show` (`ApprovalShow`) と組の画面 (`group_state.go`) に `lane`
- [ ] 1.6 `internal/readmodel`: `approval_list.go` の `ApprovalItem.Lane` (`json:"lane"`、いつも出す)・`ListedGroup.Lane`、`ApprovalShow` の `lane`・`approval_group.lane`、変更の答えの `lane` (`omitempty`)、組を作る答えの `lane`
- [ ] 1.7 `internal/mcpserver`: `LaneArg` (`RepoArg` の横)、`tools.go` の `start_review`・`request_review`・`update_description`・`propose_review`・`group_approvals` の入力に埋め込む (読む道具には入れない)、面を開く前に確かめて `InputError{Field: "lane"}`、起動のレーンより勝つ。`list_approvals` の `lane` (絞り。起動のレーンを既定にしない)。`Server` に起動のレーン。説明と instructions に 1 行。入力の schema の golden (`testdata/`) を作り直す
- [ ] 1.8 `cmd/yugao/main.go`: ルートの persistent `--lane`、annotation `yugao.lane`、`PersistentPreRunE` で印の無いコマンドの `--lane` を断る (終了コード 2)。`cmd/yugao/mcp.go` の `--lane` と `YUGAO_LANE` (形の誤りは起動を断る、2)。`internal/cli/review.go` の `request`・`describe`・`propose` と `approval_group.go` の `group` に印をつけ、フラグ > 環境変数で決める (形の誤りは何も書かずに 2)。`internal/cli/approval.go` の `list` に印、絞り、文字の行の `[レーン]`、`show` の見出しの `レーン`。`yugao web` (serve) は印を付けない
- [ ] 1.9 文書: `docs/agents.md` (レーンの付け方・確かめていない目印)・`docs/mcp.md` (`--lane`・各道具の `lane`・`list_approvals`)・`docs/cli.md` (全体の `--lane`・`YUGAO_LANE`・`approval list|show`) と `docs/en/`。`CLAUDE.md` の `mcpserver`・`cli` の行に 1 句
- [ ] 1.10 テスト: design.md 9 章の 1〜8 (8 は `status` で)

## 2. `--name` → `--lane`、TUI の絞り、外から開く (design-rename.md、design-ui.md 1・2 章、design.md 3.4)

- [ ] 2.1 呼び名: `client.go` の `List` で古い版の TUI を数えて `old_version` (design-rename.md 2 章)。`internal/tuiopen/tuiopen.go` (`Self.Lane`・`Info.Lane`・`LaneKey`・`laneSock`・`laneLock`・`laneSockRE` (`^l-…`)・`LaneTakenError`・`ReasonLaneMismatch`・要求と答えの `v` を 2)、`choose.go` (`ChosenLane`)、`client.go` (`ByLane`・`askLane`)、`server.go`、`text.go` の文言、`tuiopen_other.go`。`readmodel.ValidTUIName` を消して `review.ValidLane` に、`readmodel.TUIOpened` の `lane`・`v: 2`。`cmd/yugao/tui.go` (`--name` を消し、ルートの `--lane` に印。`serveRemote` の引数)、`cmd/yugao/tui_open.go` (`--name` → ルートの `--lane`、`giveTUI`・`failedJSON`・`label`・`failed`・`list`)。`internal/mcpserver/openintui.go` の `OpenInTUIInput.Name` → `Lane`、`TUIOpenRequest.Lane`。`internal/tui/remote.go` の `Remade`・`GaveUp` の文言
- [ ] 2.2 外から開く: `tuiopen` の要求に `Approvals`・`ApprovalsLane` (`target` とどちらか 1 つ)、`Desk.Deliver` の引数を開く先の値 (`tuiopen.Place{Target, Approval, Approvals, ApprovalsLane}`) に。`internal/tui/remote.go` の `Deliver` と確かめ直し (`ValidLane`、違えば `bad target`)、移る・届けるだけ・`ctrl+o` (`remote_keys.go`) で 4 を開き絞りを `lane:<レーン>` に、印 `↪ 承認待ち (<レーン>)`。`cmd/yugao/tui_open.go` に `--approvals`・`--approvals-lane` と組み合わせの確かめ (2)。`openintui.go` に `approvals`・`approvals_lane` (起動のレーンを既定に)、`target` を任意に
- [ ] 2.3 TUI の絞り: `internal/tui/dash_filter.go` の `dashFilter.lane`、`parseFilter` の `lane:` (4 だけ・大文字小文字を保つ・`-`)、`dashMatch` (件・頼みごと・組の帯のレーン)、`empty`・`clone`・上の行の `ほかに N 件` (`tDashFilterLine` の横に組を足す)、`pickOpts` の 4 のレーンの欄 (`(この TUI)`)。`readmodel.CrossRow`・`DashRow` に `Lane` (`readmodel/dash.go` で件・組から `review.ItemLane` で入れる)。頼みごとの行と結果の行は `lane:` で絞らない。タブの数 `4 承認待ち 2/5`。TUI の起動のレーン (`tui.Options` か `CrossModel`) で 4 の初めの条件を `lane:<レーン>` に、題の行にレーン
- [ ] 2.4 TUI の表示: `dash_approvals.go` の行のレーンの列 (1 つに絞っていないときだけ)・0 件の文、`dash_groups.go` の帯のレーン、確認の画面・組の画面の見出し (`sendall.go`・組の画面) と組の帯 (approval-groups design-ui.md 1.4) のレーン、ヘルプ (`help_text.go`)。文言は組で
- [ ] 2.5 人の操作のレーン (design.md 3.4): TUI の起動のレーンを、承認待ちにしうるユースケースの呼び出し (`StartTheirsOf`・書き換え など。`TakeBack` は対象外。`internal/tui/ports.go` の口) に渡す。`approvalQueued` の人の書き手の決まり (空のときだけ) は段 1 の 1.4 で入れておく。頼みごとの行と結果の行は絞らない (2.3)
- [ ] 2.6 仕様のずれがないか: `openspec/specs/tui-open`・`agent-interface` (この変更の specs の MODIFIED が archive で入る)
- [ ] 2.7 文書: `docs/tui.md` (起動の `--lane`・4 の `lane:`・`tui open --approvals`・版をそろえる注意)・`docs/cli.md` (`tui`・`tui open`・終了コードの表)・`docs/mcp.md` (`open_in_tui`) と `docs/en/`。`CLAUDE.md` の `tuiopen` の行 (`l-<鍵>.sock`)
- [ ] 2.8 テスト: design-rename.md 6 章 (古い版の TUI の `old_version` を含む)、design-ui.md 4 章の 1〜6、design.md 9 章の 9

## 3. web (design-ui.md 3 章)

- [ ] 3.1 `internal/readmodel`: `ParseLanePath` (`/l/<レーン>`、`ParseWebPath` の横)。`internal/webui/guard.go` の `tokenPath`、web のソケットの `open` のパス (`sockproto.go`)、`internal/browser` の `OpenLoopback` に `/l/<レーン>`
- [ ] 3.2 `internal/webui/guard.go` の `handler`: `/l/` を `/c/` と同じ扱いで `index.html` に。`screens.go` の `screensJSON`・`screenJSONOf` と組に `lane`
- [ ] 3.3 `internal/webui/assets/app.js`・`index.html`・`app.css`: パスから絞りを読む、レーンの選び (`/` にも)・帯・「ほかに N 件」・「全部を見る」、0 件の段を畳む、切り替えで選んだものと challenge を外す、`/c/…` から戻る先 (`history.state`)、行・組・画面の見出しのレーンは `textContent`
- [ ] 3.4 `cmd/yugao/web_open.go`: ルートの `--lane` に印、`runWebOpen` で `/l/<レーン>` (開く先の引数と一緒は 2)
- [ ] 3.5 文書: `docs/web.md`・`docs/cli.md` (`web open --lane`) と `docs/en/`
- [ ] 3.6 テスト: design-ui.md 4 章の 7
- [ ] 3.7 archive (`OPENSPEC_TELEMETRY=0 openspec archive approval-lane -y`)、`openspec/specs/approval-lane/spec.md` の `## Purpose` を書く、コードと文書の `openspec/changes/approval-lane` を archive のパスに。実装とは別のコミット

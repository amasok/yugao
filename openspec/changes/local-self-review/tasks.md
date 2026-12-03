# タスク

設計のレビューと、ユーザーの確認のあとに実装する。design.md 1 章の段に分け、どの段も 1 つの PR (大きければ 2 つ) で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。git は一時ディレクトリのリポジトリ、GitHub は偽の GraphQL でテストし、本物の GitHub には design.md 10 章の決まりのときだけ書く。

## 1. ローカルレビューの核 (段 1)
- [ ] 1.1 `domain/actor`: `Actor` (`user:tui`・`agent:cli`・`agent:mcp:<名前>`)、名前の洗い方、`Can(op)` の表 (ADR 0101)
- [ ] 1.2 `domain/review`: `Change` (番の移り方・状態)・`Thread` (状態の移り方)・`Comment` (下書きと sent_local)・`Round`・上限 (design.md 8 章)。`domain/anchor`: `Anchor`・`Side`・`Hunk`・`Validate` (差分の中の行か)
- [ ] 1.3 store の移行: `repos`・`changes`・`rounds`・`threads`・`comments`・`fix_links` (design.md 2 章)。`data_version` を読む口。termsafe のドライバー (asagao から)
- [ ] 1.4 `gitrepo`: `Head`・`MergeBase`・`Diff` (解析・50 MiB の上限・`--no-ext-diff --no-textconv`)・ref の検査・既定のブランチ・リポジトリの識別 (remote の URL → `owner/name`)
- [ ] 1.5 app `Review`: `StartReview`・`AddComment`・`Reply`・`EditDraft`・`DeleteDraft`・`HandOff`・`TakeBack`・`RequestReview`・`Resolve`・`Reopen`・`UpdateDescription`。`Query`: 一覧・概要・スレッド・差分
- [ ] 1.6 CLI: `review start|list|show|describe|request`・`thread list|comment|reply`・`diff` (`--json`、書き手は `agent:cli`)
- [ ] 1.7 テスト: 書き手の表 (全ユースケース × 書き手 3 種)、番と状態の移り方、下書きがエージェントの読み取りに出ないこと、位置の検証、攻撃 (本文・ref・id)

## 2. 位置の当て直しと修正コミット (段 2)
- [ ] 2.1 `anchor.Map` と outdated (ADR 0105)。表のテスト (範囲の端・hunk の端・消しただけ・改名・削除・LEFT と merge-base の移動・戻らない)
- [ ] 2.2 app `Refresh`: head と merge-base を読み直し、スレッドの今の位置と outdated を書く。`RequestReview` と確認の画面の前に呼ぶ
- [ ] 2.3 `gitrepo.Log` (trailer)・`FixLink` (trailer と明示、範囲の確かめ、merge のコミットを断る、`lost`)。app `MarkAddressed`
- [ ] 2.4 差分の範囲: 全体・前回から (`reviewed_oid` が履歴にないときの扱い)・スレッドの修正コミット。CLI `thread addressed`・`diff --range`
- [ ] 2.5 テスト: 修正コミットを積むと位置が付き直る、rebase で oid が変わると trailer の結び付けが付き直り明示のものが `lost` になる、trailer の偽の値

## 3. MCP サーバー (段 3)
- [ ] 3.1 `yugao mcp` (go-sdk、stdio)。書き手 `agent:mcp:<名前>`。既定の変更 (起動したディレクトリの今のブランチ)
- [ ] 3.2 道具 10 個 (design.md 6 章)。出力の型を CLI の `--json` と共有する。ReadOnlyHint。instructions と `next_action`
- [ ] 3.3 `wait_for_review` (`data_version` を 1 秒ごと、`timeout_sec` 1〜1800)。CLI `review wait` (時間切れは終了コード 3)
- [ ] 3.4 出力の上限 (512 KiB・`get_diff` の 256 KiB と `cursor`)、termsafe の JSON、双方向制御文字を見える形に、書き込みの回数の上限
- [ ] 3.5 テスト: メモリの transport で道具の一覧 (承認・送り出し・解決・渡すがない)・スキーマ・待ち受けの時間切れと受け取り・書き手を引数で変えられないこと

## 4. TUI (段 4)
- [ ] 4.1 一覧 (このリポジトリ / 全リポジトリ、番の順)・概要 (説明・まとめ・コミット・ファイル・スレッド)
- [ ] 4.2 差分 (unified・行番号・スレッドの差し込み・範囲の切り替え・修正コミット・大きなファイルとバイナリと改名・双方向制御文字の警告)・ファイル一覧
- [ ] 4.3 行と範囲の選択・コメントの入力 (textarea・`$EDITOR`)・全体のコメント・スレッドの画面 (返信・下書きを直す・消す・解決・開き直す)
- [ ] 4.4 渡す (確かめる)・取り戻す・番の表示・他プロセスの書き込みの反映 (`data_version`)・知らせ
- [ ] 4.5 テスト: teatest で主な流れ、書き手の印が本文に左右されないこと、制御文字が端末に出ないこと

## 5. PR を出す (段 5)
- [ ] 5.1 `internal/github`: asagao の client (トークンを `gh` から借りる・リダイレクトを拒む・上限・エラーの型・Date) を持ってくる。`Viewer`・`CreatePullRequest`・`FindPullRequests`。`testsupport/fakegithub`
- [ ] 5.2 `domain/outbox`: `Op`・状態の移り方・`Digest`・`SafeToResend`・`Marker`・`StripMarkers`。store の移行 `outbox`、積む・`BeginSend`・`Complete` (PR の結び付けと同じトランザクション)・`MarkVerify`・`held`・中断の回復・送り出しのロック
- [ ] 5.3 `gitrepo`: `LsRemote`・`Push` (`--force` なし、oid の refspec)・`SetUpstream`
- [ ] 5.4 `ghsync.Sender`: 順番・指紋と viewer の確かめ・push・作成・照合・回数 (design.md 7 章)。app `Publish` (`Approve`・`Send`・`Retry`・`Reapprove`・`Discard`)
- [ ] 5.5 TUI の確認の画面 (viewer・push の行き先・draft・題と本文を直す・注意・進み具合・`held` と `failed` の扱い)、起動時と `r` で `pending` を送る
- [ ] 5.6 archtest: 入り口は store・gitrepo・github・ghsync を import しない、GitHub の書き込みと `gitrepo.Push` は ghsync だけ、`Approve` は tui だけ
- [ ] 5.7 テスト: 承認 → push → 作成、承認のあとのコミットで `held`、viewer が違うと `held`、応答が切れたときの照合で 2 つ作らない、「既に PR がある」、non-fast-forward で `failed`、中断の回復
- [ ] 5.8 文書: docs/tui.md・cli.md・mcp.md・agents.md・github.md、README の始め方
- [ ] 5.9 本物で確かめる (ユーザーの了承を得て、使い捨てのリポジトリで 1 回)

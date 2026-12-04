# タスク

設計のレビューと、ユーザーの確認のあとに実装する。土台 (段 0、別の PR) のあとに、design.md 1 章の段に分け、どの段も 1 つの PR (大きければ 2 つ) で `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。git は一時ディレクトリのリポジトリ、GitHub は偽の GraphQL でテストし、本物の GitHub には design.md 10 章の決まりのときだけ書く。

## 1. ローカルレビューの核 (段 1)
- [x] 1.1 `domain/actor`: `Actor` (`user:tui`・`agent:cli`・`agent:mcp:<名前>`)、名前の洗い方、`Can(op)` の表 (ADR 0101)
- [x] 1.2 `domain/review`: `Change` (番の移り方・状態)・`Thread` (状態の移り方)・`Comment` (下書きと sent_local)・`Round`・上限 (design.md 8 章)。`domain/anchor`: `Anchor`・`Side`・`Hunk`・`Validate` (差分の中の行か)
- [x] 1.3 store: 置き場所 (`git rev-parse --path-format=absolute --git-common-dir` の実体のパスの下の `yugao/`、0700・0600、シンボリックリンクと持ち主と権限の確かめ、bare を断る、共通ディレクトリの持ち主と書き込み権、開いたあとの `os.SameFile`、git の環境変数を外す、`repo_meta` は最初の 1 回だけ書く。ADR 0106)。移行: `repo_meta`・`changes` (`start_oid`、`open`・`published` の一意の索引)・`rounds`・`threads`・`comments`・`fix_links` (design.md 2 章)。`data_version` を読む口。termsafe のドライバー (asagao から)
- [x] 1.4 `gitrepo`: 共通ディレクトリを `--git-dir` で呼ぶ、`Head` (`refs/heads/<head>`)・`MergeBase` (remote 追跡の base)・`Diff` (解析・50 MiB の上限・`--no-ext-diff --no-textconv`)・ref の検査 (termsafe で変わる名前を断る)・既定のブランチ・リポジトリの識別 (remote の URL → `owner/name`)
- [x] 1.5 app `Review`: `StartReview` (`head` の引数)・`AddComment`・`Reply`・`EditDraft`・`DeleteDraft`・`HandOff` (`needs_agent` の条件)・`TakeBack`・`RequestReview`・`Resolve`・`Reopen`・`Close`・`UpdateDescription`。`Query`: 一覧・概要・スレッド・差分
- [x] 1.6 CLI: `review start|list|show|describe|request`・`thread list|comment|reply`・`diff` (`--json`、書き手は `agent:cli`)
- [x] 1.6b CLAUDE.md の store の場所の記述 (`~/.local/share/yugao/store.db`) を、`<git の共通ディレクトリ>/yugao/yugao.db` に直す (テストは一時ディレクトリのリポジトリだけを使う)
- [x] 1.7 テスト: store の置き場所 (worktree で同じ store・submodule で別の store・bare を断る・`yugao/` がシンボリックリンクのとき・権限が広いとき・持ち主が違うとき・共通ディレクトリをグループが書けるとき・`GIT_DIR` があるとき・worktree の中で head を省いたとき)、 書き手の表 (全ユースケース × 書き手 3 種)、番と状態の移り方、下書きがエージェントの読み取りに出ないこと、位置の検証、攻撃 (本文・ref・id)

## 2. 位置の当て直しと修正コミット (段 2)
- [x] 2.1 `anchor.Map` と outdated (ADR 0105)。表のテスト (範囲の端・hunk の端・消しただけ・改名・削除・LEFT と merge-base の移動・戻らない)
- [x] 2.2 app `Refresh`: head と merge-base を読み直し (読み始めの `head_oid` を条件に書く)、スレッドの今の位置と outdated を書く。`RequestReview` と確認の画面の前に呼ぶ (確認の画面は段 5 で呼ぶ)
- [x] 2.3 `gitrepo.Log` (trailer)・`FixLink` (trailer と明示、範囲の確かめ、merge のコミットを断る、`lost`)。app `MarkAddressed`
- [x] 2.4 差分の範囲: 全体・前回から (`reviewed_oid` が履歴にないときの扱い)・スレッドの修正コミット。CLI `thread addressed`・`diff --range`
- [x] 2.5 テスト: 修正コミットを積むと位置が付き直る、rebase で oid が変わると trailer の結び付けが付き直り明示のものが `lost` になる、trailer の偽の値

## 3. MCP サーバー (段 3)
- [x] 3.1 `yugao mcp` (go-sdk、stdio)。書き手 `agent:mcp:<名前>`。既定の変更 (起動したディレクトリの今のブランチ)
- [x] 3.2 道具 10 個 (design.md 6 章)。出力の型を CLI の `--json` と共有する。ReadOnlyHint。instructions と `next_action` の表。`wait_for_review` は開いている・対応済みのスレッドを `needs_agent` の印つきで返す
- [x] 3.3 `wait_for_review` (`data_version` を 1 秒ごと、`timeout_sec` 1〜1800)。CLI `review wait` (時間切れは終了コード 3)
- [x] 3.4 出力の上限 (512 KiB・`get_diff` の 256 KiB と hunk の単位の `cursor`、差分が変わったら断る)、termsafe の JSON、双方向制御文字を見える形に、書き込みの回数の上限
- [x] 3.5 テスト: メモリの transport で道具の一覧 (承認・送り出し・解決・渡すがない)・スキーマ・待ち受けの時間切れと受け取り・書き手を引数で変えられないこと

## 4. TUI (段 4)
- [x] 4.1 一覧 (このリポジトリ、番の順)・概要 (説明・まとめ・コミット・ファイル・スレッド)
- [x] 4.2 差分 (unified・行番号・スレッドの差し込み・範囲の切り替え・修正コミット・大きなファイルとバイナリと改名・双方向制御文字の警告)・ファイル一覧
- [x] 4.3 行と範囲の選択・コメントの入力 (textarea・`$EDITOR`)・全体のコメント・スレッドの画面 (返信・下書きを直す・消す・解決・開き直す)
- [x] 4.4 渡す (確かめる)・取り戻す・閉じる・番の表示・他プロセスの書き込みの反映 (`data_version`)・知らせ
- [x] 4.5 テスト: teatest で主な流れ、書き手の印が本文に左右されないこと、制御文字が端末に出ないこと

## 5. PR を出す (段 5)
- [ ] 5.1 `internal/github`: asagao の client (トークンを `gh` から借りる・リダイレクトを拒む・上限・エラーの型・Date) を持ってくる。`Viewer`・`CreatePullRequest`・`FindPullRequests`。`testsupport/fakegithub`
- [x] 5.2 `domain/outbox`: `Op`・状態の移り方・`Digest` (design.md 7.1)・`SafeToResend`・`Marker`・`StripMarkers`。store の移行 `outbox`、積む (終わっていない操作があれば断る・古い承認の残りを `discarded`)・`BeginSend`・`Complete` (PR の結び付けと同じトランザクション)・`MarkVerify`・retry で `verify` を残す・`held`・中断の回復・送り出しのロック
- [x] 5.3 `gitrepo`: `PushURL` (`remote get-url --push` と `owner/name` の確かめ)・`LsRemote`・`Push` (`--force` なし、oid の refspec)・`SetUpstream`
- [x] 5.4 `ghsync.Sender`: 承認の中の順番・指紋 (git から読み直す) と viewer の確かめ・push・作成の前の `ls-remote`・作成・照合 (`first_sent_at` は viewer の Date と単調時計)・回数 (design.md 7 章)。app `Publish` (`Approve(画面の値)`・`Send`・`Retry`・`Reapprove`・`Discard`)
- [x] 5.5 TUI の確認の画面 (viewer・push 先の URL・remote 追跡の base と手元の base の警告・push するコミットの一覧と未レビューの印・本文の全文・`D` で draft の切り替え (既定はしない)・題と本文を直す・注意・進み具合・`held` と `failed` の扱い)、起動時と `ctrl+r` で `pending` を送る、`o` の URL の確かめ
- [x] 5.6 archtest: 入り口は store・gitrepo・github・ghsync を import しない、GitHub の書き込みと `gitrepo.Push` は ghsync だけ、`Approve` は tui だけ
- [x] 5.7 テスト: 承認 → push → 作成、画面を開いたあとの説明の書き換えで積まない、承認のあとのコミットと push 先の書き換えで `held`、viewer が違うと `held`、push と作成の間にブランチが進むと `held`、応答が切れたときの照合で 2 つ作らない、`failed` からの「もう一度」が照合から始まる、「既に PR がある」、non-fast-forward で `failed`、2 つの TUI からの承認、中断の回復
- [x] 5.8 文書: docs/tui.md・cli.md・mcp.md・agents.md・github.md、README の始め方
- [ ] 5.9 本物で確かめる (ユーザーの了承を得て、使い捨てのリポジトリで 1 回)
- [x] 5.10 承認の署名 (ホストだけの鍵の HMAC、送る前に確かめて合わなければ `held`) と、確認の画面の「push のときに動くもの」 (フックと設定、指紋に含める)。sbx での使い方の文書 (design.md 7.5)

## 6. Markdown の整形とプレビュー (段 6。段 4 のあと、段 5 と並べてよい)
- [x] 6.1 `internal/mdrender`: glamour (`charm.land/glamour/v2`) を包む。描く前の termsafe、描いたあとに SGR 以外のエスケープを落とす、リンクを `文字 ⟨URL⟩` に、画像を `[画像: alt] ⟨URL⟩` に、生の HTML を文字に、決まったスタイル (環境変数を読まない)、コードの色付けなし、65,536 バイト・入れ子 20 段の上限、(本文・幅・テーマ) の覚え、描く処理は同時に 1 つ、2 秒を超えた本文は生で覚える
- [x] 6.2 TUI: スレッド・説明・まとめ・確認の画面の本文を整形して出し `m` で切り替え、入力欄の `ctrl+p`
  - 確認の画面の本文は対象外。確認の画面を作る #6 (5.5) が、同じ部品 (`mdLines`・`toggleRaw`) でつなぐ
- [x] 6.3 Markdown のファイルのプレビュー: `mdrender.Blocks` (design.md 3.10 の 1 の決まり)、`git cat-file -s` と `cat-file blob` で読む、ブロックごとに描いてつなげる (参照の定義を足す・番号を保つ)、見えているブロックだけを描く、`┃+`・`┃~`・「消えた n 行」の印、ブロックへのコメント (hunk と重なる部分、ADR 0107)、スレッドの差し込み、1 MiB・5,000 ブロックの上限
  - 済み (1-6a): `mdrender.Blocks`・`NewDoc` (1 MiB・5,000 ブロックの上限)・`Doc.Source` (参照の定義を足す・番号を保つ)。残り: git からの読み込み・ブロックをつなげて描く・見えているブロックだけを描く・印・ブロックへのコメント・スレッドの差し込み (TUI のあと)
- [x] 6.4 テスト: 攻撃 (OSC 8・OSC 52・カーソル移動の列、文字と URL の違うリンク、`javascript:` の URL、画像、HTML、深い入れ子・深い強調・大量の参照の定義・長いコードブロックで描き直しても goroutine が増えないこと、大きい本文とファイル)、`Blocks` の表のテスト (fenced code・setext・入れ子のリスト・表・引用・区切り線・front matter・CRLF)、参照形式のリンクと番号付きリストの描き方、プレビューで付けたスレッドが差分の画面の同じ行に出ること
  - 済み (1-6a): 攻撃のテスト・`Blocks` の表のテスト・参照形式のリンクと番号付きリストの描き方 (`internal/mdrender`)。残り: プレビューで付けたスレッドが差分の画面の同じ行に出ること
- [x] 6.5 文書: docs/tui.md にプレビューと整形のキー

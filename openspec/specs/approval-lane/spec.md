# approval-lane Specification

## Purpose

承認待ちに、エージェントが付ける確かめていない目印「レーン」を持たせ、TUI・CLI・MCP・web で承認待ちをレーンで絞って見られるようにする。レーンは絞りと表示にだけ使い、承認の中身・指紋・署名には入らない。

## Requirements

### Requirement: レーンの形
レーンは、英数字 (ASCII) で始まり、英数字・`-`・`_`・`.` の 1〜64 字 (`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`) でなければならない (MUST)。大文字と小文字は区別し、正規化しない。空は「レーンなし」。形の違う値は、入る所 (MCP の起動と引数、CLI のフラグと環境変数、TUI のソケットの要求、web のパス、store への書き込み) のどこでも切らず直さずに断り、何も書かない。store から読んだ形の違う値は「レーンなし」として読む。TUI のレーン (`yugao tui --lane`) も同じ形にする。
根拠: Issue #221 (asagao #303 にそろえる。approval-lane の design.md 3.1・6 章)

#### Scenario: 点で始まるレーン
- **WHEN** `lane: ".."` を付けて `request_review` を呼ぶ
- **THEN** 引数のエラーになり、変更の番・レーン・出来事は変わらない

#### Scenario: 制御文字
- **WHEN** `YUGAO_LANE=$'prj\x1b[31m' yugao review request` を動かす
- **THEN** 終了コード 2 で終わり、store は変わらない

#### Scenario: 書き換えられた store
- **WHEN** store の `changes.lane` に直に `-x` が入っている変更を `approval list --json` で読む
- **THEN** その件の `lane` は `""`

### Requirement: 承認待ちにする呼び出しで変更にレーンを付ける
エージェントが変更を承認待ちにする呼び出し (`request_review`・`update_description`・`propose_review`・`start_review` の `pr`、CLI の `review request`・`review describe`・`review propose`) は、レーンを変更に記録しなければならない (MUST)。レーンは引数 `lane` (CLI は全体のフラグ `--lane`)、無ければ起動の `yugao mcp --lane` (CLI は環境変数 `YUGAO_LANE`) で決まる。決まったレーンが空でなければ変更のレーンをそれにし、空なら今のまま残す。人 (TUI・web) の操作は、レーンの付いた TUI から頼む・発言する・対応案を受け入れる・承認待ちにするときに空のレーンを埋めるほかは、変更のレーンを変えない。
根拠: Issue #221 (approval-lane の design.md 3.2・3.3・4.2 章、決めること 1)・#242・#263

#### Scenario: 起動のレーンで頼む
- **WHEN** `yugao mcp --lane prj-a` の MCP で `request_review` を呼ぶ
- **THEN** 変更のレーンは `prj-a` になり、`list_approvals` のその件の `lane` は `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `yugao mcp --lane prj-a` の MCP で `update_description` を `lane: "prj-b"` で呼ぶ
- **THEN** 変更のレーンは `prj-b`

#### Scenario: レーンなしで頼み直す
- **WHEN** レーン `prj-b` の変更に、起動のレーンの無い MCP で `lane` を付けずに `request_review` を呼ぶ
- **THEN** 変更のレーンは `prj-b` のまま

### Requirement: 承認の組にレーンを付ける
`group_approvals`・`approval group` は、承認待ちにする呼び出しと同じ決め方のレーンを組に記録しなければならない (MUST)。組のレーンはあとから変わらない。組を作っても件の変更のレーンは変わらない。
根拠: Issue #221 (approval-lane の design.md 4.2 章、決めること 2)

#### Scenario: 組のレーン
- **WHEN** レーン `prj-b` の変更の画面を、`group_approvals` で `lane: "prj-a"` を付けて組にする
- **THEN** 組のレーンは `prj-a`、変更のレーンは `prj-b` のまま

### Requirement: レーンは絞りと表示の目印だけ
レーンは承認待ちの絞り込みと表示にだけ使い、承認できるかどうか・送る中身・承認の指紋・署名・組のまとめての承認・組の件の単独の承認の止め方・出来事に効いてはならない (MUST NOT)。レーンは書き手と並べて出し、確かめていない目印として扱う。絞りは隠すだけで、隠した件の数を出し、どの絞りからも全部に戻れる。
根拠: Issue #221 (approval-lane の design.md 4.2・6 章)

#### Scenario: 指紋に入らない
- **WHEN** 同じ中身でレーンだけが違う 2 つの承認待ちの画面の指紋を作る
- **THEN** 2 つの指紋は同じ

#### Scenario: 出来事に出ない
- **WHEN** レーン `prj-a` を付けて `request_review` を呼び、`yugao events --jsonl` を読む
- **THEN** `approval_queued` の行にレーンは無い

### Requirement: CLI の全体のフラグ `--lane`
CLI の全体のフラグ `--lane` は、意味のあるコマンド (承認待ちにする 4 つ・`approval list`・`yugao`・`tui`・`tui open`・`web open`・`mcp`) でだけ受け、ほかのコマンドで付けたら何もせずに終了コード 2 で終わらなければならない (MUST)。環境変数 `YUGAO_LANE` は承認待ちにする 4 つと `mcp` だけが読み、ほかのコマンドは読まない (形が違っても止まらない)。
根拠: Issue #221 (approval-lane の design.md 3.3 章、決めること 3)

#### Scenario: 意味の無いコマンド
- **WHEN** `yugao status --lane prj-a` を動かす
- **THEN** 終了コード 2 で終わり、何も読まない

#### Scenario: 読まないコマンドの環境変数
- **WHEN** `YUGAO_LANE=-x yugao status` を動かす
- **THEN** 今までどおり動く

### Requirement: 承認待ちのレーンを読み、レーンで絞る
`approval list --json`・`list_approvals` の件と組は `lane` を持たなければならない (MUST)。組で待っている件の `lane` は組のレーン、ほかの件は変更のレーンとする。`approval list --lane <レーン>`・`list_approvals {lane}` は、`lane` が完全一致する件と組だけを返す。`approval show --json`・`get_approval` は変更の `lane` と組の `lane` を出す。形の違う絞りは何も読まずに断る。
根拠: Issue #221 (approval-lane の design.md 5 章)

#### Scenario: レーンで絞って読む
- **WHEN** `prj-a` の件 2 つと `prj-b` の件 1 つがある状態で `list_approvals {lane: "prj-a"}` を呼ぶ
- **THEN** `prj-a` の 2 件だけが返り、どの件にも `lane` が付く

#### Scenario: 組の件は組のレーン
- **WHEN** 組のレーンが `prj-a`、件の変更のレーンが `prj-b` のとき `approval list --lane prj-b --json` を動かす
- **THEN** その件は出ない

### Requirement: TUI の 4 承認待ちをレーンで絞る
TUI のダッシュボードの絞り込みは、4 承認待ちでだけ `lane:<レーン>`・`lane:-` (レーンなし) を受けなければならない (MUST)。`yugao tui --lane <レーン>` で起動した TUI は、4 承認待ちを `lane:<レーン>` で絞って始める。絞っているときは上の行とタブに見えている数と全部の数を、上の行に隠れた件の数を出し、`F` で外せる。`f` の画面の 4 にはレーンの欄を出す。承認待ちの行は件のレーン、組の帯と件は組のレーンで絞る。
根拠: Issue #221 (approval-lane の design-ui.md 1 章)

#### Scenario: レーンを付けた TUI
- **WHEN** `prj-a` の件 2 つ、ほかに 3 つがある状態で、`yugao tui --lane prj-a` の TUI の 4 承認待ちを開く
- **THEN** `prj-a` の 2 件だけが並び、上の行に `2/5 件` と「ほかに 3 件」、タブに `4 承認待ち 2/5` が出て、`F` で 5 件に戻る

#### Scenario: ほかのセクションでは効かない
- **WHEN** 1 レビュー待ちで `/` から `lane:prj-a` を打つ
- **THEN** 語に下線が付き、絞りは変わらない

### Requirement: 外から承認待ちをレーンで絞って開く
`yugao tui open --approvals` は動いている TUI に 4 承認待ちを開かせ、`--approvals-lane <レーン>` (単独でもよく、`--approvals` とみなす) はそのレーンで絞って開かせなければならない (MUST)。開く先の引数・`--approval` とは一緒に使えない (終了コード 2)。MCP の `open_in_tui` は `approvals`・`approvals_lane` で同じことをし、`approvals` で `approvals_lane` を省くと起動の `yugao mcp --lane` を使う。TUI は受けたレーンを確かめ直し、形が違えば断る。`yugao web open --lane <レーン>` は `/l/<レーン>` を開く一度きりの URL を作り、開く先の引数と一緒には使えない (終了コード 2)。
根拠: Issue #221 (approval-lane の design-ui.md 2・3.2 章)

#### Scenario: レーンで絞って開く
- **WHEN** 人が操作していないレーンの無い TUI が動いている状態で `yugao tui open --approvals-lane prj-a` を動かす
- **THEN** TUI は 4 承認待ちを `lane:prj-a` で絞って開く

#### Scenario: 組み合わせの誤り
- **WHEN** `yugao tui open --approvals acme/api:x` を動かす
- **THEN** 終了コード 2 で終わり、TUI には何も届かない

### Requirement: web の一覧をレーンで絞る
web の一覧は、`/` (全部) のほかに `/l/<レーン>` で開け、見えるレーンがそのレーンの件と組だけを出さなければならない (MUST)。レーンの付いた件が 1 件でもあれば `/` にもレーンの選びを出す。絞っているときは、レーン・見えている数・隠れた件の数・「全部を見る」を一覧の上に出す。絞りを変えると、選んだものと進んでいる承認の確かめを外す。承認を送っている間は、絞りを変えられない。`/api/screens` の画面と組は `lane` を持ち、ページはレーンを文字として入れる。形の違う `/l/` のパスは 404。
根拠: Issue #221 (approval-lane の design-ui.md 3 章)

#### Scenario: 絞った一覧を開く
- **WHEN** `prj-a` の件 2 つとほかに 3 つがある状態で `yugao web open --lane prj-a` を動かす
- **THEN** ブラウザに `/l/prj-a` の一覧が開き、2 件だけが並び、「ほかに 3 件」と「全部を見る」が出る

#### Scenario: 絞りを変えると選んだものが外れる
- **WHEN** `/` の一覧で 2 件を選び、レーンの選びで `prj-a` に変える
- **THEN** 選んだものは無くなる

### Requirement: 人が作った承認待ちと頼みごとを隠さない
TUI の 4 承認待ちの頼みごとの行と結果の行は、`lane:` の絞りによらず出さなければならない (MUST)。レーンを付けた TUI での人の操作が変更を承認待ちにするときは、変更のレーンが空ならその TUI のレーンを付け、エージェントが付けたレーンは変えない。web とレーンの無い TUI の人の操作はレーンを付けない。
根拠: Issue #221 (approval-lane の design.md 3.4 章、決めること 4)

#### Scenario: TUI で始めたレビュー
- **WHEN** `yugao tui --lane prj-a` の TUI でほかの人の PR のレビューを始める
- **THEN** その変更のレーンは `prj-a` で、4 承認待ちの `lane:prj-a` の絞りに出る

#### Scenario: エージェントのレーンは変えない
- **WHEN** エージェントがレーン `prj-b` を付けた変更で、`yugao tui --lane prj-a` の TUI の人が承認待ちにする操作をする
- **THEN** 変更のレーンは `prj-b` のまま

#### Scenario: 頼みごとは絞らない
- **WHEN** `lane:prj-b` で絞った 4 承認待ちに、レーンの無い変更への頼みごとがある
- **THEN** 頼みごとの行と結果の行は出る

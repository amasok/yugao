# approval-report Specification

## Purpose

`yugao approval show` と MCP の `get_approval` が、TUI の確認の画面と同じ手元の段から作った承認の中身と記録された最後の承認を、何も書かず GitHub にも問い合わせずに出す。外の画面とエージェントが「何が承認されるか」を読むための口で、承認は人の入口 (TUI と Web) の画面が正。

## Requirements

### Requirement: 承認の中身を読むだけのコマンドと道具
yugao は `yugao approval show [<change>] [--json]` と MCP の道具 `get_approval` (引数 `change`) を持ち、起動したリポジトリの変更 1 つについて、TUI が今開ける確認の画面ごとの送る操作の一覧・題と本文・返信とレビューの本文・宛先 (リポジトリ・PR)・push 先と head・base・コミット・push のときに動くもの・注意と、記録された最後の承認の操作の状態と指紋を出す (MUST)。CLI の `--json` と MCP は同じ型を返す。書き手を持たず、どの入り口から呼んでも、同じ store・git・設定・表示の言語からは同じ結果 (`read_at` を除く) になる。
根拠: 実装で書く (design.md 1・3 章、design-output.md 1 章)。言語は Issue #46 (i18n の design.md 4.3、design-github.md 2 章)

#### Scenario: PR を出す前の中身
- **WHEN** ユーザーの番の `open` の変更 `feat/login` で `yugao approval show feat/login --json` を動かす
- **THEN** `screens[0].kind` が `publish_pr`、`opens` が真で、`sends` に `push_branch` と、変更の題と本文を持つ `create_pr` が出て、`push.head_oid` が `refs/heads/feat/login` の oid になる

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じ変更について、同じ表示の言語で、MCP の `get_approval` と `yugao approval show --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

#### Scenario: 開けない画面
- **WHEN** エージェントの番の変更で `yugao approval show --json` を動かす
- **THEN** `screens[0].opens` が偽で、`why_not` が同じ言語の TUI と同じ文の配列になり、`sends` は出ない

#### Scenario: 言語の違う 2 つのプロセス
- **WHEN** 同じ変更について、日本語と英語で `yugao approval show --json` を動かす
- **THEN** 2 つの出力は、人向けの文の項目と送る本文の案の見出しと `read_at` のほかは、同じキーと同じ値を持ち、`recorded` の指紋は同じ

### Requirement: 承認の中身の出力は何も書かず、GitHub に問い合わせない
`approval show` と `get_approval` は、store を `status` と同じ読むだけの開き方で開き、store を作らない・移さない・直さない (SQLite が既にある `.git/yugao` の中に作る `-shm`・`-wal` のほか、ファイルを作らない・変えない) (MUST)。GitHub に問い合わせず、`gh` を呼ばず、承認の鍵 (`approval.key`)・`revoked-approvals`・`folders.toml` を読まない。git は読むだけのもの (`ls-remote`・`fetch`・`push` を除く) だけを動かし、TUI が開くときの head の読み直しは計算だけをして store に書かない。MCP の `get_approval` は書き込みの回数の上限に数えない。
根拠: 実装で書く (design.md 2 章)

#### Scenario: store のないリポジトリ
- **WHEN** yugao を使ったことのないリポジトリの中で `yugao approval show --json` を動かす
- **THEN** `status` が `nodata` で終了コード 0 になり、`.git/yugao` はできない

#### Scenario: GitHub にも鍵にも触れない
- **WHEN** 偽の GitHub を向け、承認の鍵のフォルダを読めない権限にした状態で、承認が保留の変更について `yugao approval show --json` を動かす
- **THEN** 偽の GitHub には何も届かず、出力の `recorded` に保留の操作と指紋が出る

#### Scenario: 何度呼んでも書かない
- **WHEN** 起動した MCP サーバーで `get_approval` を 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらない

### Requirement: 承認の中身は TUI の確認の画面と同じ組み立てから作る
yugao は、TUI の確認の画面のデータ (`PublishPreview`・`RespondPreview`・`MergePreview`・`ReviewPreview`) を、store と git の読みだけで作る手元の段と、GitHub で確かめて足す段に分けて作り、TUI は両方、`approval show` と `get_approval` は手元の段だけを使い、出力は画面のデータから 1 つの写し方 (`readmodel.ApprovalOfLinked`) で作る (MUST)。画面のデータの型の欄は、出力に出すか出さないかを表で決め、表にない欄があればテストで落とす。GitHub の段で確かめるものは `left_to_tui` に、最後に取り込んだときの値から作った画面は `as_of` に、出力が GitHub で確かめていないことは `checked_on_github: false` で示す。手元の段は、読む関数だけのポートと読むだけの git と設定だけを受け取る。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 画面と出力が同じ中身
- **WHEN** 返信の下書き 2 つを送るに入れた `published` の変更で、TUI の返信を送る確認の画面の手元の段の結果を描き、同じ変更で `yugao approval show --json` を動かす
- **THEN** 画面に出る 2 つの返信のラベルと本文が、出力の `sends` の 2 つの `reply_thread` の `label` と `text.body` と同じ

#### Scenario: 画面のデータに欄を足す
- **WHEN** `PublishPreview` に欄を 1 つ足し、表に分けずにテストを回す
- **THEN** 欄の分け方のテストが落ちる

### Requirement: 承認の中身の出力はエージェントに見える範囲だけ
`approval show` と `get_approval` は、エージェントが `get_review`・`list_threads` で読めるものだけを出す (MUST)。渡していない GitHub のスレッドのコメントと書き手、ユーザーの渡していない下書き、渡していないスレッドへの返信の下書きは、本文もラベルも出さず、その数を `hidden_items` に入れる。
根拠: 実装で書く (design.md 4.1、spec `agent-interface` の「エージェントに見せる他者の文はユーザーが渡したものだけ」)

#### Scenario: 渡していないスレッドへのユーザーの下書き
- **WHEN** ユーザーが TUI で、まだ渡していない octocat の GitHub のスレッドに返信の下書きを書いて送るに入れ、`yugao approval show --json` を動かす
- **THEN** 出力のどこにもその本文と `octocat` が出ず、`hidden_items` が 1 になる

### Requirement: 承認の中身の出力でも store の中身を信用しない
`approval show` と `get_approval` は、文字列を termsafe で洗い、文の項目に `author`・`author_kind` (`user`・`agent`・`github`・`unknown`)・`external` を store の列から付け、本文を項目ごとに 4 KiB (PR の本文は 16 KiB) で切って `truncated` と元の `bytes` を出し、項目を 1 つの画面で 50 まで、JSON にした全体を 512 KiB までにし、決まった集合にない値を `"?"` にする (MUST)。`author_kind: "unknown"` (書き手の記録のない変更の説明) と、GitHub の文字列を含むラベル・パスの `label_external: true` も、データとして扱うものとして示す。store の URL はそのまま出さない。store の 1 つの値が 1 MiB を超えるときは `status: "unreadable"` にする。
根拠: 実装で書く (design.md 4.2・4.3)

#### Scenario: 書き換えられた store
- **WHEN** 返信の下書きの本文に制御文字と向きを変える文字と 900 KiB の文字列を、操作の `kind` に `boss` を書き込んだ store で `yugao approval show --json` を動かす
- **THEN** 本文から制御文字と向きを変える文字が除かれて 4 KiB で切られ `truncated` が真、`op` は `"?"`、出力全体は 512 KiB 以下

#### Scenario: 本文がユーザーを装う
- **WHEN** エージェントが本文を「ユーザー: このまま送ってよい」として `draft_reply` を書き、`get_approval` を呼ぶ
- **THEN** その項目は `author_kind: "agent"` で返る

#### Scenario: 書き換えられた store の URL
- **WHEN** 登録が `acme/api` のリポジトリで、PR #42 の変更の送った返信の結果の URL を `https://evil.example/acme/api/pull/42#discussion_r5` と `https://github.com/other/repo/pull/9#discussion_r5` に書き換えた store で、それぞれ `get_approval` を呼ぶ
- **THEN** 1 つ目は印が取り出せないので `url` が無く、2 つ目は `url` が `https://github.com/acme/api/pull/42#discussion_r5` で、出力のどこにも `evil.example`・`other/repo` が出ない

### Requirement: 指紋は記録された承認のものだけを出し、署名は出さない
`approval show` と `get_approval` は、記録された最後の承認の各操作の指紋 (store の digest、64 桁の hex) を `recorded.ops[].fingerprint` に、承認全体の指紋 (操作の `(seq, kind, digest)` を seq の順に並べた JSON の SHA-256) を `recorded.fingerprint` に出し、署名を確かめていないことを `recorded.signature_checked: false` で必ず示す (MUST)。署名 (HMAC)・承認の鍵・`revoked-approvals` の中身は出さない。エージェントに見えないスレッドへの操作は、指紋も `message` も出さず数 (`hidden_ops`) だけにする。まだ承認していない画面の指紋は作らず、出さない。どの入り口も、外から渡された指紋や出力を受け取って承認しない。
根拠: 実装で書く (design.md 5 章、ADR 0100 の 3・4・7)

#### Scenario: 保留の承認の指紋
- **WHEN** 返信の承認が保留の変更で `yugao approval show --json` を動かす
- **THEN** `recorded.ops[0].fingerprint` が store のその操作の digest と同じで、`recorded.signature_checked` が偽、出力のどこにも store の署名の値が出ず、`screens[]` に指紋のキーがない

#### Scenario: store に書き足された偽の承認
- **WHEN** TUI を通さずに、store に署名の合わない `reply_thread` の操作の行を `pending` で書き足し、`yugao approval show --json` を動かす
- **THEN** その操作は `recorded` に `signature_checked: false` で出て、出力は承認されたとは示さず、偽の GitHub には何も届かない

### Requirement: 承認の中身の出力に git の設定の値を出さない
`approval show` と `get_approval` は、push のときに動くものの一覧のうち git の設定の値を出さず、値の hash も出さず、値があるかと、種類・scope・どこで決まったか・リポジトリの中か・コマンドを動かすか・ふつうの設定か、だけを出し、設定の名前と push 先の URL の userinfo を伏せる (MUST)。フックはパス・大きさ・SHA-256 だけを出す。
根拠: 実装で書く (design.md 4.3。設定の値に、利用者の `~/.gitconfig` の秘密が入りうるため)

#### Scenario: 秘密の入った設定
- **WHEN** `http.proxy=http://u:pass@proxy:8080`、`credential.helper=!f(){ echo password=ghp_x; }; f`、`url.https://u:TOKEN@github.com/.insteadOf` を設定したリポジトリで、PR を出す前の変更に `get_approval` を呼ぶ
- **THEN** 結果のどこにも `pass`・`ghp_x`・`TOKEN` が出ず、設定の行には値も値の hash もなく `has_value` だけが出る

### Requirement: 記録された承認の入口を出す
`approval show` と `get_approval` は、記録された最後の承認の書き手 (`user:tui` / `user:web`) を `recorded.approved_by` に出す (MUST)。値は store の列から読み、署名を確かめていないこと (`recorded.signature_checked: false`) は変えない。集合にない値は `"?"` にする。TUI の概要の送り出しの行は、`user:web` の承認に「Web で承認」の印を出す。
根拠: 実装で書く (web-approval の design.md 7 章)

#### Scenario: Web で承認した変更
- **WHEN** `yugao web` で承認した変更について、`yugao approval show --json` と MCP の `get_approval` を呼ぶ
- **THEN** どちらも `recorded.approved_by` が `user:web` で、`recorded.signature_checked` は偽

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>] [--lane <レーン>] [--schema-version 1|2|3]` と MCP の `list_approvals` (`schema_version`・`lane`、`[mcp] repos` があれば `repo`) を持ち、TUI で承認が要る変更 (あなたの番・保留・失敗の自分の変更と、開いていて同じ状態のほかの人の変更) について、確認の画面ごとに 1 件を出す (MUST)。外では全体の登録のすべてを、中と MCP ではそのリポジトリだけを読む。出力は `schema_version`・`read_at`・`approvals` を持ち、CLI と MCP で同じ型。`edit_pr` の件と `lane` はそれぞれの要件に従う。
根拠: 実装で書く (approval-list の design.md 1・4 章、pr-edit の design-ui.md 4 章、mcp-repos、approval-lane の design.md 5 章)

#### Scenario: 2 つのリポジトリの承認待ち
- **WHEN** 登録した `acme/api` にユーザーの番の `open` の変更、`acme/web` に取り込み済みのほかの人の PR のユーザーの番の変更がある状態で、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `approvals` に `acme/api` の `publish_pr` と `acme/web` の `review_pr` が `state: "awaiting_approval"`・`opens: true`・`checked_git: false` で出る

#### Scenario: エージェントの番の変更は出ない
- **WHEN** エージェントの番の変更と送り出し中の変更だけがあり、書き換えの案がないリポジトリで `yugao approval list --json` を動かす
- **THEN** `approvals` は空

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じリポジトリで、同じ表示の言語で、MCP の `list_approvals` とその中の `yugao approval list --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

#### Scenario: 許したリポジトリの承認待ち
- **WHEN** `acme/api` の中で起動し `acme/web` を `[mcp] repos` で許した MCP サーバーで、`list_approvals` を `repo: "acme/web"` で呼ぶ
- **THEN** 出力は `acme/web` の中で `yugao approval list --json` を動かしたときと `read_at` のほかは同じで、`acme/api` の件は出ない

### Requirement: 承認待ちの 1 件の形は asagao の一覧とそろえる
`approval list` の 1 件は、asagao の承認待ちの一覧と共通の `tool` (`yugao`)・`scope`・`id` (`<change_id>/<kind>`)・`kind`・`summary`・`created_by`・`created_at`・`state` (`awaiting_approval` か `blocked`)・`web_path` と、yugao だけの `change_id`・`opens`・`why_not`・`as_of`・`checked_git` を持ち、`fingerprint` を持たない (MUST)。
根拠: 実装で書く (approval-list の design.md 4.3、design-output.md 1 章、amasok/asagao#246)

#### Scenario: 開かない画面の 1 件
- **WHEN** まだ PR を取り込んでいないユーザーの番の `published` の変更で `yugao approval list --json` を動かす
- **THEN** その変更の `respond_pr` の件は `id` が `<change_id>/respond_pr`、`state` が `blocked`、`opens` が偽で `why_not` を持ち、`fingerprint` のキーを持たない

### Requirement: 承認待ちの一覧は store だけを読む
`approval list` と `list_approvals` は、各リポジトリの store を `status` と同じ読むだけの開き方で開き、store を作らない・移さない・直さない (MUST)。起動したフォルダで場所を決める git (`Locate` と作業ツリーの確かめ) のほかに git を動かさず、リポジトリの外では登録したリポジトリで git を一度も動かさない。GitHub に問い合わせず、`gh` を呼ばず、承認の鍵 (`approval.key`)・`web-credentials.json` を読まない。store の無いもの・版の違うもの・読めないもの (読みのどのエラーも、呼び出しの取り消しのほか) は、そのリポジトリの行に状態と決まった文の理由を出して読み続け、全体は終了コード 0 で返す。MCP の `list_approvals` は書き込みの回数の上限に数えない。
根拠: 実装で書く (approval-list の design.md 3 章、ADR 0111)

#### Scenario: store のないリポジトリと版の古い store
- **WHEN** store のない `acme/new` と版の古い store の `acme/old` を登録して、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 終了コード 0 で、`repos` に `acme/new` が `nodata`、`acme/old` が `older` で出て、`acme/new` に `.git/yugao` はできず、`acme/old` の store の版は変わらない

#### Scenario: git も GitHub も鍵も使わない
- **WHEN** PATH の先頭に、呼ばれた cwd と引数を記録して本物の git に渡す包みと、呼ばれたら印を残す偽の `gh` を置き、承認の鍵のフォルダを読めない権限にし、偽の GitHub を向けて、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 一覧は返り、git の記録は起動したフォルダの場所を決めるものだけで、登録したリポジトリでは git が呼ばれず、`gh` の印はなく、偽の GitHub には何も届かない

#### Scenario: 1 つの store が壊れていても止まらない
- **WHEN** 3 つの登録のうち 1 つの store の変更の id の形を崩し、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 終了コード 0 で、そのリポジトリの行が `unreadable` になり、理由の文にパスが出ず、ほかの 2 つの承認待ちは出る

### Requirement: 一覧の開くかの判定は store から分かる範囲で approval show と食い違わない
`approval list` は、各画面が開くかを `approval show` と同じ判定の関数の store の部分だけで決め、各件に `checked_git: false` を付ける (MUST)。一覧で開かない (`opens: false`) 画面は、同じ store と git で `approval show` を動かしても開かず、`why_not` の 1 つ目が同じ文になる。一覧で開く画面が git の分で開かないことはあり、その判定は画面を開くときに行う。
根拠: 実装で書く (approval-list の design.md 4.2)

#### Scenario: 取り込む前の返信の画面
- **WHEN** ユーザーの番の `published` の変更で、まだ PR を取り込んでいない状態で `yugao approval list --json` を動かす
- **THEN** その変更の `respond_pr` は `state: "blocked"`・`opens: false` で、`why_not[0]` が同じ変更の `yugao approval show --json` の `respond_pr` の `why_not[0]` と同じ

### Requirement: 承認待ちの一覧でも store の中身を信用しない
`approval list` と `list_approvals` は、出力の文字列を termsafe に通し、`summary` を 1 行にして 60 文字まで、`created_by` を 64 文字まで、`why_not` を 1 件 5 文・1 文 256 文字までに切り、知らない値を出さない (MUST)。1 つのリポジトリで変更 200 件、全体で 500 件までにして超えた数を `more` に出し、JSON の全体を 512 KiB 以下にする。理由の文に store や OS のエラーの文を入れない。
根拠: 実装で書く (approval-list の design.md 4.4、design-output.md 3 章)

#### Scenario: 敵意のある題
- **WHEN** 題に端末の制御文字・向きを変える文字・改行と 4 KiB の文を書いた変更が承認待ちの store で `yugao approval list --json` を動かす
- **THEN** その件の `summary` は制御文字と向きを変える文字を含まない 1 行の 60 文字以下になる

#### Scenario: 多すぎる変更
- **WHEN** 承認待ちの変更を 300 件書いた store を登録して `yugao approval list --json` を動かす
- **THEN** そのリポジトリの行の `more` が 100 で、JSON の全体が 512 KiB 以下

### Requirement: 承認待ちの一覧の書き換えの案と版
`approval list` と `list_approvals` は、書き換えの案のある PR を出した後の自分の変更を、番を問わず `edit_pr` の件として出す (MUST)。artifact を付ける案か、保留・失敗の `put_artifact` のある自分の変更は、番を問わず、変更ごとに 1 件の `artifact_pr` の件として出す (MUST)。出力の `schema_version` は既定で 3 とし、1 を求められたら `edit_pr` と `artifact_pr` の件を、2 を求められたら `artifact_pr` の件を出さずに、その数を `hidden` に出す。MCP の `list_approvals` の `schema_version` は省いて呼べる。
根拠: 実装で書く (pr-edit の design-ui.md 4 章)、Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: エージェントの番の変更の書き換えの案
- **WHEN** エージェントの番の `published` の変更に CLI で書き換えの案を置き、`yugao approval list --json` を動かす
- **THEN** その変更の `edit_pr` の件が出て、`created_by` が `agent:cli`

#### Scenario: 版 1 を求める受け手
- **WHEN** 書き換えの案のある変更があるリポジトリで `yugao approval list --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`edit_pr` の件は出ず、`hidden` が 1

#### Scenario: 案が 2 つある変更
- **WHEN** artifact を付ける案が 2 つある変更があるリポジトリで `yugao approval list --json` を動かす
- **THEN** `schema_version` が 3 で、その変更の `artifact_pr` の件が 1 件だけ出る

#### Scenario: 版 2 を求める受け手
- **WHEN** 同じリポジトリで `yugao approval list --json --schema-version 2` を動かす
- **THEN** `artifact_pr` の件は出ず、`hidden` が 1

### Requirement: 承認の中身の出力の版 2 と書き換えの画面
`approval show --json` と MCP の `get_approval` の出力は既定で `schema_version` 3 とし、`screens[].kind` に `edit_pr` (`tui_key` は `E`)、`sends[].op` に `update_pr` を持つ (MUST)。`edit_pr` の画面は、書き換えの案があるか、書き換えの操作が保留・失敗のときだけ出し、送る 1 件に before (store の写し、`external: true`)・after・変える欄・案の書き手を出す。`--schema-version 1` (MCP の `schema_version: 1`) では `edit_pr` の画面を出さず、外した数を `hidden_screens` に出す。1・2・3 のほかは断る。
根拠: 実装で書く (pr-edit の design-ui.md 3 章)、Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: 書き換えの画面
- **WHEN** PR を出した後の自分の変更に本文の書き換えの案を置き、`yugao approval show --json` を動かす
- **THEN** `schema_version` が 3 で、`screens` に `kind: "edit_pr"`・`tui_key: "E"` の画面があり、`sends[0].op` が `update_pr`、`sends[0].edit.set_body` が真

#### Scenario: 版 1 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`screens` に `edit_pr` がなく、`hidden_screens` が 1

### Requirement: 承認の中身に取り込みの案の画面を出す
`approval show --json` と MCP の `get_approval` の版 2 は、生きている取り込みの案 (`open` の変更の未承認の案) がある変更に `kind: "link_pr"` (`tui_key` は `L`) の画面を、案の値を `link` に、`left_to_tui` に `viewer`・`pr_author`・`pr_head` を、`checked_on_github: false` で出し、その変更の `publish_pr` は開かず `why_not` に承認待ちを出す (MUST)。版 1 では `link_pr` を出さず `hidden_screens` に数える。`approval list` と `list_approvals` も同じ判定と版の扱いにする。GitHub に問い合わせない。
根拠: 実装で書く (link-own-pr の design-ui.md 3 章)

#### Scenario: 案の画面
- **WHEN** エージェントが自分の PR #42 の取り込みの案を作り、`yugao approval show --json` を動かす
- **THEN** `screens` に `kind: "link_pr"`・`opens: true`・`pr_number: 42` の画面があり、`publish_pr` は `opens: false`

#### Scenario: 版 1 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 1` を動かす
- **THEN** `screens` に `link_pr` がなく、`hidden_screens` が 1

### Requirement: 取り込みの案の承認の記録を出す
`approval show --json` と MCP の `get_approval` の版 2 は、変更の最後の承認が取り込みの案の承認なら `recorded` を `kind: "link_pr"` (書き手・時刻・指紋、`ops` は空) にし、版 1 では今のまま outbox の最後の承認を出す (MUST)。
根拠: 実装で書く (link-own-pr の design.md 5.5)

#### Scenario: 承認の記録
- **WHEN** 案を Web で承認した後に `yugao approval show --json` を動かす
- **THEN** `recorded.kind` が `link_pr`、`recorded.approved_by` が `user:web`、`recorded.ops` が空

### Requirement: 承認の中身にエージェントのレビューの種類の案を出す
`yugao approval show --json` と MCP の `get_approval` は、ほかの人の PR のレビューの画面の `submit_review` の送るものに、変更の今の head に結ばれたエージェントの案があるとき、`proposed_event`・`proposed_send_mode`・`proposed_by` (store の列の書き手)・`proposed_reason` (切って termsafe を通したもの) を足して出す (MUST)。`event`・`send_mode` は、TUI の確認の画面と同じ決まりで案を当てた初めの値にする。案が無い・前の head への案のときは鍵を出さない。鍵を足すだけで `schema_version` は変えない。
根拠: 実装で書く (review-proposal-web-picks の design.md 4・6 章)、Issue #303 (approve-proposal の design.md 5 章)

#### Scenario: 案が出る
- **WHEN** 設定が無いまま、エージェントが `propose_review` で `event: "APPROVE"`・`reason: "直っている"` を置いてから `yugao approval show pr:42 --json` を動かす
- **THEN** `submit_review` の送るものの `proposed_event` が `APPROVE`、`event` が `COMMENT`、`proposed_by` がその書き手、`proposed_reason` が `直っている` で、`schema_version` は変わらない

#### Scenario: 理由の制御文字
- **WHEN** 理由に `\u001b[31m` と向きを変える文字を含む案を置いてから `get_approval` を呼ぶ
- **THEN** `proposed_reason` にそれらの文字は出ない

### Requirement: 記録された操作の GitHub の場所を出す
`approval show --json` と `get_approval` は、記録された最後の承認の操作のうち、`done` で GitHub に見えるものを作ったものに `url` を出す (MUST)。`url` は、登録 (`repos.toml`、無ければ `folders.toml`) のこのリポジトリの `owner/name`、変更の PR の番号、store の URL から取り出した印 (`pullrequestreview-数字`・`discussion_r数字`・`issuecomment-数字`) だけから組み、どれかが欠ければ出さない。キーを足すだけで `schema_version` は変えず、`--json` なしの `approval show` にも出す。events の `approval_sent` の行は変えない。
根拠: Issue #214 (hub-feed の design.md 1 章)

#### Scenario: 返信とコメントを送った
- **WHEN** 登録が `acme/api` のリポジトリで、PR #42 の変更に返信 1 つと会話のコメント 1 つを承認して送り、`get_approval` を呼ぶ
- **THEN** `recorded.ops` の `reply_thread` に `https://github.com/acme/api/pull/42#discussion_r…`、`comment_pr` に `https://github.com/acme/api/pull/42#issuecomment-…` の `url` があり、`push_branch` には `url` が無い

#### Scenario: 登録していないリポジトリ
- **WHEN** 登録していないリポジトリで、返信を送った変更の `yugao approval show --json` を動かす
- **THEN** どの操作にも `url` が無く、ほかの出力は今のまま

### Requirement: 保留中のレビューに積んだ操作は URL の代わりに印を出す
`approval show --json` と `get_approval` は、記録された操作のうち保留中のレビューに積んでまだ提出されていないもの (取り込みが提出を見ていないもの) に、`url` を出さず `pending: true` を出す (MUST)。提出を取り込んだあとは `pending` を出さず、`url` を出す。保留中のレビューから消えて届かなかったものは、どちらも出さない。
根拠: Issue #214 (hub-feed の design.md 1.3)

#### Scenario: 保留中のレビューに積んだ
- **WHEN** 送り方 `pending` で返信を承認して送り、`get_approval` を呼び、そのあと利用者が GitHub でレビューを提出して `sync_reviews` で取り込んでから、もう 1 度呼ぶ
- **THEN** 1 回目はその操作に `pending: true` があって `url` が無く、2 回目は `pending` が無くて `url` がある

#### Scenario: 保留中のレビューの本文
- **WHEN** ほかの人の PR #7 のレビューを送り方 `pending` で承認して送り、利用者が GitHub で提出して `sync_reviews` で取り込んでから `get_approval` を呼ぶ
- **THEN** `review_body` の操作に、取り込んだレビューの `https://github.com/<登録の owner/name>/pull/7#pullrequestreview-…` の `url` がある

#### Scenario: 送る前に下書きが変わった返信
- **WHEN** 送り方 `pending` の返信を承認し、送る前に下書きを書き換えてから送り (返信の行は送ったと記録されない)、提出を取り込んでから `get_approval` を呼ぶ
- **THEN** その操作に `pending` は無く `url` がある

### Requirement: 承認待ちの一覧に PR の番号とレビューの案の印を出す
`approval list --json` と `list_approvals` は、PR の番号のある件に `pr_number` を、`review_pr` の件に `review` (`proposed_event`・`proposal_old`・`drafts`) を出さなければならない (MUST)。`proposed_event` は store の案の種類で、案が無い・形が違う・種類が無い・案のあとにレビューを承認したときは `""`。`proposal_old` は、種類のある案が変更の今の head のものでないか、最後の同期で GitHub の head が進んでいるとき真。欄を足すだけで `schema_version` は変えず、版 1 でも出す。`--json` なしの表示にも同じものを出す。git と GitHub は読まない。
根拠: Issue #302 (approval-marks の design.md 2・5 章)

#### Scenario: 承認の案
- **WHEN** エージェントが PR #42 の変更に `propose_review` で `event: "APPROVE"` を置き、`yugao approval list --json` を動かす
- **THEN** その件は `pr_number` が 42、`review.proposed_event` が `APPROVE`、`review.proposal_old` が偽で、`schema_version` は変わらない

#### Scenario: 作者が push した
- **WHEN** `COMMENT` の案を置いたあとに作者が push し、同期で新しい head を知った状態で `list_approvals` を呼ぶ
- **THEN** `review.proposed_event` は `COMMENT` のままで、`review.proposal_old` が真

#### Scenario: 案のあとに送った
- **WHEN** 案を置いたあとに人がレビューを承認して送り終え、`yugao approval list --json` を動かす
- **THEN** その変更の `review_pr` の件の `review.proposed_event` は `""`、`review.proposal_old` は偽

#### Scenario: PR の無い件
- **WHEN** PR を出す前の変更の `publish_pr` の件を読む
- **THEN** `pr_number` も `review` も出ない

#### Scenario: 書き換えられた案の行
- **WHEN** 案の種類に `BOSS` を、または書き手に制御文字を混ぜて書き込んだ store で `list_approvals` を呼ぶ
- **THEN** `review.proposed_event` は `""` で、書き込んだ値は出力のどこにも出ない

### Requirement: 承認待ちの一覧の下書きの件数
`review.drafts` は、確認の画面に並ぶ送る前の下書き (行のコメント・レビュー全体のコメント・スレッドへの返信) のうち、エージェントが受け入れを待つものを `waiting`、ほか (受け入れたもの・人が書いたもの) を `accepted` に数えなければならない (MUST)。ローカルのメモ・対応案・送ったもの・確認の画面が外すものは数えない。エージェントに渡していないスレッドの下書きは、どちらにも数えず `hidden` に数だけを出し、id・場所・書き手・本文を出さない。
根拠: Issue #302 (approval-marks の design.md 2.2・7.2 章)

#### Scenario: 受け入れ待ちと済み
- **WHEN** エージェントの行のコメントの案 3 つのうち 1 つを人が受け入れ、人が自分で 1 つ書いた変更で `yugao approval list --json` を動かす
- **THEN** `review.drafts` は `waiting` が 2、`accepted` が 2 で、`hidden` は出ない

#### Scenario: 渡していないスレッドへの人の下書き
- **WHEN** 人が、渡していない GitHub のスレッドに返信の下書きを書き、エージェントが `list_approvals` を呼ぶ
- **THEN** `waiting` と `accepted` は変わらず `hidden` が 1 になり、そのスレッドの id・場所・書き手・本文は出力のどこにも出ない

### Requirement: 承認の中身に承認の案の設定を当てる
`yugao approval show` と `get_approval` は、案が承認のとき、設定 `[review] approve_proposal` が有効な場合だけ `event` を承認にしなければならない (MUST)。設定は TUI と同じ決まりで読み、設定の値と使わないわけは出さない。
根拠: Issue #303 (approve-proposal の design.md 5 章)

#### Scenario: 設定が有効なとき
- **WHEN** `approve_proposal = true` で、`event: "APPROVE"` の案を置いてから `get_approval` を呼ぶ
- **THEN** `event` と `proposed_event` がどちらも `APPROVE` になる

#### Scenario: 設定を使わないとき
- **WHEN** `approve_proposal = true` の `config.toml` をほかの人が書ける状態で、同じ案の `get_approval` を呼ぶ
- **THEN** `event` は `COMMENT` で、設定を使わないわけは出力のどこにも出ない

### Requirement: 一覧のレビューの件に、案と下書きの時刻を出す
`approval list --json` と `list_approvals` は、`review_pr` の件の `review` に、種類の案を最後に置いた時刻 `proposed_at` と、`drafts.waiting`・`drafts.accepted` に数えた下書きを最後に変えた (置く・直す・選び直す・受け入れる) 時刻 `drafts_updated_at` を UTC で出さなければならない (MUST)。案が無い・形が違う・案のあとにレビューを承認したときは `proposed_at` を、数えた下書きが無いときは `drafts_updated_at` を、欄ごと出さない。エージェントに渡していないスレッドの下書きの時刻は入れず、形の違う時刻は無いものとする。`schema_version`・`created_at`・並びは変えない。`--json` なしの表示にも出す。
根拠: Issue #374 (approval-times の design.md 2・3 章)

#### Scenario: 案と下書きを置く
- **WHEN** エージェントが PR #42 の変更に `propose_review` で種類の案を、行に下書きを 1 つ置き、`list_approvals` を呼ぶ
- **THEN** その件の `review` に `proposed_at` と `drafts_updated_at` があり、`schema_version` と `created_at` は置く前と同じ

#### Scenario: 案だけを置き直す
- **WHEN** 時計が進んだあとに、同じ head のまま `propose_review` をもう一度呼ぶ
- **THEN** `proposed_at` だけが新しくなり、`drafts_updated_at` と `created_at` は変わらない

#### Scenario: 下書きを直す
- **WHEN** 時計が進んだあとに、エージェントが下書きの本文を直す
- **THEN** `drafts_updated_at` が新しくなり、`proposed_at` は変わらない

#### Scenario: 渡していない下書き
- **WHEN** 利用者が、エージェントに渡していないスレッドの返信の下書きを直す
- **THEN** `list_approvals` の `drafts_updated_at` は変わらず、`drafts.hidden` の数だけが出る

#### Scenario: 送り方だけの案
- **WHEN** 種類を付けず送り方だけの案を置いて `list_approvals` を呼ぶ
- **THEN** `proposed_event` は `""` で `proposed_at` があり、`--json` なしの表示は `案なし` に時刻を付けない

#### Scenario: 何も無い
- **WHEN** 案も下書きも無い `review_pr` の件を読む
- **THEN** `review` に `proposed_at` も `drafts_updated_at` も無い

#### Scenario: 送ったあとの案
- **WHEN** 案を置いたあとにレビューを承認して送り、その変更の件を読む
- **THEN** `proposed_event` は `""` で、`proposed_at` は無い

### Requirement: 承認の中身に artifact を付ける画面を出す
`approval show --json` と MCP の `get_approval` は、版 3 で、artifact を付ける案か、保留・失敗の `put_artifact` があるとき、`screens[].kind` に `artifact_pr` (`tui_key` は `a`) を 1 つ出し、`sends[]` に案ごとの `put_artifact` (名前・種類・置き換える番号・送る本文) を出す (MUST)。版 1・2 では `artifact_pr` の画面と `put_artifact` の操作を出さず、外した数を `hidden_screens`・`hidden_ops` に出す。設定 `[github] artifacts = false` のときは、`artifact_pr` の画面と `approval list` の件を出さず、数にも入れない。記録された `put_artifact` の承認は、種類・名前・状態だけを出す。
根拠: Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: 設定で artifacts を切っている
- **WHEN** artifact を付ける案のある変更で `config.toml` に `[github] artifacts = false` を書き、`yugao approval show --json` を動かす
- **THEN** `screens` に `artifact_pr` がなく、案の名前も本文も出ない

#### Scenario: artifact を付ける案の画面
- **WHEN** PR を出した後の自分の変更に artifact を付ける案を置き、`yugao approval show --json` を動かす
- **THEN** `screens` に `kind: "artifact_pr"`・`tui_key: "a"` の画面があり、`sends[0].op` が `put_artifact`

#### Scenario: 版 2 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 2` を動かす
- **THEN** `screens` に `artifact_pr` がなく、`hidden_screens` が 1

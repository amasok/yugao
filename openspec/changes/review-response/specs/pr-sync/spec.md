## Purpose
GitHub の PR の状態・レビュー・スレッド・コメント・CI の結果の要約を読み、ローカルのスレッドに写す (取り込む) 振る舞いの基準。GitHub には書かない。コンテキストは「PR の同期」(docs/design/context-map.md)。第 2 段階の変更 `review-response` で足す。

## ADDED Requirements

### Requirement: 取り込みは TUI だけが動かし、GitHub には書かない
yugao は、PR の取り込みを TUI (書き手 `user:tui`) からだけ動かし、取り込みでは GitHub に読む問い合わせだけを送る (MUST)。取り込むのは `published` の変更で、TUI の起動時・概要を開いたとき (前から 60 秒たっていれば)・`g`・開いている間の 5 分ごと・送り出しと merge の確認の画面を開くときに行い、同じ変更は 10 秒以内にくり返さない。CLI と MCP には取り込みの口を作らない。
根拠: 実装で書く (design.md 2.1、ADR 0108)

#### Scenario: 取り込んでも何も書かない
- **WHEN** `published` の変更の概要で `g` を押す
- **THEN** 偽の GitHub には query だけが届き、mutation は 1 つも届かない

#### Scenario: エージェントは取り込めない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 取り込みの道具はなく、どの道具を呼んでも偽の GitHub に問い合わせが届かない

### Requirement: GitHub のスレッドとコメントを写す
yugao は、PR の review thread を 1 つずつ `origin = github` のスレッドに、そのコメントを書き手 `github:<login>` のコメントに、GitHub の node id で突き合わせて写す (MUST)。元の位置は `path`・`diffSide`・`originalStartLine`・`originalLine`・最初のコメントの `originalCommit` から作り、outdated は GitHub の `isOutdated` をそのまま書き、ローカルの計算で上書きしない。解決されたスレッドは `resolved`、解決されていないのにローカルが `resolved` のものは `open` に戻し、`addressed` のスレッドに前の取り込みのあとの他者のコメントがあれば `open` に戻す。同じ内容を 2 回取り込んでも、行は増えない。
根拠: 実装で書く (design.md 2.4、ADR 0105 の結果、ADR 0108)

#### Scenario: 行の指摘を取り込む
- **WHEN** 偽の GitHub に、octocat が `map.go` の 41〜42 行 (RIGHT) に付けた未解決のスレッドがある状態で取り込む
- **THEN** `origin = github` のスレッドが 1 つでき、位置は `map.go`・RIGHT・41〜42、コメントの書き手は `github:octocat` になる

#### Scenario: 2 回取り込む
- **WHEN** 同じ PR を、何も変わらないまま 2 回取り込む
- **THEN** スレッドとコメントの数は 1 回目と同じ

#### Scenario: GitHub で解決された
- **WHEN** ローカルで `addressed` のスレッドが GitHub で解決されてから取り込む
- **THEN** そのスレッドは `resolved` になる

### Requirement: PR の会話を 1 つのスレッドにまとめる
yugao は、PR へのコメントと、本文のあるレビューを、変更に 1 つだけの会話のスレッド (`gh_subject = conversation`、位置なし) に、GitHub の作った時刻の順のコメントとして写す (MUST)。レビューの本文のコメントには、レビューの種類 (`APPROVED`・`CHANGES_REQUESTED`・`COMMENTED`) を付ける。会話のスレッドは解決できない。
根拠: 実装で書く (design.md 2.4 の 4)

#### Scenario: 変更の依頼の本文
- **WHEN** octocat が本文「全体として…」で Request changes のレビューを出した PR を取り込む
- **THEN** 会話のスレッドに、書き手 `github:octocat`・種類 `CHANGES_REQUESTED` のコメントが 1 つ足される

### Requirement: GitHub から来た値を写す前に確かめる
yugao は、取り込む PR の head と base のリポジトリが `repo_meta` の `owner/name` で、`headRefName`・`baseRefName` が変更のブランチと同じときだけ取り込む (MUST)。login・URL・oid・node id・パス・行は design.md 2.3 の形のものだけを使い、合わないものは写さずに数を知らせる。本文は termsafe を通し、65,536 バイトを超えたら切って印を付ける。スレッドは 1 つの変更に 2,000、コメントは 1 つのスレッドに 500 までで、1 回の取り込みの問い合わせは 40 回までにする。
根拠: 実装で書く (design.md 2.3、8 章)

#### Scenario: PR が fork のブランチに変わった
- **WHEN** 偽の GitHub の PR の `headRepository` が `someone/yugao` を返す状態で取り込む
- **THEN** 何も写さず、「PR のブランチが変わりました」と出る

#### Scenario: 形の違う login とパス
- **WHEN** login が `bad name`、パスが U+202E を含むスレッドを取り込む
- **THEN** 書き手は `github:ghost` になり、そのスレッドは位置なしで写り、取り込みの警告に数が出る

#### Scenario: 大きすぎる PR
- **WHEN** review thread が 2,100 ある PR を取り込む
- **THEN** 2,000 までを写し、「大きいので一部だけ取り込みました」と出て、消えたものの判定はしない

### Requirement: GitHub が持ち主のものとローカルのものを分ける
yugao は、取り込みで GitHub が持ち主のもの (他者のコメント・解決・outdated・PR の状態) を GitHub に合わせ、ローカルが持ち主のもの (`origin = local` のスレッドとコメント・返信の下書き・修正コミットの結び付け・送るの選び) を変えない (MUST)。全部読めたときだけ、GitHub にない GitHub のスレッドに `gh_gone` の印を付け、GitHub にない GitHub のコメントを消す。PR が `MERGED` なら変更を `closed` にし、`CLOSED` なら `published` のままにして送り出しの確認の画面を開かない。
根拠: 実装で書く (design.md 2.4 の 5・6、ADR 0108)

#### Scenario: GitHub でスレッドが消えた
- **WHEN** ローカルのやりとりと返信の下書きを持つ GitHub のスレッドが GitHub で消えてから、全部読めた取り込みをする
- **THEN** そのスレッドには `gh_gone` の印が付き、ローカルのやりとりと返信の下書きは残る

#### Scenario: DB に書き足された偽のコメント
- **WHEN** GitHub のスレッドに、GitHub にない `origin = github` のコメントを DB に直に書き足してから、全部読めた取り込みをする
- **THEN** そのコメントは消える

#### Scenario: GitHub で merge された
- **WHEN** PR がブラウザで merge されてから取り込む
- **THEN** 変更は `closed` になり、一覧に「merge 済み」と出る

### Requirement: 既にある PR を変更に結ぶ
yugao は、`open` の変更の概要の `L` (書き手 `user:tui` だけ) で、同じリポジトリの、変更の head と base の開いた PR がちょうど 1 つあるとき、確かめてから変更にその PR の番号・node id・URL を書いて `published` にし、すぐ取り込む (MUST)。fork の PR は結ばず、終わっていない送り出しの操作があるときは結ばない。GitHub には書かない。
根拠: 実装で書く (design.md 2.5)

#### Scenario: ブラウザで作った PR
- **WHEN** ブラウザで `feat/x` の PR #20 を作ったあと、`feat/x` の変更の概要で `L` を押して y で確かめる
- **THEN** 変更が PR #20 に結ばれて `published` になり、PR #20 のスレッドが取り込まれ、偽の GitHub に mutation は届かない

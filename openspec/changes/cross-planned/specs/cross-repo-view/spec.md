## MODIFIED Requirements

### Requirement: 行を選ぶとそのリポジトリの画面に入り、そのほかの書き込みはその中だけ
横断の画面は、GitHub に書く操作と、取り込み・確かめた移行・PR 予定から確かめて始めるレビューのほかに store に書く操作を持たず、変更の行の `enter` で、そのリポジトリで開いたときと同じ組み立てでその画面に入り、変更の概要を開く (MUST)。入る直前にパスを確かめ直し、共通ディレクトリが読んだ `.git` と違う・版がこのビルドと違う (確かめた移行のほか)・store が無い (PR 予定で作ると確かめたときのほか) なら、開かず移さず作らずに断る。入るたびに番号と `context` を作り、戻るときに止める。データなし・新しい版・読めない行では入らない。一覧の `esc` で戻り、送り出し・merge・早送りの間は戻らない。
根拠: 実装で書く (#15 の design 8.3・8.4、cross-planned の design.md 4.2)

#### Scenario: 入って戻る
- **WHEN** `api` の変更の行で `enter` を押し、概要と一覧で `esc` を押す
- **THEN** `api` の変更の概要が開き、一覧を経て横断の画面に戻る

#### Scenario: 読んだあとに版が変わった
- **WHEN** 横断の画面で読んだあとに `api` の store の版を変え、その行で `enter` を押す
- **THEN** 入らずに「api の版が変わりました」と出て、store は移されない

#### Scenario: 共通ディレクトリをすり替える
- **WHEN** 横断の画面で読んだあとに、`api/.git` を消して上のフォルダのリポジトリへたどるようにしてから、`api` の行で `enter` を押す
- **THEN** 入らずに「api を開けませんでした」と出て、上のリポジトリの `.git/yugao` はできない

#### Scenario: 送っている間は戻らない
- **WHEN** リポジトリの画面で PR の送り出しが動いている間に、一覧で `esc` を押す
- **THEN** 横断の画面に戻らず、「送っています。終わってから戻れます」と出る

#### Scenario: 入る前に取り込みを止め、古い知らせを捨てる
- **WHEN** 横断の取り込みが動いている間に `api` の変更の行で `enter` を押し、入ったあとに入る前の取り込みの知らせが届く
- **THEN** 取り込みが止まってから `api` の画面が開き、入る前の番号の知らせは画面に出ない

## ADDED Requirements

### Requirement: PR 予定の worktree の場所は利用者の設定に持つ
worktree の場所は `folders.toml` のフォルダごとの `worktrees` (登録したリポジトリの中の相対パス) だけから決め、リポジトリの中の設定 (`.git/config`・`.git/worktrees` の一覧) からは決めない (MUST)。書くのは TUI の `p` だけで、`a`・`x` と同じロックと置き換えで書き、CLI と MCP には書く口を作らない。`worktrees` が無いフォルダでは「PR 予定」の段を出さず、リポジトリの中を探さない。
根拠: 実装で書く (cross-planned の design.md 1 章・4.3)

#### Scenario: PR 予定の場所を設定する
- **WHEN** 横断の画面で `p` を押し、入力欄の `.worktrees` のまま `enter` を押す
- **THEN** `folders.toml` のそのフォルダに `worktrees = ".worktrees"` が入り、登録したリポジトリの名前と `owner/name` は変わらず、リポジトリの中のファイルは変わらない

#### Scenario: 設定が無ければ探さない
- **WHEN** `worktrees` の無いフォルダで横断の画面を開く
- **THEN** 「PR 予定」の段は出ず、`api/.worktrees` の中のファイルは開かれない

### Requirement: PR 予定は変更の無い worktree のブランチ
横断の画面は、登録したリポジトリ `R` の `R/<worktrees>` の直下の worktree のうち、そのブランチに `R` の store で自分の変更 (`role = 'mine'`) が 1 つも無いものを「PR 予定」の段に出す (MUST)。store を開くのは `R/.git` からだけで、worktree のパスや gitfile の指す先からは開かない。store の無いリポジトリでは worktree のすべてを出し、版が違う・読めない store のリポジトリでは行を出さない。
根拠: 実装で書く (cross-planned の design.md 3・4.1 章)

#### Scenario: 変更の無いブランチだけを出す
- **WHEN** `worktrees = ".worktrees"` のフォルダで、`api` に worktree `a`・`b`・`c` があり、`b` のブランチにだけ yugao の変更がある状態で横断の画面を開く
- **THEN** 「PR 予定」の段に `a` と `c` のブランチが出て、`b` は出ない

### Requirement: worktree は読むだけで、確かめたものだけを使う
yugao は worktree を `Lstat` と大きさを限った小さなファイルの読みだけで見つけ、git を動かさず何も作らない (MUST)。使うのは、gitfile が `R/.git/worktrees/<id>` を指し、その `commondir` が `R/.git` に、`gitdir` がその worktree に戻り、`HEAD` が名前の決まりに合う `refs/heads/<branch>` で、どれもシンボリックリンクでなく持ち主が今の利用者のものだけ。外れたものは数だけを出す。
根拠: 実装で書く (cross-planned の design.md 2・6 章)

#### Scenario: 別のリポジトリを指す gitfile
- **WHEN** `api/.worktrees/x/.git` の gitdir が `web/.git/worktrees/x` を指す (または `commondir` が `web/.git` を指す) 状態で横断の画面を開く
- **THEN** `x` は出ずに対象外に数えられ、`web` の store は PR 予定のために開かれない

#### Scenario: 書き換えられた HEAD
- **WHEN** worktree の `HEAD` を、制御文字を含むブランチ名・`refs/tags/v1`・1 MiB のファイル・シンボリックリンクにする
- **THEN** どれもその worktree は出ずに対象外かブランチなしに数えられ、ほかの worktree は出る

### Requirement: PR 予定の行から確かめてレビューを始める
PR 予定の行の `enter` は head・base・題を出す確かめの画面を開き、`y` のときだけ、worktree を確かめ直してブランチが画面と同じことを確かめ、変更の行と同じ組み立てで登録したリポジトリの画面に入ってから、書き手 `user:tui` でそのブランチの変更を始めてその概要を開く (MUST)。GitHub には問い合わせない。ブランチが変わった・コミットが無い・版が古いときは始めずにわけを出し、既に変更があるときはその概要を開く。store の無いリポジトリでは、確かめの画面に `.git/yugao` を作ることを出し、`y` のときだけ、git で始められることを確かめてから新しく作る (既にあれば作らず移さずに断る)。
根拠: 実装で書く (cross-planned の design.md 4.2)

#### Scenario: 始める
- **WHEN** PR 予定の `api` の `add-cache` の行で `enter`、`y` を押す
- **THEN** `api` の store に `head_branch` が `add-cache`・書き手が `user:tui` の変更ができ、その概要が開き、worktree の中のファイルは変わらない

#### Scenario: 確かめのあとにブランチが変わった
- **WHEN** 確かめの画面を出したあとに worktree の `HEAD` を別のブランチに書き換えてから `y` を押す
- **THEN** 変更はできず「ブランチが変わりました」と出て、段が読み直される

#### Scenario: 確かめのあとに古い store を置かれた
- **WHEN** データの無い `api` の PR 予定の行で確かめの画面を出したあとに、古い版の `yugao.db` を置いてから `y` を押す
- **THEN** 始めずに「api にデータができました。読み直します」と出て、置かれた store の `user_version` は変わらない

#### Scenario: PR 予定を出さないようにする
- **WHEN** `worktrees` のあるフォルダで `p`、`y` を押す
- **THEN** `folders.toml` からそのフォルダの `worktrees` だけが消え、「PR 予定」の段が消え、worktree の中のファイルは変わらない

# cross-repo-view Specification

## Purpose

git のリポジトリではないフォルダ (ghq の並びの org のフォルダなど) で TUI を開いたときに、そのフォルダについて登録した直下のリポジトリの変更と PR を、各リポジトリの store を読むだけで 1 つの一覧に出し、自分の PR の取り込みと、利用者が確かめた store の移行だけを横断の画面から行う振る舞いの基準。コンテキストは「表示」と「ローカルの保存」(docs/design/context-map.md)。Issue #15 の変更 `cross-repo-view` で足す。

## Requirements

### Requirement: リポジトリでないフォルダで開くと横断の画面になる
TUI (`yugao` / `yugao tui`) は、store に触る前に起動した場所を決め、git が「リポジトリではない」と答えたときと、上のフォルダがリポジトリでも起動したフォルダの直下にリポジトリがあるときに限り、止まらずに、登録したすべてのリポジトリを並べた画面 1 を開く (MUST)。bare の中 (作業ツリーなし) と作業ツリーの中 (bare につないだ worktree を含む) では、そのリポジトリの画面 2 を開く。そのほかの git の失敗では、わけを出して止まる。CLI (`status`・`repos` を除く) と MCP は、リポジトリの外と bare の中では止まる。MCP は `[mcp] repos` があれば外でも起動する。
根拠: 実装で書く (ghq-anywhere の design.md 2.1、design-bare.md 4 章、mcp-repos の design.md 4 章、cross-repo-first の design.md 2・5 章)

#### Scenario: 初めて org のフォルダで開く
- **WHEN** 何も登録していない状態で、リポジトリを 3 つ直下に持つ、リポジトリでないフォルダで `yugao` を開く
- **THEN** 画面 1 が開き、「まだ登録したリポジトリがありません」と `a` の案内が出る

#### Scenario: どこで開いても同じ
- **WHEN** 2 つの ghq の root の下のリポジトリと ghq の外のリポジトリを登録し、ホーム・`/tmp`・ghq の root・org のフォルダのそれぞれで `yugao` を開く
- **THEN** どれも同じ画面 1 が開き、登録した 3 つの行が出る

#### Scenario: リポジトリの中では今までどおり
- **WHEN** 登録したリポジトリの作業ツリーの中で `yugao` を開く
- **THEN** 今までどおりそのリポジトリだけを出す画面 (そのリポジトリの画面 2) が開き、ほかのリポジトリの行は出ず、`esc` で画面 1 に上がる

#### Scenario: 登録していないリポジトリの中
- **WHEN** 登録していないリポジトリの作業ツリーの中で `yugao` を開き、`esc` を押す
- **THEN** 画面 2 のままで、「登録していません (a で登録すると…)」が出て、`repos.toml` は変わらない

#### Scenario: ホームのフォルダが dotfiles のリポジトリ
- **WHEN** 上のフォルダがリポジトリで、直下にリポジトリを 2 つ持つフォルダで `yugao` を開く
- **THEN** 画面 1 が開き、上のリポジトリの `.git/yugao` はできない

#### Scenario: bare の中で開く
- **WHEN** `repo/.git` が bare で worktree `repo/main`・`repo/feat` がある `repo` で `yugao` を開く
- **THEN** `repo` の画面 2 が worktree を選ばずに開き、`repo/.git/yugao` はできない

#### Scenario: git の失敗では開かない
- **WHEN** `safe.directory` で git に断られるリポジトリの中で `yugao` を開く
- **THEN** 横断の画面は開かず、今までどおりわけを出して止まる

#### Scenario: CLI は変えない
- **WHEN** リポジトリでないフォルダで `yugao review list` を動かす
- **THEN** 今までどおり「git のリポジトリの中で実行してください」で止まる

#### Scenario: status は登録したリポジトリを読む
- **WHEN** リポジトリでないフォルダで `yugao status --json` を動かす
- **THEN** 止まらずに、全体の登録のリポジトリを `mode: "folder"` で出す

#### Scenario: MCP はリポジトリの外で起動するのは許したときだけ
- **WHEN** `[mcp] repos` が無い状態と、ある状態で、リポジトリでないフォルダで `yugao mcp` を起動する
- **THEN** 無いときは今までどおり止まり、あるときは起動する

### Requirement: 登録はホストの設定に持つ
TUI は、横断の画面の `a` (owner か起動したフォルダの直下から選ぶ)・`x`・`p` で、登録を `$XDG_CONFIG_HOME/yugao/repos.toml` (全体で 1 つ。GitHub の `owner/name` と、登録するときに引いた実体の絶対パス。手元にないものはパスなし) にだけ書き、起動したフォルダとリポジトリの中には何も書かない (MUST)。手元の場所は登録するときに ghq の root から引いた実体のパスを書き、読むときは確かめるだけで ghq を動かさない。書くときはロックの中で読み直し、0600 の一時ファイルから rename で置き換える。外しても、フォルダと store は消さない。CLI は `yugao repos` の書く操作を端末で確かめたときだけ書き、MCP には登録の口を作らない。
根拠: 実装で書く (ghq-anywhere の design.md 1・3 章、design-cli.md 1 章)

#### Scenario: 2 つ登録する
- **WHEN** `a` の GitHub のタブで `acme` を読み、手元にある `acme/api` と `acme/infra` を `space` で選んで `enter` を押す
- **THEN** `repos.toml` が 0600 で書かれて `acme/api` と `acme/infra` が ghq の下の実体のパスとともに入り、リポジトリの中のファイルは 1 つも増えず変わらない

#### Scenario: 読むときは ghq を使わない
- **WHEN** PATH に ghq が無く `GHQ_ROOT` も無い環境で、登録した `acme/api` の行を横断の画面と `yugao status` で読む
- **THEN** どちらも登録の場所から `api` を読み、`missing` にならない

#### Scenario: 外しても store は消えない
- **WHEN** `api` の行で `x` を押し、`y` で確かめる
- **THEN** `repos.toml` から `acme/api` が消え、`~/ghq/github.com/acme/api` と `.git/yugao/yugao.db` は変わらない

#### Scenario: CLI は端末でなければ書かない
- **WHEN** 標準入力が端末でない状態で `yugao repos add acme/web` を動かす
- **THEN** 終了コード 2 で止まり、`repos.toml` は変わらない

### Requirement: 登録の設定は確かめられるときだけ使う
TUI は、設定のフォルダと `repos.toml` (無いときに読む `folders.toml`) が、シンボリックリンク・持ち主が違う・グループかほかの人が書ける・1 MiB を超える・登録したリポジトリの中にある、のどれかなら登録を使わず、`a`・`x`・`p` を断る (MUST)。`github` は GitHub の名前の決まりに合い `.git` で終わらないもの、`path` は絶対パスでホーム・`/`・設定のフォルダとその中でないものだけを使い、合わないものと 1,000 件を超えるものは飛ばして知らせる。TOML として読めないときは、上書きせずに `a`・`x`・`p` を断る。ghq の root は、絶対パスで、持ち主が今の利用者で、グループとほかの人が書けないものだけを使う。
根拠: 実装で書く (ghq-anywhere の design.md 1.1・1.2)

#### Scenario: 設定のフォルダが org のフォルダの中
- **WHEN** `XDG_CONFIG_HOME` を、org のフォルダの下の登録したリポジトリの中に向けて `yugao` を開く
- **THEN** 登録を使わず、「設定のフォルダが登録したリポジトリの中にあるので、登録を使えません」と出て、`a` を押しても何も書かない

#### Scenario: 名前で外に出ようとする
- **WHEN** `repos.toml` に `github = "acme/../x"` と `github = "acme/api.git"` と `path = "relative/dir"` を手で書いてから開く
- **THEN** 3 つは読まずに飛ばされ、「登録の 3 件を読めませんでした」と出る

#### Scenario: 壊れた設定を上書きしない
- **WHEN** TOML として読めない `repos.toml` がある状態で開き、`a` を押す
- **THEN** 「repos.toml を読めません」と出て、ファイルは変わらない

### Requirement: 探すときは読むだけ
yugao は、登録の場所と直下のリポジトリを確かめるとき、`Lstat` とディレクトリの一覧と、小さなファイルの読み (`include` をたどらない `config` は 64 KiB、gitfile は 1 KiB まで) だけを使い、git のコマンドを動かさず、何も作らない (MUST)。名前が `termsafe.Visible` で変わるものは使わない。シンボリックリンクはたどらず、持ち主が違うもの、`.git`・bare のフォルダをほかの人が書けるもの、`commondir`・`core.worktree` のあるものは使わない。gitfile は、`repo/.git` が `repo` の直下の 1 つのフォルダ (bare) を指すときだけたどり、ほかの gitfile (worktree・submodule・ほかを指すもの) は候補にしない。データのないリポジトリに store のフォルダを作らない。
根拠: 実装で書く (ghq-anywhere の design-bare.md 1 章)

#### Scenario: データのないリポジトリ
- **WHEN** yugao のデータのないリポジトリを登録し、横断の画面と `a` の画面を開いて閉じる
- **THEN** そのリポジトリの `.git` の中は開く前と同じで、`.git/yugao` はなく、行は「データなし」になる

#### Scenario: シンボリックリンクの子
- **WHEN** 起動したフォルダの直下に、別の場所のリポジトリを指すシンボリックリンク `link` がある状態で `a` のフォルダのタブを開く
- **THEN** `link` は候補に出ず、「対象外 1 件」に数えられる

#### Scenario: 外を指す gitfile
- **WHEN** 登録した `repo` の `.git` を `gitdir: ../other/.bare` の gitfile に書き換えて横断の画面を開く
- **THEN** `repo` の行は「読めません」になり、`other` の store は開かれない

### Requirement: 一覧のためには store を読むだけで開き、版が違えば飛ばす
yugao は、横断の画面の一覧のために各リポジトリの store を、読むだけの接続 (`mode=ro`・`query_only`・`trusted_schema` を切る) で開き、作らない・移さない・権限を直さない・写しを作らない (MUST)。開く前に store のフォルダとファイルを `Lstat` で確かめ (シンボリックリンクでない・持ち主・ハードリンクの数が 1)、開いたあとに同じものかを確かめ直す。読み取りのトランザクションの中で、view と trigger がなく表がそろっていること (違えば「形が違います」) と、版がこのビルドと同じこと (違えば移さずに「版が違います」) を確かめる。1 つが読めなくても、ほかは出す。詳しくは design.md 5.1。
根拠: 実装で書く (design.md 5.1、ADR 0111)

#### Scenario: 古い版の store
- **WHEN** 1 つ前の版で作った store を持つリポジトリを登録して横断の画面を開く
- **THEN** その行は「版が違います (古い yugao のデータ)。enter で移して開けます」で、`yugao.db` は開く前と同じバイト列のまま、`backups/` もできない

#### Scenario: 新しい版の store
- **WHEN** このビルドより新しい版の store を持つリポジトリと、今の版の store を持つリポジトリを登録して開く
- **THEN** 前者は「版が違います (新しい yugao のデータ)」になり、後者の変更の行は出る

#### Scenario: store をシンボリックリンクにする
- **WHEN** 登録したリポジトリの `.git/yugao/yugao.db` を、別のリポジトリの store を指すシンボリックリンクに置き換える
- **THEN** その行は「読めません: シンボリックリンク」になり、指す先は開かない

### Requirement: 一覧に出すもの (第 1・第 2 段階)
横断の画面は、読めたリポジトリの `open` と `published` の変更を 1 行ずつ、リポジトリの名前 (登録の名前) とともに、失敗 (最後の承認に `failed` の操作がある)・保留 (`held`)・送り出し中 (`pending`・`sending`)・あなたの番・エージェントの番・GitHub で閉じた PR、の印と順で出す (MUST)。あなたの番・エージェントの番・閉じた PR の分けは、リポジトリの一覧と同じ決まりを使う。PR のある変更には、そのリポジトリで最後に取り込んだ (横断の画面の取り込みを含む) PR の番号・判定・CI・返事がまだの GitHub のスレッドの数 (`gh_awaiting`、渡さないものを除く) と取り込んだ時刻を出す。閉じた変更は出さない。変更の行がないリポジトリは、下の段に状態 (データなし・版が違う・読めない・見つからない・変更なし) を出す。
根拠: 実装で書く (design.md 5.2・8.1)

#### Scenario: あなたの番と返事がまだ
- **WHEN** `api` に自分の番の変更が 1 つ、`web` に返事がまだの GitHub のスレッドが 2 つある PR の変更がある状態で開く
- **THEN** 2 行が出て、`web` の行に `PR #n` と「返事がまだ 2」と「取り込み n 分前」が出て、見出しに「あなたの番 1 ・ 返事がまだ 2」が出る

#### Scenario: 承認し直しが要る送り出し
- **WHEN** `web` の変更の最後の承認の操作が `held` になっている
- **THEN** その行が `⏸ 保留` の印で一番上に出る

#### Scenario: 読み直しでは GitHub に問い合わせない
- **WHEN** 偽の GitHub を立てた状態で横断の画面を開いて最初の読み込みが済んだあと、`ctrl+r` を押す
- **THEN** 偽の GitHub に新しい問い合わせは届かず、store は変わらない

### Requirement: 横断の画面から自分の PR を取り込む
横断の画面は、開いたとき・`g`・開いている間 5 分ごとに、登録したリポジトリの `published` で PR が開いている変更を、第 2 段階の取り込み (`app.SyncPR`、書き手 `user:tui`) で各リポジトリの store に取り込む (MUST)。書くのは、`.git/commondir` がなく、store が既にあり、版がこのビルドとちょうど同じで、view と trigger のないリポジトリだけで、作らない・移さない・権限を直さない。git のコマンドは動かさない。変更の結び付きの `owner/name` が登録と違うとき (取り込みの中で、GitHub を読む前と書き込みのトランザクションの中で比べる)、署名が合わないときは GitHub に問い合わせない・書かない。既にあるスレッドの、そのリポジトリの画面が git で求めた今の位置と印は書き換えない。GitHub には query だけを送る。
根拠: 実装で書く (design.md 5.3・5.4、ADR 0111)

#### Scenario: 開いたときに取り込む
- **WHEN** `api` に PR が開いている `published` の変更があり、偽の GitHub にその PR の新しいレビューのスレッドがある状態で横断の画面を開く
- **THEN** `api` の store にそのスレッドが取り込まれ、行に「返事がまだ 1」と新しい「取り込み n 分前」が出て、偽の GitHub には query だけが届く

#### Scenario: 書いてはいけない store には書かない
- **WHEN** 古い版の store・新しい版の store・trigger を足した store・`.git/commondir` を書き足したリポジトリの store を、それぞれ PR のある変更とともに登録して横断の画面を開く
- **THEN** どの `yugao.db` も開く前と同じバイト列のままで、`backups/` もできず、偽の GitHub にそれらの PR の問い合わせは届かない

#### Scenario: 登録と違う PR は読まない
- **WHEN** `api` の store の `repo_meta` の `owner/name` を、登録の `owner/name` と違うものに書き換えてから横断の画面を開く
- **THEN** 偽の GitHub に `api` の変更の問い合わせは届かず、その行に「取り込めません: GitHub の名前が登録と違います」と出る

#### Scenario: git を動かさない
- **WHEN** GitHub の head が手元の head と違う PR を、横断の画面で取り込む
- **THEN** git のコマンドは 1 回も動かず、新しく入ったスレッドは「手元の修正で変わった行」の印で取り込まれ、既にあるスレッドの今の位置と印は前のまま残る

#### Scenario: 取り込みの途中で先を替える
- **WHEN** 横断の取り込みが `api` の変更を GitHub から読んだあと書く前に、`api` の store の `repo_meta` と変更の行を、別のリポジトリの署名つきのものに替える
- **THEN** その取り込みは store に書かない

### Requirement: 横断の取り込みは間隔を空け、ほかの画面とぶつからない
横断の画面は、前の取り込み (どのプロセスのものも) から自動では 4 分、`g` では 60 秒たっていない変更を取り込まず、1 回に 30 変更まで 1 つずつ取り込む (MUST)。横断の画面の問い合わせが GitHub の上限を受けたら、自分の PR の取り込みとほかの人の PR を休み、残りが 2 割を切った間も取り込まない。store の `gh_backoff` で休んでいるリポジトリは、そのリポジトリだけを飛ばす。同じプロセスでリポジトリの画面に入るときは、横断の取り込みを止めてから入る。
根拠: 実装で書く (design.md 5.4)

#### Scenario: ほかの画面が取り込んだばかり
- **WHEN** `api` で開いている TUI が 1 分前に取り込んだ変更がある状態で、横断の画面を開く
- **THEN** その変更は偽の GitHub に問い合わせず、横断の画面は store の値を出す

#### Scenario: 1 つの store の休みで全体を止めない
- **WHEN** `api` の store の `gh_backoff` に 15 分先の時刻を書き続けた状態で、横断の画面を開いて 5 分ごとの取り込みを待つ
- **THEN** `api` は取り込まれず、`web` の自分の PR とほかの人の PR は読まれる

#### Scenario: 入る前に止める
- **WHEN** 横断の取り込みが `api` の変更を読んでいる間に、`api` の変更の行で `enter` を押す
- **THEN** 取り込みが止まってから `api` の画面に入り、入ったあとに横断の取り込みは `api` の store に書かない

### Requirement: 版の古い store は、確かめてから移して入る
横断の画面は、「版が違います (古い yugao のデータ)」の行の `enter` で、今の版と移す先の版・古い yugao で開けなくなること・`backups/` に写しを残すことを出して確かめ、`y` のときだけ移してからそのリポジトリの画面に入る (MUST)。一覧を作るとき・取り込むときは移さず、新しい版の store の行では入らない。
根拠: 実装で書く (design.md 8.5、ADR 0111)

#### Scenario: 確かめて移す
- **WHEN** 古い版の store の行で `enter` を押し、確かめの画面で `y` を押す
- **THEN** `backups/` に移す前の写しができ、store が今の版になり、そのリポジトリの一覧が開く

#### Scenario: やめる
- **WHEN** 古い版の store の行で `enter` を押し、確かめの画面で `n` を押す
- **THEN** 横断の画面に戻り、`yugao.db` は開く前と同じバイト列のままで、`backups/` もできない

#### Scenario: 新しい版は移さない
- **WHEN** 新しい版の store の行で `enter` を押す
- **THEN** 確かめの画面は出ず、「新しい yugao で開いてください」と出る

### Requirement: 移す前に確かめ直し、失敗したら入らない
横断の画面は、移す前に、パスと `.git` (`.git/commondir` がないことを含む)、git が見つけた共通ディレクトリが読んだ `.git` と同じこと、store がありシンボリックリンクでなく持ち主と権限が合うこと、移さずに開いたあとに SQLite が開いたファイルが確かめたものと同じこと、書き込みのロックの中で view と trigger がなく版が確かめの画面で見せた版と同じことを、この順に確かめ、どれかが違えば移さない (MUST)。移すのは今のマイグレーションの中身 (最初の移行の前に `backups/` へ写しを作る) で、写しを作れなければ何も移さない。移行は 1 つのトランザクションで当て、最後に 1 回だけ確定するので、移している最中にほかのプロセスが開いても、元の版か最新の版しか見えない (途中の版の写しもできない)。失敗したら元の版のままにして入らずに、わけと、どの移行で失敗し元の版のままであることを出す。
根拠: 実装で書く (design.md 8.5、ADR 0111)

#### Scenario: 確かめたあとに版が変わった
- **WHEN** 確かめの画面を出したあと、別のプロセスが store の版を変えてから `y` を押す
- **THEN** 移さずに「api の版が変わりました」と出て、そのリポジトリの画面に入らない

#### Scenario: 仕掛けのある store は移さない
- **WHEN** trigger を足した古い版の store の行で `enter` を押し、`y` を押す
- **THEN** 移さずに「api を移せませんでした」とわけが出て、`yugao.db` は同じバイト列のまま

#### Scenario: 途中で失敗する
- **WHEN** 2 つ先の版まで移す途中の 2 つ目の移行が失敗する
- **THEN** 入らずに、2 つ目の移行で失敗したこと、元の版のままで何も移していないことと写しのファイルの名前が出て、横断の画面に戻り、store は元の版のまま (1 つ目の移行も残らない)

#### Scenario: 移している最中にほかが開く
- **WHEN** 横断の画面で 2 つ先の版まで移している途中 (1 つ目の移行のあと) に、別のプロセスが同じ store を開く
- **THEN** 別のプロセスには元の版か最新の版しか見えず、`backups/` には移す前の版の写しだけができる

### Requirement: ほかの人の開いている PR を、依頼のされ方の順に出す
横断の画面は、登録の `owner/name` があるリポジトリの、viewer 以外が作った開いている PR を GitHub から読むだけで (query だけ) 取り、自分が直接レビュアーに指定されている PR、自分の入っているチームが指定されている PR、どちらでもない PR (見るだけ) の順に分けて出す (MUST)。直接の依頼は検索 `user-review-requested:@me`、チームの依頼は検索 `review-requested:@me` に入るかで決め (リポジトリの新しい順の件数の外の PR も出す)、検索が失敗した・件数を超えたときは、チームに依頼された PR を「どちらでもない」に印つきで出してわけを出す。1 つのリポジトリが権限などで読めなくても、ほかのリポジトリは出す。応答のリポジトリが登録と違えば捨て、題・login・チームは termsafe を通して長さを切り、読んだものはメモリにだけ持つ。
根拠: 実装で書く (design.md 6 章)

#### Scenario: 3 つに分けて出す
- **WHEN** `api` に viewer が直接指定された PR、`web` に viewer の入っているチームが指定された PR、`infra` に指定のない PR があり、横断の画面を開く
- **THEN** 「あなたに依頼」「チームに依頼」「指定なし・見るだけ」の順に 1 行ずつ出て、偽の GitHub には query だけが届き mutation は届かない

#### Scenario: 1 つのリポジトリだけ読めない
- **WHEN** 10 個を束ねた query で、偽の GitHub が 1 つのリポジトリだけ `FORBIDDEN` を返す
- **THEN** そのリポジトリには「PR を読めません」と出て、ほかの 9 個の PR は出る

#### Scenario: チームを確かめられない
- **WHEN** 検索が権限のエラーを返す偽の GitHub で、チームが指定された PR がある状態で横断の画面を開く
- **THEN** その PR は「指定なし」に `チーム?` の印で出て、段の見出しに「チームへの依頼を確かめられませんでした」とわけが出る

#### Scenario: 読む先をすり替える
- **WHEN** 登録したあとに、リポジトリの `.git/config` の remote を別のリポジトリに書き換えて横断の画面を開く
- **THEN** 偽の GitHub に届く query の宛先は、登録の `owner/name` のまま

### Requirement: ほかの人の PR を読む回数を抑える
横断の画面は、ほかの人の PR を、開いたとき・`g`・開いている間 5 分ごとにだけ読み、60 秒以内はくり返さず、GitHub の残りが 2 割を切ったときと上限で休む間は読まない (MUST)。リポジトリ 10 個を 1 つの query に、owner ごとの検索 (依頼の 2 つと自分の PR の 1 つ) と viewer の入っているチームの読みを 1 つの query にまとめる。チームの読みが権限で断られて問い合わせ全体が失敗したときだけ、チームの読みを外して同じ読みの中で 1 度だけ読み直し、そのプロセスの間はチームの読みを付けない (`g` のときは付けて試す)。上限で休む間は、自分の PR の取り込みと分け合い、時刻はメモリにだけ持つ。
根拠: 実装で書く (design.md 6.2・6.3、cross-organize の design-read.md 1・4 章)

#### Scenario: 続けて g を押す
- **WHEN** 横断の画面を開いて読み終えたあと、すぐに `g` を押す
- **THEN** 偽の GitHub に問い合わせは届かず、「n 秒後に読めます」と出る

#### Scenario: 登録 25 個
- **WHEN** 同じ owner のリポジトリを 25 個登録して横断の画面を開く
- **THEN** 偽の GitHub に届く query は、リポジトリの分が 3 回と検索の分が 1 回だけ

### Requirement: 各 store の中身を信用しない
横断の画面は、各 store の中身を sandbox から書き換えられうるものとして扱い、読んだ文字列を termsafe と `termsafe.Visible` に通して長さを切り、数を 0〜9,999 に収め、決まった値 (番・状態・PR の状態・判定・CI) でないものは「?」と出す (MUST)。印は記録の値から描き、題やブランチの文字列から描かない。1 つの store の読み取りは 2 秒・変更 50 行・ファイル 256 MiB・文字列は SQL の中で 256 文字までで、超えたら打ち切る。store の中の値で URL を開かず、パスをたどらず、コマンドを動かさない。
根拠: 実装で書く (design.md 5.2・9 章)

#### Scenario: 題が印を装う
- **WHEN** 変更の題を `\x1b[2J● あなたの番` に書き換えた store を持つリポジトリを登録して開く
- **THEN** 画面は消えず、その行の印は記録の番から描かれ、題は制御文字を落として題の欄に出る

#### Scenario: 行を大量に足す
- **WHEN** ある store の `changes` に 100 万行を足してから開く
- **THEN** そのリポジトリは 2 秒ほどで、50 行と「ほか n 件」か「読めません: 時間切れ」になり、ほかのリポジトリの行は出る

### Requirement: 行を選ぶとそのリポジトリの画面に入り、そのほかの書き込みはその中だけ
横断の画面は、GitHub に書く操作と、取り込み・確かめた移行・行から確かめて始めるレビューのほかに store に書く操作を持たず、画面 2 とまとめの画面の変更の行の `enter` で、そのリポジトリで開いたときと同じ組み立てでその画面に入り、概要を開く (MUST)。入る直前にパスを確かめ直し、共通ディレクトリが読んだ `.git` と違う・版がこのビルドと違う (確かめた移行のほか)・store が無い (作ると確かめたときのほか)・新しい版・読めないなら、開かず移さず作らずに断る。入るたびに番号と `context` を作り、戻るときに止める。入った画面へ `esc` で戻り、送り出し・merge・早送りの間は戻らない。
根拠: 実装で書く (#15 の design 8.3・8.4、cross-planned の design.md 4.2、cross-organize の design-read.md 8 章、cross-repo-first の design.md 4 章)

#### Scenario: 入って戻る
- **WHEN** まとめの画面の `api` の変更の行で `enter` を押し、概要と一覧で `esc` を押す
- **THEN** `api` の変更の概要が開き、一覧を経てまとめの画面に戻る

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

### Requirement: 他のプロセスの書き込みを出す
横断の画面は、登録したリポジトリの `yugao.db` と `-wal` を `Lstat` で数秒ごとに見て、変わったリポジトリだけを読み直し、store を開き続けない (MUST)。
根拠: 実装で書く (design.md 8.3)

#### Scenario: エージェントがレビューを頼む
- **WHEN** 横断の画面を開いている間に、`api` のエージェントが MCP でレビューを頼む
- **THEN** 5 秒以内に `api` の行が `● あなたの番` になる

### Requirement: ほかの人の PR の行からレビューを始める
横断の画面は、ほかの人の PR の行の `enter` で、そのリポジトリの store にその PR の開いた `theirs` の変更があればリポジトリの画面に入って概要を開き、なければ「head を取ってきます (チェックアウトしません)」の確かめを出して `y` で変更を作って開く (MUST)。ブラウザで開くキーは置かず、PR の URL を開かない。手元に `theirs` の変更がある行には「レビュー中」と、自分が立てたスレッドの返事の数 (「返事あり n」) を、store を読むだけで出す。
根拠: 実装で書く (design-theirs.md 3.1、design-review.md 4.1)

#### Scenario: 初めての PR
- **WHEN** ほかの人の PR の行で `enter` を押し、`y` を押す
- **THEN** PR が取ってこられ、リポジトリの画面でその変更の概要が開く

#### Scenario: やめる
- **WHEN** ほかの人の PR の行で `enter` を押し、`esc` を押す
- **THEN** 何も取ってこられず、store も変わらず、ブラウザを開く口は呼ばれない

#### Scenario: レビュー中の PR
- **WHEN** 手元に `theirs` の変更があり、返事のあるスレッドが 2 つの PR の行を見る
- **THEN** 行に「レビュー中 返事あり 2」と出て、`enter` で確かめなしに概要が開く

### Requirement: PR 予定の worktree の場所は利用者の設定に持つ
worktree の場所は `repos.toml` の項目ごとの `worktrees` と、その既定の `[planned] worktrees` だけから決め、リポジトリの中の設定 (`.git/config`・`.git/worktrees` の記録) からは決めない (MUST)。項目の `worktrees` は 8 か所まで (1 か所なら文字列で書く)。ふつうの形は相対の 1 か所、bare の形 1・2 は相対か絶対パス、`name.git` は絶対パスだけ (探し方は要件「bare の worktree は直下と書いた置き場所から探す」)。書くのは TUI の `p`・`P` と、端末で確かめた `yugao repos set-worktrees` だけで、MCP には書く口を作らない。場所の無いリポジトリでは「PR 予定」を出さず、リポジトリの中を探さない。
根拠: 実装で書く (ghq-anywhere の design-tui.md 4 章、design-bare.md 2・3 章、mcp-repos-bare の design.md 1〜3 章)

#### Scenario: PR 予定の場所を設定する
- **WHEN** 横断の画面の `api` の行で `p` を押し、入力欄に `.worktrees` を入れて `enter` を押す
- **THEN** `repos.toml` の `acme/api` の項目に `worktrees = ".worktrees"` が入り、ほかの項目は変わらず、リポジトリの中のファイルは変わらない

#### Scenario: 設定が無ければ探さない
- **WHEN** `worktrees` も既定も無い、ふつうのリポジトリを登録して横断の画面を開く
- **THEN** そのリポジトリの「PR 予定」は出ず、`api/.worktrees` の中のファイルは開かれない

#### Scenario: 形 3 の記録だけではたどらない
- **WHEN** 場所を決めていない `api.git` (bare) の `worktrees/x/gitdir` が別の場所の worktree を指している状態で横断の画面を開く
- **THEN** その worktree は PR 予定にも worktree を選ぶ画面にも出ず、「worktree の場所が決まっていません」と出る

#### Scenario: 置き場所を 2 つ書く
- **WHEN** 形 1 の `infra` の行で `p` を押し、`/Users/u/ghq/github.com/acme, .worktrees` を入れて `enter` を押す
- **THEN** `repos.toml` の `acme/infra` の項目に `worktrees = ["/Users/u/ghq/github.com/acme", ".worktrees"]` が入る

#### Scenario: ふつうの形に 2 つ書く
- **WHEN** ふつうの `api` に `yugao repos set-worktrees --repo acme/api .worktrees /Users/u/wt` を打つ
- **THEN** 断られ、`repos.toml` は変わらない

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

### Requirement: 段に見出しを付け、畳める
横断の画面は、自分の変更・リポジトリの状態・自分の PR (まだ yugao にない)・PR 予定・ほかの人の PR (あなたに依頼・チームに依頼・指定なし・見るだけ) の段に、件数と開いているか (`▾`/`▸`) の見出しを付け、見出しの行にもカーソルを止める (MUST)。見出しの行の `enter` と、どの行でも `z` で一番内側の段を畳む・開き、`Z` で全部を畳む (開いている段が 1 つもなければ全部を開く)。畳んだ状態はプロセスのメモリにだけ持ち、リポジトリの画面に入って戻っても残し、ファイルに書かない。初めは「指定なし・見るだけ」だけを畳む。
根拠: 実装で書く (cross-organize の design.md 1 章)

#### Scenario: 指定なしは初めから畳む
- **WHEN** ほかの人の指定なしの PR が 42 件あるフォルダで横断の画面を開く
- **THEN** 「▸ 指定なし・見るだけ 42」の 1 行だけが出て、その PR の行は出ない

#### Scenario: 見出しで畳む
- **WHEN** 「自分の変更」の見出しの行で `enter` を押す
- **THEN** 変更の行が消えて「▸ 自分の変更 n」の 1 行になり、もう一度 `enter` で行が戻る

#### Scenario: 入って戻っても畳んだまま
- **WHEN** 「PR 予定」を畳んでから変更の行でリポジトリに入り、`esc` で戻る
- **THEN** 「PR 予定」は畳んだままで、`folders.toml` と各 store は変わらない

### Requirement: リポジトリと作者で絞る
横断の画面は、行の `r` でその行の登録のリポジトリの行だけを、行の `u` でその行の作者の行だけを、すべての段に出す (MUST)。自分の変更・PR 予定・自分の PR の行の `u` は「自分」に絞り、自分の段は「自分」のときだけ出す。`/` の文字が `@` で始まるときは作者の login の前方一致 (大文字小文字を問わない) として効かせる。3 つの絞り込みは同時に効き、`r`・`u` をもう一度押すと外れ、`esc` で全部外れる。絞り込みは覚えず、絞っている間は一番上に絞り込みと戻し方を、段の見出しに「合う数 / 全部の数」を出し、合う行のない段は出さない。絞っているリポジトリの登録がなくなったら外す。
根拠: 実装で書く (cross-organize の design.md 2・3 章)

#### Scenario: 1 つのリポジトリだけ
- **WHEN** `yugao` と `yugao-review-demo` を登録したフォルダで、`yugao` の「変更なし」の行で `r` を押す
- **THEN** すべての段で `yugao` の行だけが出て、一番上に「絞り込み: リポジトリ yugao」と「r・esc で戻す」が出る

#### Scenario: 作者で絞る
- **WHEN** `@alice` の PR の行で `u` を押す
- **THEN** ほかの人の PR の段に `@alice` の PR だけが出て、自分の変更と PR 予定とリポジトリの状態の段は出ない

#### Scenario: 両方を外す
- **WHEN** `r` と `u` で絞ったあとに `esc` を押す
- **THEN** すべての行が戻り、畳んだ段は畳んだまま

#### Scenario: 作者の分からない行
- **WHEN** 作者が `?` の PR の行で `u` を押す
- **THEN** 絞り込みは変わらず「作者が分かりません」と出る

### Requirement: チームに依頼をチームごとに分ける
横断の画面は、「チームに依頼」の PR を、viewer の入っているチームのうちその PR に依頼されたチームごとの小見出しに分けて出し、2 つ以上に当たる PR はそれぞれに出して、「チームに依頼」の件数には 1 回だけ数える (MUST)。viewer の入っているチームは、今のオーナーごとの検索の問い合わせに足した組織のチームの読みから知り、問い合わせの回数を増やさない。確かめられないときは依頼されたチームをすべて小見出しにしてそう出し、チームへの依頼そのものを確かめられないときは今のまま「指定なし」に `チーム?` で出す。チームの名前は形を確かめ、合わないものは小見出しにしない。
根拠: 実装で書く (cross-organize の design.md 5 章、design-read.md 4 章)

#### Scenario: 2 つのチームに依頼された PR
- **WHEN** viewer が `acme/backend` と `acme/frontend` に入っていて、`web` の PR #12 が両方のチームに依頼されている
- **THEN** #12 は 2 つの小見出しの下に 1 行ずつ出て、「チームに依頼」の件数は 1 と数え、偽の GitHub に届く検索の問い合わせは owner ごとに 1 回のまま

#### Scenario: チームを読めない
- **WHEN** 組織のチームの読みを付けた検索の問い合わせ全体に、偽の GitHub が data を null にして `INSUFFICIENT_SCOPES` を返す
- **THEN** チームの読みを外した問い合わせが 1 度だけ届き、依頼されたチームがすべて小見出しになって「入っているチームを確かめられないので、依頼されたチームをすべて出しています」と出て、次の `g` ではチームの読みを付けない

#### Scenario: 個人の owner
- **WHEN** 個人のアカウントの owner の検索で、組織のチームの読みが path つきの `NOT_FOUND` になる
- **THEN** 読み直しは届かず、依頼の検索の結果は今のまま使われる

### Requirement: まだ yugao にない自分の PR を出す
横断の画面は、ほかの人の PR と同じ読み (同じ問い合わせ・間隔・上限、query だけ、保存しない) の中で、登録したリポジトリの viewer が作った開いた PR のうち、fork からでなく、そのリポジトリの store の閉じていない変更に結ばれていないものを「自分の PR (まだ yugao にない)」の段に出す (MUST)。store が無いリポジトリでは全部を出し、版が違う・読めない store のリポジトリでは出さずに数だけを出す。fork からの PR は数だけを出す。PR 予定と同じブランチの PR は、この段にだけ出す。
根拠: 実装で書く (cross-organize の design-read.md 2・8 章)

#### Scenario: yugao を入れる前の PR
- **WHEN** `api` に viewer の開いた PR #98 があり、`api` の store にはその PR に結ばれた変更がない状態で横断の画面を開く
- **THEN** 「自分の PR (まだ yugao にない)」の段に #98 が head と base とともに出て、偽の GitHub に届く問い合わせの回数は今と同じで、store は変わらない

#### Scenario: 結ばれた PR は出さない
- **WHEN** `api` の store に PR #98 に結ばれた `published` の変更がある
- **THEN** #98 はこの段に出ない

#### Scenario: fork からの PR
- **WHEN** viewer の PR #7 が fork のブランチから出ている
- **THEN** #7 は行に出ず、「fork からの PR 1 件は出していません」と出る

### Requirement: 自分の PR の行から N と同じ流れで始める
自分の PR の行の `enter` は head・base・題 (store が無いときは `.git/yugao` を作ること) を出す確かめの画面を開き、`y` のときだけ、変更の行と同じ組み立てでそのリポジトリの画面に入り、その head と base の開いた PR を GitHub に query 1 回で読み直し (`L` と同じ読み)、その番号の PR が viewer のもので fork からでなく、閉じていない変更に結ばれていないことを確かめてから、書き手 `user:tui` で始めて結び、取り込んで概要を開く (MUST)。リポジトリが登録の `owner/name` と違う・読み直しに無い・head か base が違う・手元に head のブランチが無いときは、始めずにわけを出す。store を作るときは、PR の base で始められることを git で確かめてから作る。GitHub には書かない。
根拠: 実装で書く (cross-organize の design-read.md 8 章)

#### Scenario: 始める
- **WHEN** 自分の PR #98 の行で `enter`、`y` を押す
- **THEN** `api` の store に PR #98 に結ばれた変更が書き手 `user:tui` ででき、その概要が開き、偽の GitHub には query だけが届く

#### Scenario: やめる
- **WHEN** 自分の PR の行で `enter`、`n` を押す
- **THEN** 何も作られず、偽の GitHub に新しい問い合わせは届かない

#### Scenario: 手元にブランチが無い
- **WHEN** 別の PC で出し、手元に head のブランチが無い PR の行で `enter`、`y` を押す
- **THEN** 変更はできず「手元に docs-98 のブランチがありません (git fetch と git switch docs-98 のあとで始めてください)」と出る

#### Scenario: 確かめのあとに結ばれた
- **WHEN** 確かめの画面を出したあとに、ほかのプロセスが PR #98 を結んでから `y` を押す
- **THEN** 新しい変更はできず、「PR #98 はもう yugao の変更に結ばれています」と出る

### Requirement: GitHub の owner のリポジトリを読んで登録の候補に出す
登録の画面の GitHub のタブは、利用者が打った owner の下のリポジトリを、借りたトークンで api.github.com の GraphQL にだけ問い合わせて、100 件ずつ 1,000 件まで読み、更新の新しい順に並べる (MUST)。同じ owner は 60 秒以内に読み直さない。GitHub の上限が近い (残り 100 未満) か上限を受けたら、続きを読まずに休む。名前が GitHub の名前の決まりに合わないもの・打った owner と違うもの・disabled と locked のものは出さず、archived は隠して件数を出す。各行に、手元にあるか (ふつう・bare)・private・fork の印と大きさを出す。結果はメモリだけに持ち、ファイルに書かない。
根拠: 実装で書く (ghq-anywhere の design-github.md 1・2 章)

#### Scenario: 1,000 件で止める
- **WHEN** 偽の GitHub に 1,200 件のリポジトリを持つ owner を置き、その owner を読む
- **THEN** 問い合わせは 10 回で、1,000 件が出て「ほか 200 件」と出る

#### Scenario: 別の owner の名前を捨てる
- **WHEN** 偽の GitHub が `acme` の応答に `evil/x` と制御文字を含む名前を混ぜる
- **THEN** その 2 つは出ず、ほかの行は出る

#### Scenario: gh がない
- **WHEN** gh も環境のトークンもない状態で GitHub のタブを開く
- **THEN** 「GitHub から読めません (gh auth login)」と出て、フォルダのタブと `owner/name` の手打ちの登録は使える

### Requirement: 手元にないリポジトリは確かめてから ghq get で取ってくる
手元にない登録 (選んだもの・「手元にありません」の行) は、取ってくる先・動かすコマンド・大きさを見せて利用者が `y` で確かめたときだけ、端末を ghq に渡して `ghq get` を 1 つずつ動かす (MUST)。1 GiB を超えるものはもう一度確かめる。引数は、確かめた `owner/name` から yugao が組んだ `https://github.com/<owner>/<name>` (設定で ssh) と `--no-recursive` だけで、トークンは引数にも環境にも入れない。ghq は一時のフォルダで、`GIT_DIR`・`GIT_CONFIG_*` などを外した環境で動かす。取ってくる先に何かがあれば動かさず、取ってきたあとは組み立てた場所にできたことを確かめ、store は作らない。失敗しても取り消しても、登録は残し、残ったフォルダを消さない。MCP からは取ってこない。
根拠: 実装で書く (ghq-anywhere の design-github.md 3・4 章)

#### Scenario: 取ってくる
- **WHEN** 手元にない `acme/web` を選んで `enter`、`y` を押す
- **THEN** 偽の `ghq` に `get --no-recursive https://github.com/acme/web` だけが渡り、その cwd は利用者のリポジトリの中でなく、環境に `GIT_CONFIG_PARAMETERS` とトークンがなく、戻ったあと `acme/web` の行が「データなし」になる

#### Scenario: 登録だけ
- **WHEN** 同じ確かめの画面で `r` を押す
- **THEN** `repos.toml` に `acme/web` が入り、`ghq` は動かず、行は「手元にありません」になる

#### Scenario: 失敗
- **WHEN** 偽の `ghq` が終了コード 128 で終わる
- **THEN** 「ghq get が失敗しました」と出て、登録は残り、取ってくる先にできたものは消されない

### Requirement: bare のリポジトリに入るときは worktree を選ぶ
画面 2 の bare のリポジトリの行から入るときは、その行のブランチの worktree (変更・自分の PR は head のブランチ、PR 予定はその worktree) があればそこで入り、無いときと、ほかの人の PR・「すべての変更」の行では、worktree (gitfile と記録が bare と互いに指し合うものだけ) を選ぶ画面を出す (MUST)。選んだ worktree を確かめ直し、共通ディレクトリが見せた bare と同じときだけ、その worktree で開いたのと同じ組み立てで入る。store はいつも bare の共通ディレクトリの下から開き、作る・移すのは確かめのあとだけ。worktree が 1 つならそのまま入り、無ければわけを出す。選ぶ画面の `esc` は画面 2 に戻る。
根拠: 実装で書く (ghq-anywhere の design-tui.md 3 章、design-bare.md 2・4 章、cross-repo-first の design.md 3.3)

#### Scenario: 選んで入る
- **WHEN** worktree `main`・`feat` を持つ bare の `infra` の画面 2 で、「すべての変更」の行で `enter`、`feat` で `enter` を押す
- **THEN** `feat` のブランチのリポジトリの一覧が開き、store は `infra/.git/yugao/yugao.db` で、`esc` で画面 2 に戻る

#### Scenario: 画面 1 からは選ばない
- **WHEN** 画面 1 で bare の `infra` の行で `enter` を押す
- **THEN** worktree を選ぶ画面は出ず、`infra` の画面 2 が開き、store は作られない

#### Scenario: 選んだあとにすり替わった
- **WHEN** worktree を選ぶ画面を出したあと、`feat/.git` を別のリポジトリの `worktrees/<id>` を指すように書き換えてから `enter` を押す
- **THEN** 入らずに「worktree が変わりました」と出て、別のリポジトリの store は開かれない

#### Scenario: worktree がない
- **WHEN** worktree の無い bare の画面 2 で「すべての変更」の行で `enter` を押す
- **THEN** 入らずに「worktree がありません (git worktree add で作ってください)」と出る

### Requirement: 今のフォルダごとの登録から移す
yugao は、`repos.toml` が無い間は `folders.toml` のフォルダごとの登録から全体の登録を読むだけで作って使い (各リポジトリの `owner/name`・フォルダの下の場所・フォルダの PR 予定の場所を写す)、初めて登録を書くときに、ロックの中で `repos.toml` がまだ無いことを確かめ、`folders.toml` を読み直してから書き出す (MUST)。`folders.toml` を使えない・移せない項目があるときは、その数とわけを見せて利用者が確かめたときだけ書く。`folders.toml` は書き換えず消さない。`repos.toml` ができたあとは `folders.toml` を読まない。
根拠: 実装で書く (ghq-anywhere の design.md 1.3)

#### Scenario: 何もしないで同じ行
- **WHEN** 2 つのフォルダに `api`・`web`・`docs` を登録した `folders.toml` だけがある状態で、新しい yugao をホームで開く
- **THEN** 3 つの行が出て「folders.toml の登録 3 件を使っています」と出て、`repos.toml` はできず `folders.toml` は変わらない

#### Scenario: 移せないものを知らせずに落とさない
- **WHEN** グループが書ける `folders.toml` がある状態で `a` で `acme/infra` を登録しようとする
- **THEN** 「folders.toml を使えません」と移せない数が出て、`y` を押すまで `repos.toml` はできない

#### Scenario: 初めて書くときに書き出す
- **WHEN** 続けて `a` で `acme/infra` を登録する
- **THEN** `repos.toml` に 4 つが入り、`folders.toml` は変わらない

### Requirement: データのないリポジトリは確かめてから store を作って開く
画面 2 の状態の行「データなし」(取ってきた直後を含む) の `enter` と、データのないリポジトリのほかの人の PR の行の `enter` は、store を作ることを見せる確かめを出し、利用者が `y` を押したときだけ、git で開けることを確かめてから共通ディレクトリの下に store を新しく作り (確かめのあとに store ができていれば作らず移さずに断る)、そのリポジトリの画面に入る (MUST)。ほかの人の PR の行では、作ったあとにその PR のレビューを始め、手元にないリポジトリでは取ってくる確かめのあとにこの確かめに進む。`n` では何も作らない。
根拠: 実装で書く (ghq-anywhere の design-tui.md 2 章、cross-repo-first の design.md 3.2)

#### Scenario: 作って開く
- **WHEN** 取ってきたばかりの `acme/web` の画面 2 で、状態の行で `enter`、`y` を押す
- **THEN** `web/.git/yugao/yugao.db` ができて、`web` の変更の一覧が開く

#### Scenario: やめる
- **WHEN** 同じ行で `enter`、`n` を押す
- **THEN** `web/.git/yugao` はできず、画面 2 のまま

#### Scenario: ほかの人の PR から作って始める
- **WHEN** データのない `acme/web` の画面 2 で、octocat の PR #34 の行で `enter` を押し、確かめに「データを作ります」が出たのを見て `y` を押す
- **THEN** `web/.git/yugao/yugao.db` ができ、PR #34 の `theirs` の変更ができて概要が開く

#### Scenario: 手元にないリポジトリのほかの人の PR
- **WHEN** 手元にない `acme/cli` の画面 2 で、ほかの人の PR の行で `enter` を押し、取ってくる確かめと「データを作ります」の確かめにそれぞれ `y` を押す
- **THEN** `cli` を取ってきて store を作り、その PR の `theirs` の変更の概要が開く

### Requirement: bare の worktree は直下と書いた置き場所から探す
bare の形 1・2 の worktree は `P` (登録の `path`) と書いた置き場所の直下から、形 3 は書いた置き場所の直下から探す (MUST)。絶対パスの置き場所は `/`・ホーム・設定のフォルダ (とその中・それを含むもの) とリンクを通る道を使わない。使うのは要件「worktree は読むだけで、確かめたものだけを使う」を通ったものだけ。絶対パスの置き場所では、シンボリックリンクの子をたどらず、`.git` の gitfile がその bare の `worktrees/<id>` を指すと書いている名前だけを候補にし、ほかのリポジトリ・ほかの bare の worktree は対象外にも数えない。置き場所ごとの誤りは、その置き場所だけを外す。確かめる数は全部の置き場所で 50、時間は 1 秒まで。同じフォルダは 1 回だけ出す。TUI の選ぶ画面・PR 予定・MCP はこの探し方を使う。
根拠: 実装で書く (mcp-repos-bare の design.md 3 章、Issue #188)

#### Scenario: P の隣の worktree
- **WHEN** 形 1 の `infra` (`acme/infra` の下) に worktree `infra/main` があり、`acme` の下に `infra-wt-feat` (infra の worktree) とふつうのリポジトリ 150 個があり、`infra` の置き場所に `acme` のフォルダを書いて、横断の画面で `infra` の行の `enter` を押す
- **THEN** 選ぶ画面に `main` と `infra-wt-feat` が出て、ふつうのリポジトリは出ず対象外にも数えられない

#### Scenario: 置き場所をリンクにする
- **WHEN** `infra` の置き場所に書いたフォルダを、ほかの場所へのシンボリックリンクに置き換えて横断の画面を開く
- **THEN** その置き場所は探さず、`infra` の直下の worktree だけが出る

#### Scenario: 直下と書いた場所が同じ
- **WHEN** 形 1 の `infra` の置き場所に `.` と `infra` の絶対パスを書く
- **THEN** `infra` の直下の worktree はそれぞれ 1 回だけ出る

### Requirement: 絶対パスの置き場所では bare を指す名前だけを確かめる
絶対パスの置き場所では、シンボリックリンクの子をたどらず、`.git` の gitfile がその bare の `worktrees/<id>` を指すと書いている名前だけを候補にして確かめ、ほかのリポジトリ・ほかの bare の worktree は対象外にも数えない (MUST)。確かめる数は全部の置き場所で 50、時間は 1 秒まで。
根拠: 実装で書く (mcp-repos-bare の design.md 3 章の 5)

#### Scenario: ほかの bare の worktree
- **WHEN** `infra` の置き場所に書いた `acme` の下に、別の bare の `web` の worktree `web-wt-x` がある
- **THEN** `web-wt-x` は `infra` の選ぶ画面に出ず、対象外にも数えられず、`web` の store は開かれない

### Requirement: リポジトリを選ぶ画面 (画面 1)
横断の画面は、初めに登録したリポジトリを 1 行ずつ並べ、行に自分の変更の印ごとの数・ほかの人の PR の依頼の数 (あなたに依頼とチームに依頼、同じ PR は 1 回)・返事あり・新しい push・自分の PR (まだ yugao にない)・PR 予定の数と、リポジトリの状態を出す (MUST)。数は今の横断の画面と同じ読み (store を読むだけ・owner ごとの検索) から作り、問い合わせを足さない。行は、失敗・保留・送り出し中があるもの、あなたの番・あなたに依頼・返事あり・新しい push・返事がまだがあるもの、エージェントの番・チームに依頼・自分の PR・PR 予定があるもの、状態の行だけのもの、何もないもの、の順に並べ、同じ組の中は登録の名前の順にする。読み直して並びが変わってもカーソルは同じリポジトリにとどまる。行の `enter` はどの状態のリポジトリでも画面 2 を開き、store を作らない・移さない・取ってこない。
根拠: 実装で書く (cross-repo-first の design.md 2 章)

#### Scenario: やることのある順
- **WHEN** `api` に失敗した送り出しが 1 つ、`web` にあなたに依頼の PR が 1 つ、`tools` に何もない状態で開く
- **THEN** 画面 1 の行が `api`・`web`・`tools` の順に並び、`web` の行に「依頼 1 (あなた 1)」と出る

#### Scenario: 状態の違うリポジトリでも画面 2
- **WHEN** データのない `docs` の行で `enter` を押す
- **THEN** `docs` の画面 2 が開き、一番上に「データなし ─ enter で yugao のデータを作って開く」の行が出て、`docs/.git/yugao` はできない

#### Scenario: 問い合わせは増えない
- **WHEN** 偽の GitHub を立てて、同じ owner のリポジトリを 3 つ登録して画面 1 を開き、画面 2 に入って画面 1 に戻る
- **THEN** 偽の GitHub に届く問い合わせは、今の横断の画面を開いたときと同じ数

### Requirement: PR と変更の画面 (画面 2)
画面 2 は、1 つのリポジトリの自分の変更・ほかの人の PR (あなたに依頼・チームに依頼 (チームごと)・指定なし・見るだけ)・自分の PR (まだ yugao にない)・PR 予定を段に分けて並べ、レビュー中のほかの人の PR は「ほかの人の PR」の段にだけ出す (MUST)。リポジトリの状態がデータなし・手元にありません・版が違います・読めないときは一番上に状態の行を出し、その `enter` で今と同じ確かめをする。store の無いリポジトリでも GitHub から読んだ行と PR 予定を出す。最後の「すべての変更」の行の `enter` で、そのリポジトリの一覧 (`N`・`O`・閉じた変更) を開く。段の畳み・`u`・`/` (`/@login`) は今の横断の画面と同じに効き、`esc` は絞り込みがあれば外し、なければ画面 1 に戻る。画面 2 にいる間も、横断の画面の裏の読みは今と同じ間隔ですべてのリポジトリについて続ける。
根拠: 実装で書く (cross-repo-first の design.md 3 章)

#### Scenario: 閉じた PR のレビュー中の変更
- **WHEN** `api` に PR #41 の開いた `theirs` の変更があり、GitHub では PR #41 が閉じていて、`api` の一覧を全部読めた状態で、`api` の画面 2 を開く
- **THEN** 「ほかの人の PR」の段の終わりに `#41` の行が「(GitHub の一覧にありません)」で出る

#### Scenario: 一覧の上限の外
- **WHEN** `api` の開いた PR が読みの上限を超え、PR #41 の `theirs` の変更が読んだ一覧に無い状態で、`api` の画面 2 を開く
- **THEN** `#41` の行は「(GitHub を読めていません)」で出て、「一覧にありません」とは出ない

#### Scenario: store が無くても PR が見える
- **WHEN** データのない `docs` に、あなたに依頼の PR が 2 つある状態で、`docs` の画面 2 を開く
- **THEN** 状態の行の下の「あなたに依頼」の段に 2 行出る

#### Scenario: 登録が消えた
- **WHEN** `api` の画面 2 を開いている間に、ほかのプロセスが `api` の登録を外す
- **THEN** 画面 1 に戻り、「api の登録がなくなったので、リポジトリの一覧に戻りました」と出る

#### Scenario: 画面 1 に戻る
- **WHEN** 画面 2 で `/fix` と打って `enter`、`esc`、`esc` を押す
- **THEN** 1 回目の `esc` で絞り込みが外れ、2 回目で画面 1 に戻り、カーソルはそのリポジトリの行にある

### Requirement: 概要から画面 2 に戻る
画面 2 の行から入って概要を開いたときは、概要の `esc` でリポジトリの一覧を見せずに画面 2 に戻り、カーソルを入った行に戻す (MUST)。「すべての変更」の行から入った一覧の `esc` (絞り込みが無いとき) も画面 2 に戻る。送り出し・merge・早送りの間は戻らず、裏の取り込みが動いていれば終わるのを待ってから戻る。まとめの画面から入ったときは、今と同じく一覧を経てまとめの画面に戻る。
根拠: 実装で書く (cross-repo-first の design.md 4 章)

#### Scenario: 概要から直接戻る
- **WHEN** `api` の画面 2 の変更の行で `enter` を押し、概要で `esc` を押す
- **THEN** リポジトリの一覧は出ずに `api` の画面 2 に戻り、カーソルはその変更の行にある

#### Scenario: 送っている間は戻らない
- **WHEN** 画面 2 から入った概要で PR の送り出しが動いている間に `esc` を押す
- **THEN** 画面 2 に戻らず、「送っています。終わってから戻れます」と出る

### Requirement: まとめの画面
画面 1 の `v` は、登録したすべてのリポジトリの行を 1 つの一覧に並べる今の横断の画面 (まとめの画面) を開き、段・畳み・`r`・`u`・`/` は今のままに効く (MUST)。まとめの画面の `esc` (絞り込みが無いとき) は画面 1 に戻る。
根拠: 実装で書く (cross-repo-first の design.md 6 章)

#### Scenario: まとめて見て戻る
- **WHEN** 画面 1 で `v` を押し、`esc` を押す
- **THEN** すべてのリポジトリの行が段に分かれて出て、`esc` で画面 1 に戻る

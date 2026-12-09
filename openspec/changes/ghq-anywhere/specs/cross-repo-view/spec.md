## MODIFIED Requirements

### Requirement: リポジトリでないフォルダで開くと横断の画面になる
TUI (`yugao` / `yugao tui`) は、store に触る前に起動した場所を決め、git が「リポジトリではない」と答えたとき (どのフォルダでも) と、上のフォルダがリポジトリでも起動したフォルダの直下にリポジトリがあるときに限り、止まらずに、登録したすべてのリポジトリの横断の画面 (全体の横断の画面) を開く (MUST)。bare のリポジトリの中 (作業ツリーなし) では、そのリポジトリの worktree を選ぶ画面を開く。そのほかの git の失敗 (git がない・`safe.directory`・時間切れなど) では、わけを出して止まる。作業ツリーの中 (bare につないだ worktree を含む) ではそのリポジトリの一覧を開く。CLI (`status`・`repos` を除く) と MCP は、リポジトリの外と bare の中では止まる。
根拠: 実装で書く (ghq-anywhere の design.md 2.1、design-bare.md 4 章)

#### Scenario: 初めて org のフォルダで開く
- **WHEN** 何も登録していない状態で、リポジトリを 3 つ直下に持つ、リポジトリでないフォルダで `yugao` を開く
- **THEN** 全体の横断の画面が開き、「まだ登録したリポジトリがありません」と `a` の案内が出る

#### Scenario: どこで開いても同じ
- **WHEN** 2 つの ghq の root の下のリポジトリと ghq の外のリポジトリを登録し、ホーム・`/tmp`・ghq の root・org のフォルダのそれぞれで `yugao` を開く
- **THEN** どれも同じ全体の横断の画面が開き、登録した 3 つの行が出る

#### Scenario: リポジトリの中では今までどおり
- **WHEN** 登録したリポジトリの作業ツリーの中で `yugao` を開く
- **THEN** 横断の画面ではなく、そのリポジトリの変更の一覧が開く

#### Scenario: ホームのフォルダが dotfiles のリポジトリ
- **WHEN** 上のフォルダがリポジトリで、直下にリポジトリを 2 つ持つフォルダで `yugao` を開く
- **THEN** 全体の横断の画面が開き、上のリポジトリの `.git/yugao` はできない

#### Scenario: bare の中で開く
- **WHEN** `repo/.git` が bare で worktree `repo/main`・`repo/feat` がある `repo` で `yugao` を開く
- **THEN** `main` と `feat` を並べた worktree を選ぶ画面が開き、`repo/.git/yugao` はできない

#### Scenario: git の失敗では開かない
- **WHEN** `safe.directory` で git に断られるリポジトリの中で `yugao` を開く
- **THEN** 横断の画面は開かず、今までどおりわけを出して止まる

#### Scenario: CLI は変えない
- **WHEN** リポジトリでないフォルダで `yugao review list` を動かす
- **THEN** 今までどおり「git のリポジトリの中で実行してください」で止まる

#### Scenario: status は登録したリポジトリを読む
- **WHEN** リポジトリでないフォルダで `yugao status --json` を動かす
- **THEN** 止まらずに、全体の登録のリポジトリを `mode: "folder"` で出す

### Requirement: 登録はホストの設定に持つ
TUI は、横断の画面の `a` (owner か起動したフォルダの直下から選ぶ)・`x`・`p` で、登録を `$XDG_CONFIG_HOME/yugao/repos.toml` (全体で 1 つ。GitHub の `owner/name` と、ghq の外のものと GitHub でないものだけ実体の絶対パス) にだけ書き、起動したフォルダとリポジトリの中には何も書かない (MUST)。手元の場所は登録するときに ghq の root から引いた実体のパスを書き、読むときは確かめるだけで ghq を動かさない。書くときはロックの中で読み直し、0600 の一時ファイルから rename で置き換える。外しても、フォルダと store は消さない。CLI は `yugao repos` の書く操作を端末で確かめたときだけ書き、MCP には登録の口を作らない。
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
TUI は、設定のフォルダと `repos.toml` (無いときに読む `folders.toml`) が、シンボリックリンク・持ち主が違う・グループかほかの人が書ける・1 MiB を超える・登録したリポジトリの中にある、のどれかなら登録を使わず、`a`・`x`・`p` を断る (MUST)。`github` は GitHub の名前の決まりに合い `.git` で終わらないもの、`path` は絶対パスでホーム・`/`・設定のフォルダとその中・ghq の root そのものでないものだけを使い、合わないものと 1,000 件を超えるものは飛ばして知らせる。TOML として読めないときは、上書きせずに `a`・`x`・`p` を断る。ghq の root は、絶対パスで、持ち主が今の利用者で、グループとほかの人が書けないものだけを使う。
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

### Requirement: PR 予定の worktree の場所は利用者の設定に持つ
worktree の場所は `repos.toml` の項目ごとの `worktrees` と、その既定の `[planned] worktrees` だけから決め、リポジトリの中の設定 (`.git/config`・`.git/worktrees` の記録) からは決めない (MUST)。bare の形 1・2 (`repo/.git` か `repo/.bare` が bare) では、項目に値が無ければ `repo` の直下を場所にする。ghq の `--bare` の形 (`name.git`) では、利用者が `p` で決めた絶対パスだけを使う。書くのは TUI の `p`・`P` と、端末で確かめた `yugao repos set-worktrees` だけで、MCP には書く口を作らない。場所の無いリポジトリでは「PR 予定」を出さず、リポジトリの中を探さない。
根拠: 実装で書く (ghq-anywhere の design-tui.md 4 章、design-bare.md 2・3 章)

#### Scenario: PR 予定の場所を設定する
- **WHEN** 横断の画面の `api` の行で `p` を押し、入力欄に `.worktrees` を入れて `enter` を押す
- **THEN** `repos.toml` の `acme/api` の項目に `worktrees = ".worktrees"` が入り、ほかの項目は変わらず、リポジトリの中のファイルは変わらない

#### Scenario: 設定が無ければ探さない
- **WHEN** `worktrees` も既定も無い、ふつうのリポジトリを登録して横断の画面を開く
- **THEN** そのリポジトリの「PR 予定」は出ず、`api/.worktrees` の中のファイルは開かれない

#### Scenario: 形 3 の記録だけではたどらない
- **WHEN** 場所を決めていない `api.git` (bare) の `worktrees/x/gitdir` が別の場所の worktree を指している状態で横断の画面を開く
- **THEN** その worktree は PR 予定にも worktree を選ぶ画面にも出ず、「worktree の場所が決まっていません」と出る

## ADDED Requirements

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
横断の画面の bare の行 (`repo/.git` か `repo/.bare` が bare、または `name.git`) の `enter` と、bare の中で起動したときは、そのリポジトリの worktree (場所の直下で、gitfile が bare の `worktrees/<id>` を指し、その `commondir` が bare に、`gitdir` が worktree に戻るものだけ) を選ぶ画面を出し、選んだ worktree を確かめ直してから、共通ディレクトリが見せた bare と同じことを確かめて、その worktree で開いたのと同じ組み立てでリポジトリの画面に入る (MUST)。store が無い・版が古いときは、横断の画面の行と同じ確かめのあとにだけ作る・移す。worktree が 1 つならそのまま入り、無ければ入らずにわけを出す。store はいつも bare のフォルダ (共通ディレクトリ) の下から開く。
根拠: 実装で書く (ghq-anywhere の design-tui.md 3 章、design-bare.md 2・4 章)

#### Scenario: 選んで入る
- **WHEN** worktree `main`・`feat` を持つ bare の `infra` の行で `enter`、`feat` で `enter` を押す
- **THEN** `feat` のブランチのリポジトリの画面が開き、store は `infra/.git/yugao/yugao.db` で、`esc` で横断の画面に戻る

#### Scenario: 選んだあとにすり替わった
- **WHEN** worktree を選ぶ画面を出したあと、`feat/.git` を別のリポジトリの `worktrees/<id>` を指すように書き換えてから `enter` を押す
- **THEN** 入らずに「worktree が変わりました」と出て、別のリポジトリの store は開かれない

#### Scenario: worktree がない
- **WHEN** worktree の無い bare の行で `enter` を押す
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
横断の画面の「データなし」の行 (取ってきた直後を含む) の `enter` は、store を作ることを見せる確かめを出し、利用者が `y` を押したときだけ、git で開けることを確かめてから共通ディレクトリの下に store を新しく作り (既にあれば作らず移さずに断る)、そのリポジトリの画面に入る (MUST)。`n` では何も作らない。
根拠: 実装で書く (ghq-anywhere の design-tui.md 2 章)

#### Scenario: 作って開く
- **WHEN** 取ってきたばかりの `acme/web` の行で `enter`、`y` を押す
- **THEN** `web/.git/yugao/yugao.db` ができて、`web` の変更の一覧が開く

#### Scenario: やめる
- **WHEN** 同じ行で `enter`、`n` を押す
- **THEN** `web/.git/yugao` はできず、横断の画面のまま

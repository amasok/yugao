# 設計 (GitHub と ghq): owner のリポジトリを読み、確かめて `ghq get` で取ってくる

design.md の 3.1・4 章の中身。

## 1. owner のリポジトリを読む (GraphQL、読むだけ)

今の `internal/github` のクライアント (トークンは `gh auth token` から借り、api.github.com にだけ送り、リダイレクトに従わない) で、GraphQL を使う (REST は使わない。今の土台と偽の GitHub をそのまま使えるため)。

```graphql
query($owner: String!, $after: String) {
  repositoryOwner(login: $owner) {
    __typename login
    repositories(first: 100, after: $after, ownerAffiliations: [OWNER],
                 orderBy: {field: PUSHED_AT, direction: DESC}) {
      totalCount
      pageInfo { hasNextPage endCursor }
      nodes { nameWithOwner isPrivate visibility isArchived isFork isDisabled isLocked
              diskUsage pushedAt defaultBranchRef { name } }
    }
  }
  rateLimit { remaining resetAt }
}
```

- `repositoryOwner` は org と利用者のどちらでも同じ。`owner/name` を打ったときは `repository(owner, name)` で同じ欄を 1 つ読む。
- ページは 100 件ずつ、10 ページ (1,000 件) まで。超えたら「ほか n 件 (名前を打って `owner/name` で読んでください)」と出す (`totalCount` から)。1 ページは GraphQL の点数 1 で、1 回の読みは 10 点まで。
- `rateLimit.remaining` が 100 を切ったら次のページを読まずに止め、`resetAt` まで GitHub の読みを休む (横断の画面のほかの人の PR の読みと休みを分け合う。#15 の 6.3)。上限 (HTTP 403・429・`RATE_LIMITED`) を受けたときも同じ。
- private は、トークンに見える範囲だけ出る (`gh` の既定のトークンは `repo` を持つ)。SAML の SSO で断られた (`FORBIDDEN` で SSO の印) ときは「acme は SSO の許可が要ります (gh auth refresh か GitHub の設定でトークンを許可してください)」。owner が無いときは「acme は見つかりません」。
- `isDisabled`・`isLocked` のものは出さない (件数だけ)。archived は隠して件数、`.` で出す (design.md 9 章の 6)。fork は印だけ。
- 確かめ: `nameWithOwner` は design.md 1.1 の `github` の決まりに合い、`owner` が打った owner と大文字小文字を問わずに同じものだけを使う (合わないものは捨てて数える)。`defaultBranchRef.name` は表示だけで、128 文字で切る。`diskUsage` は 0 以上の整数 (KiB)。文字列はすべて termsafe を通す。応答の大きさは今のクライアントの上限。
- 登録と取ってくるのに使う綴りは `nameWithOwner` (GitHub の綴り)。

## 2. いつ読むか・上限

- TUI: 入力欄の `enter` と `g` のときだけ読む。同じ owner は 60 秒以内に読み直さず、前の結果をメモリから出す (「1 分前に読みました」)。結果はメモリだけで、ファイルに書かない。
- CLI `yugao repos search`: state のフォルダの `repos-read.json` (owner ごとの最後の読みの時刻。中身は owner の名前 (小文字) と時刻だけで、結果は書かない。64 件まで、古いものから捨てる) で、同じ owner は 60 秒あける。GitHub の上限の休みの時刻も同じファイルに書き、休みの間は読まない。`others-read.json` と同じロックと書き方 (`approvalkey.OthersGate` を使い回す)。
- MCP は読まない (design.md 4 章)。

## 3. 確かめと取ってくる流れ (TUI)

```
 リポジトリを登録する
 ────────────────────────────────────────────────────────────────────────────────────
   acme/api       手元にあります
   acme/web       手元にありません  12 MB  → 取ってきます
 ────────────────────────────────────────────────────────────────────────────────────
 取ってくる先:  ~/ghq/github.com/acme/web
 コマンド:      ghq get --no-recursive https://github.com/acme/web
 端末を ghq に渡します。やめるときは Ctrl-C
 y 登録して取ってくる   r 登録だけ   n やめる
```

- 確かめに出すもの: 取ってくる先 (ghq の決める場所の見込み: `ghq.<url>.root` が無ければ 1 つ目の root の `github.com/<owner>/<name>`、ホームは `~`)、動かすコマンド (そのまま)、大きさ (`diskUsage`)、fork・archived の印。手元にないものが 2 つ以上なら、全部を並べて 1 回で確かめる。
- 1 GiB を超えるものがあれば、`y` のあとにもう一度「acme/big-data は 3.2 GB です。取ってきますか y/n」(design.md 9 章の 10)。
- `y`: ロックの中で登録を (`path` なしで) 書いてから、1 つずつ `tea.ExecProcess` で `ghq get` を動かす (TUI は止まり、端末は ghq の出力になる)。終わるたびに design.md 1.2 で場所を引き直し (`ghq.<url>.root` で別の root にできても見つかる)、1 か所に見つかればロックの中でその項目に `path` を書く。1 つ失敗したら残りは動かさない。
- 終わったあと: 「acme/web を取ってきました」か「ghq get が失敗しました (終了コード 128)。登録はそのままです。行の enter でもう一度」。Ctrl-C でやめたときも同じ (終了コードで分けない)。
- 途中で止まって、取ってくる先にフォルダが残ったとき: 消さない。行は「読めません」とわけを出す (利用者が消すか、`ghq get` をもう一度)。yugao は利用者のフォルダを消さない。
- 取ってくる前に、取ってくる先に何かがあれば動かさない (「既に ~/ghq/github.com/acme/web があります」。行を読み直す)。
- 取ってきたあと、store は作らない (行は「データなし」)。
- 横断の画面の「手元にありません」の行の `enter` は、登録済みのものについて同じ確かめ (`r` なし) を出す。

## 4. `ghq get` の守り (ADR 0110 との違い)

ADR 0110 の早送り・取り込みは、sandbox が書き換えられる**既にある**リポジトリの設定とフックを動かさないための守り。clone は**新しい**フォルダに作るので、その中の設定とフックは無い。守るのは、組み立てる引数・ghq と git が読む設定・取ってくる中身。

| 何を | どうする |
|---|---|
| URL | yugao が組む (design.md 9 章の 8)。`https://github.com/<owner>/<name>` か、config.toml の `[ghq] protocol = "ssh"` のとき `ssh://git@github.com/<owner>/<name>`。`[ghq] bare = true` のとき `--bare` を足す (どちらも既定は無し。`internal/settings` に `GhqConfig` を足す)。ホストは固定。`owner`・`name` は 1 章で確かめた `nameWithOwner` (CLI では design.md 1.1 の決まり) で、URL が `-` で始まることはない。ghq の引数はこの URL 1 つと `--no-recursive` (と設定の `--bare`) だけ |
| 名前 | design.md 1.1 の `github` の決まり (英数字・`-`・`.`・`_`、`.`・`..` でない、`.git` で終わらない)。取ってくる先は `<root>/github.com/<owner>/<name>` で、終わったあとに design.md 1.2 で引き直し、B の 1 章の確かめに通ったものだけを `path` に書く。見つからなければ「取ってきた場所が見つかりません (ghq list -p で確かめてください)」 |
| トークン | yugao は ghq に何も足さない (URL にも引数にも入れず、`gh auth token` で借りたトークンを環境に入れない)。利用者が自分で export している `GH_TOKEN` などは利用者の環境のまま残す (利用者の git の認証が使うもの)。認証は利用者の git の認証 (credential helper・ssh) のまま。yugao のトークンは今までどおり api.github.com の GraphQL にだけ送る |
| 環境 | `GIT_DIR`・`GIT_WORK_TREE`・`GIT_INDEX_FILE`・`GIT_OBJECT_DIRECTORY`・`GIT_CONFIG_PARAMETERS`・`GIT_CONFIG_COUNT` と `GIT_CONFIG_KEY_*`・`GIT_CONFIG_VALUE_*` を外す (gitrepo と同じ)。ほかは利用者のまま (`SSH_AUTH_SOCK` など) |
| 動かす場所 | 一時のフォルダ (`os.MkdirTemp`、終わったら消す) を cwd にする。利用者のリポジトリの中で動かすと、ghq と git がその `.git/config` (sandbox が書ける) の `ghq.*`・`url.*.insteadOf` を読むため |
| submodule | `--no-recursive` で取らない (`.gitmodules` の URL は信用できない)。要るときは利用者が `git submodule update --init` |
| フック | clone はリモートのフックを写さない。動くのは利用者の `init.templateDir` のフックだけ (利用者のもの) |
| LFS・filter | 利用者が入れた git-lfs と `filter.*` はそのまま動く (design.md 9 章の 9)。リポジトリの `.lfsconfig` が別のホストを指しても、git-lfs がそのホストに渡すのはそのホストの認証だけ |
| 取ってくる中身のパス | git が守る (`core.protectNTFS`・`.git` の名前の守り)。git 2.31 より古いものは今までどおり断る。確かめの画面に「この git (2.45.1 より古い) には clone の守りの修正が入っていません」を、古いときだけ出す |
| コマンドの場所 | `ghq` は `exec.LookPath` で PATH から。見つからなければ取ってくるのだけを断る (「ghq がありません。入れるか、自分で取ってきてください: git clone https://github.com/acme/web ~/ghq/github.com/acme/web」) |

- 誰が動かすか: TUI は確かめのあと。CLI `yugao repos get` は端末で `y` を打ったとき (design-cli.md)。大きさは gh のトークンで 1 回読み (エージェントの読みの回数に数えない。利用者の端末の操作のため)、読めなければ「大きさは分かりません」と出して確かめる。MCP からは動かさない。
- GitHub の `diskUsage` には LFS のファイルが入らない。確かめの画面に「LFS のファイルは大きさに入っていません」と出す。
- 一度に 1 つ。TUI では動かしている間は止まっている (ExecProcess) ので、ほかの読み・取り込みとぶつからない (戻ったら全部読み直す)。

## 5. `ghq root --all` を動かす

- `exec.LookPath("ghq")`、cwd は一時のフォルダ、環境は 4 章と同じ、5 秒、出力 64 KiB・16 行まで、標準入力は空。
- 各行は design.md 1.2 の 1 で確かめる。1 つも使えなければ、ghq がないときと同じ決まりで決める。
- ghq がないときの `git config --global --get-all --path ghq.root` も `gitrepo` の git の動かし方 (環境を外す・上限) で、cwd は一時のフォルダ。

## 6. テスト

- 偽の GitHub (`fakegithub`) に `repositoryOwner` を足す: 250 件 (3 ページ)、1,200 件 (10 ページで止まる)、private・archived・fork・disabled、`nameWithOwner` が別の owner・制御文字・`..`・`x.git` (捨てる)、SSO の断り、`remaining` が 50 (1 ページで止まる)。トークンが api.github.com 以外 (偽のサーバーのリダイレクト) に届かない。
- `ghq` は偽のコマンド (テストが作る小さなスクリプトを PATH の先頭に置く) で、渡された引数・環境・cwd を書き出させて確かめる: URL が組んだもの、`--no-recursive`、`GIT_CONFIG_PARAMETERS` が無い、cwd がリポジトリの中でない、トークンが引数・環境に無い。失敗 (終了コード 128)・違う所に作る・取ってくる先が既にある。
- 本物の `ghq get` と本物の GitHub は使わない。

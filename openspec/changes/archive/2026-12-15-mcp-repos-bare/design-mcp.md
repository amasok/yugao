# 設計 (道具・エラー・画面・テスト): `mcp-repos-bare`

登録・探し方・開き方・守りは design.md。ここは道具ごとの枝の決め方、エラーの文、TUI と CLI の形、テスト、利用者に確かめたいこと。

## 1. 道具ごとの枝の決め方 (bare の形の `repo` のとき)

ふつうの形の `repo` とホームは今と同じ (この表は使わない)。

| 道具 | 枝を決める引数 (`Target`) | 無いとき |
|---|---|---|
| `get_status`・`list_approvals`・`open_approval_page` | 要らない (git を動かさない。`ReadOnly`) | — |
| `list_repos` | 引数なし (今と同じ) | — |
| `start_review` | `head` → その枝。`pr` だけ → ほかの人の PR の選び方 | `ErrRepoNeedsBranch` |
| `get_diff` | `change`、または `range: "thread"` の `thread` | `ErrRepoNeedsBranch` |
| `get_review`・`list_threads`・`add_comment`・`request_review`・`wait_for_review`・`update_description`・`sync_reviews`・`propose_reviewers`・`get_approval`・`propose_review` | `change` (id・ブランチの名前・`pr:<番号>`) | `ErrRepoNeedsBranch` |
| `reply`・`mark_addressed` | `thread` (必須の引数。スレッドの変更を引く) | — (今と同じ引数のエラー) |
| `draft_reply` | `thread` か、位置を渡すときの `change` | `ErrRepoNeedsBranch` |
| prompt `ask_review` | `change` か `thread` | `ErrRepoNeedsBranch` |

- `get_diff` の `cursor` は今と同じく `change` と一緒に渡す。`cursor` だけでは枝を決めない。
- `change` を省いたときの「登録の `path` の今のブランチ」(ふつうの形の今の振る舞い) は、bare には無い (`P` に作業ツリーが無い)。
- `start_review {head}` で、その枝に yugao の変更がまだ無くても、枝の worktree があれば開いて始める (PR 予定から始める流れ。`get_status {planned: true}` の `planned[].branch` を `head` に渡す)。
- 道具の入力の型は変えない (引数は今のまま)。`jsonschema` の説明だけを直す: `head`・`change` の「省くと…今のブランチ」に「bare の形の `repo` では省けない」を足す。
- instructions の `repo` の段に 1 文足す: 「`list_repos` で `bare: true` のリポジトリは、`head` (start_review) か `change`・`thread` で枝を渡してください。その枝を checkout している worktree で開きます。」

### 1.1 例

```text
list_repos → {"schema_version":1,"repos":[{"scope":"acme/infra","bare":true}]}

start_review {repo:"acme/infra", head:"fix-dns", title:"DNS を直す"}
  → infra-wt-fix-dns (P の親の下、登録の worktrees に書いた場所) で開き、G/yugao/yugao.db に変更を書く
get_review {repo:"acme/infra", change:"ch_…a1b2c3"}
  → 変更の head (fix-dns) の worktree で開く
get_review {repo:"acme/infra"}
  → エラー: bare の形のリポジトリでは change を渡してください …
start_review {repo:"acme/infra", pr: 42}
  → G/HEAD (main) の worktree infra/main で開き、PR #42 を取り込む
start_review {repo:"acme/infra", head:"no-such"}
  → エラー: この枝を checkout している worktree が … ありません
```

## 2. エラーの文 (`internal/wire/text.go` の末尾、i18n の組)

| sentinel | 日本語 | 英語 |
|---|---|---|
| `ErrRepoNeedsBranch` (引数のエラー) | bare の形で登録したリポジトリでは、head (start_review) か change・thread を渡してください。その枝を checkout している worktree で開きます | For a repository registered in bare form, pass head (start_review), change or thread. It is opened in the worktree that has that branch checked out |
| `ErrRepoBranchArg` (引数のエラー) | head はブランチの名前で渡してください | Pass head as a branch name |
| `ErrRepoNoWorktree` | この枝を checkout している worktree が、登録した置き場所にありません。登録した置き場所に worktree を作ってから呼び直してください (置き場所は利用者に聞きます。足すのは利用者で、yugao repos set-worktrees・横断の画面の p) | No worktree in the registered places has this branch checked out. Make the worktree in a registered place and call again (ask the user where; the user adds places with yugao repos set-worktrees or p in the cross-repo view) |
| `ErrRepoWorktreeTwice` | この枝を checkout している worktree が 2 つあり、どちらで開くか決められません。利用者が片方を外します | Two worktrees have this branch checked out, so yugao cannot choose one. The user removes one of them |
| `ErrRepoNoPlace` | このリポジトリは worktree の置き場所が決まっていません。決めるのは利用者です (yugao repos set-worktrees・横断の画面の p) | No place is set for this repository's worktrees. The user sets one (yugao repos set-worktrees, p in the cross-repo view) |

- `ErrRepoBare` と組 `tRepoBare` は消す (どこからも返さない)。
- どの文にも、エージェントの入力 (枝の名前・変更の id)・パス・worktree の名前を入れない。worktree を探せない・開けないわけは今の `ErrRepoUnavailable` と標準エラーの 1 行 (`logOpen`) のまま。
- `ErrRepoNeedsBranch`・`ErrRepoBranchArg` は `app.InputError` と同じく「引数のエラー」として返す (`toolError` が今の引数のエラーと同じ扱いにする)。

## 3. 道具の説明・文書

- `list_repos` の説明: 「`bare: true` は bare の形で登録したもの (`repo` では、git を動かす道具に head・change・thread のどれかが要る)」。
- `docs/mcp.md`: `list_repos` の行、サーバーが bare の worktree の中で動いていて `repo` がサーバー自身の `scope` のときは今と同じくホームを使い `head`・`change` を見ないこと、「断るもの」の段 (bare を断る文を消し、上の 3 つの断り方を書く)、bare の例 (1.1)、守りの段に「探すのは登録の置き場所と `P` の直下だけ」「`P` の親を置き場所にすると、その下の `config.toml` は登録の中と見なされ `[mcp] repos` を使わない」。
- `docs/cli.md`: `repos set-worktrees` の行と例 (4 章)。`docs/tui.md` (66・76・77 行あたりの選ぶ画面・`p`・段): `,` で区切ること、形 1・2 は直下 + 書いた場所、絶対パスも書けること。英語版 (`docs/en/`) も同じ。
- ADR: `docs/design/adr/0115-mcp-allowed-repos.md` に「#188 で bare を扱うようにした」の段 (4 章の要点と、記録から探さない理由)、`0113-global-registry-and-bare-worktrees.md` に「置き場所を複数にした」の行。

## 4. TUI と CLI

### 4.1 TUI の `p` (横断の画面のリポジトリの行)

形 1・2 の行:

```text
 infra の worktree の置き場所 (infra の直下はいつも探します。足す場所を , で区切って書きます)
 > /Users/u/ghq/github.com/acme, .worktrees█
   相対は infra の下、絶対パスも書けます (8 か所まで)
   2 か所以上を保存すると、古い yugao では登録を読めなくなります
 enter 保存  esc やめる
```

形 3 の行 (今の `abs` の入力欄に `,` を足す):

```text
 infra.git の worktree の置き場所: worktree を置くフォルダ (絶対パス、, で区切って 8 か所まで)
 > /Users/u/work/infra█
 enter 保存  esc やめる
```

ふつうの形の行は今のまま (相対の 1 か所。`,` を入れると「ふつうの形の置き場所は 1 か所です」で保存しない)。

- 区切りは `,`。前後の空白は取る。空の要素 (`a,,b`) は形の違いとして断る。`,` を含むフォルダは TUI からは書けない (CLI で書ける)。
- 入力の上限は、bare の形で 1,024 字 (今の `maxAbsPlaceRunes`)。ふつうは今の 100 字。
- 初めの値は今の並びを `, ` でつないだもの。保存したあとの知らせは今の `tRepoPlaceSet` (場所の文字列は、つないだものを termsafe に通す)。
- 今の並びに `,` を含む場所か、前後に空白のある場所があれば、`p` では書き換えさせず「この置き場所は CLI で直してください (yugao repos set-worktrees)」を出す (分け直すと別の並びになるため)。初めの値から変えずに `enter` を押したときは何も書かない。
- 保存する前に、design.md 2 章の確認の行 (古い yugao・`[mcp] repos`) を入力欄の下に出す。
- 保存したあと、選ぶ画面と PR 予定は今と同じく読み直す。

### 4.2 CLI `yugao repos set-worktrees`

```text
$ yugao repos set-worktrees --repo acme/infra --add /Users/u/ghq/github.com/acme
  acme/infra
  今: .
  次: . , /Users/u/ghq/github.com/acme
  2 か所以上を書くと、古い yugao では repos.toml を読めなくなります
よろしいですか [y/N]
```

- `Use: "set-worktrees <dir>..."`、`cobra.MinimumNArgs(1)`。`--repo` があるときだけ 2 つ以上を受ける。`--repo` が無い (`[planned]` の既定) ときに 2 つ以上なら、今の使い方のエラー (終了コード 2)。
- `--add` を付けると、渡した場所を今の並びの後ろに足す (同じ場所は足さない)。付けなければ今と同じく並び全体を置き換える。`--add` は `--repo` と一緒のときだけ。
- 確認には、今の並び (`今:`) と書いたあとの並び (`次:`) を、どちらも全部 (絶対パスも) termsafe を通して出す (端末の利用者に、黙って消す場所が無いことを見せるため。`repos list --json` は今のまま絶対パスを出さない)。
- 形の確かめは `workspace.CheckPlaces` (design.md 2 章)。ふつうの形に `.worktrees /abs/wt` は `ErrRepoPlaceForm` で断る。
- `""` 1 つだけは今と同じ「無しに戻す」。`""` をほかと一緒に渡すと形の違い。
- 端末だけで動き、確かめてから書く今の決まりはそのまま。
- `wire.ReposServices.SetPlace(ctx, p *app.RepoPick, places []string, leave bool)` (今の `dir string` を並びに。CLI が使うポートも同じ)。

## 5. テスト

段 a (`workspace`・`app`・`cli`・`tui`):
- 読み書き: 文字列 1 つ・配列・配列で 1 つ (書き戻すと文字列)・9 か所 (項目を使わない)・空の文字列を含む配列・数字などの型 (項目を使わない)・同じ場所 2 回 (1 つに)。今の文字列の `repos.toml` を読んで書き戻すと、バイトが変わらない。
- 探し方 (`gitfixture` で形 1 を作り、`P` の直下に `main`・`develop`、`P` の親に `infra-wt-feat` と、ほかのふつうのリポジトリ 150 個・ほかの bare の worktree):
  - 置き場所なし → `main`・`develop` だけ。`P` の親を足す → `infra-wt-feat` も出る。ほかのリポジトリも、ほかの bare の worktree (`.git` が別の `G` を指す) も、対象外に数えない。
  - `P` の親にほかの bare の worktree 60 個 (名前順で `infra-wt-feat` より前) → 上限に数えず、`infra-wt-feat` が出る。`.git` の綴りが `G` を指すが記録が合わないもの 60 個 → 50 の上限で `More` に入る (上限は全体で 50)。MCP ではそのとき `ErrRepoUnavailable`。
  - 置き場所の子がリンク (`/net/…` 風の先) → 先を Stat しない (`probe` の stat を見張る)。
  - 置き場所 2 つのうち 1 つがリンク → その場所だけ外し `Unusable` 1、もう 1 つは探す。
  - 置き場所にリンク・ホーム・設定のフォルダ (とそれを含むフォルダ)・ほかの人のフォルダ → その場所を探さない。worktree のフォルダがリンク → 外す。
  - `G/worktrees/x/gitdir` が登録の外のフォルダを指す → 出ない (今のテストを並びでも)。
  - 同じフォルダを `.` と `P` の絶対パスで書く → 1 回だけ出る。
  - 形 3 に相対・ふつうの形に絶対や 2 か所 → 使えない。
- `SetRepoWorktrees`: 形ごとの組み合わせの断り (1 章の表)。CLI: 2 つ以上・`--repo` 無しで 2 つ・`""` の混ざり・確認の文。TUI: `,` の区切り・空の要素・ふつうの形の `,`・初めの値・上限。
- PR 予定: 形 1 の `worktrees = ".worktrees"` の登録で、`P` の直下の worktree も出る。`G/HEAD` の枝は出ない。
- 選ぶ画面: 隣の worktree が出て、選ぶと `G/yugao/yugao.db` で開く。選んだあとに隣の worktree をすり替える → 入らない。

段 b (`wire`・`mcpserver`):
- 扱える: 形 1・2・3 のそれぞれで `start_review {head}` → 枝の worktree で開き、`G` の store に書く。`get_review {change}`・`reply {thread}`・`wait_for_review {change}` が同じ席を使う。`get_status`・`list_approvals` は枝なしで読む (git を動かさない: 偽の git が呼ばれない)。
- 断る: 枝なし (`ErrRepoNeedsBranch`)・枝の worktree が無い (`ErrRepoNoWorktree`)・2 つ (`ErrRepoWorktreeTwice`)・detached だけ (`ErrRepoNoWorktree`)・形 3 で置き場所なし (`ErrRepoNoPlace`)・形の違う `head` (`ErrRepoBranchArg`)。どの結果にも `P`・`W`・worktree の名前・入力の枝が入らない (結果の JSON を文字列で探す)。
- ほかの人の PR: `start_review {pr}` で `G/HEAD` の worktree、それが無ければ探した順の最初、無ければ断る。`role: theirs` の変更の `change` も同じ。
- 守り: store を書き換えて変更の `head` を別の枝にする → その枝の (同じ `G` の) worktree で開くか断るだけで、ほかのリポジトリの store・git に届かない。探してから開くまでに `W/.git` をほかのリポジトリへ付け替える → `ErrRepoUnavailable`、ほかの store は開かれない。
- `open_approval_page` は bare の登録を今と同じく断り、`list_approvals` の bare の行は `web_path` を持たない。
- 席: 2 つの worktree で開くと 2 席。5 つ目で一番古い席が退き、使っている呼び出しが終わってから閉じる。`W` を付け替えると開き直す。2 席から同時に書いて壊れない (`-race`)。
- `list_repos` の `bare: true` は今と同じ。`schema_version` 1。`repos` が空のときの道具の入力は `testdata/repos_off.golden.json` のまま (説明の文だけ変わるなら golden を直す)。

## 6. 利用者に確かめたこと

2026-12-15 に Issue #188 のコメントで、1〜5 のすべてを A で確かめた。4 は「困らない (相対の場所を書いた登録は無い)」。3 について、bare でない登録の隣の worktree が PR 予定に出ないことは、今回の範囲に入れない (`head` を渡せば始められる)。以下は聞いたときの選択肢。

1. **TUI で複数の置き場所を入れる形**: A `,` で区切った 1 行 (推奨。今の入力欄のまま足りる。`,` を含むフォルダは CLI で書く) / B 置き場所の一覧の画面 (足す・消す・直す)。
2. **スレッドだけを受ける道具 (`reply`・`mark_addressed`)**: A `change` を足さず、store からスレッドの変更を引いて枝を決める (推奨。エージェントは今と同じ引数で呼べる) / B bare の `repo` では `change` も必須にする (引数を足す)。
3. **ふつうの形の置き場所**: A 今のまま相対の 1 か所 (推奨。要望は bare だけ) / B ふつうの形も複数にする。
4. **形 1・2 で相対の場所を書いている登録**: `P` の直下も探すようになり、PR 予定と選ぶ画面に `P` の直下の worktree が増える (Issue のコメントのとおり)。これで困る使い方が無いか。
5. **ほかの人の PR の変更 (`draft_reply`・`propose_review` など) を開く worktree**: A いつも `G/HEAD` の枝の worktree → 探した順で最初 (推奨。作業ツリーを読まないので結果は同じで、PR の枝の名前が手元の別の枝と同じでも取り違えない) / B Issue のコメントのとおり、PR の枝の名前の worktree があればそれ、無ければ A。

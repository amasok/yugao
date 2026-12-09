# 設計: 横断の画面の「PR 予定」(Issue #65)

#15 の design (`openspec/changes/archive/2026-12-05-cross-repo-view/design.md`、以下「#15 の n 章」) と `status-reviews` の design の上に、足すところだけを書く。

## 0. 方針

1. **worktree は登録の単位にしない** (#15 の 4 章の「`.git` がファイルのものは候補にしない」を変えない)。#15 が避けたのは、gitfile と `commondir` をたどって別の store を開くことと、同じ store を 2 回読むこと。ここでは worktree をブランチの名前を読む先としてだけ使い、store はいつも登録したリポジトリ `R` の `.git/yugao` から開く。
2. **場所は利用者の設定 (`folders.toml`) だけから決める**。探すのは `Lstat` と小さなファイルの読みだけで、git を動かさず何も作らない。
3. **書くのは利用者が確かめたときだけ、`R` の store だけ** (書き手 `user:tui`)。
4. **3 つの入り口で同じ行を出す**。TUI・`status --planned`・`get_status {planned}` は `app` の同じ読み方を使い、GitHub に問い合わせない。

## 1. 設定 (`folders.toml`)

```toml
[[folder]]
path = "/home/me/ghq/github.com/acme"
worktrees = ".worktrees"   # 足す。登録したリポジトリの中の相対パス。無ければ「PR 予定」を出さない
```

- フォルダごとに 1 つ (9 章の 1)。そのフォルダの登録したリポジトリすべてに当てる。
- 値: 空でない相対パスで `filepath.Clean` と同じ、要素は 1〜3 個、どの要素も #15 の 3.2 の `repo.name` の決まりに合い、`.git` (大文字小文字を問わない) でない。合わなければ使わず「登録の n 件を読めませんでした」に数える。
- 書くのは TUI の `p` だけ (4.3) で、#15 の 3.3 のロックと置き換えを使う。CLI・MCP には書く口を作らない。
- 古い yugao が `a`・`x` で書き直すと `worktrees` は消える (知らないキーを残さないため)。「PR 予定」が出なくなるだけ。

## 2. worktree を見つける (読むだけ)

`R` (#15 の 4 章の確かめに通ったもの) ごとに、`G = EvalSymlinks(R/.git)` として:

1. `R/<worktrees>` の各要素を `Lstat`: シンボリックリンクでないディレクトリ・持ち主が今の利用者。無ければ、そのリポジトリには PR 予定なし。
2. `ReadDir` を名前の順に、`.` で始まるものを飛ばして 50 件まで (超えたら「ほか n 件」)。子 `W` ごとに次を確かめ、外れたら「対象外」に数える:
   - `W`: シンボリックリンクでないディレクトリ・持ち主。名前が `termsafe.Visible` で変わらない。
   - `W/.git`: 普通のファイル・1 KiB 以下・`gitdir: <p>` の 1 行。`<p>` (相対なら `W` から) を `Clean` したものが `G/worktrees/<id>` で、`<id>` は 1 つの要素。
   - `G/worktrees`: シンボリックリンクでないディレクトリ・持ち主・グループとほかの人が書けない。
   - `A = G/worktrees/<id>`: シンボリックリンクでないディレクトリ・持ち主・グループとほかの人が書けない。
   - `A/commondir`: 256 バイト以下で、指す先 (`A` からの相対か絶対) を `Clean` したものが `G`。別のリポジトリの `.git` を指すものはここで落ちる。
   - `A/gitdir` (戻りの印): 指す先 (相対なら `A` から。git 2.48 の `worktree.useRelativePaths`) が `W/.git`。`.git/worktrees` に書き足しても、設定の場所の外の worktree は出ない。
   - `A/HEAD`: 256 バイト以下・`ref: refs/heads/<branch>` の 1 行で、`<branch>` が 6 章の決まりに合う。detached は「ブランチなし」に数える。
3. パスの比べは文字列でなく `os.SameFile` で行う (大文字小文字を区別しないファイルシステムで、正しい worktree を落とさないため)。ファイルは `os.OpenRoot(A)` から `workspace` の `noFollow` (`O_NOFOLLOW|O_NONBLOCK`、FIFO で止まらない) で開き、`Fstat` で普通のファイル・持ち主を確かめる。何も作らない・書かない。
4. `ReadDir` は `File.ReadDir(100)` で 100 件までだけ読む。1 つのリポジトリで 1 秒を超えたら打ち切る。同時に読むのは 4 リポジトリまでで、前の読みが終わるまで次の読みを始めない。リポジトリの画面に入るときは、#15 の 8.4 のほかの裏の仕事と同じく番号を付けて止める。
5. 結果は `workspace.Worktree{Dir /* R から見た相対パス */, Branch}` の列と、対象外・ブランチなし・ほかの数。

## 3. 「PR 予定」の決め方

- worktree のブランチのうち、`R` の store に**自分の変更 (`role = 'mine'`) が 1 つも無い**もの (開いている変更は上の段に出る。merge・閉じたものは出さない)。
- #15 の 5.1 の読むだけの開き方と、5.2 と同じ読み取りのトランザクションで `SELECT DISTINCT head_branch FROM changes WHERE role = 'mine' AND head_branch IN (…)` を足す (`ReadOnly.CrossSummary` に heads を渡し `MineHeads` を返す)。マイグレーションは足さない。
- store が無い (`nodata`) リポジトリでは worktree のすべてが PR 予定。版が違う・読めないリポジトリは決められないので行を出さず、#15 の状態の行に任せる。
- 本流の作業ツリー (`R` そのもの) は出さない。PR があるかは GitHub に問い合わせない (9 章の 3)。

## 4. TUI

### 4.1 画面

```
 yugao ─ 横断 (acme・登録 3)                     あなたの番 1 ・ PR 予定 3
 ────────────────────────────────────────────────────────────────────────────
   api    ● あなたの番    feat/login → main     ラウンド 2  未解決 3   3 分前
 ────────────────────────────────────────────────────────────────────────────
   infra  データなし
 ── PR 予定 (worktree・yugao の変更なし) ─────────────────────────────────────
 ▶ api    add-cache        .worktrees/add-cache
   api    fix/timeout      .worktrees/fix-timeout
   web    feat/search      .worktrees/search
   web    対象外 1・ブランチなし 1
 ── ほかの人の PR (GitHub から 2 分前) ───────────────────────────────────────
 ────────────────────────────────────────────────────────────────────────────
 enter 開く/始める  a 登録  x 外す  p PR 予定の場所  g GitHub  / 絞り込み  q 終わる
```

- 段は自分の変更の段とほかの人の PR の段の間。数の行 (「対象外 1・…」) にはカーソルが止まらない。`worktrees` が無いフォルダでは段を出さない。0 件なら「PR 予定のブランチはありません」。
- 並びは登録の順、その中は worktree のフォルダの名前の順。全体で 200 行まで。見出しに「PR 予定 n」。`/` はリポジトリの名前とブランチに効く。
- 読み直し: 開いたとき・`ctrl+r`・`p` のあと・リポジトリの画面から戻ったとき・そのリポジトリの store を読み直したとき (#15 の 8.3)、と 30 秒ごと。

### 4.2 行の `enter` (レビューを始める)

```
 api の add-cache のレビューを始めますか
   head  add-cache            (.worktrees/add-cache)
   base  リポジトリの既定のブランチ   (横断の画面は git を動かさないので名前は出さない)
   題    add-cache            (PR を出す確かめの画面で直せます)
 y で始めて api の画面に入る ・ n やめる
```

`y` のとき、順に行う。断られたら始めずに、わけを出して読み直す。

1. worktree を 2 章の決まりで確かめ直し、ブランチが画面と同じこと (違えば「ブランチが変わりました」)。
2. store を開く前に、git だけで始められるかを確かめる (`Review.CheckStart`: `newChange` のうち store に触らない部分。ブランチがある・既定のブランチと違う・base からのコミットがある)。断られたら (「base からのコミットがありません」など) 何も作らず、横断の画面にとどまる。
3. #15 の 8.4 と同じ組み立て (`wire.Open(R, WithoutMigrate(), WithCommonDir(G))`) で **`R` の画面に入る**。worktree のパスでは開かない。版の古い store では始めず「先に enter で移してください」(#15 の 8.5)。
   - store が無いと確かめの画面で見せたときだけ (9 章の 2 の A)、`WithCreateNew()` で開く: `.git/yugao` を `Mkdir` (あれば失敗) し、`yugao.db` を `O_CREATE|O_EXCL` で作ってからマイグレーションを流す。どちらかが既にあれば作らず移さずに断り、「api にデータができました。読み直します」と出す (確かめのあとに sandbox が古い store を置いても、見せていない版を移さない)。作ったあとも #15 の 5.1 の 6 (`SameFile`・`database_list`) と `WithCommonDir(G)` を確かめる。
4. `Review.StartReview(user:tui, {Head: branch, Title: branch})`。2 のあとに変わって断られたときは、わけを出して `R` の一覧にとどまる。`ExistsError` はその変更の概要を開く。
5. できた変更の概要を開く。そこからは今の TUI と同じ。

GitHub には問い合わせない。書くのは `R` の store の変更とリポジトリの行 (`InitRepoMeta`) だけ。

### 4.3 `p` (PR 予定の場所)

- 設定が無いとき: 入力欄に `.worktrees` を入れて開き、`enter` で 1 章の決まりを確かめて書く。
- あるとき: 「PR 予定を出さないようにしますか (worktree には触りません) y/n ・ e で場所を変える」。
- 登録を使えないとき (#15 の 3.2) は、`a`・`x` と同じく断る。

## 5. CLI・MCP

- `yugao status [--json] --planned` と `get_status {"planned": true}`。`--reviews` と同じく、付けたときだけ `planned` のキーを足し、付けないときは出力も振る舞いも今のまま。`--reviews` と一緒に使える。`schema_version` は 1 のまま。
- 範囲は今の `status` と同じ。フォルダ (`mode: folder`) では、そのフォルダの `worktrees` で登録したリポジトリすべてを `Cross.Planned` と同じ並び・上限で読む。リポジトリの中では `wire.registeredRepo` の照らし合わせ (`ownTree`・名前・`CheckRepo`。共通ディレクトリが `<フォルダ>/<名前>/.git`) を関数に抜き出して使い、そのフォルダの `worktrees` を使う。`owner/name` は求めない (GitHub でないリポジトリも出す)。worktree の中で動かしても元のリポジトリの worktree を読む。

```json
"planned":{"state":"ok","reason":"",
  "rows":[{"repo":"api","branch":"add-cache","worktree":".worktrees/add-cache"}],
  "more":0,"notes":[{"repo":"web","excluded":1,"no_branch":1,"more":0,"text":""}]}
```

- `state`: `ok` / `unavailable` (登録・`worktrees` が無い、登録を使えない。`rows` は `[]` で、`reason` にわけ「横断の画面の p で PR 予定の場所を設定したリポジトリだけ読めます」)。
- `worktree` は `R` から見た相対パスだけ (絶対パスを出さない)。`more` は 200 行を超えた数、`notes` はリポジトリごとの数 (`excluded`・`no_branch`・`more`) と、読めないときのわけ (`text`)。
- `--json` なしの文: 自分の変更のあとに「PR 予定 (worktree・yugao の変更なし)」と `api  add-cache  .worktrees/add-cache` の行。
- MCP: 引数 `planned` を足し、説明に「PR 予定は start_review に head を渡して始めます」。道具は増やさない。書き込みの回数にも GitHub の読みの回数にも数えない。ブランチの名前は他者の PR の文ではないので `external` は付けない。
- 型は `readmodel.StatusPlanned`・`PlannedRow`・`PlannedNote`、`Status.Planned` (`json:"planned,omitempty"`)。キーの集合はテストの表で固定する。
- `status-reviews` とは、同じ `Status`・`StatusOpener`・`StatusInput` に引数を 1 つずつ足すだけで、`reviews` の形・上限・間隔のファイルに触らない。`status-reviews` を取り込んだあとに実装する。

## 6. 上限と信用できない入力

- worktree と `R/.git` の中は sandbox が書ける。読むのは 2 章のファイルだけで、大きさ・種類・持ち主を確かめ、シンボリックリンクをたどらない。リポジトリごとに 50 件・全体 200 行・1 秒。
- ブランチの名前: UTF-8・1〜255 バイト・`termsafe.Visible` で変わらない・空白と `~^:?*[\` を含まない・`-` で始まらない・`..`・`@{`・`//` を含まない・`/` で始まり終わらない・`.lock` で終わらない・要素が `.` で始まらない。出すときは 128 文字で切る。
- 偽のブランチの名前 (`HEAD` の書き換え) は表示が違うだけ。始めるときは `gitrepo.CheckBranch` と `refs/heads/<branch>` の読みを通るので、無いブランチは断られ、あるブランチなら利用者が確かめの画面で見た名前のものが始まる。

## 7. 層

- `workspace`: `[[folder]] worktrees` の読み書き (`Registration.Worktrees`・`SetWorktrees`)、`Folder.Worktrees(name)` (2 章、`os/exec`・`gitrepo` を使わない)。import してよいのは今どおり `wire` だけ。
- `store`: `CrossSummary` の heads と `MineHeads`。
- `app`: ポート `Folders` に `Worktrees`・`SetWorktrees`、`Cross.Planned` (フォルダ) と `PlannedOf` (1 つのリポジトリ)、`Status.WithPlanned`。
- `app`・`wire`: `Review.CheckStart` (store に触らない git の確かめ)、`wire.WithCreateNew` (4.2 の 3)、`registeredRepo` の照らし合わせを `owner/name` なしで使える関数に分ける。
- `readmodel`・`wire` (`WithStatusPlanned`、MCP の読み手)・`cli` (`--planned`)・`mcpserver` (`StatusInput.Planned`)・`tui` (段・確かめ・`p`)。

## 8. テスト

`gitfixture` で `git worktree add` した本物の worktree と、一時ディレクトリの `XDG_CONFIG_HOME` で。

1. `worktrees` なし: 段も `planned` も出ず、`--planned` は `unavailable`。worktree の中は開かれない。
2. 3 つの worktree のうち変更のある 1 つを除く 2 つが順に出る。`nodata` はすべて出る。`older` は出ず `notes`。
3. 攻撃: gitfile・`commondir`・`gitdir` が別のリポジトリや設定の場所の外を指す、各所のシンボリックリンク・FIFO、1 MiB の `HEAD`、制御文字のブランチ、`refs/tags/x`、detached、子 1,000 個。どれも対象外で、別のリポジトリの store は開かれない。
4. 始める: `y` で `user:tui` の変更ができる。確かめのあとの `HEAD` の書き換えで断る。コミットの無いブランチでは `.git/yugao` を作らない。確かめのあとに古い `yugao.db` を置かれたら移さずに断る。`ExistsError` で概要。`nodata` (9 章の 2)。版の古い store では始めない。
5. CLI と MCP: フォルダの `status --json --planned` で登録の順。`owner/name` の無い登録も出る。`status --json --planned` と `get_status {planned:true}` が `read_at` のほか同じ。worktree の中でも同じ。GitHub に何も届かない。`--planned` なしは今の出力とバイトで同じ。キーの表。
6. `p`: 書く・消す・壊れた `folders.toml` で断る・ほかの登録を消さない。

## 9. 決めること

1. **場所の設定の単位**
   - A: フォルダごとに 1 つ (おすすめ)。worktree の置き場所は人ごとに決まりがちで、`p` 1 回で済む。
   - B: リポジトリごと。置き場所がリポジトリで違う人に合うが、登録ごとに設定が要る。A のあとで足せる。
2. **yugao のデータが無いリポジトリで始めるとき**
   - A: 確かめの画面に「api に yugao のデータを作ります (.git/yugao)」を足し、`y` のときだけ新しく作る (4.2 の 3、おすすめ)。使い始めのリポジトリこそ PR 予定が多く、そこで `yugao` を開いたときと同じものを作るだけ。
   - B: 断って「api で yugao を開いてから始めてください」。#15 の「入るときに作らない」をそのまま守れるが、Issue の「ここから始める」が半分になる。B を選んだら spec の該当の文を直す。
3. **yugao の外で作った PR を除くか**
   - A: 除かない。store だけで決める (おすすめ)。3 つの入り口が同じ行を出し、`--planned` が GitHub に届かない。yugao で出した PR は既に除かれる。
   - B: #15 の 6.2 の検索に `is:pr is:open author:@me` を足し、head のブランチで除く。`gh pr create` の PR も除けるが、TUI と CLI・MCP で行が違うか、`--planned` も GitHub に届いて `status-reviews` の間隔と回数の決まりに入れる必要がある。
4. **既定で出すか**
   - A: 出さない (設定が無ければ段も無い。おすすめ)。今の画面を変えず、リポジトリの中を探すのは利用者が `p` で頼んだときだけ。
   - B: 設定が無いとき `.worktrees` を探す。設定なしで出るが、頼んでいない場所を読み、「場所は利用者が決める」と合わない。
5. **CLI・MCP の出し方**
   - A: `--planned` / `planned: true` を付けたときだけ (おすすめ)。`--reviews` と同じ形で、今の出力を変えない。
   - B: 常に出す。指定は要らないが、今の出力が変わり、worktree を毎回探す。

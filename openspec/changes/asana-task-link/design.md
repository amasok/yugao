# 設計: PR の本文に Asana のタスクの URL を入れる

Issue #32。proposal.md の「何を変えるか」の詳しい形。PR を出す流れは第 1 段階 (`openspec/changes/archive/2026-12-04-local-self-review/design.md` 3.7・7 章) と spec `pr-publish` のとおりで、ここでは足す分だけを書く。「決めること」は 8 章。

## 1. asagao の `.asana.json` (読む側として知っておくこと)

asagao (兄弟のリポジトリ) の仕様とコードで確かめた形:

- 置き場所: リポジトリの一番上、またはその下のフォルダ。asagao は今のフォルダから `.git` のあるフォルダまで上へ探す。作るコマンドはなく、利用者かエージェントが手で置く。
- 形: `{"project": "<gid か名前>", "section": "<gid か名前>", "task": "<タスクの gid>"}`。どのキーも省ける。`task` は数字だけ。知らないキー・JSON のあとの余計なもの・制御文字はエラー。版のキーはない。タスクは 1 つだけ。URL は持たない。
- asagao の守り: 64 KiB まで、普通のファイルだけ、持ち主が自分のものだけ。
- asagao が PR の本文からタスクを拾う形: `https://app.asana.com/0/<project>/<task>` (末尾に `/f` も可) と `https://app.asana.com/1/<workspace>/(project/<p>/)?task/<task>`。

yugao は `task` だけを使う。`project`・`section` は形を確かめるだけで使わない。

## 2. どの `.asana.json` を読むか

確認の画面を開くとき (`Publish.Prepare`。`held`・`failed` から承認し直すときも) に読む。

1. head のブランチを開いている worktree を、早送りと同じ `gitrepo.Repo.BranchWorktree` で探す (`git worktree list --porcelain`。worktree の場所の確かめ: 絶対パス・シンボリックリンクなし・利用者のフォルダ・`gitdir` と `commondir` が合う)。エージェントはふつう `.worktrees/<branch>` で作業し、その一番上に `.asana.json` を置く。
2. どこにも開いていなければ読まない (行を出さない)。今のフォルダ (TUI を開いた worktree) の `.asana.json` は、ほかのタスクのものかもしれないので、代わりに読まない。
3. 見つかった worktree の一番上の `<W>/.asana.json` だけを読む。下のフォルダは探さない。

## 3. 読み方 (信用しない)

`.asana.json` は sandbox のエージェントが書ける。読むのは `internal/gitrepo` (worktree の場所を確かめたのと同じところ) で、`readPointer` と `workspace.readGitHub` と同じ作りにする。

| 順 | 確かめること | 当たったときの画面の行 |
|---|---|---|
| 0 | 2 章の 1 の `BranchWorktree` がエラー (head が rebase・bisect の途中、2 つ以上の worktree に開いている、`<common>/worktrees/*` に普通のファイルでないもの、worktree の場所の確かめに通らない) | 「head の worktree を確かめられません」(URL を作らない。確認の画面を開くことと承認は止めない。`Prepare` と `Approve` で同じ扱い) |
| 1 | `Lstat(<W>/.asana.json)` がない | 行を出さない |
| 2 | シンボリックリンクでない・普通のファイル・持ち主が今の利用者・64 KiB 以下 | 「.asana.json を読めません: <わけ> (シンボリックリンク・普通のファイルでない・持ち主が違う・大きすぎる)」 |
| 3 | `O_RDONLY|O_NOFOLLOW|O_NONBLOCK` で開き、`f.Stat()` が 2 と `os.SameFile` で同じ・普通のファイル。`LimitReader` で 64 KiB + 1 バイトまで読み、超えたら止める | 「.asana.json を読めません: 読む間に変わりました / 大きすぎる」 |
| 4 | 正しい UTF-8 で、JSON のオブジェクト 1 つ (あとに空白のほか何もない)、キーは `project`・`section`・`task` だけ、値はどれも文字列 (`DisallowUnknownFields`) | 「.asana.json を読めません: 形が違います」 |
| 5 | `task` の前後の空白を落として空でない (asagao と同じく、`""` は指定なし) | 行を出さない (タスクの指定がない。`project` だけのときなど) |
| 6 | 空白を落とした `task` が ASCII の数字だけで 1〜32 文字 | 「.asana.json を読めません: task が gid の形ではありません」 |

- 使うのは 6 を通った gid の数字だけ。URL は yugao が `https://app.asana.com/0/0/<gid>` と作る (8 章の 2)。ファイルの中の文字列を URL・本文・画面の文として使わない。わけの文は yugao の決まった文だけ (ファイルの中身を出さない)。
- 読むのは確認の画面を開くたびの 1 回。Asana・ネットワークには出ない。
- 読めないときも確認の画面は開き、承認もできる (行を入れないだけ)。

## 4. 本文への入れ方

確認の画面で見せる本文 (= 承認する本文) は、変更の説明 (`changes.body`) に行を足したもの:

```
<changes.body の末尾の空白を落としたもの>

Asana: https://app.asana.com/0/0/1203455468597469
```

- 説明が空なら `Asana: <URL>` の 1 行だけ。送るときは今までどおり、そのあとに yugao の印 (`<!-- yugao:op=… -->`) が付く (`outbox.WithMarker`)。印は末尾のままなので、送れたか分からないときの照合は変わらない。
- 次のときは足さない (画面の行にわけを出す。`t` は効かない):
  - 説明にもう同じタスクの URL がある: 「本文にもう入っています」。判定は asagao が本文からタスクを拾う形 (1 章の最後) で URL を切り出し、その task の gid がちょうど同じときだけ (`123` は `…/1234` に当たらない)。
  - 足すと本文が `review.MaxDescriptionBytes` (65,000 バイト) を超える: 「本文が長いので入れられません」。
- `changes.body` は書き換えない。行を足すのは、確認の画面の値と、承認の payload の本文だけ。

## 5. 承認に結ぶ

外したかどうかは `D` (draft) と同じ、利用者が確認の画面で選ぶ値として扱う。

- 確認の画面の値 (`PublishPreview`) に `TaskLink` (URL か空) と、行のわけを足す。
- `held`・`failed` から承認し直すとき (`again`) は、前の承認の選びを引き継ぐ (`Draft` と同じ): 前の承認の `TaskLink` が空で今は URL があれば、既定を「外した」(`☐`) にする。前の承認の URL と今の URL が違えば、既定は今の URL を入れた形にして、今と同じく `Changes` に「Asana のタスク」と出す。承認 (`Approve`) には、画面に出した `TaskLink` (外したときは空) を渡す。
- `Approve` は、渡された `TaskLink` が空か、3 章の手順で今読み直した URL とちょうど同じことを確かめる。違えば (画面を開いたあとに `.asana.json` が変わった、など) `ErrChanged` で積まずに画面を出し直す (今の「承認は内容に結ぶ」と同じ)。URL の形 (`https://app.asana.com/0/0/` + 1〜32 桁の数字) も domain の関数でもう一度確かめる。
- `outbox.Fingerprint` に `TaskLink` を足す。`Digest` は、`TaskLink` が空のときは今と同じ並びのまま (今までに積んだ承認の指紋が変わらないよう)、空でないときだけ末尾に足す。`Changes` は違いを「Asana のタスク」と言う。
- `outbox.CreatePayload` に `task_link` を `json:"task_link,omitempty"` で足す。署名 (`SignedMessage`) は payload の JSON ごとなので、`omitempty` で、URL を入れない承認の payload とその署名が今と同じバイトになるようにする (前から積んである承認の指紋も署名も合う)。また、あとから DB で書き足された `task_link` は署名が合わずに `held` になる (今の「承認に署名し、送る前に確かめる」のまま)。
- 送る直前の指紋の作り直しでは、`.asana.json` を読み直さない。`TaskLink` は承認した値 (`approved.TaskLink`) を使う (`Draft` と同じ)。送る本文は `WithMarker(WithTaskLink(c.Body, c.TaskLink), marker)`。

## 6. 画面

確認の画面 (spec `pr-publish` の「確認の画面」) の、題と本文のあいだに 1 行を足す。

```
 ── PR を出す ─────────────────────────────────────────────────────
  題      ログインの画面
  draft   しない (D で切り替え)
  Asana   ☑ https://app.asana.com/0/0/1203455468597469  (t で外す)
          .worktrees/feat-login/.asana.json から
 ── 本文 (全文) ───────────────────────────────────────────────────
   ログインの画面を足した。

   Asana: https://app.asana.com/0/0/1203455468597469
 ─────────────────────────────────────────────────────────────────
  y 承認して送る   e 題と本文を直す   D draft   t Asana   m 生の文字   esc 戻る
```

- `t` を押すと `☐ 外しました (t で戻す)` になり、本文 (全文) から行が消える。既定は入れる。
- `.asana.json` がない・`task` がない・head がどの worktree にも開いていないときは、`Asana` の行を出さない。読めないとき・足さないときは `Asana  .asana.json を読めません: 形が違います` のようにわけだけを出し、`t` は効かない。
- `.worktrees/feat-login` は、worktree の場所をリポジトリの一番上からの相対で `termsafe.Visible` を通して出す (外にあれば最後の要素だけ)。
- `e` で題と本文を直すとき、入力欄に出すのは `changes.body` (行は入れない)。直したあとの画面で、もう一度行が足される。

## 7. テスト

- 読み方 (`internal/gitrepo`): 3 章の表の各行 (head が 2 つの worktree に開いている・rebase の途中、`task` が `""` と前後の空白つき、シンボリックリンク・FIFO・ディレクトリ・ほかの人の持ち物は Unix だけ・64 KiB + 1・壊れた JSON・知らないキー・JSON のあとの余計なもの・`task` が数字でない・33 桁・`task` なし・BOM・NUL)。どれでも確認の画面が開き、URL を作らない。FIFO で待ち続けない。
- worktree: head が `.worktrees/<branch>` に開いているとき、そこの `.asana.json` を読み、TUI を開いた main の worktree の `.asana.json` は読まない。head がどこにも開いていなければ読まない。
- 本文: 末尾の空白を落として 1 行足す。説明が空。同じ gid がもうある (`…/1234` は `123` と別)。65,000 バイトを超える。`changes.body` が変わらない。
- 承認: `t` で外して承認すると偽の GitHub の `createPullRequest` の本文に URL がない。入れて承認すると本文の印の前に `Asana: <URL>` がある。確認の画面を開いたあとに `.asana.json` の gid を変えると `ErrChanged`。承認したあとに `.asana.json` を変えても送る本文は承認した URL のまま。payload の `task_link` を DB で書き換えると `held`。`TaskLink` が空の指紋と payload の署名が今と同じ値になる (前から積んである承認が `held` にならない)。`t` で外して承認し、`held` になったあと承認し直すと、既定が外したままになる。
- 送れたか分からない作成の照合が、URL を入れた本文でも末尾の印で合う。

## 8. 決めること

| # | 決めること | おすすめ | ほかの案 |
|---|---|---|---|
| 1 | URL をいつ・どこに入れるか | **確認の画面で、承認する本文の末尾に `Asana: <URL>` の行で入れる** (`changes.body` は書き換えない)。エージェントが説明を直しても行が消えず、外すかは利用者が承認のときに選ぶ | (a) 本文の先頭に入れる。(b) `start_review` のときに説明へ書き込む (エージェントの `update_description` で消えたり 2 つになったりする)。(c) Markdown のリンク `[Asana のタスク](URL)` にする (asagao は拾えるが、本文を生で読む人に URL が見えにくい) |
| 2 | URL の形 | **`https://app.asana.com/0/0/<gid>`** (gid だけで作れる、昔からの形。asagao が本文から拾える `0/<project>/<task>` の形に合う) | `https://app.asana.com/1/<workspace>/task/<gid>` (新しい形だが workspace の gid が要り、`.asana.json` にない)。`0/<project>/<gid>` (`project` は名前のこともあり、gid のときだけ使えるので分かれ道が増える) |
| 3 | どの `.asana.json` を読むか | **head のブランチを開いている worktree の一番上だけ** (どこにも開いていなければ読まない)。worktree ごとに違うタスクを置ける | TUI を開いた worktree (main) も読む (ほかのタスクの URL が入るおそれ)。asagao と同じく下のフォルダから上へ探す (確認の画面には「今のフォルダ」がない) |
| 4 | 既定で入れるか | **入れる** (Issue の「あれば入れる。承認の画面で外せる」) | 既定は外し、`t` で入れる |
| 5 | 外すキー | **`t`** (確認の画面で空いている。対応の画面の `a` とぶつけない) | `A` |

## 9. 残る確かめ

- 8 章の 2 の URL が、今の Asana で目的のタスクを開くこと。実装のあと、利用者のブラウザで 1 回確かめる (Asana の API は呼ばない)。

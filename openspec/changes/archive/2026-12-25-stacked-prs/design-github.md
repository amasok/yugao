# 設計: GitHub とのやりとり (`stacked-prs`)

GitHub の stacked PR の読み方、REST の client、GitHub の stack の merge、2 枚以上を出す流れ。言葉とデータは [design.md](design.md)。

## 1. GitHub の stacked PR (公式の文書で確かめたこと。2026-12-25)

- 同じリポジトリの 2 つ以上の PR。いちばん下が土台を、上は下の PR のブランチを base にする。fork をまたげない。
- **base を下の head にしただけでは stack にならない。** 作る・足す・外すは REST だけ (GraphQL に mutation は無い)。
- 差分は 1 つ下との差。必要な承認・CI の決まりは、いちばん下の base (土台) のもの。
- merge は下から順。途中の段を merge すると、その段までが入り、上は開いたまま残って土台に付け替わる。方法は merge commit・squash・rebase。
- 土台が先へ進むと、stack は GitHub で積み直す (Rebase stack) まで merge できないことがある。
- **stack の PR は、今までの merge (REST の `PUT …/merge`・GraphQL の `mergePullRequest`) では merge できない。** 非同期の merge を使う。

### 1.1 読む (GraphQL。段 3)

`PullRequest` の読むだけの欄 `stack {number size baseRefName}` と `stackEntry {position}` を、取り込みの問い合わせ (`ReadPR`) と一覧の問い合わせ (`pullFields`) に足す。読んだ値は数と土台の名前だけ使う (重なりは design.md 2.1 の決まりで作る)。merge の準備と送る直前に、段の並びと head を確かめるときは `stack {entries}` を読む (REST の読みは使わない)。

### 1.2 REST (段 8a・9。ヘッダー `X-GitHub-Api-Version: 2026-03-10`)

| 用途 | 呼び出し | 返るもの |
|---|---|---|
| stack を作る | `POST /repos/{o}/{r}/stacks` body `{"pull_requests":[下から順]}` | 201。404・422 (並びが stack にならない) |
| stack に足す | `POST …/stacks/{stack}/add` body `{"pull_requests":[今の上から順]}` | 200。409 (ほかの依頼が書き換え中)・422 |
| stack を読む (作れたかの照合) | `GET /repos/{o}/{r}/stacks?pull_request={n}` | `number`・`base.ref`・`pull_requests[]` (下から順) |
| merge を頼む | `PUT /repos/{o}/{r}/pulls/{n}/merge-async` body `sha`・`merge_method`・`merge_action` | 202 (受け付けた。uuid)・200 (もう merge 済みか、もう merge queue にある。`status` で分かれる)・400 (閉じている・draft)・409 (ほかの依頼が進んでいる。その uuid と中身が返る)・403・404・422 |
| merge の結果 | `GET …/pulls/{n}/merge-async/{uuid}` | `status`: `pending`・`merged` (merge のコミット)・`enqueued`・`failed` (文)。結果は最後の更新から 24 時間で消え、404 になる |

- merge を頼んだ PR までの全部の段が、**まとめて入るか、1 枚も入らない**。受け付けのときは PR の基本の状態だけを見て、ブランチの決まり (承認・CI) は実行のときに見る。破れば `failed`。
- `sha` は頼んだ PR (いちばん上に入れる段) の head。合わなければ取り消される。
- `unstack` (stack から外す) は使わない。

## 2. REST の client (段 8a)

`internal/github` に `rest.go` を足す。今の GraphQL の client と同じ守りを使う。

- 宛先は client の持つホスト (既定 `api.github.com`。テストは `WithEndpoint` と同じ口で偽のサーバーへ)。パスは決まった形だけで、入れるのは検査済みの owner・name・整数・形を確かめた uuid。応答の URL (`url`・`html_url`) はたどらない。
- リダイレクトを拒む・応答の大きさの上限・トークンは今の借り方・エラーを「届いていない / 断られた / 分からない」に分ける、は GraphQL と同じ関数を通す。
- 応答の JSON は、使う欄だけの型に `strictjson` の `BytesNewer` (知らない欄を許す読み方) で読む。GitHub は欄を足すので、知らない欄で失敗させない。文字列 (`base.ref`・失敗の `message`) は termsafe を通し、`clip` で切る。
- [ADR 0103](../../../../docs/design/adr/0103-github-api.md) を書き直す: REST は「GraphQL に無い操作」の上の表のパスだけ。差分・一覧・ふつうの merge は GraphQL のまま。
- 偽の GitHub (`internal/testsupport/fakegithub`) に `stacks.go` を足す: stack の表、上のパス (使わない欄も返す)、GraphQL の `stack`・`stackEntry`、stack の PR への `mergePullRequest` を断ること、merge のあと残りの段の base を土台に変える (head を変える・変えないをテストが選べる)。非同期の merge は、テストが「結果を出す」合図を送るまで `pending` のままにできる (sleep を使わない)。

## 3. GitHub の stack の merge (段 8a・8b)

### 3.1 準備 (`PrepareMerge` を広げる)

見ている段が GitHub の stack にあり、下に開いた段があるとき、まとめて merge の画面にする (いちばん下の 1 枚でも、stack の PR は 3.3 の送り方を使う)。

1. GitHub から stack の段の並びと head を読む。下から見ている段までを「入れる段」の初めの値にする。
2. **入れる段は、全部が自分の PR で、yugao に取り込んである変更に限る** (design.md 6 章)。そうでない段が下にあれば、画面を開かずにわけを言う。多くて 10 枚。
3. 段ごとに、今の merge の準備と同じ確かめをする: 結び付きの署名・head が手元と GitHub で同じ・承認と CI (土台の決まり)・その変更に進んでいる操作が無いこと。そろわない段があれば、その段より上は選べない (わけを段の右に出す)。
4. `J`/`K` で入れる段を減らす・増やすたびに、指紋と片付けの一覧を作り直す (GitHub は読み直さない)。

### 3.2 段をまたぐ操作 (payload・指紋・記録)

今の操作は、変更 1 つ・PR 1 つが前提 (`readOps`・`recordMerged`・`approvalDone`・片付け)。段をまたぐ操作 (この merge と、4 章の `publish_stack`) のために、次を足す。

- **`outbox_layers`** (`op_id`・`change_id`・`position`): 操作がどの変更の話かを持つ。操作の行そのものは、いちばん上に入れる段の変更に付く。`readOps(change)` は、この表を通して、段になっている操作も返す。
  - どの段の変更から見ても「進んでいる操作」になる。終わるまで、その変更の返信・push・別の merge の承認を作れず、変更を閉じられない (今の未完了の操作と同じ扱い)。
  - 承認の署名は操作の行に 1 つ。段の変更から読んだときも、その行の署名を確かめる (段の行だけを足して、ほかの変更を巻き込めないよう、`outbox_layers` の中身は payload の `Layers` と同じであることを読むたびに確かめる)。
- **payload**: `outbox.MergePayload` に欄を足す (無ければ今の 1 枚の merge で、指紋は変わらない)。

  ```go
  Stack  int          `json:"stack,omitempty"`  // GitHub の stack の番号
  Layers []MergeLayer `json:"layers,omitempty"` // 下から順。最後が頼む PR
  type MergeLayer struct {
      Number   int           `json:"number"`
      PRNodeID string        `json:"pr_node_id"`
      Branch   string        `json:"branch"`
      HeadOID  string        `json:"head_oid"`
      ChangeID string        `json:"change_id"`
      Cleanup  *MergeCleanup `json:"cleanup,omitempty"` // 段 8b
  }
  ```

  `MergeDigest` は、`Layers` があるときだけ、stack の番号と段の並び (番号・node id・ブランチ・head・変更・片付け) を足す。
- **記録**: merge できたら、1 つのトランザクションで、段ごとに今の `recordMerged` と同じ記録 (変更を閉じる・merge の証し) を書く。GitHub のブランチを消す操作 (`delete_branch`) と手元の片付けは、段ごとに今の形で 1 つずつ作る (段 8b)。
- **結果待ち**: 操作の状態に `waiting` を足す。頼めて uuid を書いたあとの状態で、`Sending` のように次の送信で取り戻されず、`Pending` のように新しい承認で捨てられない。ユーザーも捨てられない (GitHub の依頼は取り消せないため)。終わるのは、結果を見て `done` か `failed` になったときだけ。ただし、依頼が 404 (24 時間たった) で、PR も読めない (消えた・権限が無い) ときだけは、`x` で捨てられる (変更を閉じられないまま残さないため)。

### 3.3 送る

送信のロック (`LockSend`) は、1 回の読み・1 回の `PUT`・1 回の `GET` の間だけ持ち、待つ間は放す (ほかの変更の送信を止めない)。

1. **もう頼んであるか**: `request_ref` があれば、4 の「結果を見る」から始める。
2. **もう入っているか**: 入れる段を GitHub で読む。全部が merge 済みで、merge された head が承認した oid なら、成功として 5 へ (応答が切れたあとの送り直しは、ここで終わる)。
3. **頼む**: 段の並び・head・開いていること・土台が payload と同じでなければ、送らずに失敗にする (「承認のあとで GitHub が変わりました」)。同じなら `PUT …/pulls/{いちばん上に入れる段}/merge-async` を、`sha` = その段の head、`merge_method` = 選んだ方法、`merge_action` = `direct_merge` で送る。
   - 202: uuid の形を確かめて `request_ref` に書き、状態を `waiting` にする。
   - 200: `status` が `merged` なら 2 と同じ確かめへ。`enqueued` なら「GitHub の merge queue に入っています」と出して `waiting` (取り込みが merge を見つけたら閉じる)。
   - 409: 返った依頼の `expected_head_sha`・`merge_method`・`merge_action` が payload と同じで、`bypass_rules` が false のときだけ、その uuid を引き継ぐ。1 つでも違えば失敗 (「ほかの merge の依頼が進んでいます」)。**決まりを飛ばす依頼を引き継がない。**
   - 400・403・422: 断られた (文を出す)。
4. **結果を見る**: `GET …/merge-async/{uuid}` を、時計に合わせて間を空けて見直す (初めは 1 秒、だんだん延ばして 10 秒まで)。TUI の確認の画面は「GitHub が merge しています…」を出して待つ。2 分たっても `pending` なら、`waiting` のまま画面を閉じ、次の取り込み・次に開いたときに続きを見る。
5. **終わり**: `merged` → 2 と同じ確かめをしてから 3.2 の記録。`failed` → 失敗の文を出し、1 枚も入っていないことを PR の状態で確かめて `failed` にする (段の変更は、また承認を作れる)。

### 3.4 あいまいなとき (自動で照合する)

| 起きたこと | 照合 |
|---|---|
| `PUT` の応答が切れた・uuid を書く前に落ちた | 送り直しは 3.3 の 2 から。もう入っていれば成功。まだなら 3 の `PUT` が 409 で同じ依頼の uuid を返す |
| 結果を見る途中で落ちた・閉じた | `request_ref` の uuid で `GET` を続ける |
| `GET` が 404 (24 時間たった) | 入れる段の PR を読む。全部 merge 済みなら成功、全部開いていれば失敗。混ざっていたら、merge 済みの段だけ閉じ、残りは「入っていません」と知らせる (まとめての約束からは起きないはずだが、決め付けない) |
| merge 済みなのに、ある段の merge された head が承認した head と違う | 変更は閉じるが、片付けはしない。「承認した `1a2b3c4` ではなく `9f8e7d6` が入りました」と、消えない知らせで出す。`sha` がいちばん上の段しか縛らないための守り (design.md 10 章) |

どの場合も、確かめられなければ `waiting` のまま残し、次に確かめ直す。ユーザーに「入りましたか」と聞かない。

本物の GitHub で確かめた答えの形 (2026-12-25。merge queue は試していない):

- 頼む `PUT`: 202 `{"status":"pending","details":{"message","uuid","merge_method","merge_action","expected_head_sha","bypass_rules":false}}`。進んでいる間の 2 回目は、方法が違っても 409 で、本文は同じ形 (先の依頼の uuid と設定)。
- head が違う: 400 `{"status":"failed","details":{"message":"Pull request head branch was modified."}}`。わけは上の `message` ではなく `details.message` に入る。
- 済んだあとの `PUT` と結果の `GET`: 200 `{"status":"merged","details":{"message","sha"}}` (uuid は無い)。
- merge 済みの段は stack の `entries` に残る (`MERGED`、`position` も base もそのまま)。残った上の段は、base が土台に変わり、**head も GitHub が積み直した新しいコミットになる** (手元のブランチとは分かれるので、`b` の画面のコマンドで載せ直す)。merge 済みの段が下にある stack の、残った 1 枚の merge も通る。2 枚で 10 秒ほど。

GitHub に届いているのに、結果も PR も 24 時間読めないままなら、操作を `held` にして捨てられるようにする (`Result.unread_since`。つながらない間は数えず、1 度でも読めたら数え直す)。もう 1 度承認する画面は GitHub を読めなければ開かないので、進み具合が分からないうちに頼み直すことはない。

### 3.5 片付けと、merge のあと (段 8b)

- 片付けは段ごと。今の順 (GitHub のブランチ → base の早送り → worktree → ローカルのブランチ) を、下の段から行う。全部の段が merge できてから始め、片付けの失敗は merge を戻さない。
- いちばん上に入れた段の GitHub のブランチは、残った段の base が土台に付け替わるまで「ほかの PR が使っている」(`KeptOtherPR`) で消せない。付け替わったことを取り込みで見てから、もう一度だけ試す。消せなければ「残しました」と出す。
- 残った段は、次の取り込みが base の違いを見つけ、一覧と概要に `⚠ base が main に変わった ・ b` を出す (design-base.md)。merge の結果の行に「残り 1 枚: #368」を 1 行足す。
- merge 済みの段は、今と同じく 24 時間だけ薄く残る。

## 4. 2 枚以上を出す (段 9)

`P` を押した段の下に、PR を出していない自分の段があるとき。下から順に、見ている段までを出す (上の段は出さない)。多くて 10 枚。

### 4.1 準備

今の PR を出す準備 (`approvalLocal.current`) は、base の追跡の参照 (GitHub にあるブランチ) を必ず求める。下の段がまだ GitHub に無いので、**「下の段が同じ承認で先に出る」段**のための読み方を足す。

| | いちばん下に出す段 | その上の段 |
|---|---|---|
| base | 今のまま (GitHub にあるブランチ) | 下の段の head のブランチ (手元) |
| `base_oid` | 今のまま (追跡の参照の oid) | **下の段の、承認する `head_oid`** |
| GitHub の base の確かめ (`githubBase`) | 今のまま | 準備ではしない (まだ無い)。送るときに確かめる (4.3) |

- 下が変わっている (`Stale`) 段があれば、出す前に積み直しを案内して断る (上の段の `under_oid` が下の段の `head_oid` と同じであること)。
- 「GitHub の stack にする」は初めから入っている。いちばん下に出す段の下が、もう GitHub の stack のいちばん上なら「足す」、stack でない自分の PR なら、その PR も入れて「作る」(カンプの「#364 と合わせて 3 枚」)。下がほかの人の PR のときは、stack にする選びを外して出し、わけを 1 行で言う。
- 確認の画面は、左に出す順、右に選んだ段の中身 (今の PR を出す画面と同じ欄)。**全部の段を開いて見るまで `y` は承認しない**: 見ていない段があるとき `y` を押すと、その段へ移って「② をまだ見ていません」と言う。見た印は画面の中だけで持ち、段の中身が変われば消える。

### 4.2 操作と指紋

操作は 1 つ (`publish_stack`。承認の種類も同じ名前)。いちばん上に出す段の変更に付き、`outbox_layers` に全部の段を書く (3.2 と同じ仕組み)。

- payload: 段ごとの、今の PR を出す payload (`CreatePayload` と push・依頼の材料) を下から順に + stack にするか + 足す先の stack の番号 (作るなら 0) + 一緒に stack にする既にある PR の番号。
- 指紋: payload の全部を、決まった順で。どの段の中身が変わっても、承認は外れる (`Held`)。
- 1 枚だけ出すときは、今の `publish_pr` のまま (指紋も変わらない)。

### 4.3 送る・途中の失敗

操作 1 つの中を、下から順に進む。どの手順も「もう済んでいるか」を GitHub で確かめてから行うので、**途中まで進んだ操作を初めから送り直しても、同じことを 2 回しない**。進み具合は別に持たない。

1. 段ごとに: (a) GitHub に、yugao の印を持つ開いた PR がこの head にもうあるか → あれば次の段へ。(b) 上の段なら、GitHub の下のブランチが、承認した下の `head_oid` であることを読む (違えば止める)。(c) push (今の確かめと、動くフックの照合)。(d) PR を作る (今の照合)。(e) 依頼。できたら、その段の変更に PR を結ぶ (今の `finishCreate` と同じ記録)。
2. **途中で失敗したら、そこで止める** (操作は 1 つなので、上の段へ進まない)。出せた PR は残す。操作は「失敗」か「送り直せる」で残り、`P` か承認待ちの一覧から続きを送れる。中身が変わっていなければ、承認し直さない。
3. 全部の PR ができたら stack: `GET …/stacks?pull_request=<いちばん下>` で、もう並びどおりの stack があれば済み。無ければ `POST …/stacks` か `…/add` (番号は、1 で結んだ PR のもの)。409 は間を空けて 1 回だけ送り直す。
4. stack だけ断られた (404・422)・あいまい: PR は残り、操作は「stack にする所だけ残っています」の失敗で残る。もう一度送るか、捨てる (`x`) と、つないだだけの重なり (点線) のままになる。

`s` で外したときは、3 と 4 を行わない。

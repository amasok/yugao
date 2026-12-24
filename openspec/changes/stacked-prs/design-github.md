# 設計: GitHub とのやりとり (`stacked-prs`)

GitHub の stacked PR の読み方、REST の client、正式な stack の merge、2 枚以上を出す流れ。言葉とデータは [design.md](design.md)。

## 1. GitHub の stacked PR (公式の文書で確かめたこと。2026-12-25)

- 同じリポジトリの 2 つ以上の PR。いちばん下が土台を、上は下の PR のブランチを base にする。fork をまたげない。
- **base を下の head にしただけでは stack にならない。** 作る・足す・外すは REST だけ (GraphQL に mutation は無い)。
- 差分は 1 つ下との差。必要な承認・CI の決まりは、いちばん下の base (土台) のもの。
- merge は下から順。途中の段を merge すると、その段までが入り、上は開いたまま残って土台に付け替わる (残りのブランチは GitHub が積み直す)。方法は merge commit・squash・rebase。
- **stack の PR は、今までの merge (REST の `PUT …/merge`・GraphQL の `mergePullRequest`) では merge できない。** 非同期の merge を使う。

### 1.1 読む (GraphQL。段 3)

`PullRequest` に、読むだけの `stack` と `stackEntry` がある。取り込みの問い合わせ (`ReadPR`) と一覧の問い合わせ (自分の PR・ほかの人の PR) に、stack の番号・枚数・土台と、PR の位置を足す。欄の名前は実装の初めに公式の schema で確かめる (design.md 10 章)。REST の PR にも `stack {id, number, size, position, base {ref, sha}}` がある。

読んだ値は数と土台の名前だけ使う。stack のほかの PR の一覧は読まない (重なりは design.md 2.1 の決まりで作る)。

### 1.2 REST (段 8・9。ヘッダー `X-GitHub-Api-Version: 2026-03-10`)

| 用途 | 呼び出し | 返るもの |
|---|---|---|
| stack を読む | `GET /repos/{o}/{r}/stacks?pull_request={n}`・`GET …/stacks/{stack}` | `number`・`base.ref`・`open`・`pull_requests[]` (`number`・`state`・`merged_at`・`head.ref`・`head.sha`)。下から順 |
| stack を作る | `POST /repos/{o}/{r}/stacks` body `{"pull_requests":[下から順]}` | 201。404・422 (並びが stack にならない) |
| stack に足す | `POST …/stacks/{stack}/add` body `{"pull_requests":[今の上から順]}` | 200。409 (ほかの依頼が書き換え中)・422 |
| merge を頼む | `PUT /repos/{o}/{r}/pulls/{n}/merge-async` body `sha`・`merge_method`・`merge_action` | 202 (受け付けた。uuid)・200 (もう merge 済み)・400 (閉じている・draft)・409 (ほかの依頼が進んでいる。その uuid と中身が返る)・403・404・422 |
| merge の結果 | `GET …/pulls/{n}/merge-async/{uuid}` | `status`: `pending`・`merged` (merge のコミット)・`enqueued`・`failed` (文)。結果は最後の更新から 24 時間で消え、404 になる |

- merge を頼んだ PR までの全部の段が、**まとめて入るか、1 枚も入らない**。受け付けのときは PR の基本の状態だけを見て、ブランチの決まり (承認・CI) は実行のときに見る。破れば `failed`。
- `sha` は頼んだ PR (いちばん上に入れる段) の head。合わなければ取り消される。
- `unstack` (stack から外す) は使わない (proposal の「やらないこと」)。

## 2. REST の client (段 8)

`internal/github` に `rest.go` を足す。今の GraphQL の client と同じ守りを使う。

- 宛先は client の持つホスト (既定 `api.github.com`。テストは `WithEndpoint` と同じ口で偽のサーバーへ)。パスは決まった形だけで、入れるのは検査済みの owner・name・整数・形を確かめた uuid。応答の URL (`url`・`html_url`) はたどらない。
- リダイレクトを拒む・応答の大きさの上限・トークンは今の借り方・エラーを「届いていない / 断られた / 分からない」に分ける、は GraphQL と同じ関数を通す。
- 応答の JSON は `strictjson` で、使う欄だけの型に読む。文字列 (`base.ref`・`head.ref`・失敗の `message`) は termsafe を通し、`clip` で切る。
- [ADR 0103](../../../docs/design/adr/0103-github-api.md) を書き直す: REST は「GraphQL に無い操作」の上の表のパスだけ。差分・一覧・ふつうの merge は GraphQL のまま。
- 偽の GitHub (`internal/testsupport/fakegithub`) に `stacks.go` を足す: stack の表、上の 5 つのパス、GraphQL の `stack`・`stackEntry`、stack の PR への `mergePullRequest` を断ること、merge のあと残りの段の base を土台に変える (head を変える・変えないをテストが選べる)。非同期の merge は、テストが「結果を出す」合図を送るまで `pending` のままにできる (sleep を使わない)。

## 3. 正式な stack の merge (段 8)

### 3.1 準備 (`PrepareMerge` を広げる)

見ている段が GitHub の stack にあり、下に開いた段があるとき、まとめて merge の画面にする (1 枚目なら今の画面のまま、ただし送り方は 3.3)。

1. GitHub から stack を読む (REST)。下から見ている段までを「入れる段」の初めの値にする。
2. 段ごとに、今の merge の準備と同じ確かめをする: 手元の変更の結び付き・head が GitHub と同じ・承認と CI (土台の決まり)。そろわない段があれば、その段より上は選べない (わけを段の右に出す)。
3. 入れる段のうち、yugao に変更の無い段 (取り込んでいない PR) があってもよい。片付け (worktree・ブランチ) は、変更のある段だけ。
4. `J`/`K` で入れる段を減らす・増やすたびに、指紋と片付けの一覧を作り直す (GitHub は読み直さない)。

### 3.2 payload と指紋

`outbox.MergePayload` に欄を足す (無ければ今の 1 枚の merge で、指紋は変わらない)。

```go
Stack  int          `json:"stack,omitempty"`  // GitHub の stack の番号
Layers []MergeLayer `json:"layers,omitempty"` // 下から順。最後が頼む PR
type MergeLayer struct {
    Number   int    `json:"number"`
    PRNodeID string `json:"pr_node_id"`
    Branch   string `json:"branch"`
    HeadOID  string `json:"head_oid"`
    ChangeID string `json:"change_id,omitempty"` // 片付けと、閉じる変更
}
```

`MergeDigest` は、`Layers` があるときだけ、stack の番号と段の並び (番号・node id・ブランチ・head) を足す。片付けは段ごとに持つ (今の `MergeCleanup` を段の数だけ)。操作は 1 つで、いちばん上に入れる段の変更に付く。ほかの段の変更からは、同じ操作が「下からまとめて merge」として見える (承認待ちの一覧では 1 行)。

### 3.3 送る

1. GitHub の stack を読み直す。入れる段の並び・head・開いていること・土台が payload と同じでなければ、送らずに失敗にする (「承認のあとで GitHub が変わりました」。承認を作り直す)。
2. `PUT …/pulls/{いちばん上に入れる段}/merge-async` を、`sha` = その段の head、`merge_method` = 選んだ方法、`merge_action` = `direct_merge` で送る。
3. 202: uuid を `operations.request_ref` に書いてから、結果を見にいく。200: もう入っている (5 へ)。409: 返った依頼の head と方法が payload と同じならその uuid を引き継ぎ、違えば失敗 (「ほかの merge の依頼が進んでいます」)。400・403・422: 断られた (文を出す)。
4. 結果を見る: `GET …/merge-async/{uuid}` を、時計に合わせて間を空けて見直す (初めは 1 秒、だんだん延ばして 10 秒まで)。TUI の確認の画面は「GitHub が merge しています…」を出して待つ。2 分たっても `pending` なら、操作を「結果待ち」のまま残して画面を閉じ、次の取り込み・次に開いたときに続きを見る。
5. `merged`: 段ごとに PR を読み、merge 済みであることを確かめてから、変更を閉じ、片付けを今と同じ順で行う (片付けの失敗は merge を戻さない)。`failed`: 失敗の文を出し、1 枚も入っていないことを PR の状態で確かめる。`enqueued`: merge queue に入った。扱わないので「GitHub のキューに入りました。入ったら取り込みで閉じます」と出し、取り込みに任せる。

### 3.4 あいまいなとき (自動で照合する)

| 起きたこと | 照合 |
|---|---|
| `PUT` の応答が切れた (頼めたか分からない) | もう一度 `PUT` する。頼めていれば 409 で同じ uuid が返り、入っていれば 200 が返る |
| uuid を書く前に落ちた | 同じ (次の送り直しで 409 か 200) |
| 結果を見る途中で落ちた・閉じた | `request_ref` の uuid で `GET` を続ける |
| `GET` が 404 (24 時間たった) | 入れる段の PR を読む。全部 merge 済みなら成功、全部開いていれば失敗。混ざっていたら、merge 済みの段だけ閉じ、残りは「入っていません」と知らせる (まとめての約束からは起きないはずだが、決め付けない) |
| `merged` なのに、ある段の merge された head が承認した head と違う | 変更は閉じるが、片付けはしない。「承認した `1a2b3c4` ではなく `9f8e7d6` が入りました」と、消えない知らせで出す。`sha` がいちばん上の段しか縛らないための守り (design.md 10 章) |

どの場合も、確かめられなければ「結果待ち」のまま残し、次に確かめ直す。ユーザーに「入りましたか」と聞かない。

### 3.5 merge のあと

- 残った段は GitHub が土台に付け替える。次の取り込みが `remote_base` を見つけ、一覧と概要に `⚠ base が main に変わった ・ b` を出す (design.md 4 章)。merge の結果の行に「残り 1 枚: #368」を 1 行足す。
- merge 済みの段は、今と同じく 24 時間だけ薄く残る。

## 4. 2 枚以上を出す (段 9)

`P` を押した段の下に、PR を出していない自分の段があるとき。下から順に、見ている段までを出す (上の段は出さない)。

### 4.1 準備

- 段ごとに、今の PR を出す準備 (`Prepare`) をそのまま行う。上の段の base は下の段の head のブランチで、`base_oid` は下の段の `head_oid`。下が変わっている (`Stale`) 段があれば、出す前に積み直しを案内して断る。
- 「GitHub の stack にする」は初めから入っている。いちばん下に出す段の下が、もう GitHub の stack のいちばん上なら「足す」、stack でない PR なら、その PR も入れて「作る」(カンプの「#364 と合わせて 3 枚」)。下の PR がほかの人のものでも作れるかは GitHub が決める (断られたら 4.3)。
- 確認の画面は、左に出す順、右に選んだ段の中身 (今の PR を出す画面と同じ欄)。`j`/`k` で段を選ぶ。**全部の段を開いて見るまで `y` は承認しない**: 見ていない段があるとき `y` を押すと、その段へ移って「② をまだ見ていません」と言う。見た印は画面の中だけで持ち、段の中身 (指紋) が変われば消える。

### 4.2 操作と指紋

- 段ごとに、今の `create_pr` の操作を 1 つずつ作る (payload も指紋も今のまま)。
- stack にするなら、操作 `stack_prs` を 1 つ足す。payload: owner・name・足す先の stack の番号 (作るなら 0)・既にある PR の番号・**これから出す段の head のブランチ (下から順)**。PR の番号は承認のときにまだ無いので、ブランチで持ち、送るときに番号へ引き当てる。
- 承認は 1 回: 承認の組 (`approval-groups`) と同じまとめ方で、操作の指紋を下から順に並べたものに署名する。組の 1 つでも中身が変われば、全部の承認が外れる。

### 4.3 送る・途中の失敗

1. 下から順に、push と PR の作成 (今の送り方と照合。同じ head の開いた PR を印で確かめるので、やり直しても 2 つ作らない)。
2. 上の段を送る前に、下の段の PR が開いていて head が承認した oid であることを読む。
3. 全部できたら `stack_prs`: ブランチを今できた PR の番号に引き当て (その PR が yugao の印を持つことを確かめる)、`POST …/stacks` か `…/add`。
4. **途中で失敗したら、そこで止める。** 出せた PR は残す (消さない)。残りの操作は承認済みのまま保留になり、`P` か承認待ちの一覧から続きを送れる (もう一度見て承認し直すのは、中身が変わったときだけ)。
5. `stack_prs` が断られた (404・422)・あいまい: `GET …/stacks?pull_request=<いちばん下>` で、もう並びどおりの stack があれば成功。無ければ失敗として残し、PR はつないだだけの重なりとして見える (点線)。もう一度送れる。409 は間を空けて 1 回だけ送り直す。

`s` で外したときは `stack_prs` を作らない。

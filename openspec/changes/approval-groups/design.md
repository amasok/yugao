# 設計: 承認の組と理由 (Issue #213)

画面のモック (TUI・web・CLI) と入り口ごとの操作は design-ui.md に分ける。この文書は、決めたこと・今の仕組み・データ・組の作り方・理由・外す・まとめての承認・読む口・安全・段階・受け入れ条件を書く。決めることは、asagao #294 (`approval-edit-batch`) に答えがあるものはそれにそろえ、無いものは推し案で決めた (1 章の表の「出どころ」)。

## 1. 決めたこと

| 問い | 決めたこと | 理由 (出どころ) |
|---|---|---|
| 組の表し方 | **1 回の呼び出しで組を作る** (MCP `group_approvals`・CLI `yugao approval group --file -`)。`items: [{change, kind, group?}]` は 1〜10 件、1 つのリポジトリ (1 つの store) の中。答えは組の id `grp_…` (Issue の合意 1-A) | 閉じ忘れが起きず、作りかけの組が人に見えず、ほかのプロセスの承認が混ざらない。asagao の `write_batch` と同じ形 |
| 組と画面の結び付き | 各件を、作ったときの**画面の指紋** (4.2) に結ぶ。あとで指紋が変わった画面は組から外れて単独で出る (「中身が変わった」) | `propose_review` の案が head に結ばれるのと同じ。エージェントが組を作ったあとに中身を変えて、組のまま承認させることを防ぐ |
| 一部を外す | 承認の前に、人が件を**外せる・戻せる** (TUI と web だけ)。外した件は単独の承認待ちに戻る。承認は残りをまとめて 1 回 (合意 2-B) | yugao の画面は変更ごとに別で、互いを指さない。1 つ外しても残りは壊れない |
| 外せない組 | 各件に任意の `group` (1〜64 文字の英数字と `-` `_` `.`)。同じ `group` の件は一緒に外れ、一緒に戻る (asagao にそろえた変更) | 一緒でないと意味がない承認 (同じ依頼の 2 つの返事など) を守る |
| まとめての承認 | 残りの件を **1 つの store の Tx** で全部承認するか、何も承認しない (7 章)。送るのは今のまま変更ごと | 組の承認が途中で半分だけ入ることがない |
| 送る途中の失敗 | **今のまま** 変更ごと。送れなかった件は `failed`・`held` で残り、人が承認し直すか捨てる。組の見出しに「送った 1/2」(合意 3-A) | GitHub に送ったものは取り消せない。別の変更を止めても得がない |
| 理由 | 組に 1 つ、任意。**500 文字・20 行まで**、超えたら断る (切らない)。C0 (改行・タブを除く)・DEL・C1・正しくない UTF-8 は断る。作ったあとは変えない (asagao にそろえた変更) | hub が同じ文を asagao と yugao に渡せる |
| 理由を出す所 | TUI・web の確認の画面と組の画面 (全文)、TUI・web の一覧 (1 行目だけ、120 文字まで)、`approval show`・`get_approval` (全文)。`approval list --json`・`list_approvals` には `has_rationale` だけ。出来事・承認の記録・GitHub には出さない | 「events は文を持たない」という今の決まりのまま。asagao と同じ (一覧は `has_rationale`、画面と show は `rationale`) |
| 人の操作の入り口 | 外す・戻す・承認する・捨てるは TUI と web だけ。MCP・CLI は作るのと読むだけ | 承認の道は人の入り口だけ (ADR 0101)。CLI はエージェントが動かせる |
| TUI の外すキー | 組の画面で `x` 外す・`u` 戻す・`d` 組を捨てる (asagao と同じ)、`y` まとめて承認 (yugao の確認の画面の承認のキー。asagao の `a` と違えた)。Ctrl+s は使わない (herdr の prefix) | ダッシュボードの 4 の `x` (案を捨てる) と混ざらないよう、組の操作は組の画面の中だけにする |
| 組に入った画面の単独の承認 | 組の件が `waiting` の間は、その画面を単独で承認できない (「組 grp_… の中です。組の画面から承認するか、`x` で外してから承認してください」)。外した件・中身が変わった件・承認したあと (失敗の承認し直し) は単独で承認できる | asagao では、まとめの件は 1 つの承認で、外さないと別に承認できない。それにそろえる。外せない組 (`group`) の仲間だけが先に送られることもない |
| 組を捨てる | 組を閉じ、承認していない件の**エージェントの案** (`edit_pr`・`link_pr` の案、`review_pr` の種類と送り方の案) も捨てる。`publish_pr`・`respond_pr`・`merge_pr` は案が無いので単独の承認待ちに戻る。下書きは捨てない (6 章) | asagao の「捨てる」は積んだ書き込みを消す。yugao の承認待ちは画面で、消せるエージェントのものは案だけなので、それにいちばん近い形 (asagao に無い部分。推し案で決めた) |
| 一覧の JSON の版 | 版 2 のまま欄を足す (`omitempty`) | 消す・名前を変える欄が無い。asagao も一覧に `has_rationale` を足しただけ |
| 理由の欄の名前 | 引数は `reason`、出す欄は `rationale`・`has_rationale` | asagao と同じ名前。hub が 2 つを同じ読み方で並べられる |

## 2. 今の仕組み (調べたこと)

- **承認待ちは、積んだ行ではなく画面**。`approval list` の件は、変更の状態から決まる確認の画面 (`publish_pr`・`respond_pr`・`merge_pr`・`review_pr`・`edit_pr`・`link_pr`、`readmodel.Screen*`) で、`app.approvalItems` が store だけで判じる (`checked_git: false`)。エージェントは下書き・案を置くだけで、承認の行は人が承認したときに初めて `queue` が書く (`approval_core.go`)。
- **画面の指紋**: `Publish.ApprovalDigests` が、画面の値で `approvalPlan.build` を作り、`readmodel.ApprovalFingerprint(ops)` (各操作の `[seq, kind, digest]` の SHA-256) を出す。web の画面はこれに結ばれ、`ApproveVerified` が同じものを作り直して比べる。`seq` は承認の中の番号 (1, 2, 3)、`digest` は送る中身で、書き手・時刻を含まない。
- **web のまとめての承認**: 選んだ画面をリポジトリごとの部分にして 1 回の passkey で確かめ、画面ごとに `ApproveVerified` (画面ごとに 1 つの Tx)。
- **TUI**: ダッシュボードの 4 承認待ち (`dash_approvals.go`・`dash_results.go`) に頼みごとの段と結果の行、その下に `approval list` の承認待ちの行。`S` で変更の確認の画面 (`sendall.go` など) を開き、`y` で承認する。
- **理由**: 今は `propose_review` の `reason` (1,024 バイト、`review.MaxProposalReason`) だけ。
- **store は 1 リポジトリに 1 つ**。最後のマイグレーションは 22 (`change_refs`)。読んだ TEXT はすべて `termsafe.String` を通る (向きを変える文字・見えない文字は消える)。

## 3. データ (マイグレーション 23)

```sql
CREATE TABLE approval_groups (
  id           TEXT PRIMARY KEY CHECK (length(id) = 24 AND substr(id,1,4) = 'grp_'
                 AND substr(id,5) NOT GLOB '*[^a-z2-7]*'),
  reason       TEXT CHECK (reason IS NULL OR length(reason) BETWEEN 1 AND 6000),
  created_by   TEXT NOT NULL CHECK (length(created_by) BETWEEN 1 AND 128),
  created_at   TEXT NOT NULL,
  discarded_at TEXT,
  discarded_by TEXT CHECK (discarded_by IS NULL OR discarded_by IN ('user:tui','user:web'))
) WITHOUT ROWID;
CREATE TABLE approval_group_items (
  group_id     TEXT NOT NULL REFERENCES approval_groups(id),
  n            INTEGER NOT NULL CHECK (n BETWEEN 1 AND 10),
  change_id    TEXT NOT NULL REFERENCES changes(id),
  kind         TEXT NOT NULL CHECK (kind IN ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  fingerprint  TEXT NOT NULL CHECK (length(fingerprint) = 64 AND fingerprint NOT GLOB '*[^0-9a-f]*'),
  head_oid     TEXT NOT NULL,
  label        TEXT CHECK (label IS NULL OR (length(label) BETWEEN 1 AND 64 AND label NOT GLOB '*[^A-Za-z0-9._-]*')),
  excluded_at  TEXT,
  excluded_by  TEXT CHECK (excluded_by IS NULL OR excluded_by IN ('user:tui','user:web')),
  approved_at  TEXT,
  approval_id  TEXT,
  PRIMARY KEY (group_id, n),
  UNIQUE (group_id, change_id, kind)
) WITHOUT ROWID;
```

- `reason` は確かめたあとの**見える形** (5 章) で書く。500 文字の各字が `⟨U+E0041⟩` (9 字) になっても収まる上限にする。
- `head_oid` は作ったときの変更の head。一覧 (store だけ) が「中身が変わった」を安く判じるため (8.1)。
- `approved_at`・`approval_id` は、この件の画面が承認されたとき (組のまとめての承認でも、画面を単独で開いた承認でも) に `approvalCore` が書く (7.3)。`link_pr` は outbox の行を持たないので `approval_id` は NULL で、`approved_at` だけ。
- 片付け: 組を作る Tx で、作って 30 日を過ぎた組 (と件) を消す。1 つの store の組は 200 まで (超えたら断る)。
- 読むだけの `ReadOnly` (`approval list`・TUI の横断) は、表が無い版の store では組が無いものとして読む (`approvalColumns` に足し、無ければ空)。

## 4. 組を作る (`group_approvals`・`yugao approval group`)

### 4.1 引数

```json
{
  "items": [
    {"change": "chg_ab12", "kind": "respond_pr", "group": "req-7"},
    {"change": "chg_cd34", "kind": "respond_pr", "group": "req-7"},
    {"change": "chg_ef56", "kind": "edit_pr"}
  ],
  "reason": "依頼 #7 の 2 つの返事です。どちらもテストの指摘への答えなので、一緒に送ってください。"
}
```

- `change`: `get_approval` の `change` と同じ読み方 (変更の id か、その引き方)。MCP の `repo` があれば、そのリポジトリの中。
- `kind`: 画面の種類 6 つのどれか。
- `group`: 任意。`^[A-Za-z0-9._-]{1,64}$`。
- `reason`: 任意。5 章。前後の空白を落とし、空なら無いのと同じ。
- 件は 1〜10。同じ `(change, kind)` を 2 回は断る (引き方の違いも、引いたあとの id で比べる)。
- CLI: `yugao approval group --file <path|->`。中身は同じ JSON、64 KiB まで (読む前に `io.LimitReader`、パスは `safefile.Read`: 通常のファイル・シンボリックリンクを追わない)。`--json` で MCP と同じ答え。書き手は `agent:cli`。

### 4.2 確かめと書き方

1. 引数の形 (件の数・`kind`・`group`・理由) を確かめる。誤りは `InputError` で、欄の名前は `items[2].kind` のように何件目かを言う。誤りの文に理由の中身を写さない (何文字目の何、だけ)。
2. 各件について、`approval show` と同じ読み (`ApprovalShow` の画面の作り方。store と git、GitHub に触れない) で画面を作る。画面が無い・開かない (`why_not` がある) 件があれば、何件目とそのわけ (`why_not` の文) を返し、何も書かない。
3. 各件の**画面の指紋**を、画面の既定の値 (`ApproveInputOf` と同じ、人の選びが無い値) で `Publish.ScreenFingerprint(ctx, id, kind)` が出す (`ApprovalDigests` と同じ計算で、書き手の確かめはしない。読むだけ)。
4. 1 つの書き込みの Tx で: 同じ `(change, kind)` が、ほかの捨てていない組で、外しておらず、承認しておらず、指紋が同じ件として入っていれば断る (`ErrInGroup`、その組の id を言う)。そうでなければ組と件を書く。2〜3 と 4 の間に中身が変わっても、書いた指紋は古いほうで、その件は「中身が変わった」として組から外れて出るだけ (安全な向き)。
5. 書き込みの回数に数える (MCP の 1 時間 600 回)。出来事は書かない。

### 4.3 答え

```json
{
  "group_id": "grp_k3m9q2x7a4b5c6d7e8f9",
  "items": [
    {"n": 1, "change_id": "chg_ab12", "kind": "respond_pr", "group": "req-7", "web_path": "/c/acme/app/chg_ab12"},
    {"n": 2, "change_id": "chg_cd34", "kind": "respond_pr", "group": "req-7", "web_path": "/c/acme/app/chg_cd34"},
    {"n": 3, "change_id": "chg_ef56", "kind": "edit_pr", "web_path": "/c/acme/app/chg_ef56"}
  ],
  "reason_kept": true,
  "next_action": "人が TUI のダッシュボード (4 承認待ち) か yugao web で組を見て承認します。open_approval_page で web に開けます。"
}
```

## 5. 理由

- **役目**: 「この承認をしてほしい理由」だけ。計画そのものの承認の役目は持たない。道具の説明・agent の案内・画面の枠の見出しでそう書く。
- **上限**: 500 文字 (rune) かつ 20 行 (`\n`・U+2028・U+2029 の数 + 1)。先にバイトで見る (`len(s) > 4*500` ならすぐ断る)。超えたら断り、切らない。
- **断る文字**: 正しくない UTF-8、C0 (`\n` とタブを除く。`\r` も断る)、DEL、C1 (U+0080〜U+009F)。断りの文は「何文字目に U+001B」の形。
- **残す文字**: 双方向の書式文字・見えない文字・タグ文字・異体字セレクタは、正しい文に要ることがあるので断らず、**書く前に見える形にする**: 各行を `termsafe.Visible` に通し (`⟨U+202E⟩`)、U+2028・U+2029 は `\n` にしてから書く。store の driver は読むときに見えない文字を消すので、見える形で書かないと画面で気づけない。絵文字の直後の U+FE0F 1 つは `Visible` が残す (今のまま)。
- **出すとき**: 行ごとに頭に `│ ` を付け、書き手の名前の付いた枠に入れる (design-ui.md 1.3)。理由に「yugao が確かめました」「指紋 …」のような行を書いても、画面の行に見えない。一覧には 1 行目だけ (`textfit.OneLine` のあと 120 文字まで)。
- **変えられない**: 書く口は組を作るときだけ。人も変えない。

## 6. 外す・戻す・捨てる

- **外す** (`Groups.Exclude(ctx, by, groupID, n)`、`actor.OpExcludeGroupItem`: `user:tui`・`user:web` だけ): 件 n と、同じ `label` の件をすべて外す (`excluded_at`・`excluded_by`)。承認した件は外せない。
- **戻す** (`Groups.Restore`、同じ op): 件 n と同じ `label` の件を戻す。戻した件の指紋が今と違えば「中身が変わった」のまま (承認には入らない)。
- **捨てる** (`Groups.Discard`、`actor.OpDiscardGroup`: 人だけ): 組に `discarded_at` を書き、承認していない件の**エージェントの案**を捨てる: `edit_pr` は `Review.DiscardEdit`、`link_pr` は `Sync.DiscardLinkProposal`、`review_pr` は `Review.DiscardReviewProposal` (レビューの種類と送り方の案だけ。下書きは残す)。`publish_pr`・`respond_pr`・`merge_pr` は案を持たないので、単独の承認待ちに戻るだけ。全部を 1 つの Tx で行う。確かめの画面に、捨てる案と単独に戻る件を並べてから行う (1 章の表)。
- 外す・戻す・捨てるは web の承認の challenge を捨てる (組の中身が変わるため)。

## 7. まとめての承認と送信

### 7.1 承認する件

組の画面を開くたびに、各件の画面を作り直し、件の状態を決める: `waiting` (開く・指紋が同じ・外していない)、`excluded`、`changed` (指紋が違う)、`blocked` (画面が開かない)、`approved` 以降 (7.3)、`gone` (画面が無くなった。変更を閉じたなど)。

まとめての承認に入れるのは `waiting` だけ。`changed`・`blocked` の件と同じ `label` の `waiting` の件も入れない (外したのと同じ扱い。画面に「一緒の件が変わったので入れません」と出す)。入れる件が 0 なら承認しない。

### 7.2 1 つの Tx で承認する

`approvalCore.queueGroup(ctx, by, groupID, plans []groupPlan) ([]outbox.Op, error)`: `queue` と同じことを、件ごとに 1 つの `store.Update` の中で行う。

1. Tx の中で組と件を読み直し、どの件も `waiting` のまま (外していない・承認していない・組を捨てていない) かを確かめる。
2. 件ごとに: 既定の値で build した指紋が件の指紋と同じか (違えば `ErrGroupChanged` で件の番号を言う)。画面の値 (web の選び) で build し、`queue` と同じく前の未完の操作を捨て・下書きを決め・署名して入れる。`link_pr` は今の `link_approve.go` の承認を同じ Tx で行う。
3. 件に `approved_at`・`approval_id` を書く。
4. どこかで断られたら Tx ごと戻り、何も承認しない。答えは何件目がなぜ、の 1 つ。

TUI は既定の値で承認する (選びを変えたいときは、件を `enter` で開いて画面で選びを変え、`esc` で組の画面に戻って `y`。選びは TUI の画面の値として組の承認に使う)。web は画面の選び (picks) を使う。指紋の比べは既定の値なので、選びを変えても組から外れない。

web の passkey: 組の件をすべて 1 つの部分 (1 リポジトリ) に入れて今の challenge v2 を作り、`finish` で `Publish.ApproveVerifiedGroup(ctx, by, groupID, previews, proof)` を呼ぶ (各件は `proof.take` で確かめ、7.2 の Tx で承認)。begin で選んだ件の集まりが、その時点の組の `waiting` の件 (7.1) とちょうど同じでなければ断る。

### 7.3 単独の承認を止めることと、送ったものの数

- 単独の承認 (`queue`・`ApproveVerified`・`link_pr` の承認) は、Tx の中で、同じ `(change, kind)` が捨てていない組で外しておらず・承認しておらず・既定の値の指紋が同じ件として入っていれば `ErrInGroup` で断る (`Tx.WaitingGroupItem`)。画面の上には組の帯を出し、`y` の代わりに「組の画面へ (`O`)」を案内する (design-ui.md 1.4)。
- 承認した件の状態は、`approval_id` の操作の状態から読む: `sending` (送る途中・待ち)・`sent` (全部 done)・`held`・`failed`。`link_pr` は承認した時点で `sent`。
- 組の見出しの「送った k/m」: m は承認した件の数、k は `sent` の数。`held`・`failed` があれば「失敗 1」も出す。
- 送り方・出来事 (`approval_sent`・`approval_failed`) は今のまま変更ごと。組の残りを止めない。
- 組を一覧に出すのは、`waiting`・`changed`・`blocked` の件か、`sending`・`held`・`failed` の件があるあいだ。全部 `sent`・`excluded`・`gone` になったら出さない (store には 30 日残る)。

## 8. 読む口

`approval list --json`・`list_approvals` (件に `group_id`・`group`・`has_rationale`、上に `groups[]` の数) と、`approval show --json`・`get_approval` (画面に `group`、理由の全文 `rationale`) の形は design-ui.md 4 章。一覧は store だけで判じ (件の `head_oid` と今の head を比べる)、画面は指紋で判じる。

## 9. 安全

信用できない入力は、エージェントの引数 (理由・`group`・件) と、書き換えられうる store の行。

- **大きさ**: 件 10、理由 500 文字・20 行、`group` 64 字、CLI の入力 64 KiB、組 200。超えたら断り、何も書かない。
- **書き手の詐称**: `created_by` は入り口が決める (`agent:mcp:<名前>`・`agent:cli`)。引数では受けない。外す・戻す・捨てる・承認は `actor.Can` の表で人だけ (`user:tui`・`user:web`)。MCP・CLI に口を置かない。web の外す・戻すは今の `/api/` の守り (`gate`: Host・cookie・CSRF・Origin・Content-Type) を通り、passkey は求めない (承認の範囲を狭めるか、戻すだけで、承認には別に passkey が要る)。
- **中身のすり替え**: 組は指紋に結ぶ。組のまとめての承認は Tx の中で既定の値の指紋を作り直して比べる (7.2)。エージェントが組を作ったあとに下書きや案を変えると、その件は組から外れる。
- **全部か無しか**: 作るのも承認するのも 1 つの Tx。途中で断られたら何も残らない。
- **端末の制御文字**: 理由は積む前に断り (5 章)、見える形で書く。出すときは行ごとの `│` と枠。CLI は termsafe の writer、web は `textContent`、MCP の答えは termsafe の JSON。
- **store を書き換えられたとき** (sandbox は `.git` を書ける): 組の行を足されても、承認は人の操作で、各件の画面と指紋は作り直して比べ、承認の操作は今のとおり署名と取り消しで守られる。足された理由は「確かめていない」枠に入り、制御文字は driver が消す。外した印を書き足されても、承認される範囲が狭まるだけ。
- **出さない所**: 理由は events・`list_events`・承認の記録・GitHub に出さない。

## 10. 段階

4 つの段に分け、段ごとに 1 つのブランチ (`approval-groups-<段>`)・担当を替える (tasks.md)。段 1 を先に取り込み、段 2・3・4 は段 1 のあとならどの順でもよい (文書は段ごとに別の節)。

1. **段 1 — store と app**: マイグレーション 23、`review` の理由・`group`・id の確かめ、store の読み書き、`Publish.ScreenFingerprint`、`app.Groups` (作る・外す・戻す・捨てる・状態を決める)、`approvalCore.queueGroup` と単独の承認を止める確かめ、readmodel の型、`ApprovalShow`・`ApprovalList` に組を載せる、actor の表。
2. **段 2 — MCP と CLI**: `group_approvals`、`yugao approval group`、`approval list`・`approval show` の文の出力、道具の一覧・golden・案内、文書。
3. **段 3 — TUI**: ダッシュボードの 4 の組の見出しと件、組の画面 (`x`・`u`・`y`・`d`・`enter`)、確認の画面の組の帯と理由の枠、ヘルプ、文書。
4. **段 4 — web**: 一覧の組、`POST /api/groups/exclude`・`/api/groups/discard`、組のまとめての承認 (`ApproveVerifiedGroup`)、画面の理由の枠、文書。

## 11. 受け入れ条件 (テスト)

1. `group_approvals` に 2 件の `respond_pr` (同じ `group`) と 1 件の `edit_pr` と理由を渡すと、組が 1 つでき、`list_approvals` の 3 件に同じ `group_id`・`has_rationale: true` が付き、`groups[0].waiting` が 3。偽の GitHub には何も届かない。
2. 3 件目の画面が開かない (エージェントの番など) と、何も書かず、`items[3]` とわけを返す。11 件・同じ `(change, kind)` 2 回・`kind` の誤り・`group` に `/`・65 字は断る。
3. 理由が 501 文字・21 行 (U+2028 で数えても)・ESC・`\r`・U+0085・正しくない UTF-8 を含むと断り、誤りの文に理由が写らない。U+202E・タグ文字を含む理由は積まれ、`get_approval` と TUI に `⟨U+202E⟩` で出て、各行の頭に `│` が付く。
4. 理由は `approval show --json`・`get_approval` に出て、`approval list --json`・`list_approvals`・`events`・`list_events`・承認の記録には出ない。
5. 組を作ったあとにエージェントが 1 件目の下書きを書き換えると、その件は `changed` になり、組のまとめての承認に入らず、同じ `group` の 2 件目も入らない。3 件目だけを承認できる。
6. TUI の組の画面で `x` を 1 件目に押すと 2 件目も外れ、`u` で両方戻る。外した件は単独の承認待ちとして一覧に残る。Ctrl+s では何も起きない。
7. `y` で残りをまとめて承認すると、1 つの Tx で入る。承認の途中で 2 件目の build が断られる (その間にほかが変えた) と、1 件目も承認されない。
8. 送る途中で 2 件目が GitHub に断られると、1 件目は送れたまま、組の見出しに「送った 1/2 ・ 失敗 1」が出て、2 件目を単独で承認し直せる。
9. MCP・CLI・web の ctx から外す・戻す・捨てるの口を呼ぶ: MCP・CLI は `actor` の表で断る。web は守り (CSRF の違い・Origin の違い) を通らない要求で何も変えない。
10. web で組を passkey 1 回で承認できる。begin のあとに TUI が 1 件を外すと、finish は「中身が変わりました」で何も承認しない。begin で組の `waiting` の件の一部だけを選ぶと断る。
11. 組に入った `waiting` の画面を TUI の `S`・web の 1 画面で単独で承認しようとすると `ErrInGroup` で断り、何も承認しない。`x` で外したあとは単独で承認できる。
12. 組を捨てると、`edit_pr` の案が消え、`respond_pr` の件は単独の承認待ちに戻り、下書きは残る。組は一覧から消える。
13. 表の無い版の store を `approval list` で読むと、組なしで今までどおり出る。`foreign_key_check` が空。

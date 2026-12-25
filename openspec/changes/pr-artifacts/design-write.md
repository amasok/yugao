# 設計: 自分の PR に artifact を付ける (段 3〜5)

GitHub に書く道。今の「PR の題と本文の書き換え」(`edit_pr`、archive の `2026-12-15-pr-edit`) と同じ形にする: **案を置く → ユーザーが確かめの画面で承認する → 送る直前に GitHub を読み直して照合する → 送る → 届いたかを確かめる**。agent は案を置けるだけで、承認と送り出しはできない (ADR 0100)。

## 1. 言葉

- **付ける案**: まだ GitHub に無い、手元の案。名前・本文・書き手を持つ。1 つの変更に、名前ごとに 1 つ。
- **承認 `artifact_pr`**: 案 1 つを送る承認。操作は **`put_artifact`** 1 つ (`PUT …/artifacts/{名前}`)。
- **before**: 同じ名前で viewer が作った、GitHub に今ある artifact (無いこともある)。
- **viewer が作った**: REST の `creator.id` が、GraphQL の `viewer { databaseId }` と同じ数。今の `outbox.Viewer.ID` は GraphQL の node id で、REST の数とは比べられないので、数の id を別に読む (design.md 9 章の 5 で同じ数だと確かめられなければ、段 3〜5 は作らない)。
- **畳んだ名前**: 名前を NFKC にそろえ、大文字と小文字の違いを畳み、続く空白を 1 つにしたもの。GitHub がどこまで同じとみなすか分からない (design.md 9 章の 13) ので、yugao は「畳むと同じ」を広めに疑う。

## 2. 付けられるとき

- 自分の変更で、PR を出した後、PR が開いていて、fork からの PR でなく、PR の作者が viewer で、結び付きを確かめられるとき。
- ほかの人の PR には付けない (API は許すようだが、対象外)。
- 種類は Markdown (`generic`) だけ (design.md 10 章の 3)。
- 設定 `[github] artifacts = false` のときは、案を置く口も確かめの画面も断る。

## 3. 案 (段 3)

### 3.1 表 (マイグレーション)

```sql
CREATE TABLE artifact_drafts (
  change_id   TEXT NOT NULL REFERENCES changes(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  body        TEXT NOT NULL,
  proposed_by TEXT NOT NULL,          -- 書き手 (agent:mcp:… / agent:cli / user:tui)
  seen_number INTEGER,                -- 案を置いたときに store の写しにあった before の番号 (無ければ NULL)
  seen_sha    TEXT,                   -- その body_sha
  created_at  TEXT NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (change_id, name)
);
```

### 3.2 決まり (`internal/domain/review`。純粋な関数)

- **名前**: GitHub の決まりより狭くする。Unicode の文字と数字・空白・`.`・`-`・`_` だけ。初めと終わりは文字か数字。数字だけは不可 (GitHub が番号として読む)。200 バイトまで。termsafe を通して変わらないこと。結合文字・連続した空白は不可。名前の同じ変更の案どうしは、畳んだ名前が同じなら同じ名前として断る (文字列が違うのに畳むと同じ案は置けない)。
- **本文**: 空でない UTF-8、65,536 バイトまで (今の `MaxSentBody` と同じ)、termsafe を通して変わらないこと (変わるなら断る。送る文と画面に見える文を同じにするため)。`\r\n` は `\n` にして持つ。
- **数**: 1 つの変更に 10 まで。
- **書き手**: ユーザーが書いた・直した案 (`user:tui`) を、agent は置き換えも取り下げもできない (今の `update_description` と同じ)。agent の案は、同じ・別の agent が置き換えられる。
- **見ていた版** (`seen_number`・`seen_sha`): 案を置く・直すたびに、store の写しにある before (名前が同じで、viewer が作った行。ほかの人が最後に直したものも含む。`Mine` に絞るのは付け直しの初めの値だけ) の番号と `body_sha` を書く。確かめの画面で、GitHub の今の before がこれと違えば開かない (4 章。今の書き換えの案の `SeenBody` と同じ守り: 古い版を見て作った案で、気づかずに上書きしない)。
- 番は問わない (書き換えの案と同じ)。置く回数は、今の案の道具と同じ回数の上限に入れる。

### 3.3 入り口

| 入り口 | 置く・直す | 取り下げる |
|---|---|---|
| MCP (組 `artifact`) | `propose_artifact {change, name, body}` | `propose_artifact {change, name, withdraw: true}` |
| CLI | `yugao artifact propose <change> --name N --body-file F` (`-` で標準入力) | `yugao artifact propose <change> --name N --withdraw` |
| TUI | artifacts の画面の `c` (名前の 1 行 → 本文の入力欄。今の入力欄で、外のエディタも今のキーで使える)。案の行の `e` で直す | 案の行の `x` (確かめを 1 回) |

- 返すのは案 (名前・大きさ・書き手・時刻) と、`next_action` の「ユーザーの承認待ち」。道具の説明に「置くだけで、送るのはユーザーの承認の後」と書く (MCP の instruction にも)。
- `--body-file` は今の CLI の本文のファイルの読み方 (`safefile`・大きさの上限) をそのまま使う。TUI にファイルを選ぶ画面は作らない (ファイルから付けたいときは CLI で案を置いて TUI で承認する)。
- 同じ名前で viewer が作った artifact が GitHub にあるとき (store の写しで見て)、案の行に「#2 を置き換える」と出す。無ければ「新しく作る」。これは目安で、決めるのは確かめの画面の読み直し (4 章)。
- **付け直し**: `Mine` の行 (自分が作って、ほかの人が直していない) で `c` を押すと、その名前と今の本文を初めの値にした案を書ける (push のあとの付け直し)。初めの値にするのは、写しが GitHub の本文と 1 バイトも違わない (`body_exact`) ときだけ。切った写し・端末に出せない文字を落とした写しからは作らず、「全文を写していないので、付け直しの初めの値にできません」と出す (後ろが消えた文で置き換えないため)。ほかの人が最後に直した行では付け直せない (その文は他者の文で、案にすると `external` の印が外れるため)。
- agent が自分の artifact を読んで直す案を作るときも同じ: `body_exact: false` の本文をもとにした置き換えは、確かめの画面が開かない (4 章の「before が大きい」)。
- `list_artifacts`・`artifact list` は、案 (`drafts`: 名前・大きさ・書き手・時刻) も出す。本文は `get_artifact {change, draft: 名前}` で。案は手元の文なので `external` は付けない。

## 4. 確かめの画面 (段 5)

artifacts の画面で案の行を `enter`。確かめの画面は**案 1 つずつ**で、名前を受け取る専用の入り口 (`PrepareArtifact(change, name)`) から開く。変更の id だけを受け取る今の共通の入り口 (ダッシュボードの承認待ち・`open_in_tui`・`approval show` の `tui_key` = `a`) は、確かめの画面でなく artifacts の画面 (案の一覧) を開く (design.md 10 章の 10)。開くときに GitHub を読む:

1. PR (今の書き換えと同じ読み: node id・状態・作者・head の oid・head と base のリポジトリ) と、viewer の node id・数の id。
2. artifacts の一覧 (`commit_oid=all`、100 件ずつ、10 ページまで。本文は切らずに読む。8 MiB を超えたら、ページを半分にして初めのページから読み直す)。`creator.id` が viewer のもののうち、畳んだ名前が案と同じものを探す。

```
┌ artifact を付ける ─ acme/api #42 ────────────────────────────────────────────┐
│ 案: agent:mcp:claude-code (12-25 10:31)   GitHub を読んだ: 10:40:02            │
│ viewer: octocat                                                              │
│                                                                              │
│ 名前     test-report                          種類  Markdown                 │
│ すること 新しく作る (同じ名前の自分の artifact は GitHub にありません)        │
│ コミット 9f8e7d6 (今の head) に結ぶ                                          │
│                                                                              │
│ 本文 (1.2 KiB ・ 34 行)                                                      │
│   # Test report                                                              │
│                                                                              │
│   - go test ./... : ok (412 tests)                                           │
│   <!-- generated by agent -->                                                │
│   …                                                                          │
│                                                                              │
│ ⓘ この PR を読める人は、誰でもこの文書を読めます                             │
│ ⓘ head が進むと、GitHub の既定の表示から外れることがあります                 │
│                                                                              │
│ y 承認して送る   e 直す   d 差分/全文   m 整形   x 案を捨てる   esc 戻る     │
└──────────────────────────────────────────────────────────────────────────────┘
```

- 本文は、今の送る前の確認と同じく**生の文字が既定** (HTML のコメントも見える)。`m` はこの画面の中だけの整形。長い本文は `j`/`k` で送る。全部を見ていない間の初めの `y` は、承認せずに末尾まで送る (今の「差が全部見えていないとき」と同じ考え)。
- 置き換えのとき: 「すること」は「#2 を置き換える (GitHub の今の版: 12-24 18:03、最後に直した人 ● あなた、古いコミット 1a2b3c4)」。本文は before と after の行の差分 (`+`・`−`) が既定で、`d` で after の全文。最後に直した人が viewer でなければ「⚠ ほかの人 (○ github:hanako) が直した版を置き換えます」と出す。
- `e`: 入力欄で本文を直す。保存すると書き手は `user:tui` になり、画面を開き直す。名前は直せない (別の名前にするなら、捨てて書き直す)。
- 結ぶコミットは、1. で読んだ head (いつも明示して送る。省いたときの GitHub の既定に頼らない)。

**開かないとき** (わけをすべて出す):

- PR が開いていない・作者が viewer でない・fork・結び付きを確かめられない。
- 畳んだ名前が同じ、viewer が作った artifact が 2 つ以上ある。または 1 つあって、名前の文字列が案と違う (「GitHub に、よく似た名前 `Test-Report` の自分の artifact があります。同じ名前にするか、別の名前にしてください」。GitHub が同じとみなして、意図せず上書きするのを防ぐ)。
- 今の before が、案の見ていた版 (`seen_number`・`seen_sha`) と違う (「案を作った後に GitHub で変わりました」。取り込んでから案を置き直す道を出す。案は消さない)。
- before の種類が Markdown でない (種類は変えられない)。
- before が 65,536 バイトを超える・端末に出せない文字を含む (差分を見せられないまま全文を置き換えない。今の書き換えと同じ)。
- 一覧を読み切れない (10 ページを超える)・読めない (design.md 6 章のわけ)。
- after が before と同じで、結ぶコミットも同じ (送るものが無い)。
- この変更の操作 (種類を問わない) を送っている最中 (pending・sending)。

**ほかの承認との分け** (design.md 10 章の 9): `put_artifact` と、ほかの種類の承認 (返信・merge・書き換え・レビュー) は、**送っている最中 (pending・sending) の間だけ**互いに画面を開かない。保留・失敗の `put_artifact` は、返信・merge・書き換えを止めない (preview を有効にしていなくて失敗しただけで、ほかが止まらないように)。ほかの種類を承認し直しても、`put_artifact` の承認は捨てない。`put_artifact` を承認し直して捨てるのは、同じ名前の前の承認だけ。違う名前の保留・失敗は残る。保留・失敗の `put_artifact` は、GitHub で merge された変更を取り込みで閉じること・ユーザーが変更を閉じること・base を合わせることも止めず、そのまま残る (pending・sending の間は止める)。今のコードは「`edit_pr` か、それ以外か」で分けているので、分ける所を tasks.md 4.5 に並べる。

## 5. 承認と指紋

- 承認できるのは `user:tui` だけ (`actor.OpApproveArtifact`)。`yugao web`・承認の組は不可: `screenKinds` に `web`・`group` が偽の行として足し、**`review.GroupKinds` (組に入れられる種類) には足さない**。agent の `group_approvals` に `artifact_pr` を渡すと断る。`approval_group_items.kind` の CHECK は変えない。
- payload `ArtifactPayload`:

| 欄 | 中身 | 指紋 |
|---|---|---|
| `Owner`・`Name`・`Number`・`PRNodeID` | PR | 入れる |
| `ViewerDBID` | viewer の数の id (「viewer が作った」を決めた値) | 入れる |
| `ArtifactName` | 名前 | 入れる |
| `Type` | `generic` | 入れる |
| `HasBefore`・`BeforeNumber`・`BeforeSHA`・`BeforeCommit` | GitHub にあった版 (番号・全文の SHA-256・結んだコミット)。無ければ偽と空 | 入れる |
| `AfterBody` | 送る本文 | 入れる |
| `CommitOID` | 結ぶコミット (読んだ head) | 入れる |
| `ProposedBy` | 案の書き手 (見せるだけで、信用しない) | 入れる |

  指紋は、上の欄すべてと viewer の node id を決まった順に並べた SHA-256 (`ArtifactDigest`)。承認の鍵で署名する。before の全文は payload に持たない (大きいので SHA だけ)。
- 承認するとき、画面の値と、store の今の案・結び付き・viewer・読み直した GitHub の値が 1 つでも違えば承認しない (今の `ApproveEdit` と同じ)。
- 承認したら、すぐ送り出す (merge・書き換えと同じ)。

## 6. 送り出しと照合

送る直前に、4 章の 1.・2. をもう一度読む (`ArtifactSeen`)。上から順に見て、初めに当たった行で決める (「済み」を head より先に見る: PUT が届いて応答だけ切れたあとに push されても、済みにできるように):

| 読めたもの | すること |
|---|---|
| 指紋を計算し直して記録と違う・署名が合わない・承認の後に案が変わった | 送らず保留 |
| 変更の状態が `published` でない (閉じた)、または設定で切ってある | GitHub を読まずに、送らず保留 |
| PR が無い・開いていない・node id が違う・作者が違う・viewer の node id か数の id が payload と違う | 送らず保留 |
| 畳んだ名前が同じ自分の artifact が 2 つ以上、または名前の文字列が違うものがある | 送らず保留 |
| 同じ名前の自分の artifact が、本文が after と同じ (下の比べ方)・コミットが `CommitOID` | **済み** にする (前の送りが届いていた・誰かが同じにした)。送らない |
| **head が `CommitOID` と違う** (承認の後に push された) | 送らず保留 (「承認の後に head が進みました」)。古いコミットに結んだ文書を、気づかずに付けないため |
| before と同じ (無い同士、または番号・SHA・コミットが同じ) | **送る** |
| どちらでもない (承認の後に GitHub で変わった・できた・消えた) | 送らず保留 (「承認の後に GitHub で変わりました」) |
| 読めない | そのままにして、次に確かめ直す |

- 送るのは `PUT …/artifacts/{名前}` 1 回。body は `type: "generic"`・`body`・`commit_oid`。
- 201・200: 応答を確かめる (名前が送った文字列と同じ・`creator.id` が viewer・本文が after と同じ・コミットが `CommitOID`・番号が、置き換えなら before の番号で 201 でないこと、新しく作るなら 200 でないこと)。合えば済みにして、応答で `pr_artifacts` の行を直し (取り込みと同じ形で書く)、案を消す。応答が合わなければ保留にして、どこが違ったかを出す (意図しない artifact を置き換えた疑い)。
- **本文の比べ方**: 改行を `\n` にそろえ、末尾の空白を除いて比べる (GitHub が直すかは design.md 9 章の 4。段 0 の結果で決め直す)。
- **応答が切れた・時間切れ**: 送り出し中のまま残し、次の送り出しで上の表をもう一度通す (after と同じなら済み、before と同じなら送り直す、どちらでもなければ保留)。PUT は名前で置き換えるので、送り直しても artifact は増えない (版が 1 つ増えるだけ)。本文に印は入れない。
- **読み直しと PUT のあいだに GitHub で変わる**隙は残る (条件つきの PUT は文書に無い)。上書きされうるのは viewer が作った artifact だけ (ほかの人がその隙に直した版を含む) で、前の版は GitHub の版の一覧に残る。

## 7. 断られたとき

| GitHub の答え | 状態 | 見せる文 |
|---|---|---|
| 401 | 今の `ErrUnauthorized` の道 | 今の送り出しと同じ |
| 404・403 | 失敗 | 「この PR に artifact を付けられませんでした (GitHub の答え: 404)。Feature preview の Pull Request Artifacts を有効にしているか、PR に書き込めるかを確かめてください」 |
| 409 | 保留 | 「同じ名前の artifact が GitHub に複数あります」 |
| 422・そのほかの 4xx (400・413 など) | 失敗 (自動でやり直さない) | GitHub の文 (切って termsafe を通す) と「名前か本文が断られたか、短い間に書きすぎた扱いです」 |
| 429・rate limit | 送らずに残す | 「GitHub が待つよう言っています (〜 10:52)」。言われた時刻のあとの、次の送り出し (`r`) で送る。自動で繰り返さない |
| 5xx・通信の失敗 | 6 章の「応答が切れた」と同じ | – |

- 失敗・保留の間、案は残る。artifacts の画面の案の行に状態 (⏸・✗) とわけを出し、`enter` で承認し直し (前の承認は捨てる)、`x` で捨てる。失敗は `r` でもう一度送る。`r`・`x` が artifact の承認に効くのは artifacts の画面だけで、概要の `r`・`x` は効かせない (どの案のことか分からないため)。概要の artifacts の行とダッシュボードの 4 承認待ちの行に、失敗・保留・送信待ちを出す。保留・失敗の間も、返信・merge・書き換えは止まらない (4 章)。
- 案がもう無く承認だけが残ったものも、一覧に行を出し、`x` で捨てられる。閉じた変更に残った保留・失敗は送られない。PR の番号があれば、閉じた変更でも artifacts の画面を開けて、`x` で捨てられる。
- `e`・`x` は、画面が見せていた案の版を渡し、その間に置き換わっていたら断って読み直す。
- 済んだら、下の行に「artifact test-report を付けました (#4)」。一覧では GitHub の節に移る。

## 8. 出力 (`approval show`・`approval list`・MCP)

- `approval list`: 案か、保留・失敗の `put_artifact` のある変更に、`artifact_pr` の件を**変更ごとに 1 件** (番を問わない。`summary` は案の数)。
- `approval show`: `screens[]` に `artifact_pr` の画面を 1 つ (`tui_key` は `a`。開くと artifacts の画面)。`sends[]` は案ごとに 1 件: `op: "put_artifact"`・`artifact {name, type, replaces}` (`replaces` は store の写しで見た before の番号。無ければ出さない)・`text` (after。今の `text` と同じ形)。GitHub は読まないので、結ぶコミットと before の本文は出さない (`checked_on_github` は今のとおり偽、`left_to_tui` に `artifact_on_github`)。
- 出力の版を 3 に上げ、版 1・2 (`--schema-version`) では `artifact_pr` の画面と件・`put_artifact` の操作を出さず、`hidden_screens`・`hidden`・`hidden_ops` に数える (`edit_pr` を足したときと同じやり方)。
- 出来事 (`approval_queued`・`approval_sent`) の `approval` に `artifact_pr`。
- マイグレーション (段 4): `outbox` (承認の種類 `approval_kind` と、承認と操作の組) と `events` (`approval`) の CHECK に `artifact_pr`・`put_artifact` を足す (表の作り直し。既にある行・署名・指紋が変わらないテストを付ける)。`approval_group_items.kind` の CHECK は変えない (5 章。`web_approvals` に種類の CHECK は無い)。CHECK のある表は、実装の初めに `schema.go` を種類の名前で探して、漏れが無いかを確かめる。

## 9. テスト (偽の GitHub。sleep を使わない)

偽の GitHub (`fakegithub`) に REST の artifacts を足す: 一覧 (`commit_oid`・`per_page`・`page`)・PUT (名前と作った人で置き換え・版・201/200)、仕掛け (404・403・409・422・429 と待ち時間・応答を切る・受けてから切る・大きい応答・欄を足す/欠く・別の人の同じ名前・viewer でない PUT)。

- 読む (段 1・2): 取り込みで写る / 断られても取り込みは成功 / 形の違う件は写さず数える / 知らない欄があっても読める / 64 KiB で切る / 50 件の上限 / 8 MiB で半分にする / 消えたものが消える・読めなかった回は残る / 設定で切ると問い合わせが 0 回 / 端末のエスケープを含む名前・本文・login / 本文が「● あなた:」で始まる / `<!-- -->` を含む Markdown / スクリプトを含む HTML がソースの文字で出る / トークンが偽の GitHub のホスト以外に届かない (リダイレクトを返す仕掛け)。
- agent (段 1・2): 渡していないものは名前も本文も出ない / 渡すと出る / 渡した後に変わると出ない / 自分のものは渡さなくても出る / 作ったのは自分で直したのがほかの人なら出ない。
- 案 (段 3): 名前の決まりの表 (畳むと同じ名前の案を断る) / 切った写し・ほかの人が直した行から付け直せない / 大きさ・数の上限 / ユーザーの案を agent が置き換えられない・取り下げられない / 端末に出せない文字を断る / 対象でない変更 (PR の前・ほかの人の PR・fork) を断る。
- 承認と送り出し (段 4・5): 案の後に GitHub で before が変わると画面が開かない / 大文字だけ違う自分の artifact があると開かない・送らない / PUT の応答の名前・番号・作った人が違うと保留 / 届いたあと応答が切れ、そのあと push されても済みになる / 保留・失敗の `put_artifact` があっても返信と merge の画面が開いて送れ (merge の `mergeOps` も止めない)、返信を承認し直しても `put_artifact` が捨てられない / `group_approvals` に `artifact_pr` を渡すと断る / 版 1・2 の出力に出ない / 承認すると PUT が 1 回だけ届き、本文・名前・コミットが案のとおり / agent の書き手では承認できない / 承認の後に head が進む・同じ名前のものができる・変わる・消える → 送らず保留 / 承認の後に store の案・payload をすり替える → 保留 / 応答が切れたが届いていた → 2 回目は送らない / 届いていなかった → もう 1 回 / 429 → 送らずに残り、時計を進めて `r` で届く / 404・422 → 失敗でわけが出る / 別の人の同じ名前のものは before に数えない / 6 章の照合を 1 つずつ外すとテストが落ちる (`/mutation`)。

## 10. 選ばなかった案

- **`edit_pr` の承認に操作を足す**: 題と本文の書き換えと一緒に承認する形。指紋と照合が別物で、1 つが保留になるともう 1 つも止まるので、種類を分ける。
- **`gh pr-artifact` を動かす**: 拡張の有無に頼り、添付では文書に無いエンドポイントを使う。送る直前の照合も挟めない。
- **PATCH で番号を指して直す**: ほかの人が作った artifact も番号で指せてしまう。PUT は「呼んだ人が作った同じ名前のもの」だけを置き換えるので、こちらだけを使う。
- **TUI でファイルを選んで付ける**: パスの確かめ (リンク・大きさ) と画面が増える。CLI の `--body-file` で足りる。
- **送った本文に yugao の印を入れる**: 文書に見えない文字を足すことになる。PUT は送り直しても増えないので、印なしで照合できる。

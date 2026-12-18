# 設計: 変更に外の参照 (好きなキーと値) を付ける (`change-refs`)

Issue #216。合意 (変えないこと): 付けるのは MCP・CLI・TUI、PR の本文からは読まない、人 (TUI) が付けた・空にしたキーはエージェントから変えられない (キーごと)、TUI のキーは Ctrl+s と重ねない、PR の無い変更にも付けられる、events の行・get_status・変更の要約・頼みごとに出す、events の行は読んだ時点の値、GitHub の行には出さない、読んだ値は確かめ直す。

2026-12-18 にユーザーが「キーを決め打ちにせず、好きなキーを付けられる形にする」と決めた。前の設計 (`prj`・`asagao` の 2 列) は main に段階 1・2・5 が入っているが、リリースも push もしていないので、マイグレーション 22 を含めて作り直す (9 章)。

## 1. キーと値の形 (`internal/domain/review/refs.go`)

| | 形 | 例 |
|---|---|---|
| キー | `^[a-z][a-z0-9_-]{0,31}$` (1〜32 字) | `prj`・`asana`・`jira-key`・`desk_task` |
| 値 | `^[!-~]{1,200}$` (空白を含まない ASCII の印字できる字、1〜200 字) | `prj-security`・`https://app.asana.com/0/1/2`・`desk:3f9a0c1d` |

- 1 つの変更に持てるのは **8 行まで** (値のある行と、人が空にした行を合わせて。2.2)。キーごとに値は 1 つ。
- 形だけを確かめ、指す先があるかは確かめない。キーごとの特別な形 (前の設計の asagao の gid の検査) は持たない。キーの意味は付ける人と受け手 (hub) が決めることで、yugao は知らないため。
- 形に合わないものは断る。前後の空白を削る・小文字にする・切る、をしない (渡した値と違う値を黙って持たないため)。
- 値を「制御文字・改行・双方向制御の字を断る、1〜200 字」より狭い「空白の無い印字できる ASCII」にした理由:
  - 制御文字・改行・空白・双方向制御・ゼロ幅・タグ文字・全角空白が、1 つの字の範囲で全部はじける。Go の検査と store の CHECK (`NOT GLOB '*[^!-~]*'`) が同じ決まりになり、CHECK で全部を確かめられる。
  - 値は振り分けの鍵や URL で、文ではない。空白が無いので、エージェントが値に文 (受け手への指示) を書き込みにくい (5 章)。
  - 端末の幅が字数と同じなので、TUI の行が崩れない。
  - URL は入る (`:/?&=#%` は範囲の中)。ASCII の外の字を含む URL は `%` で符号化して渡す。日本語のラベルは入らない (やらないこと)。

型:

```go
const MaxRefKeyLen, MaxRefValueLen, MaxRefs, MaxRefEdits = 32, 200, 8, 16
type Ref struct {
    Key, Value string     // Value "" は人が空にした行 (By は user)
    By         actor.Kind // user・agent
}
type Refs []Ref // キーの順、MaxRefs まで、同じキーは無い
func (r Refs) Get(key string) (Ref, bool)
func (r Refs) Values() map[string]string // 値のある行だけ。無ければ nil
func ValidRefKey(s string) bool
func ValidRefValue(s string) bool
// RefsOf は store から読んだ行を確かめ直す (5 章): 形に合わない行・書き手が user/agent でない行・
// 値が無く書き手が agent の行・2 つ目の同じキーを捨て、キーの順に並べて MaxRefs で切る。
func RefsOf(rows []Ref) Refs
```

## 2. 付け方と人の値の守り

### 2.1 1 回の入力

```go
type RefOp string // RefSet・RefUnset・RefForget
type RefEdit struct{ Key string; Op RefOp; Value string } // Value は RefSet のときだけ
type RefsInput []RefEdit
// PlanRefs は今の参照 cur に、書き手の種類 by が in を当てたあとの参照を返す (純粋)。
func PlanRefs(cur Refs, by actor.Kind, in RefsInput) (Refs, error)
```

- `RefSet`: その値にする。`RefUnset`: 外す。`RefForget`: 人だけ。行を消し、人が空にした状態を解く (2.2 の 4)。
- MCP・CLI が作れるのは `RefSet`・`RefUnset` だけ。触らないキーは入力に入れない。
- 1 回の入力は 1〜16 (`MaxRefEdits`) 個で、同じキーを 2 回入れない。空は `ErrNoRefs`、多すぎは `ErrTooManyRefEdits`、同じキーは `ErrDupRefKey`。

### 2.2 決まり (`PlanRefs`)

1. 入力のキーと値の形をすべて確かめる。1 つでも合わなければ何も書かずに断る。キーの形の誤り `ErrBadRefKey` は キーも値も文に写さない。値の形の誤り `ErrBadRefValue` はキーの名前だけを言う (形を確かめたキーなので写してよい)。
2. 書き手が人 (`user`):
   - `RefSet` → 値を書き、書き手を `user` にする。
   - `RefUnset` → 値を無しにして書き手を `user` にする (「人が空にした」行)。行が無いキーなら何もしない。
   - `RefForget` → 行を消す (だれも触っていない状態。エージェントが付けられるようになる)。
3. 書き手がエージェント (`agent`)。触ったキーごとに:
   - 行の書き手が `user` で、渡した値が今の値と同じ (人が空にした行に `""`(外す) を含む) → 何もしない (毎回付け直すエージェントが無駄に断られないため)。
   - 行の書き手が `user` で、値が違う・外す → 呼び出し全体を断る。値のある行は `ErrRefUserSet` (「人が付けた <キー> は変えられません」)、人が空にした行は `ErrRefUserCleared` (「人が <キー> を空にしています。付けるのは人だけです」)。値は出さない。ほかのキーも書かない。
   - 行が無い・書き手が `agent` → `RefSet` は書いて書き手を `agent` に、`RefUnset` は行を消す。
   - `RefForget` → `ErrRefForget` (MCP・CLI からは作れない。守りとして)。
4. 結果の行が 8 を超えれば `ErrTooManyRefs` (「参照は 8 つまでです」) で断る。人が空にした行も数える。人は TUI で行を消して (`RefForget`) 空ける。
5. 結果が今と同じなら書かない。

守りは yugao の口 (MCP・CLI・TUI) を通る書き込みについてのもの (5 章)。CLI の書き手は常に `agent:cli` なので、CLI からは人として付け直せない。

### 2.3 書き手の種類

前の設計と同じ。`actor.Actor.Kind()` から取り、`actor` の表の `OpSetRefs` は `{KindUser, KindAgent}` (main にある)。`user:web` は断る。道具の引数に書き手は無く、MCP は `agent:mcp:<名前>`、CLI は `agent:cli` に固定。

### 2.4 書き込みの競合

app は 1 つの書き込みの Tx (`BEGIN IMMEDIATE`) で、読む → `PlanRefs` → `Tx.SetRefs(id, cur, next)`。store は変わったキーだけを、読んだ行との比較 (CAS) で書く:

```sql
-- 読んだときに行があったキー: 値か書き手が変わる
UPDATE change_refs SET value = ?next, written_by = ?nextBy
 WHERE change_id = ?id AND key = ?k AND value IS ?curValue AND written_by = ?curBy
-- 読んだときに行があったキー: 消す
DELETE FROM change_refs WHERE change_id = ?id AND key = ?k AND value IS ?curValue AND written_by = ?curBy
-- 読んだときに行が無かったキー
INSERT INTO change_refs (change_id, key, value, written_by) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING
```

どれかが 0 行なら Tx を戻して `ErrRefsChanged` (「参照がほかで変わりました。読み直してください」)。比べるのは `RefsOf` で確かめ直した値 (確かめ直しで捨てた行は「無い」として比べ、INSERT がぶつかって `ErrRefsChanged` になる。書き換えた store は守らない)。「同じ値なら何もしない」「人の値は断る」は `PlanRefs` だけで決める。

### 2.5 そのほか

- 変更の状態・役 (`mine`・`theirs`)・PR の有無を問わず付けられる。閉じた変更にも。
- 付けても `updated_at` を変えない。出来事は書かない。MCP の書き込みの回数 (1 時間に 600 回) に数える。

## 3. store (`internal/store/schema.go` のマイグレーション 22 を置き換える)

```sql
CREATE TABLE change_refs (
  change_id  TEXT NOT NULL REFERENCES changes(id),
  key        TEXT NOT NULL CHECK (typeof(key) = 'text' AND length(key) BETWEEN 1 AND 32
               AND key GLOB '[a-z]*' AND key NOT GLOB '*[^a-z0-9_-]*'),
  value      TEXT CHECK (value IS NULL OR (typeof(value) = 'text'
               AND length(value) BETWEEN 1 AND 200 AND value NOT GLOB '*[^!-~]*')),
  written_by TEXT NOT NULL CHECK (written_by IN ('user','agent')),
  CHECK (value IS NOT NULL OR written_by = 'user'),
  PRIMARY KEY (change_id, key)
) WITHOUT ROWID;
```

- 列でなく表にした: キーが決まっていないため。`(change_id, key)` の主キーで「キーごとに 1 つ」を store でも守る。
- 書き手の列は `by` (SQL の語) でなく、`gh_replies` と同じ `written_by`。actor の文字列ではなく種類だけを持つ (守りに要るのは種類だけ)。
- 値が NULL の行は「人が空にした」(書き手は `user` だけ。CHECK)。エージェントが外すと行を消す。
- 8 行までは app (`PlanRefs`) で守り、store には持たない (トリガーを置かない)。読みは変更ごとに 8 行で切る (5 章) ので、書き換えた store でも出力は大きくならない。
- 書き込み: `Tx.SetRefs(id, cur, next review.Refs) error` (2.4)。
- 読み: 新しい `internal/store/refs.go` の `refsFor(ctx, q, ids []review.ChangeID) (map[review.ChangeID]review.Refs, error)`。`changes` の行を読んだあとに、同じ Tx で 1 回 (200 件ずつ) 引く。

```sql
SELECT change_id, key, value, written_by FROM (
  SELECT substr(CAST(change_id AS TEXT),1,40) AS change_id, substr(CAST(key AS TEXT),1,33) AS key,
         substr(CAST(value AS TEXT),1,201) AS value, substr(CAST(written_by AS TEXT),1,16) AS written_by,
         row_number() OVER (PARTITION BY change_id ORDER BY key) AS n
    FROM change_refs WHERE change_id IN (…)) WHERE n <= 9
```

  9 行目まで読み、`RefsOf` が確かめて 8 行で切る (上限 + 1 で切ってから確かめる: 長い値が切られて形に合ってしまわないため)。
- `changes` から読む所 (`ReadTx.Change`・`LiveChangeByHead`・`LiveTheirs`・`Changes`・`github.go` の `LiveChangesOfPR`) は、`changeSelect`・`scanChange` から前の 4 列を外し、読んだあとに `refsFor` で `Change.Refs` を埋める。

## 4. 出す所

| 出す所 | 型 | 欄 |
|---|---|---|
| `get_review`・`review show --json`・`review list --json`・`wait_for_review`・`set_change_refs` の結果など変更の要約 | `readmodel.ChangeSummary` | `refs`・`refs_by` |
| `get_status`・`status --json` の変更の行 | `readmodel.CrossRow` | `refs` |
| `yugao events --jsonl`・`list_events` の store の行 | `readmodel.EventLine` | `refs` |
| 頼みごと (`wait_for_request`・`take_request`・`agent list|wait|take`) | `readmodel.Request` | `refs` (その変更の今の値) |
| TUI の概要 | `readmodel.Overview` (`ChangeSummary` を含む) | 6 章 |

```json
"refs":    {"asana": "https://app.asana.com/0/1/2", "prj": "prj-security"},
"refs_by": {"asana": "agent", "jira": "user", "prj": "user"}
```

- `refs` は値のある行だけの `{キー: 値}` (`map[string]string`、`omitempty`)。値が無ければ欄を出さない。JSON のキーの順は Go の符号化で並ぶ (決まった順)。
- `refs_by` は `ChangeSummary` だけ。値のある行と人が空にした行 (上の `jira`。`refs` には無い) の書き手。エージェントが、断られる前に人が決めたキーを知るため。CrossRow・EventLine・Request には値だけ。
- 欄の名前は入れ子の `refs` 1 つなので、利用者のキーが行のほかの欄 (`v`・`kind` など) とぶつからない。
- `finish_request`・`yugao agent finish` の結果は、今も変更を読まないので参照も出さない (`take_request` に出ている)。
- events: 表 `events` は変えない。`store.ReadTx.EventChanges` (`ReadOnly.View` からも同じ) で `refsFor` も引き、`review.EventChange.Refs` → `readmodel.EventIn` → `EventLine.Refs`。読んだ時点の値。GitHub の行には出さない。
- 行の形の版 `v`・`status --json` の `schema_version` は 1 のまま (欄を足すだけ)。前の設計の `prj`・`asagao`・`prj_by`・`asagao_by` の欄はリリースしていないので、消してよい。キーの集合を固定したテストの表を `refs` に直す。
- 大きさ: 1 つの変更で 8 × (32 + 200) 字。MCP の 512 KiB・`list_events` の上限は今のまま効く。

## 5. 信用できない入力と出力

- 入力: エージェントが渡すキーと値は 1 章の形でだけ受ける。1 回 16 個まで。値をエラーの文に写さない。
- 書き手の詐称: 守りの根は書き手の種類で、道具の引数には無い (2.3)。
- 受け手への文: 値はエージェントが書けるので、events の「agent の申告を出さない」決まりとの関係を spec `event-feed` に書く。値は空白の無い 200 字までの ASCII で、受け手は照合の鍵・リンクとしてだけ使い、指示として読まない。キーは小文字の識別子。これを出してよいものとして決まりを足す。URL の値を開く・リンクにするのは受け手の責任で、yugao は開かない。
- 読み出し: store は sandbox の中から書き換えられうる (ADR 0100 の 7)。`refsFor` の読みは 1 章の形・書き手の集合で確かめ直し、合わない行は無いものとして出す (`RefsOf`)。readmodel も出すときに `RefsOf` を通す (前の `checkedRefs` と同じ)。`ReadOnly` の横断の読みは他のリポジトリの store も読む。`crossColumns` に `change_refs` の 4 列を足し、`changes` の前の 4 列を外す。
- store の CHECK は正直な書き込みの最後の守り。`length`・`GLOB` は NUL のあとを見ないので、改ざんへの守りは読み出しの確かめ直し。
- store のファイルを直接書き換えることへの守りはしない (前の設計と同じ。参照は送り出しや承認に使わない)。

## 6. TUI

### 6.1 概要に出す

概要 (`overviewLeft`) の 3 行目 (ブランチの行) の下に 1 行:

```
 feature/retry → main ・ +42 −7
 参照 prj=prj-security (あなた) ・ asana=https://app.asana.com/0/1/2 ・ jira なし (あなたが空にした)
```

- キーの順。値のある行は `キー=値`、人が付けた行に `(あなた)`。人が空にした行は `キー なし (あなたが空にした)`。エージェントの印は出さない (多くはエージェントが付けるので)。
- 行が無ければ出さない。幅に合わせて `textfit` で切る (末尾 `…`)。全部は `R` の画面で見る。

### 6.2 `R` で参照の画面を開く

キーは前の設計と同じ `R` (概要で空いているキー。Ctrl+s は使わない)。下の帯に、行の一覧の小さな画面 `refsView` (`grabView`、`internal/tui/refs.go`) を出す。

```
──── 参照 (↑↓・Tab で移る・Enter で保存・Esc でやめる) ────
   prj    › prj-security                         あなた
   asana  › https://app.asana.com/0/1/2▏          エージェント
   jira   › (空)                                  あなたが空にした
   ＋     › キー: ____  値: ____                  新しい行
 値を空にして保存すると外します (エージェントは付けられなくなります)。
 空の値で ⌫ を押すと行を消します (エージェントも付けられるようになります)。
```

- 欄の並び: 今の行ごとに値の欄、最後に新しい行のキーと値の欄 (行が 8 つあるときは新しい行を出さない)。`Tab`・`↓` で次、`shift+Tab`・`↑` で前。今の行のキーは直せない (外して足し直す)。
- 打てる字: キーの欄は `a-z0-9_-`、値の欄は `!`〜`~`。ほかの字 (大文字のキー・空白・改行・ASCII の外) は入れない。`backspace` で 1 字消し、`ctrl+u` で欄を空にする。
- 貼り付け (`tea.PasteMsg`、`tui.go` の分岐に `refsView`): termsafe を通し、今の欄で打てる字だけを足す (URL を貼ることが多いため)。前後の改行も落ちる。
- 行の印 (保存で何になるか): 値を変えた → 付ける、値を空にした → 外す (人が空にした行に)、空の値の欄で `backspace` → 消す (`RefForget`。印 `消す`。字を打つと戻る)。消せるのは今の行だけ。
- `Enter` で保存。変えた行だけを `RefsInput` にする (開いて閉じただけ・変えずに保存では書かない)。新しい行はキーと値の両方があるときだけ (片方だけなら「キーと値の両方を入れてください」)。今の行と同じキーなら「同じキーがあります」。形の誤り・`ErrTooManyRefs` は帯の下に出して閉じない。
- `Esc` でやめる (聞かない)。
- 書き込みは `m.write` で `Review.SetRefs(ctx, me, id, in)`。成功すると「参照を保存しました」。
- `?` の一覧 (`tOverviewHelp`) に `R 参照 (外のキーと値)`。

## 7. MCP と CLI

### 7.1 MCP: `set_change_refs`

```
set_change_refs  (write、OpenWorld なし)
  change  string                  (省けば今のブランチの変更)
  refs    object {キー: string}    (1〜16 個。値 "" は外す。欄の無いキーは触らない)
  repo    string                  ([mcp] repos があるときだけ)
→ {"change": <ChangeSummary>}
```

- schema は `refs` を `additionalProperties: {type: string}` の object にする。null・数などは引数のエラー。`refs` が無い・空は `ErrNoRefs`。
- Go の map は順が決まらないので、`RefsInput` にするときにキーの順に並べる (エラーがどのキーで出るかを決まったものにするため)。
- 結果は git を読まない `Query.Summary` で作る (閉じた変更や取ってきていない PR でも返る)。
- 説明: 「変更に参照 (キーと値) を付ける。PR が無くても付けられる。キーは英小文字で始まる英小文字・数字・`_`・`-` の 32 字まで、値は空白の無い ASCII の 200 字まで (URL も可)。`""` は外す。欄の無いキーは触らない。1 つの変更に 8 つまで。`refs_by` が `user` のキー (ユーザーが付けた・空にした) は変えられない。GitHub には何も送らない。」
- 書く道具なので bare の形の登録でも `s.face(ctx, in.Repo, Target{Change: in.Change}, true)`。名前に `approve`・`send` などを含まない。`set_` で始まる道具はほかに無い。道具の数は 26 → 27 (tui-open の `open_in_tui` は 28 で書いてある)。

### 7.2 CLI: `yugao review refs`

```
yugao review refs [<change>] [--set <キー>=<値>]... [--unset <キー>]... [--json]
```

- `--set`・`--unset` は `StringArray` (`StringSlice` は値の `,` で割るので使わない。URL に `,` が入りうる)。`--set` は最初の `=` で分ける (値に `=` が入りうる)。`=` が無い・キーが空は引数のエラー。
- `--set` も `--unset` も無い・同じキーを 2 回は、終了コード 2 の引数のエラー。`--unset k` は MCP の `"k": ""` と同じ。
- 書き手は `agent:cli`。`--json` は MCP と同じ `{"change": …}`。文は「参照を保存しました: <id>」と、`キー=値` の行。
- 例: `yugao review refs --set prj=prj-security --set asana=https://app.asana.com/0/1/2`、`yugao review refs feature/retry --unset asana --json`。

## 8. 決めたこと (と理由)

1. **列でなく表 `change_refs`** (3 章)。キーが決まっていないため。
2. **キーは `^[a-z][a-z0-9_-]{0,31}$`、8 行まで**。`.` を入れない (hub の設定のキーの書き方とぶつけないため)。8 は「prj・タスク・Issue ほか」で足りる数で、出力の大きさを決めておくため。
3. **値は空白の無い印字できる ASCII の 1〜200 字** (1 章)。推奨の「制御文字・改行・双方向制御を断る」より狭い。CHECK で全部を守れ、文を書き込みにくく、端末の幅が崩れないため。日本語の値は入らない。
4. **キーごとの特別な形 (asagao の gid の検査) はやめる** (1 章)。キーの意味を yugao が持たないため。
5. **人の守りはキーごと、人が空にした行はエージェントから付けられない、同じ値は断らない** (2.2)。前の設計のまま。
6. **人は行を消して守りを解ける (`RefForget`、TUI の空の値で ⌫)**。前の設計は「人が空にした状態を戻す操作は作らない」だったが、好きなキーでは打ち間違えたキーの空の行が残り、8 行を埋めうるため。
7. **JSON は入れ子の `refs` (値だけ) と `refs_by`** (4 章)。利用者のキーが行の欄とぶつからないため。
8. **出来事の表は変えず、読んだ時点の値を出す。`v`・`schema_version` を上げない**。前の設計のまま。
9. **マイグレーション 22 を置き換える** (9 章)。CLAUDE.md の「既にある項目は書き換えない」の例外。リリースも push もしておらず、22 で移した store は手元のテストの一時のものだけのため。

## 9. main にあるコードの作り直しと、古い store のテスト

### 9.1 置き換えてよいわけ

- マイグレーション 22 (`changes` に 4 列) は main にだけあり、リリース・push していない。入っている `yugao` (go install したもの) は 22 より前の版で、利用者の store は 22 に移っていない。
- 万一、main のビルドで 22 (前の形) に移した store があると、新しい 22 は走らず `change_refs` が無いままになり、参照の読み書きが「no such table」で失敗する。そのときは `backups/` の移す前の写しに戻す (移行の前に必ず作る)。横断の読み (`crossColumns`) は表が無いのを `ErrShape` として読まない。

### 9.2 main で落ちているテストの原因

`internal/tui` の `TestCrossMigratesAfterConfirming` と `TestBareWorktreeStoreStates/older` は、「古い版の store」を、今の store の `user_version` を 1 下げ、`undoLastMigration` で最後のマイグレーションが足したものを消して作る。`undoLastMigration` (`internal/tui/cross_test.go`) は 21 (`DROP TABLE events; DROP TABLE event_meta`) のままで、change-refs の段階 1 が 22 を足したときに直していなかった。そのため版 21 の印で 22 の列が残った store ができ、移行で 22 の `ALTER TABLE changes ADD COLUMN prj` を流し直して「duplicate column name: prj」になる (21 の表は消して作り直すので通り、22 で落ちる)。段階 1 は `internal/store` と下の層だけを回し、`internal/tui` を回さなかったので見つからなかった。

新しい 22 (表を作るだけ) でも、`undoLastMigration` を直さなければ「table change_refs already exists」で同じく落ちる。直し方 (tasks.md 1.6):

- `undoLastMigration` を `DROP TABLE change_refs` (22 が足した物だけ) にする。
- 「このテストが知っている最後の番号」`undoneMigration = 22` を横に置き、`wire.StoreVersion() != undoneMigration` なら 2 つのテストを始めに `t.Fatalf` (「マイグレーションが増えました。undoLastMigration を直してください」) で止める。次にマイグレーションを足したとき、意味の分からない SQL の誤りでなく、直す所を名指して落ちる。
- マイグレーションを足す段階の tasks に、`internal/tui` の `-run 'Migrat|StoreStates'` を回すことを書く (tasks.md の前書き)。

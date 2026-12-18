# 設計: 変更に外の参照 (`prj`・`asagao`) を付ける (`change-refs`)

Issue #216。合意: ラベルは決まったキーの `prj` と `asagao` (各 1 つ)、付けるのは MCP・CLI・TUI、PR の本文からは読まない、人の値はエージェントから変えられない、TUI のキーは Ctrl+s と重ねない、PR の無い変更にも付けられる。

## 1. 値の形 (`internal/domain/review/refs.go`)

| キー | 形 | 例 |
|---|---|---|
| `prj` | `^[a-z0-9][a-z0-9._-]{0,63}$` (1〜64 字) | `prj-security`・`web.v2` |
| `asagao` | `^[0-9]{1,20}$` (Asana のタスクの gid) か `^desk:[a-z0-9]{1,32}$` (asagao のローカルのタスク) | `1209876543210987`・`desk:3f9a0c1d2e4b5a69` |

- `desk:` の後ろは、英小文字と数字の 1〜32 字にする (質問者の指定)。asagao の今の形 (`gid.NewDesk(id)` の id は store の `randomID()` が作る 16 字の 16 進の小文字) はこの中に入り、asagao の gid の形が将来変わっても弾かないため。字は英小文字と数字だけなので、記号・空白・URL は入らない。
- 形だけを確かめ、asagao・Asana にあるかは確かめない。
- 形に合わないものは断る。前後の空白を削る・大文字を小文字にする・長いものを切る、をしない (エージェントが渡した値と違う値を黙って持たないため)。
- どちらの形も ASCII の英数字と `.`・`_`・`-`・`:` だけなので、制御文字・向きを変える文字・空白・`/` (URL・パス) が入る余地がない。出すときに termsafe を通す必要もないが、読み出しで形を確かめ直す (5 章)。

型:

```go
type RefKey string // "prj" | "asagao"
type Refs struct {
    Prj, Asagao     string // "" は無い
    PrjBy, AsagaoBy actor.Kind // "" (だれも触っていない)・user・agent
}
func ValidPrj(s string) bool
func ValidAsagao(s string) bool
```

## 2. 付け方と人の値の守り

### 2.1 1 回の入力

1 回の呼び出しで、キーごとに「触らない」「この値にする」「外す」のどれか。MCP では欄が無い = 触らない、`""` = 外す。CLI では旗が無い = 触らない、`--prj ''` = 外す。両方とも触らない呼び出しは断る (引数のエラー)。

```go
type RefsInput struct{ Prj, Asagao *string } // nil は触らない、"" は外す
// PlanRefs は今の値 cur に、書き手の種類 by が in を当てたあとの値を返す (純粋)。
func PlanRefs(cur Refs, by actor.Kind, in RefsInput) (Refs, error)
```

### 2.2 決まり (`PlanRefs`)

1. 渡した値の形をすべて確かめる。1 つでも合わなければ、何も書かずに断る (`ErrBadPrj`・`ErrBadAsagao`。どのキーかを言い、値は出さない)。
2. 書き手が人 (`user`) なら、触ったキーを書き、そのキーの書き手を `user` にする。人が外したときは、値を無しにして書き手は `user` のまま持つ (「人が空にした」状態)。
3. 書き手がエージェント (`agent`) なら、触ったキーごとに:
   - 書き手が `user` で、渡した値が今の値と同じ → そのキーは何もしない (エージェントが毎回同じ値を付け直しても断られない。人が空にしたキーに `""` を渡すのも同じ)。
   - 書き手が `user` で、値が違う・外す・人が空にしたキーに値を付ける → 呼び出し全体を断る。人の値なら `ErrRefUserSet` (「人が付けた `prj` は変えられません」)、人が空にしたキーなら `ErrRefUserCleared` (「人が `prj` を空にしています。付けるのは人だけです」)。どちらも値は出さない。ほかのキーも書かない。
   - 書き手が無い・`agent` → 書き、書き手を `agent` にする。外したときは値も書き手も無しに戻す。
4. 結果が今と同じなら書かない (Tx の中で何もしない)。

この守りは yugao の口 (MCP・CLI・TUI) を通る書き込みについてのもの。5 章のとおり、store のファイルを直接書き換えることは守らない。

人が触らなかったキーは守らない。人が `prj` だけを付けた変更に、エージェントが `asagao` を付けられる。人が付けた・空にしたキーを付け直せるのは人 (TUI) だけ。CLI の書き手は常に `agent:cli` なので、CLI からは人として付け直せない (人と区別できないため)。「人が空にした」状態を、だれも触っていない状態に戻す操作は作らない (人は値を付け直せばよい)。

### 2.3 書き手の種類

- 書き手の種類は `actor.Actor.Kind()` から取る。`agent:cli`・`agent:mcp:*` は `agent`、`user:tui` は `user`。
- `actor` の表に `OpSetRefs` を足し、`{KindUser, KindAgent}` にする。`user:web` は今の `Check` のまま断られる (web では付けない)。`github:*` などそのほかは何もできない。
- エージェントは、名前 (`agent:mcp:<名前>`) を変えても `user` にはなれない (`actor.AgentMCP` が名前から `user` を作らない。既にテスト済み)。CLI の書き手は常に `agent:cli`。

### 2.4 書き込みの競合

app は読む → `PlanRefs` → 書く、を 1 つの書き込みの Tx (`BEGIN IMMEDIATE`) で行う。二重の守りとして、store の更新は読んだ値との比較 (CAS) にする:

```sql
UPDATE changes SET prj = ?next, prj_by = ?nextBy
 WHERE id = ?id AND prj IS ?curPrj AND prj_by IS ?curBy
```

- `asagao` も同じ。変えたキーだけを書く。`Tx.SetRefs(id, cur, next review.Refs)` の `cur` はこの比較に使う。
- 0 行のときは Tx を戻して `ErrRefsChanged` (「参照がほかで変わりました。読み直してください」) にする。「同じ値なら何もしない」「人の値は断る」は `PlanRefs` だけで決め、SQL には持たせない。

### 2.5 そのほか

- 変更の状態・役 (`mine`・`theirs`) を問わず付けられる。PR の有無も問わない (PR の無い変更がいちばん要る)。閉じた変更にも付けられる (あとから振り分けるため)。
- 付けても `updated_at` を変えない (一覧の並びと「新しい」印を動かさない)。
- 出来事 (`events`) は書かない。
- MCP の書き込みの回数 (1 時間に 600 回) に数える。

## 3. store (`internal/store/schema.go`、マイグレーション 22 の見込み)

```sql
ALTER TABLE changes ADD COLUMN prj TEXT CHECK (prj IS NULL OR (typeof(prj) = 'text'
  AND length(prj) BETWEEN 1 AND 64 AND prj GLOB '[a-z0-9]*' AND prj NOT GLOB '*[^a-z0-9._-]*'));
ALTER TABLE changes ADD COLUMN prj_by TEXT CHECK (prj_by IS NULL OR prj_by IN ('user','agent'));
ALTER TABLE changes ADD COLUMN asagao TEXT CHECK (asagao IS NULL OR (typeof(asagao) = 'text' AND (
  (length(asagao) BETWEEN 1 AND 20 AND asagao NOT GLOB '*[^0-9]*')
  OR (length(asagao) BETWEEN 6 AND 37 AND substr(asagao, 1, 5) = 'desk:' AND substr(asagao, 6) NOT GLOB '*[^a-z0-9]*'))));
ALTER TABLE changes ADD COLUMN asagao_by TEXT CHECK (asagao_by IS NULL OR asagao_by IN ('user','agent'));
```

- 既にある行は 4 列とも NULL (だれも触っていない)。
- 値が NULL で書き手が `user` の組は「人が空にした」状態として許す (値と書き手を結ぶ CHECK は置かない)。値が NULL で書き手が `agent` の組は書かない (エージェントが外すと両方 NULL) が、読んだときは「だれも触っていない」として扱う。
- 書き手は actor の文字列ではなく種類だけを持つ (守りに要るのは種類だけ。クライアントの名前を残さない)。
- 番号は取り込む順にリーダーが決める (`hub-feed` はマイグレーションを持たない)。
- 書き込み: `Tx.SetRefs(id, cur, next review.Refs) error` (2.4 の条件付きの更新。変えたキーだけ)。
- 読み: `changeSelect` に 4 列を足し、`scanChange` で `Change.Refs` に入れる。形に合わない値 (CHECK をすり抜けた、手で書き換えた store) は無いものとして読む。

## 4. 出す所

キーの名前は JSON でも `prj`・`asagao`。無いときは欄を出さない (`omitempty`)。

| 出す所 | 型 | 欄 |
|---|---|---|
| `get_review`・`review show --json`・`review list --json`・`wait_for_review` など変更の要約を持つもの | `readmodel.ChangeSummary` | `prj`・`asagao`・`prj_by`・`asagao_by` |
| `get_status`・`status --json` の変更の行 | `readmodel.CrossRow` | `prj`・`asagao` |
| `yugao events --jsonl`・`list_events` の store の行 | `readmodel.EventLine` | `prj`・`asagao` |
| 頼みごと (`wait_for_request`・`take_request`・`agent list|wait|take`) | `readmodel.Request` | `prj`・`asagao` (その変更の今の値) |
| TUI の概要 | `readmodel.Overview` (`ChangeSummary` を含む) | 6 章 |

- `prj_by`・`asagao_by` は `user`・`agent`。値のあるキーと、人が空にしたキー (値の欄は無く `prj_by: "user"` だけ) に出す。エージェントが、断られる前に人が決めたキーだと分かるため。CrossRow・EventLine・Request には値だけを出し、書き手は出さない (人が空にしたキーは、値が無いので欄が無い)。
- `finish_request`・`yugao agent finish` の結果は、今も変更を読まず `PR` も出していない (`RequestOf(r, 0, …)`)。これに合わせ、参照も出さない (受け取ったときの `take_request` に出ている)。
- events: 表 `events` は変えない。`store.ReadTx.EventChanges` と `ReadOnly` の同じ読み (`internal/store/events.go`) で `changes` から `prj`・`asagao` も引き、`review.EventChange` → `readmodel.EventIn` → `EventLine` へ渡す。読んだ時点の値なので、付け直すと前の行も新しい値で出る (質問者と合意済み)。GitHub の行 (`review_requested` など) には出さない (store の変更に結ばれていない)。
- 行の形の版 `v` は 1 のまま。欄を足すだけで、消す・名前を変える・意味を変える欄はない。`status --json` の `schema_version` も 1 のまま (spec `status-report` の決まりは「消さない・変えない」)。キーの集合を固定したテストの表に 2 つを足す。
- 頼みごとの `listRequests`・`RequestTaken` は今も `tx.Change` で変更を読んでいる (`PR` のため)。同じ読みから参照を取る。

## 5. 信用できない入力と出力

- 入力: エージェントが渡す値は 1 章の形でだけ受ける。長さは 64 字・21 字まで。値を JSON・エラーの文に写さない (エラーはキーの名前だけ)。
- 書き手の詐称: 守りの根は「書き手の種類」で、`actor` の表と、MCP・CLI の書き手の作り方 (MCP は `agent:mcp:`、CLI は `agent:cli` に固定) による。道具の引数に書き手は無い。
- 読み出し: store は sandbox の中から書き換えられうる (ADR 0100 の 7)。`scanChange`・`EventChanges`・`crossSummary` で読んだ値は、`ValidPrj`・`ValidAsagao` と `prj_by`・`asagao_by` の値の集合で確かめ直し、合わなければ無いものとして出す。読みは上限 + 1 で切ってから確かめる (`prj` は `txt(col, "65")`、`asagao` は `txt(col, "38")`。長すぎる値が切られて形に合ってしまわないため)。`ReadOnly` の横断の読みは他のリポジトリの store も読む。
- store のファイルを直接書き換えることへの守りはしない: 値・`prj_by` を書き換えれば、人の値の守りも TUI の「(あなた)」の印も偽れる。参照は振り分けの手がかりで、送り出しや承認の根拠には使わない。守るのは yugao の口 (MCP・CLI) からの書き込み。
- 横断の読み (`crossColumns`) に 4 列を足す。版の違う store は今までどおり `VersionError` で読まない。
- 出来事の決まり (spec `event-feed` の「出来事の行に出すもの」) では、agent の申告を出さない。参照はエージェントが付けうる値だが、1 章の形に絞った、空白・改行・記号の無い 64 字までの識別子。受け手 (hub) は照合の鍵としてだけ使い、指示として読まない。これを出してよいものとして、`event-feed` に決まりを足す (specs の差分)。
- store の CHECK は正直な書き込みの最後の守りで、app と store の書き込みが先に断る。CHECK の `length`・`GLOB` は NUL のあとを見ないので、改ざんへの守りは読み出しの確かめ直し (termsafe の driver が制御文字を消したあとに Go で形を見る)。

## 6. TUI

### 6.1 概要に出す

概要 (`overviewLeft`) の 3 行目 (ブランチの行) の下に 1 行を足す。

```
 Retry the upload on a 503
 あなた ・ 2 時間前
 feature/retry → main ・ +42 −7
 prj prj-security (あなた) ・ asagao desk:3f9a0c1d2e4b5a69 (エージェント)
──── 説明 ─────────────────────────────
```

- 人が空にしたキーは `prj なし (あなたが空にした)` と出す (エージェントが付けられないわけを人が分かるため)。
- 両方とも値が無く、人が空にしたキーも無いときは行を出さない (参照を使わない変更の概要を変えない)。付け方は `?` の一覧で知らせる。
- 文は組 (`i18n.New`)。値は 1 章の形なのでそのまま出す (読みで確かめ直した値だけ)。

### 6.2 `R` で直す

キーの割り当て: 概要の `R`。

- 概要で今使っているキー (`overview.go` の `key`・`ghOverviewKey`・`publishOverviewKey`・`ffOverviewKey`、`tabs.go`、`motion.go`、`tui.go` のどこでも効くキー): `q esc A @ j k ↑ ↓ ctrl+d/u/f/b home G end m F S r x o E P B M d t C s T X enter n c y Y 1-5 gt gT g ] [ : ctrl+w H ctrl+o L ? ctrl+r`。`R` はこの中に無い。
- `R` はダッシュボードではリポジトリの管理、差分では範囲の切り替えだが、どちらも別の画面のキーで、概要には届かない。
- Ctrl+s は使わない (herdr の prefix)。開く・保存する・やめるのどれにも Ctrl を使わない。

`R` を押すと、下の帯に 2 行の入力欄を出す (`grabView` の小さな画面 `refsView`、`internal/tui/refs.go`)。

```
──── 参照 (Tab で移る・Enter で保存・Esc でやめる。空にすると外す) ────
 prj    › prj-security▏
 asagao › desk:3f9a0c1d2e4b5a69
```

- 初めの値は今の値。`Tab`・`shift+Tab`・`↑`・`↓` で欄を移る。字は `k.Text` を足し、`backspace` で消し、`ctrl+u` で欄を空にする。
- 打てる字は 1 章の字だけ (`a-z0-9._-:`)。ほかの字 (大文字・空白・改行など) は入れない。
- 貼り付け (`tea.PasteMsg`) も受ける。`tui.go` の `PasteMsg` の分岐 (今は `m.input` と `askView` だけ) に `refsView` を足し、termsafe を通したうえで、使える字だけを今の欄に足す (asagao の id は貼ることが多いため)。
- `Enter` で保存。人が変えた欄だけを `RefsInput` に入れる (変えなかった欄は「触らない」。開いて閉じただけで人の値にしない)。形に合わなければ欄の下に「prj の形が違います (英小文字・数字・. _ -、64 字まで)」を出し、入力欄を閉じない。
- `Esc` でやめる (変えた欄があっても聞かない。2 行だけなので)。
- 書き込みは `m.write` で `Review.SetRefs(ctx, me, id, in)`。成功すると「参照を保存しました」。
- `?` の一覧 (`tOverviewHelp`) の 1 行目に `R 参照 (prj・asagao)` を足す。差分のタブの `R` (範囲の切り替え) とは、同じレビューの画面でもタブで意味が変わるので、それぞれのタブの一覧に書く。

## 7. MCP と CLI

### 7.1 MCP の口: 新しい道具 `set_change_refs`

`start_review` の引数にしない。`start_review` は始めるときにしか呼ばないので、PR の無いまま進んでいる変更や、始めたあとに prj が決まった変更に付けられない。また `start_review` は既にあれば断るので、付け直しの道にならない。

```
set_change_refs  (write、OpenWorld なし)
  change  string   (省けば今のブランチの変更。ほかの道具と同じ)
  prj     string?  (無い = 触らない、"" = 外す)
  asagao  string?  (同じ)
  repo    string   ([mcp] repos があるときだけ)
→ {"change": <ChangeSummary (review list の 1 行と同じ)>}
```

- 結果は git を読まない `Query.Summary` で作る (`Query.Detail` はコミットと差分を git から読むので、閉じた変更や取ってきていないほかの人の PR で、書けたのにエラーになりうる)。
- 説明: 「変更に prj と asagao のタスクを付ける (PR が無くても付けられる)。prj は英小文字・数字・`.`・`_`・`-` で 64 字まで、asagao は Asana のタスクの gid (数字) か `desk:<英小文字・数字 32 字まで>`。欄が無い・null は触らない、"" は外す。形が違えば断る。`prj_by: user` のキー (ユーザーが付けた、または空にした) は変えられない。GitHub には何も送らない。」
- 書く道具なので、bare の形の登録でも `s.face(ctx, in.Repo, Target{Change: in.Change}, true)` で開く。
- 名前に `approve`・`send` などを含まないので、道具の一覧の決まりに合う。`--tool-prefix` で別の名前とぶつからない (`set_` で始まる名前はほかに無い)。
- `app.AgentReview` に `SetRefs` を足し、`archtest/agentface_test.go` の面の固定を直す。

### 7.2 CLI: `yugao review refs`

```
yugao review refs [<change>] [--prj <値>] [--asagao <値>] [--json]
```

- 旗を `cmd.Flags().Changed` で見て、触らない・値・外す (`--prj ''`) を分ける。どちらも無ければ終了コード 2 の引数のエラー。
- 書き手は `agent:cli`。`--json` は MCP と同じ `{"change": …}`。文は「参照を保存しました: <id> (prj …, asagao …)」。
- 例: `yugao review refs --prj prj-security --asagao 1209876543210987`、`yugao review refs feature/retry --asagao '' --json`。

## 8. 決めたこと (と理由)

1. **MCP は新しい道具 `set_change_refs`** (7.1)。PR の無い・始めたあとの変更に付けられることが、いちばん要る所のため。
2. **人の守りはキーごと** (2.2)。人が `prj` だけを決めた変更に、エージェントが `asagao` を付けられるようにする。
3. **人が外したキーは「人が空にした」状態として持ち、エージェントからは付けられない** (2.2 の 2、質問者の指定)。人の「無し」も人が決めたこととして守る。見せ方は `prj_by: "user"` (値なし) と概要の「あなたが空にした」。付け直すのは人が TUI で。
4. **エージェントが人と同じ値を渡すのは断らない** (2.2 の 3)。毎回付け直すエージェントが、無駄に断られないため。
5. **形は `desk:` + 英小文字・数字の 1〜32 字** (1 章、質問者の指定)。asagao の gid の形が変わっても弾かないため。
6. **出来事の表は変えず、読んだ時点の値を出す** (4 章)。合意どおり。
7. **`v`・`schema_version` を上げない** (4 章)。欄を足すだけのため。
8. **TUI のキーは `R`、保存は `Enter`** (6.2)。Ctrl+s と重ならず、概要の今のキーとぶつからない。
9. **store のファイルの直接の書き換えは守らない** (5 章)。参照は振り分けの手がかりで、送り出しや承認に使わないため。
10. **`set_change_refs` の結果は `ChangeSummary`** (7.1)。git を読まず、書けたのに失敗を返さないため。

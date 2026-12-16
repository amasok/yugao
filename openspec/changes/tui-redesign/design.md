# 設計: TUI のレビューの部分を作り直す (`tui-redesign`)

このファイルは全体 (残すもの・画面の地図・移動・呼び名・store・CLI と MCP・セキュリティ・決めること)。画面ごとの詳細は次のファイル。

| ファイル | 中身 |
|---|---|
| design-dashboard.md | ダッシュボード (R1)・絞り込み (R1-2)・自分の PR (R1-3)・プレビューのタブ (R2) |
| design-review.md | レビューの画面のタブ (概要・コメント・差分・openspec)・スレッドの状態・スレッドを開いた画面・markdown |
| design-send.md | 下書きの一本化・送る前の確認 (R6・R6-1b・R6-1c・R6-2) |
| design-agent.md | agent の会話と提案 (R3-5・R5)・agent に頼む (R8)・承認待ち (R8-2)・`@f` の worktree |

画面の番号 (R1〜R9) は、利用者と作った案の番号。モックは幅 100 の文字の図で、案 (幅 160) から列を減らしたもの。名前は架空 (acme/*・alice・bob)。

## 1. 今のコードと比べて、残すもの・作り直すもの

| 層 | 残す | 作り直す・足す |
|---|---|---|
| `internal/tui` の土台 | `Model`・積み上げ `stack`・`view` と印の interface (`mdView`・`underView`・`grabView`・`draftView`)・`onTop`/`viewOf`・`data_version` の 1 秒の見張り・入力欄 (`input.go`)・`$EDITOR`・確認の y/N・ヘルプの枠 | 移動の履歴 (`nav.go`、新)・vim の動き (`motion.go`、新)・タブの枠 (`tabs.go`、新) |
| 横断の画面 `cross*.go` | 読み (`app.Cross`・GitHub の検索・60 秒の間隔)・登録・bare と worktree の選び・データなし / 手元にない / 版が違うの確かめ (`enterItem` の中身) | 画面 1・画面 2・まとめの画面の描画とキーを、ダッシュボード (`dash*.go`、新) に置き換える。登録の操作は「リポジトリの管理」(`R`) に移す (決めること 2) |
| リポジトリの中の画面 | 一覧 `listView` の中身 (閉じた変更・`O`・`N`) は「ローカルの変更」のセクションと `is:closed` に移す | `listView` は消す (段階 10) |
| 概要 `overviewView` | GitHub の段・CI・レビュアー・承認の指紋の行 | 「概要」のタブに入れ、PR の説明を左、まとめを右に並べる |
| 差分 `diffView`・`filesView` | 差分の解析・範囲・行の選び・`]`/`[` のファイル送り | 「差分」のタブ。ファイルの木を常に出す。コメントの線の形を分ける。`]`/`[` は `n`/`N` に |
| スレッド・対応 `threadView`・`responseView` | 修正の差分 (`originalCommit..head`)・解決の決まり | 「コメント」のタブ (一覧) と、スレッドを開いた画面 (R3-2d) にまとめ直す |
| 相談 `askView` (`A`) | `agentask` (設定のコマンド・共有フォルダ) | 答えを store の会話に残す。agent のタブと差分の横の欄 (R5) |
| 確認の画面 `sendView`・`reviewSendView` | 組み立て (`app` の respond・review send)・指紋・署名・照合・web と同じ中身 | 1 つの「送る前の確認」(`sendAllView`、新) にまとめ、全文・`+`/`-`・`enter` で差分へ・push を足す。PR を出す・merge・書き換え・早送り・結び付けの確認の画面は今のまま |
| `internal/app` | `Review`・`Query`・`Publish`・`Sync`・承認の核・sender・`planSync` | スレッドの状態 (`thread_status.go`)・openspec の見つけ方 (`openspec.go`)・下書き (`drafts.go`)・会話 (`converse.go`)・頼みごと (`requests.go`)・`@f` の worktree (`fixtree.go`) |
| `internal/domain/review` | スレッド・コメント・`AwaitingOf`・`StartedBy` | 状態の計算 `ThreadStatus` (純粋な関数)。提案と頼みごとの決まり (`proposal.go`・`request.go`) |
| store | 表は全部残す | マイグレーション 16 (5 章) |
| MCP・CLI | 道具と命令は全部残す | 6 章 |

## 2. 画面の地図

```
ダッシュボード (R1)  ── f ─→ 絞り込みを選ぶ (R1-2)
 │ 1 レビュー待ち 2 自分の PR 3 ローカルの変更 4 承認待ち (R8-2)
 │ R ─→ リポジトリの管理 (今の画面 1 の登録の操作)
 │ enter (プレビューのタブのまま)
 ▼
レビューの画面  1 概要 (R3-1) 2 コメント (R3-2・R3-2c) 3 差分 (R3-3) 4 openspec (R3-4) 5 agent (R3-5)
 │ コメントの enter ─→ スレッドを開いた画面 (R3-2d)
 │ 差分の c ─→ 行の下の入力欄 (R4)    差分の A ─→ 差分の横の agent の欄 (R5)
 │ @ ─→ agent に頼む (R8)              S ─→ 送る前の確認 (R6) ─ enter ─→ 差分のその行 (R6-2)
どこでも  ? キーの一覧 (R7)  gh 移動の履歴 (R9)  H/ctrl+o 戻る  L 進む
```

- 起動: リポジトリの外ではダッシュボード。リポジトリの中でも同じダッシュボードを、絞り込み `repo:<そのリポジトリ>` で開く (登録していなければ、その 1 つだけを仮の項目として出す。今の cross-repo-first 段階 4 の `Here` を使う)。
- 自分の変更 (PR を出す前) は「ローカルの変更」の行から同じレビューの画面を開く。タブは概要・コメント・差分・agent (openspec は見つかれば出す)。今の第 1 段階のローカルのレビュー (番・渡す・ラウンド) はそのまま。
- 今の画面のうち、PR を出す (`P`)・merge・書き換え (`E`)・早送り (`F`)・結び付け (`L`)・レビュアー・web の鍵 (`W`) は、レビューの画面の概要のタブから今のキーで開く (中身は変えない)。

## 3. 移動

### 3.1 履歴 (`H`・`ctrl+o`・`L`・`gh`)

- `Model.nav` (`nav.go`) に「場所」の並び (100 まで) と今の位置を持つ。場所は {画面の種類, 変更の id, タブ, ファイルと行, スレッドの id, カーソル, スクロール, 絞り込み}。プロセスの中だけで、保存しない。
- 場所を残すのは: 画面・タブ・セクションを替えたとき、`enter`・`d`・`gt` で飛んだとき、ファイルを替えたとき。`j`/`k` やスクロールだけでは残さない (残す前の場所のカーソルとスクロールは書き換える)。
- `H`・`ctrl+o` で 1 つ戻る、`L` で 1 つ進む。戻ったあとに新しく移ると、先の分は捨てる (ブラウザと同じ)。戻った先では、選んでいた行・スクロール・絞り込みを戻す。行が無くなっていれば同じ段の初め。
- 変更が閉じた・消えた場所は、灰色で残し、選ぶと「この変更はもう開けません」と出して飛ばない。
- 下の帯の右に、いつも `H ← <戻る先> ・ L → <進む先>` を出す (幅 80 では `H ←` と `L →` の矢印と行き先の短い名前だけ)。
- `esc` は「閉じる・上の階層へ」のまま (入力欄・重なりを閉じる → スレッドを閉じる → レビューの画面からダッシュボードへ)。
- 入力欄に字を打っている間は、`H`・`L`・`j` などは字として入る。

### 3.2 vim の動き

| キー | 動き | 置き場所 |
|---|---|---|
| `j`/`k`・`gg`/`G` | 1 つ・先頭・最後 | どの一覧・本文 |
| `ctrl+d`/`ctrl+u`・`ctrl+f`/`ctrl+b` | 半画面・1 画面 | 同上 |
| `1`〜`5`・`gt`/`gT` | タブ (ダッシュボードは `1`〜`4` のセクション、プレビューは `gt`/`gT`) | |
| `]u`/`[u`・`]r`/`[r` | 次・前の新しい返事・自分の返事待ち (ダッシュボードではそれがある PR) | |
| `}`/`{` | 次・前のコメント (確認から飛んだ差分では、送るコメントだけ) | |
| `n`/`N` | 次・前のファイル | 差分 |
| `:42` | 差分の 42 行 (右の行番号。無ければ近い行) | 差分 |

- 2 文字のキー (`gg`・`gt`・`gh`・`]u`・`@r`) は、1 文字目を押したら下の帯に候補を出し、1 秒で消す (`motion.go` の `pending`)。
- 今の `]`/`[` (ファイル送り・前後のスレッド・ブロック) は `n`/`N`・`]u`・`}` に移す。今の `g` (GitHub の読み直し) は `r` (ダッシュボード) と `ctrl+r` (どこでも) にする。

## 4. 呼び名

| 呼び名 | 指すもの | GitHub |
|---|---|---|
| PR の説明 | 作成者が書いた description | PR の body |
| レビュー全体のコメント | レビューを送るときに 1 つ付ける、行に付かない文 | review の body |
| 行のコメント | 差分の行に付くコメント (スレッドになる) | review comment |
| スレッドへの返事 | 行のスレッドへの返事 | review comment の reply |
| 会話のコメント | レビューとは別の、PR の会話のコメント | issue comment |
| 下書き | 送っていない、あなたの (または受け入れた agent の) 文 | — |
| ローカルのメモ | 送る前の確認で外して残した下書き | — |
| agent の提案 | agent が置いた、受け入れ待ちの文・レビューの種類 | — |

「本文」はどの画面・文書・CLI の出力の見出しでも使わない (コメントの中身は「文」「全文」)。今の組 (`i18n.New`) の「本文」は、段階ごとに触る画面で直す。JSON のキー (`body`) は変えない。

## 5. store (マイグレーション 16)

1 つのマイグレーションで足す。既にある行は書き換えない (足す列は既定値で埋まる)。

```sql
-- 頼みごと (@r・@f・@v と、agent に聞く)
CREATE TABLE agent_requests (
  id TEXT PRIMARY KEY,                       -- req_…
  change_id TEXT NOT NULL REFERENCES changes(id),
  kind TEXT NOT NULL CHECK (kind IN ('reply','fix','review','ask')),
  note TEXT NOT NULL DEFAULT '' CHECK (length(CAST(note AS BLOB)) <= 2048),
  threads TEXT NOT NULL DEFAULT '[]',        -- 対象のスレッドの id (JSON、50 まで)
  head_oid TEXT NOT NULL,                    -- 頼んだときの head
  state TEXT NOT NULL CHECK (state IN ('queued','taken','done','failed','canceled')),
  taken_by TEXT, worktree TEXT, result_oid TEXT, result_note TEXT,
  created_by TEXT NOT NULL CHECK (substr(created_by,1,5) = 'user:'),
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
-- agent との会話
CREATE TABLE agent_messages (
  id TEXT PRIMARY KEY, change_id TEXT NOT NULL REFERENCES changes(id),
  request_id TEXT REFERENCES agent_requests(id),
  author TEXT NOT NULL,                      -- user:tui / agent:mcp:<名前> / agent:cli / agent:ask
  body TEXT NOT NULL CHECK (length(CAST(body AS BLOB)) BETWEEN 1 AND 65536),
  path TEXT, line INTEGER,                   -- 行を指すとき (差分の中だけ)
  created_at TEXT NOT NULL
);
-- スレッドを最後に見た時刻と、修正が入ったコミット
CREATE TABLE thread_marks (
  thread_id TEXT PRIMARY KEY REFERENCES threads(id),
  seen_at TEXT,                              -- あなたが最後に開いた時刻
  touched_oid TEXT, touched_checked_oid TEXT -- 行を変えた最初のコミット / 調べ終えた head
);
ALTER TABLE gh_replies ADD COLUMN request_id TEXT;      -- どの頼みごとの結果か
ALTER TABLE gh_replies ADD COLUMN accepted_at TEXT;    -- agent の提案を人が受け入れた時刻
ALTER TABLE gh_replies ADD COLUMN discarded_at TEXT;   -- 捨てた提案 (会話に残す)
ALTER TABLE gh_replies ADD COLUMN memo INTEGER NOT NULL DEFAULT 0; -- 送る前の確認で外して残した
ALTER TABLE changes ADD COLUMN seen_head_oid TEXT;     -- あなたが前に見た head
CREATE INDEX agent_requests_change ON agent_requests(change_id, state);
CREATE INDEX agent_messages_change ON agent_messages(change_id, created_at);
```

- 上限: 会話は 1 つの変更に 2,000 件、頼みごとは 1 つの変更に開いたもの (`queued`・`taken`) 3 つ、全体で 200 件 (古い `done` から消してよい)。
- 今の `comments.seen` (新しいコメントの印) はそのまま使う。`thread_marks.seen_at` は、`seen` を 1 つずつ立てずに「最後に見たあと」を時刻で比べるため (GitHub の編集も拾う)。移行のとき、`seen = 1` のコメントだけのスレッドは `seen_at` を移行の時刻にする (初めに全部が「新しい返事」にならないように)。
- 移行の前の写し (`backups/`) は今の仕組みのまま。

## 6. CLI と MCP

TUI でできることを、書き手の決まりの中で CLI と MCP にも置く。人だけができること (受け入れる・承認・送る・push・頼む・見た印) は、MCP・CLI に出さない (書き手 `agent:*` には `Can` が許さない。今の「MCP に承認と送り出しの道具を出さない」の続き)。

| できること | TUI | CLI (`agent:cli`) | MCP (`agent:mcp`) |
|---|---|---|---|
| ダッシュボードの数 | R1 | `status --json` の `threads` (状態ごとの数) | `get_status` の同じ欄 |
| スレッドの状態 | コメントのタブ | `thread list --state new,unreplied,waiting,fixed,resolved,others` と、出力の `status` | `list_threads` の `status` と引数 `state` |
| openspec を読む | openspec のタブ | `yugao openspec list` / `show <変更名> [--file tasks.md]` | `get_openspec` (新) |
| 下書きと提案を読む | 送る前の確認・承認待ち | `yugao draft list [--json]` | `list_drafts` (新) |
| 行・返事の提案を置く | — | `thread draft-reply` (今のまま。結果は提案) | `draft_reply` (今のまま。結果は提案) |
| レビュー全体のコメントの案 | — | `review propose --body` (足す) | `propose_review` に `body` (足す) |
| 会話を読む・書く | agent のタブ・R5 | `yugao agent messages` / `say <文> [--path --line]` | `list_messages`・`post_message` (新) |
| 頼みごとを受け取る | (頼む側) | `yugao agent requests` / `take <id>` / `finish <id>` | `wait_for_request`・`take_request`・`finish_request` (新) |
| 頼む | `@r`・`@f`・`@v` | 出さない (人の操作) | 出さない |
| 受け入れる・直す・捨てる | `a`・`e`・`x` | 出さない | 出さない (agent は自分の提案を取り下げるだけ: `finish_request` の `withdraw`) |
| 承認・送る・push | 送る前の確認 (と web) | 出さない | 出さない |

- 新しい道具は 7 つ: `get_openspec` (`name` を省くと見つけた変更の一覧)・`list_drafts`・`list_messages`・`post_message`・`wait_for_request`・`take_request`・`finish_request`。`[mcp] repos` のときは今と同じく `repo` が付く。`--tool-prefix` の表・`guides.go` の案内・`testdata/repos_off.golden.json` も足す。
- `wait_for_request` は今の `wait_for_review` と同じ待ち方 (store の `data_version` を見る、長くて 10 分)。頼みごとと番の両方を待てるよう、`wait_for_review` の結果に `requests` (待っている頼みごとの数) を足す。
- 出力は今と同じく readmodel の型を termsafe の JSON で、CLI の `--json` と MCP は同じ形 (今の「出力の形をそろえる」)。

## 7. セキュリティ

### 7.1 コメントの markdown を整えて出すときの、端末の制御文字

- 整える道は今の `mdrender` だけ (描く前と後の termsafe、SGR 以外のエスケープの除去、リンクは `文字 ⟨URL⟩`、上限、同時に 1 つ)。新しく描くもの (コメントのタブ・送る前の確認の全文・openspec のファイル・agent の会話・PR の説明) も、`mdrender.Render` か `Cached` を通す。自分で ANSI を組まない。
- 原文 (`m`) は termsafe を通した文 (`termsafe.Text`) に、記号 (`>` `|` `-` `` ` `` `#`) を灰色にする色だけを yugao が付ける。色は yugao の組んだ SGR だけで、元の文の `ESC` は残らない。
- OSC 8 (端末のリンク)・画像・HTML は出さない。HTML のコメント (`<!-- -->`) は今と同じく「隠した文があります」の印 (`hidden_html`) にして中身を出さない。
- 1 つのコメントを描くのは 64 KiB まで、超えたら切って「続きは o でブラウザで」を出す。描く幅は欄の幅で、表は欄に収まらなければ原文にする。
- 書いた人の名前・ファイル名・ブランチ名・コミットの題も termsafe を通し、1 行に畳む (`textfit.OneLine`)。「● あなた:」のような印をまねた文は、印の列 (yugao が描く) と文の列を分けて見分ける (今の「他者の文の示し方」)。

### 7.2 PR の説明から拾う openspec のパス

- 拾うのは `openspec/changes/<名前>/` (と `openspec/changes/archive/<名前>/`) の形の文字列と、バッククォートの中の変更名だけ。`<名前>` は `^[a-z0-9][a-z0-9._-]{0,99}$` で、`.`・`..`・`/` を含まない。合わないものは捨てる。1 つの PR で 8 変更まで。
- 読むのは作業ツリーではなく git のオブジェクトだけ (`gitrepo` の `ls-tree` と `File(oid, path, limit)`)。ファイルシステムを開かないので、リンクや作業ツリーの外に出ない。
- 読む oid は 2 つだけ: PR の head (手元に取ってある oid) と、既定のブランチのリモートの追跡 (`refs/remotes/<remote>/<既定>`)。どちらも yugao が決め、PR の文からは選ばない。取りにいかない (`GIT_NO_LAZY_FETCH`)。
- 木の中で `openspec/changes/<名前>/` の下だけを見る。モードが `100644`・`100755` の blob だけを読み、`120000` (シンボリックリンク)・`160000` (submodule) は「読めない種類」と出す。`.md` だけ、1 つ 256 KiB・1 変更 64 ファイル・深さ 4 まで。
- 見つけた所 (PR の説明の何行目・誰のコメント) は出すが、名前が木に無ければ「見つかりません」とだけ出し、ほかの場所を探さない。

### 7.3 agent からの入力

- 書き手は入り口が決める (MCP は `agent:mcp:<名前>`、CLI は `agent:cli`)。引数で書き手を渡せない。
- 大きさ: 会話 64 KiB・提案の文 65,000 バイト (今の下書きと同じ)・一言 2 KiB・頼みごとの結果の文 4 KiB・会話は 1 変更 2,000 件。超えたら断る。
- 行を指すもの (会話の `path`・`line`、行の提案) は、今の「差分の中の行だけ」の検証 (`anchor`) を通す。パスは差分の解析結果との一致で比べ、agent の文字列を git の引数に渡さない。
- agent の文は、出すときに termsafe を通し、agent の印 (◆) を yugao が付ける。提案を受け入れても、書き手の記録 (提案は agent、受け入れは人) は残す。
- agent ができないこと: 受け入れ・承認・送信・push・頼む・見た印・メモにする。`Can` の表に足し、archtest の `agentface_test.go` の面のメソッドの一覧で固定する。
- agent の申告 (「テストが通った」など、`finish_request` の `result_note`) は、確かめていない文として「agent の申告」と添えて出す。
- 書き込みの回数の上限 (1 時間 600 回) に新しい道具も数える。`wait_for_request` は数えない。

### 7.4 `@f` で worktree を書き換える範囲

詳細は design-agent.md 5 章。要点:

- 対象は自分の PR で、head のリポジトリが同じもの (fork の PR は断る)。
- yugao が `<メインの作業ツリー>/.worktrees/yugao-fix-<PR>` を、ブランチ `yugao/fix-<PR>` (PR の head の oid から) で作る。作るときはフック・フィルター (smudge)・LFS を動かさない (早送り `fastforward.go` と同じ確かめ: `core.hooksPath` を空のフォルダに、リポジトリの設定に filter・`core.fsmonitor` などがあれば作らずに断る)。既に同じパスがあり yugao が作ったものでない (印のファイル `.git` の gitdir が違う・シンボリックリンク) なら断る。
- agent に渡すのはパスだけ。agent がその外を書くことは yugao には止められないので、yugao が使うもの (push するもの) をこの worktree のブランチのコミットだけに限る:
  - ブランチの先が、頼んだときの head の子孫であること (早送りだけ)。コミットは 20 まで、差分は 2 MiB・200 ファイルまで。
  - 作業ツリーに書きかけ (コミットしていない変更) があれば「書きかけがあります」と出し、受け入れられない。
  - `.github/`・`.gitmodules`・`.gitattributes`・シンボリックリンク・実行の印の変化は、確認の画面で別の印 (⚠) を付けて先頭に出す。
- push は今の `push_branch` (承認した oid を fast-forward だけで、PR の head のブランチへ) を使う。承認は送る前の確認で人がしたときだけ。
- 捨てる (`x`) と、worktree とブランチを消す (`git worktree remove --force` と `branch -D`。yugao が作った印があるものだけ)。

## 8. 決めること

1. **agent に頼みごとを届ける道**
   - A (おすすめ): store に積み、MCP でつながった agent が `wait_for_request` で受け取る。agent はいつもの会話の中で動くので、`@f` で手元のファイルを直せる。つながっていないときは承認待ちに「agent がつながっていません」と出す。
   - B: 設定のコマンド (`[agent]`) を yugao が動かす (今の相談と同じ)。返信案・レビューは作れるが、`@f` は空の一時フォルダで動くので直せない。
   - C: A と B の両方 (`ask` と `@r`・`@v` は B でも、`@f` は A だけ)。
2. **今の画面 1 の登録の操作 (`a`・`x`・`p`・`P`・`g`) の置き場所**
   - A (おすすめ): ダッシュボードの `R` で開く「リポジトリの管理」の画面 (今の画面 1 の行とキーをそのまま使う)。
   - B: 絞り込みの画面 (`f`) のリポジトリの欄に置く。
3. **まとめの画面と、リポジトリの中の「すべての変更」の一覧 (閉じた変更・`O`・`N`)**
   - A (おすすめ): 消す。閉じた変更は「ローカルの変更」と「自分の PR」で `is:closed`、`O`・`N` はダッシュボードの行で足りる。
   - B: `R` の画面から開けるように残す。
4. **`@f` の結果のテストを yugao が流すか** (案の R6-1c の「t テストをもう一度流す」)
   - A (おすすめ): 流さない。yugao はリポジトリのコードを動かさない (今の決まり)。テストは agent の申告として出し、もう一度流すのは「@f に一言を足して頼み直す」で。
   - B: 設定に書いたコマンドを worktree で動かす (シェルなし・環境を外す)。
5. **送る前の確認で、agent の受け入れ待ちの提案を `space` で入れたとき**
   - A (おすすめ): 入れると同時に受け入れたことにする (書き手の記録は「agent → あなた」)。案の R6 のとおり。
   - B: 入れられない。先に承認待ちか agent のタブで受け入れる。

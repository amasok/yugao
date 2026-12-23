# approval-groups Specification

## Purpose

エージェントが承認待ちの画面を 1〜10 件の組にして承認してほしい理由を付け、人が TUI・web で組ごとに確かめて 1 回で承認する (外す・戻す・捨てるは人だけ) ための決まり。

## Requirements

### Requirement: 承認の組を作る
エージェントは MCP の `group_approvals` か CLI の `yugao approval group --file` で、1 つのリポジトリの承認待ちの画面 1〜10 件 (`{change, kind, group?}`、1 つの変更から 1 件) と任意の理由から組を作れる (MUST)。各件は store だけの段で開くかを判じ (GitHub を読まない)、1 件でも開かない画面があれば、何件目とそのわけを返して何も書かない (MUST)。組は 1 つの Tx で全部書くか、何も書かない。各件は、作ったときのエージェントが置いた中身の指紋 (store と git だけで作る) に結ぶ。組を作る口は承認しない。
根拠: Issue #213 の合意 1-A、design-store.md 3 章

#### Scenario: 3 件の組
- **WHEN** エージェントが `group_approvals` に、開く `respond_pr` 2 件 (`group: "req-7"`) と `edit_pr` 1 件と理由を渡す
- **THEN** `grp_` で始まる組の id と 3 件と `reason_kept: true` が返り、`list_approvals` の 3 件に同じ `group_id` と `has_rationale: true` が付き、偽の GitHub には何も届かず (読みも無い)、承認の行は書かれない

#### Scenario: 開かない画面がある
- **WHEN** 3 件目がエージェントの番の変更の `respond_pr` である組を作る
- **THEN** `items[3]` とわけを返し、組も件も書かない

#### Scenario: 形の誤り
- **WHEN** 11 件、同じ変更 2 回、知らない `kind`、`group` に `/` を含むか 65 文字、のどれかを渡す
- **THEN** 何件目のどの欄かを返して何も書かない

#### Scenario: 同じ中身の重なり
- **WHEN** 外しておらず承認していない件として組に入っている画面を、中身が同じまま別の組に入れようとする
- **THEN** 前の組の id を言って断る

### Requirement: 承認してほしい理由
組の理由は任意で、500 文字かつ 20 行 (`\n`・U+2028・U+2029 で数える) まで (MUST)。超えたら断り、切らない。正しくない UTF-8、改行とタブを除く C0、DEL、C1 を含む理由は断り、誤りの文に理由の中身を写さない (MUST)。双方向の書式文字・見えない文字は断らず、見える形 (`⟨U+202E⟩`) にして書く。理由は作ったあと変えない。理由は確認の画面・組の画面・`approval show`・`get_approval` に全文、TUI と web の一覧に 1 行目だけ出し、`approval list --json`・`list_approvals` には `has_rationale` だけを出す。出来事・承認の記録・GitHub には出さない (MUST NOT)。
根拠: Issue #213 の合意 4 と、asagao にそろえた 500 文字・20 行 (design-store.md 4 章)

#### Scenario: 上限
- **WHEN** 501 文字の理由、21 行の理由 (U+2028 で区切った行を含む) を渡す
- **THEN** どちらも断り、組を書かない

#### Scenario: 制御文字
- **WHEN** ESC・`\r`・U+0085・正しくない UTF-8 を含む理由を渡す
- **THEN** 何文字目の何かを返して断り、誤りの文に理由の文が無い

#### Scenario: 見えない文字
- **WHEN** U+202E を含む理由で組を作り、TUI の組の画面と `get_approval` を見る
- **THEN** `⟨U+202E⟩` と出て、TUI では各行の頭に `│` が付き、枠の見出しに書き手と「確かめていません」が出る

#### Scenario: 出さない所
- **WHEN** 理由のある組の件を承認して送ったあと、`list_events`・`approval list --json`・`approval show --json` の記録を読む
- **THEN** 理由の文はどこにも無く、`approval list --json` の件には `has_rationale: true` だけがある

### Requirement: 組の件を外す・戻す
人は TUI と web で、承認する前の組の件を外せ、戻せる (MUST)。同じ `group` の件は一緒に外れ、一緒に戻る (MUST)。外した件は単独の承認待ちに戻る。承認した件は外せない。MCP と CLI には外す・戻す口を置かない (MUST NOT)。
根拠: Issue #213 の合意 2-B と、asagao にそろえた外せない組 (design-approve.md 3 章)

#### Scenario: 外せない組
- **WHEN** TUI の組の画面で `group: "req-7"` の 1 件に `x` を押し、確かめで `y` を押す
- **THEN** 同じ `req-7` の件もすべて外れ、`u` で両方が戻る

#### Scenario: エージェントは外せない
- **WHEN** エージェントの書き手 (`agent:cli`・`agent:mcp:x`) で外す口を呼ぶ
- **THEN** actor の表で断り、何も変わらない

#### Scenario: Ctrl+s
- **WHEN** 組の画面で Ctrl+s を押す
- **THEN** 何も起きない

### Requirement: 組をまとめて承認する
人は TUI の組の画面の `y` (2 回) か web の 1 回の passkey で、組の承認に入る件 (開く・指紋が同じ・外していない件で、同じ `group` に中身が変わった件や開かない件が無いもの) をまとめて承認できる (MUST)。まとめての承認は 1 つの store の Tx で行い、どれか 1 件でも断られたら何も承認しない (MUST)。組の中で待っている画面は、単独では承認できない (外せば単独で承認できる)。送り方は今のまま変更ごと。
根拠: Issue #213 の合意 2-B・3-A と asagao の「まとまりごとの承認」(design-approve.md 2 章)

#### Scenario: 中身が変わった件
- **WHEN** 組を作ったあとにエージェントが 1 件目の下書きを書き換え、人が組の画面を開く
- **THEN** 1 件目は「中身が変わった」になり、同じ `group` の 2 件目もまとめての承認に入らず、ほかの件だけを承認できる

#### Scenario: GitHub だけの変化
- **WHEN** 組を作ったあとに、GitHub の PR の状態や viewer だけが変わる
- **THEN** 件は「中身が変わった」にならない

#### Scenario: 全部か無しか
- **WHEN** まとめての承認の Tx の中で 2 件目の build が断られる
- **THEN** 1 件目も承認されず、承認の行は 1 つも書かれない

#### Scenario: 単独の承認を断る
- **WHEN** 組で待っている画面を、TUI の確認の画面の `y` か web の 1 画面の承認で承認しようとする
- **THEN** 組の中であることを言って断り、何も承認しない

#### Scenario: 送る途中の失敗
- **WHEN** 2 件をまとめて承認し、送る途中で 2 件目が GitHub に断られる
- **THEN** 1 件目は送れたまま、組の見出しに「送った 1/2」と失敗の数が出て、2 件目は単独で承認し直せ、送れると「送った 2/2」になる

#### Scenario: web の範囲
- **WHEN** web の begin で、組の承認に入る件の一部だけを選ぶか組とほかの画面を混ぜる、または begin のあとに TUI で 1 件が外される・戻される
- **THEN** begin は断られるか、finish は何も承認しない

### Requirement: 組を捨てる
人は TUI と web で組を捨てられる (MUST)。捨てると組を閉じ、`waiting` の件 (中身が作ったときと同じ件) のエージェントの案 (`edit_pr`・`link_pr` の案、`review_pr` の種類と送り方の案) を捨て、ほかの件は単独の承認待ちに戻る。下書きは捨てない。MCP と CLI には捨てる口を置かない (MUST NOT)。
根拠: asagao の「捨てる」に近い形 (design.md 1 章、design-approve.md 3 章)

#### Scenario: 捨てる
- **WHEN** `respond_pr` と `edit_pr` の組を TUI の `d` と `y` で捨てる
- **THEN** `edit_pr` の案が消え (中身が変わった件の案は残る)、`respond_pr` は単独の承認待ちとして一覧に出て、その下書きは残り、組は一覧から消える

### Requirement: 組を読む
`approval list --json`・`list_approvals` は、組に入っている件に `group_id`・`group`・`has_rationale` を、上に組ごとの数 `groups[]` を出す (版 2 のまま欄を足す)。`approval show --json`・`get_approval` は、組の件の画面に `approval_group` (id・状態・書き手・理由の全文 `rationale`・仲間の件と状態) を出す (MUST)。前の版の store は、今のとおり「古い版」として出し、移さない。
根拠: design-ui.md 4 章

#### Scenario: 古い store
- **WHEN** マイグレーション 23 の前の store を `approval list --json` で読む
- **THEN** 今のとおり「古い版」と出て、store は移さない

### Requirement: 組の承認の前に APPROVE の件数を出す
TUI の組の画面は、`y` の 1 回目の要点に `APPROVE` で送る件数と、そのうちエージェントの案のままの件数を、2 回目の `y` の案内のすぐ上に注意の色で出さなければならない (MUST)。人が選んだ `APPROVE` も数え、pending に積むものは数えず、0 件なら出さない。案のままの件には `[agent の案]` と理由を付ける。画面が低くても、この行と案内は隠さない。
根拠: Issue #303 (approve-proposal の design.md 4 章)

#### Scenario: 3 件の組
- **WHEN** 設定が有効で、`APPROVE` の案 2 件とコメントの案 1 件の組の画面で `y` を 1 回押す
- **THEN** 「APPROVE で送る: 2 件 (うち agent の案のまま 2 件)」が出て、偽の GitHub にはまだ何も届かない

#### Scenario: 2 回の y の間に書き換わる
- **WHEN** `y` の 1 回目のあとに 1 件の案の理由と、組の行の指紋が store で書き換わり、`y` をもう一度押す
- **THEN** 1 件も承認されない

#### Scenario: 低い画面
- **WHEN** 10 件の組を高さ 20 の端末で開いて `y` を 1 回押す
- **THEN** 件数の行と「もう一度 y で承認」が見えていて、省いた要点の数が出る

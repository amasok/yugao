## ADDED Requirements

### Requirement: ほかの PR のものを気づかずに送らない
まとめて頼まれた PR が並ぶ「送るもの」は、開いた PR でないほうでは、組に入った種類の行だけに初めのチェックを付け、`y` の案内に PR の数と件数を出す (MUST)。
根拠: Issue #419 (send-all の design.md 3.3)

#### Scenario: 相手の PR の書きかけ
- **WHEN** PR A と B の `respond_pr` の組があり、B に見たあとの題と本文の案もある状態で、A で `S` を押してそのまま `y` を押す
- **THEN** B の題と本文は送られず、一覧に残る

## MODIFIED Requirements

### Requirement: 組の件を外す・戻す
人は web で、承認する前の組の件を外せ、戻せる (MUST)。TUI では「送るもの」の `space` で件を入れ外しし、外した件は組に残る。同じ `group` の件は一緒に外れ、一緒に戻る (MUST)。承認した件は外せない。MCP と CLI には外す・戻す口を置かない (MUST NOT)。
根拠: Issue #419 (send-all の design-approve.md 5 章)、Issue #213 の合意 2-B

#### Scenario: 外せない組
- **WHEN** TUI の「送るもの」で `group: "req-7"` の 1 件を `space` で外す
- **THEN** 同じ `req-7` の件もすべて外れ、もう一度 `space` を押すと両方が入る

#### Scenario: エージェントは外せない
- **WHEN** エージェントの書き手 (`agent:cli`・`agent:mcp:x`) で外す口を呼ぶ
- **THEN** actor の表で断り、何も変わらない

#### Scenario: Ctrl+s
- **WHEN** 組の PR が並ぶ「送るもの」で Ctrl+s を押す
- **THEN** 何も起きない

### Requirement: 組をまとめて承認する
人は、TUI の「送るもの」の `y` 1 回か web の 1 回の passkey で、組の件をまとめて承認できる (MUST)。TUI では、組に入った変更で「送るもの」を開くと組のほかの PR も PR の見出しと理由を付けて並び、選んだものだけを承認でき、まだの件は組に残る。同じ `group` の件は片方だけを承認できない (MUST NOT)。web では、組の承認に入る件 (開く・指紋が同じ・外していない件で、同じ `group` に中身が変わった件や開かない件が無いもの) の全部を承認する。まとめての承認は 1 つの store の Tx で行い、どれか 1 件でも断られたら何も承認しない (MUST)。web では、組の中で待っている画面は単独では承認できない。
根拠: Issue #419 (send-all の design-approve.md 5 章)、Issue #213 の合意 2-B・3-A

#### Scenario: 中身が変わった件
- **WHEN** 組を作ったあとにエージェントが 1 件目の下書きを書き換え、人が web で組の画面を開く
- **THEN** 1 件目は「中身が変わった」になり、同じ `group` の 2 件目もまとめての承認に入らず、ほかの件だけを承認できる

#### Scenario: GitHub だけの変化
- **WHEN** 組を作ったあとに、GitHub の PR の状態や viewer だけが変わる
- **THEN** 件は「中身が変わった」にならない

#### Scenario: 全部か無しか
- **WHEN** まとめての承認の Tx の中で 2 件目の build が断られる
- **THEN** 1 件目も承認されず、承認の行は 1 つも書かれない

#### Scenario: 単独の承認を断る
- **WHEN** 組で待っている画面を、web の 1 画面の承認で承認しようとする
- **THEN** 組の中であることを言って断り、何も承認しない

#### Scenario: 送る途中の失敗
- **WHEN** 2 件をまとめて承認し、送る途中で 2 件目が GitHub に断られる
- **THEN** 1 件目は送れたまま、2 件目が失敗のわけとともに「送るもの」に残り、承認し直せる

#### Scenario: web の範囲
- **WHEN** web の begin で、組の承認に入る件の一部だけを選ぶか組とほかの画面を混ぜる、または begin のあとに TUI で 1 件が外される・戻される
- **THEN** begin は断られるか、finish は何も承認しない

#### Scenario: 一部だけを送る
- **WHEN** PR 2 つの組で、1 つ目の PR のものだけを選んで `y` を押す
- **THEN** 1 つ目だけが送られ、2 つ目は組に残る

#### Scenario: 一緒の件
- **WHEN** 同じ `group` の 2 件の片方に、選べる行が 1 つも無い
- **THEN** 両方とも選べず、わけが出る

#### Scenario: TUI の merge
- **WHEN** `merge_pr` と `respond_pr` の組を「送るもの」で全部選んで `y` を押す
- **THEN** 返信だけが送られ、merge は届かない

### Requirement: 組を捨てる
人は TUI と web で組を捨てられる (MUST)。捨てると組を閉じ、`waiting` の件 (中身が作ったときと同じ件) のエージェントの案 (`edit_pr`・`link_pr` の案、`review_pr` の種類と送り方の案) を捨て、ほかの件は単独の承認待ちに戻る。下書きは捨てない。MCP と CLI には捨てる口を置かない (MUST NOT)。
根拠: asagao の「捨てる」に近い形 (design.md 1 章、design-approve.md 3 章)

#### Scenario: 捨てる
- **WHEN** `respond_pr` と `edit_pr` の組を TUI の「送るもの」の `X` と確かめで捨てる
- **THEN** `edit_pr` の案が消え (中身が変わった件の案は残る)、`respond_pr` は単独の承認待ちとして一覧に出て、その下書きは残り、組は一覧から消える

## REMOVED Requirements

### Requirement: 組の承認の前に APPROVE の件数を出す
**Reason**: `y` を 2 回押す組の画面が無くなり、2 回目の前の要点も無くなる。`APPROVE` で送ることと、agent の案のままであることは、「送るもの」のレビューの行にいつも出す。
**Migration**: `review-tui` の「レビューの行に承認と案のままを出す」に移す。web の件数は `web-approval` の「Web の本人確認の前に APPROVE の件数を出す」のまま。

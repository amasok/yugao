## ADDED Requirements

### Requirement: Web で取り込みの案を承認する
`yugao web` は、生きている取り込みの案 (`open` の変更の未承認の案) がある変更に、番を問わず `link_pr` の画面を出し、ほかの画面と同じ本人確認でまとめて承認できる (MUST)。challenge には画面を作ったときの指紋を入れ、承認の直前に GitHub から読み直して作った指紋が challenge の指紋と違えば承認しない。承認すると TUI と同じ署名で結び、`web_approvals` に種類 `link_pr` と指紋の行を書き、outbox には何も積まず、その後に変更を取り込む (取り込みが失敗しても承認と結び付きは残る)。Web では今の `L`・`N` の取り込みと案を捨てることはできない。
根拠: 実装で書く (link-own-pr の design.md 5.4、design-ui.md 2 章、ADR 0117)

#### Scenario: Web で承認して返信を送る
- **WHEN** エージェントが作った取り込みの案を Web で本人確認つきで承認し、取り込みの後に返信を送る画面を承認する
- **THEN** 結び付きの署名が合い、`web_approvals` に `kind = 'link_pr'` の行ができ、偽の GitHub に `reply_thread` が届く

#### Scenario: 本人確認の間に PR が変わった
- **WHEN** `begin` の後、偽の GitHub の head の oid を変えてから `finish` を送る
- **THEN** 承認されず、結び付きの署名も `web_approvals` の行も書かれない

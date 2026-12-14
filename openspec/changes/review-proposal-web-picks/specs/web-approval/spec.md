## ADDED Requirements

### Requirement: Web の確認の画面で選びを変える
`yugao web` は、確認の画面ごとに TUI と同じ選び (送るものの含める・外す、送るときに解決、レビューの種類、送り方、merge の方法、draft、Asana のリンク、今の候補のレビュアーの含める・外す) を出し、`POST /api/screens/pick` で 1 つずつ変えられるようにする (MUST)。受け取るのは画面の id・画面の版 (`rev`)・1 つの選びだけで、守りは今の `POST` と同じにする。選びはサーバーのメモリに画面ごとに持ち、store に書かず、GitHub を読み直さない。選べないもの (画面にない鍵・送れない項目・頼めない候補・許されていない方法・表の外の値) は断って選びを変えない。名前でレビュアーを足すこと・本文を直すことはできない。一覧を読み直すと選びは初めに戻る。
根拠: 実装で書く (review-proposal-web-picks の design-web.md 1・2・5 章)

#### Scenario: 種類と送り方を変えて承認する
- **WHEN** ほかの人の PR のレビューの画面で、種類を「変更の要求」、送り方を「下書きに積む」に変えてから、選んで本人確認で承認する
- **THEN** 偽の GitHub が受けた要求がその内容 (pending review への行のコメント) になり、記録の指紋が変えた後の内容のものになる

#### Scenario: レビュアーを外して承認する
- **WHEN** 返信を送る画面で、初めに選ばれていたレビュアーを 1 人外してから承認する
- **THEN** 偽の GitHub の再依頼にその人は入らない

#### Scenario: ほかのサイトから選びを変える
- **WHEN** ページの CSRF のトークンが無い、または `Origin` が違う `POST /api/screens/pick` を送る
- **THEN** 断られ、その画面の選びも指紋も変わらない

### Requirement: Web の選びと承認を結ぶ
`yugao web` は、選びを変えるとその画面の指紋と見せる中身を作り直し、出していた challenge を捨てる (MUST)。承認の前の作り直しには同じ選びを当てて比べ、`finish` では challenge を作ったときの画面の版と今の版が違う画面を承認しない。
根拠: 実装で書く (review-proposal-web-picks の design-web.md 3 章)

#### Scenario: 選びを変えた後の古い challenge
- **WHEN** `begin` で challenge を受けた後に同じ画面の選びを変え、変える前の challenge に署名した assertion を `finish` に送る
- **THEN** 承認されず、送り出しの行は増えない

## MODIFIED Requirements

### Requirement: 選んだ承認を 1 回の本人確認でまとめて承認する
`yugao web` は、選んだ画面 (20 まで、1 つの変更から 1 画面) をサーバーで作り直し、承認の指紋の全体・出した中身・最後の承認が一覧で見せたときと同じものだけを、指紋をサーバーで混ぜた challenge で 1 回の assertion でまとめて承認する (MUST)。承認のときにブラウザから受け取るのは画面の id と assertion だけで、指紋・中身・書き手を受け取らない。選びは「Web の確認の画面で選びを変える」でサーバーが画面ごとに持つものを使い、作り直した画面にも同じ選びを当てる。承認の口は challenge の元を計算し直して確かめた challenge と比べ、画面が challenge に入っていて、トランザクションの中で作り直した指紋が同じときだけ承認する。承認は画面ごとで、違う画面だけ承認せずにわけを返す。承認の直後に TUI と同じ送り出しを動かし、画面ごとの結果を返す。
根拠: 実装で書く (design.md 4 章、review-proposal-web-picks の design-web.md 3 章)

#### Scenario: 2 つをまとめて承認する
- **WHEN** PR を出す画面と返信を送る画面を選び、ソフトウェアの鍵で 1 回署名して `finish` を送る
- **THEN** 2 つの承認の操作の行が `approved_by = user:web` で記録されて承認の鍵の署名が合い、偽の GitHub に push・PR の作成・返信が届く

#### Scenario: 一覧を見たあとに CI だけが変わる
- **WHEN** merge の画面を一覧で見たあと、CI の状態だけが変わってから `begin` を送る
- **THEN** その画面は外され「中身が変わりました」と返り、challenge に入らない

#### Scenario: 署名の間に中身が変わる
- **WHEN** `begin` のあと `finish` の前に、エージェントが `draft_reply` で返信の本文を直す
- **THEN** 返信の画面は承認されず「中身が変わりました」と返り、ほかの選んだ画面は承認される

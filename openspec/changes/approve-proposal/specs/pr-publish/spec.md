## MODIFIED Requirements

### Requirement: エージェントのレビューの案を初めの値にする
ほかの人の PR のレビューの確認の画面 (TUI の `S`・`approval show`・`yugao web`) は、変更の今の head に結ばれたエージェントの案があれば、その種類と送り方を初めの値にし、案の値の間は「agent の案」の印と理由を出す (MUST)。人が選んだ承認には印を付けない。案の種類が承認 (`APPROVE`) のときは、設定 `[review] approve_proposal` が有効な場合だけ初めの値にする。無効 (既定) なら初めの値にせずコメントのままにし、「agent は承認を勧めています」と注記して人が選ぶ。前の head への案と、あとにレビューを承認した案は初めの値にしない。画面を開いている間に案が変わっても、人が選んだ種類は変えない。
根拠: 実装で書く (review-proposal-web-picks の design.md 4・5 章)、Issue #303 (approve-proposal の design.md 2 章)

#### Scenario: エージェントの案が初めの値になる
- **WHEN** エージェントが今の head に `event: "REQUEST_CHANGES"`・`send_mode: "pending"` の案を置いてから、ユーザーが `S` を押す
- **THEN** 種類が「変更を求める」、送り方が pending で、両方に「agent の案」の印が出て、ユーザーが `y` を押すまで偽の GitHub に何も届かない

#### Scenario: 承認の案は初めの値にならない
- **WHEN** 設定が無いまま、エージェントが `event: "APPROVE"` の案を置いてから、ユーザーが `S` を押して種類を変えずに `y` を押す
- **THEN** 画面の種類はコメントで「agent は承認を勧めています」が出て、偽の GitHub に届く `event` は `COMMENT`

#### Scenario: 設定で許した承認の案
- **WHEN** `approve_proposal = true` で、エージェントが `event: "APPROVE"` の案を置いてから、ユーザーが `S` を押す
- **THEN** 種類は承認で、「agent の案」の印・「agent の案のまま承認します」・理由が出て、`y` を押すまで偽の GitHub に何も届かず、押すと `event` が `APPROVE` で届く

#### Scenario: 作者が push した後の案
- **WHEN** エージェントが `event: "REQUEST_CHANGES"` の案を置いた後に作者が push し、ユーザーが `S` を押す
- **THEN** 種類はコメントで、「前の head への agent の案があります (使っていません)」が出る

## ADDED Requirements

### Requirement: 承認の案を初めの値にする設定は利用者の config.toml だけで効く
yugao は `[review] approve_proposal` を利用者の `config.toml` からだけ読み、確認の画面を作るたびに読み直さなければならない (MUST)。ファイルをほかの人が書ける・読めない・誤りがある・道筋を確かめられない・道筋が登録したリポジトリか今のリポジトリの中にあるときは無効として扱い、設定が真なのに使わないわけを TUI と Web の確認の画面に出す。
根拠: Issue #303 (approve-proposal の design.md 1 章)

#### Scenario: ほかの人が書ける設定ファイル
- **WHEN** `approve_proposal = true` の `config.toml` が `g+w` で、`APPROVE` の案がある変更で `S` を押す
- **THEN** 種類はコメントで、設定を使っていないわけが出る

#### Scenario: リポジトリの中の設定ファイル
- **WHEN** `config.toml` が、登録したリポジトリの中のファイルへのリンクになっている (そのファイルに、多すぎて断られる `[mcp] repos` があってもなくても)
- **THEN** `APPROVE` の案は初めの値にならず、わけが出る

#### Scenario: 設定を切る
- **WHEN** TUI を動かしたまま `approve_proposal` を `false` に書き換えて `S` を押す
- **THEN** 起動し直さなくても `APPROVE` の案は初めの値にならない

### Requirement: 案のままの承認は見せた案と同じときだけ送る
人が種類を選ばず案のまま `APPROVE` で承認するとき、yugao は承認のトランザクションの中で案を読み直し、画面に見せた案 (種類・送り方・理由・書き手・時刻) と同じで、まだ使える案であり、設定も有効なままのときだけ承認しなければならない (MUST)。違えば何も承認しない。確認の画面を読み直して案が変わっていたら、種類をコメントに戻して知らせる。人が選んだ `APPROVE` と pending に積むときは比べない。TUI の `S` では、案のままの `APPROVE` が出てから 1 秒は承認を受けない。
根拠: Issue #303 (approve-proposal の design.md 3 章)

#### Scenario: 画面を開いている間に書き換わる
- **WHEN** 案のままの `APPROVE` の画面を開いている間に案の理由が store で書き換わり、ユーザーが `y` を押す
- **THEN** 承認されず、偽の GitHub に何も届かない

#### Scenario: 案の取り下げ
- **WHEN** 案のままの `APPROVE` の画面を開いている間に、エージェントが `propose_review` の `discard: true` で案を消し、ユーザーが `y` を押す
- **THEN** 承認されず、読み直した画面の種類はコメントになる

#### Scenario: 画面の読み直しで古くなる
- **WHEN** 案のままの `APPROVE` の画面で下書きを直し、その読み直しで作者の push を取り込む
- **THEN** 種類はコメントに戻り、戻したことが `v` を押すまで種類の行の下に出る

#### Scenario: すぐに y を押す
- **WHEN** 案のままの `APPROVE` の画面が出てから 1 秒たたないうちに `y` を押す
- **THEN** 承認されず、待つように出て、1 秒たってからの `y` で送られる

#### Scenario: 失敗のあとの新しい案
- **WHEN** 送り出しが失敗したあとに `APPROVE` の案が置かれ、ユーザーが承認し直しの画面を開く
- **THEN** 設定が有効でも種類は承認にならない

#### Scenario: 自分で選んだ承認
- **WHEN** ユーザーが `v` で `APPROVE` を選んだあとに案が書き換わり、`y` を押す
- **THEN** 今までどおり `APPROVE` で届く

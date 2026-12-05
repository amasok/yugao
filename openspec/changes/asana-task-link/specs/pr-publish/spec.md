## ADDED Requirements

### Requirement: Asana のタスクの URL を本文に入れる
TUI の確認の画面は、開くときに head のブランチを開いている worktree の一番上の `.asana.json` を読み、`task` の gid から yugao が作った `https://app.asana.com/0/0/<gid>` を、承認する本文の末尾に `Asana: <URL>` の行として入れた形で見せる (MUST)。`t` で外せ、もう一度押すと戻る。変更の説明 (`changes.body`) は書き換えない。説明にもう同じ gid の Asana の URL があるとき、足すと本文の上限を超えるときは足さずにわけを出す。head がどの worktree にも開いていないとき、`.asana.json` がないとき、`task` がないときは何も足さない。
根拠: 実装で書く (design.md 2・4・6 章)

#### Scenario: worktree の .asana.json から入れる
- **WHEN** head のブランチを開いている `.worktrees/feat-login` に `{"task": "1203455468597469"}` の `.asana.json` があり、確認の画面で `y` を押す
- **THEN** 偽の GitHub に届く `createPullRequest` の本文が、説明・空行・`Asana: https://app.asana.com/0/0/1203455468597469`・yugao の印の順になり、store の変更の説明は変わらない

#### Scenario: 外して出す
- **WHEN** 同じ状態で、確認の画面で `t` を押してから `y` を押す
- **THEN** 届く本文に `app.asana.com` が含まれない

#### Scenario: ほかの worktree のファイルは読まない
- **WHEN** head のブランチがどの worktree にも開いておらず、TUI を開いた worktree に `.asana.json` がある
- **THEN** 確認の画面に Asana の行は出ず、本文に URL は入らない

#### Scenario: head の worktree を確かめられない
- **WHEN** head のブランチが 2 つの worktree に開いている状態で、確認の画面を開く
- **THEN** 確認の画面は開き、「head の worktree を確かめられません」と出て、本文に URL は入らず、承認はできる

#### Scenario: もう入っている
- **WHEN** 変更の説明に `https://app.asana.com/0/123/1203455468597469` がある
- **THEN** 行は足されず、確認の画面に「本文にもう入っています」と出る

### Requirement: .asana.json を信用しない
yugao は `.asana.json` を sandbox のエージェントが書けるファイルとして扱い、シンボリックリンクでない・普通のファイル・持ち主が今の利用者・64 KiB 以下で、開いたあとも同じファイルで、正しい UTF-8 の JSON のオブジェクト 1 つ (キーは `project`・`section`・`task` だけ、値は文字列) で、`task` が 1〜32 桁の ASCII の数字のときだけ使う (MUST)。使うのは gid の数字だけで、ファイルの中の文字列を URL・本文・画面の文として使わない。使えないときは確認の画面に yugao の決まったわけだけを出し、確認の画面を開くことと承認は止めない。Asana には問い合わせない。
根拠: 実装で書く (design.md 3 章)

#### Scenario: シンボリックリンク
- **WHEN** `.asana.json` がほかのファイルへのシンボリックリンク
- **THEN** リンクの先は開かれず、確認の画面に「.asana.json を読めません」とわけが出て、本文に URL は入らない

#### Scenario: gid でない task
- **WHEN** `.asana.json` が `{"task": "https://evil.example/x"}`
- **THEN** 本文に URL は入らず、確認の画面に「task が gid の形ではありません」と出て、承認はできる

#### Scenario: FIFO
- **WHEN** `.asana.json` が FIFO
- **THEN** 確認の画面は待たずに開き、「.asana.json を読めません」と出る

### Requirement: Asana のタスクの URL を承認に結ぶ
yugao は、確認の画面で入れた (または外した) Asana のタスクの URL を承認の値として扱い、承認するときに `.asana.json` を読み直した値と違えば積まずに画面を出し直し、積むときは指紋と署名した payload に入れる (MUST)。送る直前は `.asana.json` を読み直さず、承認した値で本文を作る。URL を入れない承認の指紋と payload の署名は、この変更の前と同じ値にする。承認し直すときは、前の承認で外したことを引き継ぐ。
根拠: 実装で書く (design.md 5 章、ADR 0100)

#### Scenario: 画面を開いたあとに gid が変わる
- **WHEN** 確認の画面を開いたあとに `.asana.json` の `task` を別の gid に書き換え、`y` を押す
- **THEN** 何も積まずに確認の画面が出し直され、新しい gid の URL が出る

#### Scenario: 承認したあとにファイルが変わる
- **WHEN** 承認したあと、送る前に `.asana.json` を消す
- **THEN** 届く本文には承認した URL が入っている

#### Scenario: payload の URL を書き換える
- **WHEN** 承認したあと、送る前に DB の payload の `task_link` を別の URL に書き換える
- **THEN** 送らずに `held` になる

#### Scenario: 外して承認し直す
- **WHEN** `t` で外して承認した `create_pr` が `held` になり、承認し直す確認の画面を開く
- **THEN** Asana の行は「外しました」のままで、本文に URL は入っていない

#### Scenario: 前から積んである承認
- **WHEN** この変更の前のビルドで承認して積んだ `create_pr` を、この変更のビルドで送る
- **THEN** 指紋が合い、`held` にならずに送られる

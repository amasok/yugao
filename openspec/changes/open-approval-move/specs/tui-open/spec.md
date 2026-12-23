## ADDED Requirements

### Requirement: 「4 承認待ち」を見ているだけなら `--approval` で移る
`cli` から `--approval` の開く先が届いたとき、TUI がダッシュボードの「4 承認待ち」の一覧を見ているだけなら、覚えるだけにせず、その変更の承認の確認画面へ移る (MUST)。絞り込みの入力・選択の画面・y/N の問い・キーの一覧・プレビューの入力が開いているとき、変更に入る途中、プレビューの書き込みの途中は「見ているだけ」に当たらず、覚えるだけにする。最後のキーから 2 秒以内と、移ってから 1 秒以内も同じ。読み直しを待つ間にキーが押されたら、開かずに印を出す。確認画面は帯に開いた先の名前を出し、開いてから 1 秒たつまで `y` を受けない。4 から移ったときは、`esc` で 4 の一覧に戻る。
根拠: Issue #305 (open-approval-move の design.md 2・3 章)

#### Scenario: 一覧を見ているだけ
- **WHEN** 「4 承認待ち」を出して 3 秒キーを押していない TUI に `yugao tui open --approval --json acme/api:add-limiter` を送る
- **THEN** add-limiter の承認の確認画面が「外から開きました: acme/api:add-limiter」の帯付きで開き、答えは `"state":"opened"` で `held_reason` は無い

#### Scenario: 移った直後の y
- **WHEN** 4 から移って開いた確認画面で、開いてから 0.5 秒後に `y` を押す
- **THEN** 承認は始まらず、下の行に「1 秒待ってから y で承認してください」が出る

#### Scenario: 4 に戻る
- **WHEN** 4 から移って開いた確認画面を、`esc` でダッシュボードまで閉じる
- **THEN** 「4 承認待ち」が元の絞りのまま出て、4 にその変更の行があればカーソルはそこにある

#### Scenario: 絞り込みを打っている
- **WHEN** 4 で `/` を押して絞り込みを打ちかけ、3 秒置いた TUI に `cli` から `--approval` の開く先が届く
- **THEN** 打ちかけの文字は変わらず、印が出て、呼ぶ側は `held` を受ける

#### Scenario: キーの一覧を出している
- **WHEN** 4 で `?` のキーの一覧を出して 3 秒置いた TUI に `cli` から `--approval` の開く先が届く
- **THEN** キーの一覧は閉じず、印が出て、呼ぶ側は `held` を受ける

#### Scenario: プレビューの書き込みの途中
- **WHEN** 4 のプレビューで案を受け入れる書き込みが終わっていない TUI に、最後のキーから 3 秒後、`cli` から `--approval` の開く先が届く
- **THEN** 書き込みは止まらずに終わり、印が出て、呼ぶ側は `held` を受ける

#### Scenario: 読み直しを待つ間に押したキー
- **WHEN** ダッシュボードの読み直しの途中に届いた `--approval` に TUI が `opened` と答え、読み終わる前に人が `j` を押す
- **THEN** 読み終わっても確認画面は開かず、印が出て、`ctrl+o` で開ける

#### Scenario: エージェントから
- **WHEN** 「4 承認待ち」を見ているだけの TUI に `from: "mcp:claude"` の `--approval` の開く先が届く
- **THEN** 画面は移らず、印が出る

### Requirement: `held` のわけを `held_reason` に出す
`yugao tui open --json` は、`state` が `held` のとき、わけを `held_reason` に次の語で出す (MUST): `approval` (承認の確認画面か組の画面)・`unfinished` (入力・問い・選択・キーの一覧などが開いている)・`busy` (途中の作業)・`recent_key` (最後のキーから 2 秒以内)・`just_moved` (移ってから 1 秒以内)。重なればこの順の先のものにする。画面・リポジトリ・書いている中身は出さない。TUI は、`cli` からの要求が `why: true` を持つときだけ語を答える。`why` を知らない TUI に `bad request` で断られたら `why` なしで 1 回だけ送り直し、`held_reason` を出さない。
根拠: Issue #305 (open-approval-move の design.md 4 章)

#### Scenario: 確認画面を開いている
- **WHEN** 承認の確認画面を開いている TUI に `yugao tui open --approval --json acme/api:x` を送る
- **THEN** 確認画面は変わらず、標準出力は `"state":"held"`・`"held_reason":"approval"` を含む 1 行で、終了コードは 0

#### Scenario: 書いている中身は出ない
- **WHEN** 返信を書いている TUI と、絞り込みを打っている TUI に、それぞれ `yugao tui open --json acme/api:x` を送る
- **THEN** どちらも `held_reason` は `unfinished` で、入力の種類も文字も答えに無い

#### Scenario: 打っている最中
- **WHEN** 最後のキーから 1 秒の、ほかに何も開いていない TUI に `yugao tui open --json acme/api:x` を送る
- **THEN** `held_reason` は `recent_key`

#### Scenario: 前の版の TUI
- **WHEN** `why` を知らない前の版の TUI に、新しい `yugao tui open --approval --json acme/api:x` を送り、TUI が覚えるだけにする
- **THEN** 開く先は 1 回だけ届き、答えは `"state":"held"` で `held_reason` は無く、終了コードは 0

#### Scenario: 前の版の CLI
- **WHEN** `why` の無い `open` の要求が `cli` から届き、TUI が覚えるだけにする
- **THEN** ソケットの答えは `{"state":"held"}` で、ほかのキーは無い

## MODIFIED Requirements

### Requirement: `yugao tui open` の終了コードと `--json`
`yugao tui open` の終了コードは、渡した (届けただけ・`queued` を含む) 0・断られた 2 (形の誤り・受け口を切った・回数・レーンの TUI が答えない を含む)・受けられる TUI が無い 3 (`not_running`)・そのほか 1 とする (MUST)。`--json` は標準出力に 1 行で、`v` (1)・`delivered`・`state` (`opened`・`held`・`queued`)・`pid`・`lane`・`scope`・`chosen_by`・`candidates`・`tui` を出し、tty は出さない。`held` のわけは `held_reason` に出す (別の要件)。届かないときは `delivered: false` と `reason` を出す。
根拠: Issue #217 (合意の 3・4、asagao#297 とそろえる。tui-open の design.md 5 章)、Issue #221 (approval-lane の design-rename.md)、Issue #305

#### Scenario: 形の誤り
- **WHEN** `yugao tui open add-limiter` (`owner/name` が無い) を実行する
- **THEN** どのソケットにもつながず、終了コード 2 で終わる

#### Scenario: JSON の答え
- **WHEN** リポジトリの外で `--lane prj-security` で起動した TUI に `yugao tui open --lane prj-security --json acme/api:x` で渡し、TUI が移る
- **THEN** 標準出力は `"v":1`・`"delivered":true`・`"state":"opened"`・`"lane":"prj-security"`・`"scope":""`・`"chosen_by":"lane"` を含む 1 行で、終了コードは 0

#### Scenario: 届かないときの JSON
- **WHEN** TUI が動いていないときに `yugao tui open --lane prj-security --json acme/api:x` を実行する
- **THEN** 標準出力は `{"v":1,"delivered":false,"reason":"not_running","lane":"prj-security","candidates":0}` で、終了コードは 3

### Requirement: 受けた TUI は移るか届けるだけにする
開く先を受けた TUI は、形と範囲を確かめ直し (`target` は登録したリポジトリだけ、`approvals_lane` は `ValidLane`)、次のときは移らずに届けるだけにする (MUST): 1.5 秒より遅れて届いた、エージェントから、書きかけがある、最後のキーから 2 秒以内、承認の確認画面か組の画面を開いているときの `--approval`、4 承認待ちを出していて見ているだけでないときの `--approval` (別の要件)、移ってから 1 秒以内。ほかのときは、ダッシュボードに戻って `yugao tui <target>` と同じに開き (`approvals` は 4 承認待ちを `approvals_lane` の絞りで)、`H` で戻れる。移った直後 0.4 秒はキーを捨てる。画面には termsafe を通して 80 字までで出す。
根拠: Issue #217 (合意の 5・6、asagao#297 とそろえる。tui-open の design-tui.md 1・4・5 章)、Issue #221 (approval-lane の design-ui.md 2.1)、Issue #305

#### Scenario: 返信を書いている間に届く
- **WHEN** 返信の入力欄に書いている TUI に `cli` から `acme/web#42` が届く
- **THEN** 入力欄の本文は変わらず、下の行の右に印が出て、呼ぶ側は `held` を受ける

#### Scenario: 閉じたら聞く
- **WHEN** 書きかけで届けた TUI で入力欄を閉じ、「開く先が届いています: acme/web#42 へ移りますか (y/N)」に `n` を押す
- **THEN** 画面は移らず、印が残る

#### Scenario: 書きかけの無い別の画面
- **WHEN** 3 秒キーを押していない、別のリポジトリの差分の画面の TUI に `cli` から `acme/api:add-limiter` が届く
- **THEN** ダッシュボードに戻ってから add-limiter のレビューの画面が開き、下の行が「外から開きました: 」で始まり、`H` でダッシュボードのその行に戻る

#### Scenario: 打っている最中
- **WHEN** 最後のキーから 1 秒の TUI に `cli` から開く先が届く
- **THEN** 画面は移らず、印が出る

#### Scenario: 制御文字を含む target
- **WHEN** 変更の名前にエスケープ文字を含む `open` が届く
- **THEN** TUI は `bad target` で断り、画面にも下の行にも何も出さない

#### Scenario: 承認待ちをレーンで開く
- **WHEN** 3 秒キーを押していない TUI に `cli` から `approvals: true`・`approvals_lane: "prj-a"` が届く
- **THEN** ダッシュボードの 4 承認待ちが `lane:prj-a` の絞りで開く

#### Scenario: 形の違う絞りのレーン
- **WHEN** `approvals_lane: "../x"` の `open` が届く
- **THEN** TUI は `bad target` で断り、画面は変わらない

#### Scenario: 組の画面を開いている
- **WHEN** 組の画面を開いて 3 秒キーを押していない TUI に、`cli` から `--approval` の開く先が届く
- **THEN** 組の画面とその中の選びは変わらず、印が出て、呼ぶ側は `held` を受ける

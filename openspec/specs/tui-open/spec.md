# tui-open Specification

## Purpose

動いている `yugao tui` に、CLI (`yugao tui open`) と MCP (`open_in_tui`) から開く先をこの計算機の UNIX ソケットで渡す決まり。TUI は届いた先へすぐ移るか、書きかけがあるときは印を出して `ctrl+o` か y/N で移る。

## Requirements

### Requirement: TUI は開く先を受けるソケットで待つ
横断の画面で動く `yugao tui` は、`$XDG_STATE_HOME/yugao/tui/` (0700・自分のもの・リンクでない) に、レーンが無ければ `<pid>.sock`、あれば `l-<レーンの鍵>.sock` (0600) を作って待ち、終わるときに消す (MUST)。相手の uid が自分でなければ読まずに閉じる。要求は 2 秒・1 KiB の 1 行の JSON で、`v` は 1、`op` は `info`・`where`・`open`・`status`・`quit`。知らないキー・違う `home` は断る。`open` は `from` の種類ごとに 1 分に 10 回まで。ソケットから承認・outbox への書き込み・送り出しはしない。前の版の `n-<鍵>.sock` は読まず、消さない。
根拠: Issue #217 (tui-open の design.md 1〜3・8 章)、#221、#308・#309 (tui-quit の design.md 2 章)

#### Scenario: ほかの利用者のつなぎ
- **WHEN** 別の uid のプロセスが TUI のソケットにつなぐ
- **THEN** TUI は何も読まずにつなぎを閉じ、画面は変わらない

#### Scenario: 知らないキー
- **WHEN** 同じ利用者が `{"v":1,"op":"open","home":"<同じ>","from":"cli","target":"acme/api:x","approve":true}` を送る
- **THEN** `bad request` で断り、画面は変わらない

#### Scenario: 回数の上限は from の種類ごと
- **WHEN** 1 分のうちに `from: "mcp:claude"` の `open` が 10 回届いたあと、`mcp:claude` の 11 回目と `cli` の 1 回目が届く
- **THEN** 11 回目は `too many` で断られ、`cli` の 1 回目は渡る

#### Scenario: 死んだ TUI のソケットだけを片付ける
- **WHEN** 強制終了した TUI の `<pid>.sock` と、同時に起動してまだ待ち始めていない TUI のソケットがあるフォルダで、`yugao tui open` を実行する
- **THEN** プロセスが無く、つないで断られるレーンの無いソケットだけが消え、起動中の TUI のソケットとレーンのソケットとソケットでないファイルは残る

#### Scenario: 受け口を切る
- **WHEN** `[ui] remote_open = false` の TUI に `open` が届く
- **THEN** `off` で断り、`yugao tui open` は終了コード 2 で終わる

### Requirement: `yugao tui open` で動いている TUI に渡す
`yugao tui open [--lane <レーン> | --to <pid>] [--approval] [--json] <target>` は、`<target>` を動いている TUI 1 つに渡して、すぐ終わる (MUST)。`--lane` はそのレーンの TUI だけに渡し、無ければ別の TUI につながない。`--to` は pid か親の pid がその数の TUI に渡す。どちらも無ければ、レーンの無い・受け口を切っていない TUI のうち、ほかのリポジトリの中で起動したものを除き、1 つだけならそれ、開く先のリポジトリの中のものがあればその中で最後に操作したもの、無ければ最後に操作したものを選ぶ。TUI を新しく起動しない。
根拠: Issue #217 (合意の 2、asagao#297 とそろえる。tui-open の design.md 4・5 章)、Issue #221 (approval-lane の design-rename.md)

#### Scenario: 名指しした TUI が無い
- **WHEN** `prj-a` の TUI だけが動いているときに `yugao tui open --lane prj-b acme/api:x` を実行する
- **THEN** `prj-a` の TUI の表示は変わらず、終了コード 3 で終わる

#### Scenario: 名指しした TUI が答えない
- **WHEN** `prj-a` のレーンのロックは持たれているが、そのソケットにつながらない状態で、`yugao tui open --lane prj-a acme/api:x` を実行する
- **THEN** 終了コード 2 (`not_answering`) で終わり、3 にはならない

#### Scenario: リポジトリの中の TUI を先に
- **WHEN** acme/api の中で起動した TUI と、リポジトリの外で起動した TUI (こちらが後に操作された) が動いていて、どちらもレーンが無く、`yugao tui open acme/api:x` を実行する
- **THEN** acme/api の中の TUI に渡り、`--json` の `chosen_by` は `repo`

#### Scenario: 名前の無い呼び出しは名前のある TUI を選ばない
- **WHEN** `--lane prj-a` で起動した TUI だけが動いていて、`yugao tui open acme/api:x` を実行する
- **THEN** どの TUI にも渡さず、終了コード 3 で終わる

#### Scenario: ほかのリポジトリの中の TUI だけ
- **WHEN** acme/web の中で起動した TUI だけが動いていて、`yugao tui open acme/api:x` を実行する
- **THEN** どの TUI にも渡さず、終了コード 3 で終わる

#### Scenario: 消えたフラグ
- **WHEN** `yugao tui open --name prj-a acme/api:x` を実行する
- **THEN** どのソケットにもつながず、0 でない終了コードで終わる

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
開く先を受けた TUI は、形と範囲を確かめ直し (`target` は登録したリポジトリだけ、`approvals_lane` は `ValidLane`)、次のときは届けるだけにする (MUST): 1.5 秒より遅れて届いた、エージェントから、書きかけがある、最後のキーから 2 秒以内、確認画面か組の画面があるとき・4 承認待ちを出し見るだけでない (別の要件) ときの `--approval`、移ってから 1 秒以内。ほかのときは、ダッシュボードに戻って `yugao tui <target>` と同じに開き (`approvals` は 4 承認待ちを `approvals_lane` の絞りで)、`H` で戻れる。移った直後 0.4 秒はキーを捨てる。画面には termsafe を通して 80 字までで出す。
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

### Requirement: 届いた先は印と ctrl+o で移る
届けるだけにした開く先は、最後に届いた 1 つだけを覚え、下の行の右に印 (`approvals` は `↪ 承認待ち (<レーン>)`) を出し、10 分で捨てる (MUST)。入力欄の外の `ctrl+o` で移り、`[keys]` が効く入力欄 (リポジトリの画面・下見の画面・`@` の頼む画面) の中の `ctrl+o` は横取りせず入力欄に渡す。`ctrl+o` は「戻る」には使わない (`H` は戻る)。エージェントからのものには y/N を聞かない。
根拠: Issue #217 (質問者の追加、asagao#297 とそろえる。tui-open の design-tui.md 3・6 章)、Issue #221 (approval-lane の design-ui.md 2.1)

#### Scenario: エージェントから届く
- **WHEN** 書きかけの無い TUI に `from: "mcp:claude"` の `open` が届く
- **THEN** 画面は移らず、問いも出ず、次に押したキーはいつもどおりに効き、印が出る

#### Scenario: 入力欄の中の ctrl+o は入力欄のもの
- **WHEN** 印のある TUI で、返信の入力欄を開いたまま `ctrl+o` を押す
- **THEN** 画面は移らず、`ctrl+o` は入力欄に渡り (`[keys]` の `input_preview` に設定されていれば確認が開く)、印は「入力欄を閉じてから ctrl+o」の文で残る

#### Scenario: ctrl+o で移る
- **WHEN** 印のある TUI で、入力欄を閉じて書きかけの無いときに `ctrl+o` を押す
- **THEN** 起動時と同じ開き方で移り、印が消える

#### Scenario: 承認待ちの印
- **WHEN** 書きかけの無い TUI に `from: "mcp:claude"` の `approvals: true`・`approvals_lane: "prj-a"` が届き、そのあと `ctrl+o` を押す
- **THEN** 届いたときは印 `↪ 承認待ち (prj-a)` だけが出て、`ctrl+o` で 4 承認待ちが `lane:prj-a` の絞りで開く

### Requirement: `--approval` は確認の画面まで
`--approval` で届いた開く先は、その変更の承認の確認画面まで開く (MUST)。承認 (鍵の確かめを含む) は人だけがする。ソケットから開いた確認の画面は、開いてから 1 秒たつまで承認と中身を変えるキーを受けず、「外から開きました」を出す。ソケットから移ったことで出た y/N の問いも、出てから 1 秒は `y` を受けない。
根拠: Issue #217 (合意の 5・6、tui-open の design-tui.md 5 章)

#### Scenario: 打ちかけの y
- **WHEN** `--approval` で確認の画面が開いた 0.5 秒後に `y` が押される
- **THEN** 承認は始まらず、下の行に「1 秒待ってから y で承認してください」が出る

#### Scenario: 移って出た問い
- **WHEN** ソケットから移ったときにほかの人の PR のレビューを始めるかの y/N の問いが出て、その 0.5 秒後に `y` が押される
- **THEN** レビューは始まらず、1 秒たってからの `y` で始まる

#### Scenario: ソケットからは承認しない
- **WHEN** `--approval` で確認の画面を開いたあと、何もキーを押さずに 1 分たつ
- **THEN** 承認待ちのまま、store に承認も送り出しも書かれない

### Requirement: 起動のときにレーンを付ける
`yugao tui --lane <レーン>` (`yugao --lane` も同じ) は、TUI にレーンを付けなければならない (MUST)。レーンは英数字 (ASCII) で始まり、英数字・`-`・`_`・`.` の 1〜64 字で、大文字と小文字は別。形が違えば終了コード 2、待ち受けられない形のときは終了コード 1、同じレーンの TUI が動いていれば終了コード 4 で、どれも端末を取る前に終わる。レーンのソケットが消されたり置き換えられたりしたら、レーンを持つ TUI が作り直す。レーンは 4 承認待ちの初めの絞りにもなる。`yugao tui --name` は無い。
根拠: Issue #217 (tui-open の design.md 0 章・2.2)、Issue #221 (approval-lane の design-rename.md・design-ui.md 1.2)

#### Scenario: 同じレーン
- **WHEN** `yugao tui --lane prj-security` が動いている間に、もう 1 つ `yugao tui --lane prj-security` を起動する
- **THEN** 後のほうは「レーン prj-security の yugao tui はもう動いています (pid …)」を出して終了コード 4 で終わり、端末を取らない

#### Scenario: 形の違うレーン
- **WHEN** `yugao tui --lane .hidden` を起動する
- **THEN** 終了コード 2 で終わり、ロックもソケットも作らない

#### Scenario: ソケットを消された
- **WHEN** `prj-security` の TUI の `l-<鍵>.sock` が消される
- **THEN** 30 秒のうちに TUI が作り直し、下の行に 1 回知らせ、`yugao tui open --lane prj-security` が届く

### Requirement: 開く先のタブを選ぶ
`yugao tui open <target> --tab agent` と MCP の `open_in_tui` の `tab: "agent"` は、その変更を agent タブで開く先として届けなければならない (MUST)。値は `agent` だけで、ほかの値・`target` なし・`--approval`・`--approvals`・`--approvals-lane` (`approval`・`approvals`・`approvals_lane`)・`web: true` と一緒は、何も届けずに断る (CLI は終了コード 2、MCP は引数のエラー)。受けた TUI は今と同じく表示を移さず印を出し、`ctrl+o` でその変更の agent タブに移る。`tab` を知らない TUI に届けたときは、別の画面で開かせず `refused`・`detail: "old_tui"` で答える。
根拠: Issue #245 (agent-watch の design-status.md 12 章、決めること Q11)

#### Scenario: agent タブで開く
- **WHEN** 動いている TUI に `yugao tui open acme/api:add-limiter --tab agent` を送り、TUI で `ctrl+o` を押す
- **THEN** 変更 `add-limiter` のレビューの画面が agent タブで開く

#### Scenario: 確認の画面と一緒
- **WHEN** `yugao tui open acme/api:add-limiter --tab agent --approval` を動かす
- **THEN** 何も届けずに終了コード 2 で終わる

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

### Requirement: 一覧に版と様子を出す
`yugao tui open --list --json` は、`tuis[]` のそれぞれに、その TUI の `version` (`yugao version` と同じ版) と `activity` (`idle`・`writing`・`busy`) を出す (MUST)。読むだけで、画面・印・`open` の回数を変えない。`info` の答えの形は変えず、別の `op` (`status`) で聞く。前の版の TUI・時間のうちに答えない TUI・形の違う値では欄を出さず、その TUI は一覧に残す。書いている中身・画面の名前・リポジトリは出さない。
根拠: Issue #309 (tui-quit の design.md 1.2・2・6 章)

#### Scenario: 書いている TUI
- **WHEN** 返信の入力欄に書いている TUI があるときに `yugao tui open --list --json` を実行する
- **THEN** その TUI の行に `"version"` と `"activity":"writing"` があり、書いた字はどこにも無く、TUI の画面は変わらず印も出ない

#### Scenario: 前の版の TUI
- **WHEN** `status` を知らない版の TUI が動いているときに `yugao tui open --list --json` を実行する
- **THEN** その TUI は今までの欄で一覧に出て、`version` と `activity` は無い

#### Scenario: 前の版の CLI
- **WHEN** 新しい版の TUI に、前の版の CLI が `info` を送る
- **THEN** 答えのキーは前の版と同じで、一覧にも `tui open` の相手にも出る

#### Scenario: 制御文字のある版
- **WHEN** `version` にエスケープ文字を入れて答えるソケットがある
- **THEN** その行に `version` は出ず、ほかの欄は出る

### Requirement: 様子の決め方
`activity` は、閉じると消えるものや決めている途中のもの (入力・問い・選択・`$EDITOR`・承認の確認画面・組の画面・差分を見るために離れたまとめて送る画面) があれば `writing`、無くて、送信・取り込み・書き込み・merge のあとの片付け・画面の移動の途中なら `busy`、どちらも無ければ `idle` とする (MUST)。ダッシュボードの裏にある、起動したリポジトリの画面 (残したまとめて送る画面・入力・問いと、作業) と下見の画面の作業も数える。裏の読み込み・カーソル・絞り込みの結果・キーの一覧・覚えた開く先の印は数えない。
根拠: Issue #309 (tui-quit の design.md 3.1 章)

#### Scenario: 両方
- **WHEN** 入力欄に書いている間に、PR の取り込みが動いている
- **THEN** `activity` は `writing`

#### Scenario: 裏の送信
- **WHEN** リポジトリの中で起動した TUI がダッシュボードを出し、そのリポジトリの承認した操作を裏で送っている
- **THEN** `activity` は `busy`

#### Scenario: 組の画面
- **WHEN** 組の画面を開いて、中の件の送るものを選んである
- **THEN** `activity` は `writing`

#### Scenario: 裏に残した選び
- **WHEN** リポジトリの中で起動した TUI で、まとめて送る画面から差分へ移り、`esc` でダッシュボードに戻る
- **THEN** `activity` は `writing`。その画面に戻って閉じると `idle`

#### Scenario: 見ているだけ
- **WHEN** ダッシュボードを絞り込んだまま見ていて、裏で一覧を読み直している
- **THEN** `activity` は `idle`

### Requirement: 書きかけが無ければ外から閉じる
`yugao tui quit` を受けた TUI は、`activity` が `idle` で、最後の操作 (キー・貼り付け・クリック・ホイール) から 2 秒たっていれば、`q` と同じ後片付けで終わる (MUST)。そうでなければ何もしない: 画面・下の行・印を変えず、あとで終わることもない。確かめと終わる決定は画面の同じ 1 回の更新で行い、決めたあとに届いたキーは捨てる。要求の締め切り (1.5 秒) を過ぎて画面に届いた頼みでは終わらない。閉じなかったあとも、次の `open`・`quit` を受ける。`[ui] remote_open = false` の TUI は断る。`--force` は無い。
根拠: Issue #308 (tui-quit の design.md 3 章)

#### Scenario: 何もしていない TUI
- **WHEN** 差分の画面を出して 3 秒操作していない TUI に `yugao tui quit` を送る
- **THEN** TUI は確認を出さずに終わり、端末は元に戻る

#### Scenario: 書きかけがある
- **WHEN** 返信を書いて 1 分置いた TUI に `yugao tui quit` を送り、そのあと入力欄を閉じる
- **THEN** 書いた字も下の行も変わらず、印も問いも出ず、入力欄を閉じたあとも TUI は動いている

#### Scenario: 残したあとの次の頼み
- **WHEN** 書きかけで `quit` を残した TUI で、書きかけを閉じて 3 秒たってから `yugao tui open acme/api:x` を送る
- **THEN** TUI はその変更へ移り、答えは `opened`

#### Scenario: 決めた直後のキー
- **WHEN** TUI が終わると決めた直後、終わる前に、入力欄を開くキーと文字が届く
- **THEN** 入力欄は開かず、TUI はそのまま終わる

#### Scenario: 止まっていた TUI
- **WHEN** 止められていた (SIGSTOP) TUI に `yugao tui quit` を送り、10 秒後に TUI を続けさせる
- **THEN** コマンドは `not_answering` で終わっていて、TUI は続けたあとも終わらない

### Requirement: `yugao tui quit` は終わるのを待って答える
`yugao tui quit [--lane <レーン> | --to <pid>] [--json]` は、TUI のプロセスが終わり、そのレーンのロックが空いてから `closed` と答える (MUST)。終わりは pid でなく、TUI が持ち続けるつなぎが切れたことで知る。`--json` は標準出力に 1 行で `v` (1)・`state`・`reason`・`pid`・`lane` を出す。終了コードは `closed` 0、`kept` (`writing`・`busy`・`recent_input`・`off`・`not_answering`・`old_tui`・`ambiguous`) 2、`not_running` 3、10 秒で終わらない `closing` とそのほか 1。形の誤りは標準出力に何も出さず 2。
根拠: Issue #308 (tui-quit の design.md 1・4 章)

#### Scenario: すぐ同じレーンで起こす
- **WHEN** `yugao tui quit --lane prj-a` が 0 で終わった直後に `yugao tui --lane prj-a` を起動する
- **THEN** 終了コード 4 にならずに始まる

#### Scenario: 残したときの JSON
- **WHEN** 書きかけのある `prj-a` の TUI に `yugao tui quit --lane prj-a --json` を実行する
- **THEN** 標準出力は `{"v":1,"state":"kept","reason":"writing","pid":48213,"lane":"prj-a"}` の形の 1 行で、終了コードは 2

#### Scenario: 動いていない
- **WHEN** `prj-a` の TUI が無いときに `yugao tui quit --lane prj-a --json` を実行する
- **THEN** 標準出力は `{"v":1,"state":"not_running","lane":"prj-a"}` で、終了コードは 3

#### Scenario: 前の版の TUI
- **WHEN** `quit` を知らない版の TUI に `yugao tui quit --json` を実行する
- **THEN** `"state":"kept"`・`"reason":"old_tui"` で終了コード 2 になり、TUI の画面は変わらない

### Requirement: 閉じる TUI は 1 つに決まるときだけ選ぶ
`yugao tui quit` は、`--lane` ならそのレーンの TUI だけ、`--to` なら pid か親の pid がその数の TUI を選ぶ (MUST)。どちらも無ければ、レーンの無い・受け口を切っていない TUI が 1 つだけのときにそれを選び、2 つ以上なら、最後に操作したものを推し量らずに `ambiguous` で断って、どれも閉じない。親の pid が同じ TUI が 2 つ以上のときも同じ。`YUGAO_LANE` は読まない。選んだ TUI と、つないだ相手の pid が違えば送らない。
根拠: Issue #308 (tui-quit の design.md 5 章)

#### Scenario: 2 つ動いている
- **WHEN** レーンの無い TUI が 2 つ動いているときに `yugao tui quit --json` を実行する
- **THEN** どちらも動き続け、`"reason":"ambiguous"`・`"candidates":2` で終了コード 2 になる

#### Scenario: レーンのある TUI だけ
- **WHEN** `--lane prj-a` の TUI だけが動いているときに、`--lane` も `--to` も無しで `yugao tui quit` を実行する
- **THEN** その TUI は動き続け、終了コード 3 で終わる

#### Scenario: エディタの中から
- **WHEN** TUI が開いた `$EDITOR` の中から、その TUI の pid で `yugao tui quit --to <pid>` を実行する
- **THEN** `writing` で残り、エディタも TUI も変わらない

### Requirement: 自動で store を移している間の quit
`[store] migrate = "auto"` で store を移している間に `yugao tui quit` を受けた TUI は、`ctrl+c` と同じに扱う (MUST): 今移している 1 つが終わったら、残りを移さずに終わる。このときは「最後の操作から 2 秒」を見ない (「書きかけが無ければ外から閉じる」の例外)。書きかけ・送信中のものがあるときは、今までどおり何もしない。
根拠: Issue #377 (store-auto-migrate の design.md 3 章)

#### Scenario: 移している間に quit が届く
- **WHEN** 2 つの store を自動で移している 1 つ目の途中の TUI に、キーを押した直後に `yugao tui quit` を送る
- **THEN** 1 つ目が移り終わったら TUI は終わり、2 つ目は移さない

#### Scenario: 書きかけがある
- **WHEN** 自動で移している間に入力欄へ字を書いた TUI に `yugao tui quit` を送る
- **THEN** TUI は終わらず、書いた字も変わらない

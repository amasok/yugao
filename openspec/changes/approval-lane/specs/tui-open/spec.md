## MODIFIED Requirements

### Requirement: TUI は開く先を受けるソケットで待つ
横断の画面で動く `yugao tui` は、`$XDG_STATE_HOME/yugao/tui/` (0700・自分のもの・リンクでない) に、レーンが無ければ `<pid>.sock`、あれば `l-<レーンの鍵>.sock` (0600) を作って待ち、終わるときに消す (MUST)。相手の uid が自分でなければ何も読まずに閉じる。要求は 2 秒・1 KiB の 1 行の JSON で、`v` は 2、`op` は `info` か `open`。知らないキー・違う `home` は断る。`open` は `from` の種類ごとに 1 分に 10 回まで。ソケットからは承認・outbox への書き込み・送り出しをしない。前の版の `n-<鍵>.sock` は読まず、消さない。
根拠: Issue #217 (tui-open の design.md 1〜3・8 章)、Issue #221 (approval-lane の design-rename.md 2 章)

#### Scenario: ほかの利用者のつなぎ
- **WHEN** 別の uid のプロセスが TUI のソケットにつなぐ
- **THEN** TUI は何も読まずにつなぎを閉じ、画面は変わらない

#### Scenario: 知らないキー
- **WHEN** 同じ利用者が `{"v":2,"op":"open","home":"<同じ>","from":"cli","target":"acme/api:x","approve":true}` を送る
- **THEN** `bad request` で断り、画面は変わらない

#### Scenario: 前の版の要求
- **WHEN** 同じ利用者が `{"v":1,"op":"info","home":"<同じ>"}` を送る
- **THEN** `bad request` で断る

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
`yugao tui open` の終了コードは、渡した (届けただけ・`queued` を含む) 0・断られた 2 (形の誤り・受け口を切った・回数・レーンの TUI が答えない を含む)・受けられる TUI が無い 3 (`not_running`)・そのほか 1 とする (MUST)。`--json` は標準出力に 1 行で、`v` (2)・`delivered`・`state` (`opened`・`held`・`queued`)・`pid`・`lane`・`scope`・`chosen_by`・`candidates`・`tui` を出し、tty は出さない。届かないときは `delivered: false` と `reason` を出す。
根拠: Issue #217 (合意の 3・4、asagao#297 とそろえる。tui-open の design.md 5 章)、Issue #221 (approval-lane の design-rename.md 2 章)

#### Scenario: 形の誤り
- **WHEN** `yugao tui open add-limiter` (`owner/name` が無い) を実行する
- **THEN** どのソケットにもつながず、終了コード 2 で終わる

#### Scenario: JSON の答え
- **WHEN** リポジトリの外で `--lane prj-security` で起動した TUI に `yugao tui open --lane prj-security --json acme/api:x` で渡し、TUI が移る
- **THEN** 標準出力は `"v":2`・`"delivered":true`・`"state":"opened"`・`"lane":"prj-security"`・`"scope":""`・`"chosen_by":"lane"` を含む 1 行で、終了コードは 0

#### Scenario: 届かないときの JSON
- **WHEN** TUI が動いていないときに `yugao tui open --lane prj-security --json acme/api:x` を実行する
- **THEN** 標準出力は `{"v":2,"delivered":false,"reason":"not_running","lane":"prj-security","candidates":0}` で、終了コードは 3

## REMOVED Requirements

### Requirement: 起動のときに名前を付ける
**Reason**: TUI の名前を承認待ちのレーンと同じ呼び名にそろえるため (Issue #221、利用者の決定)。別名は残さない。
**Migration**: `yugao tui --name <名前>` を `yugao tui --lane <レーン>` に、`yugao tui open --name` を `--lane` に替える。レーンの形は英数字で始まる (`.`・`-`・`_` で始まる名前は使えない)。

## ADDED Requirements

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

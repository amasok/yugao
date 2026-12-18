## ADDED Requirements

### Requirement: TUI は開く先を受けるソケットで待つ
横断の画面で動く `yugao tui` は、`yugao web` と同じ候補のフォルダ (0700・自分のもの・リンクでない) のそれぞれに `tui-<pid>.sock` (0600) を作って待ち、終わるときに消す (MUST)。つないだ相手の uid が自分でなければ、何も読まずに閉じる。要求は 2 秒・1 KiB の 1 行の JSON で、`v` は 1、`op` は `who` か `open`、`from` は `cli` か `agent`、知らないキーがあれば断る。`home` が自分の `HomeMark` と違えば断る。回数は `from` ごとに、`open` は 1 分に 10 回、`who` は 60 回まで。ソケットからは、表示を移す・自分の名前と範囲と最後のキーの時刻を答える、のほかに何もしない。`yugao web` のソケットの振る舞いは変えない。
根拠: Issue #217 (tui-open の design.md 1・2・5 章)

#### Scenario: ほかの利用者のつなぎ
- **WHEN** 別の uid のプロセスが TUI のソケットにつなぐ
- **THEN** TUI は何も読まずにつなぎを閉じ、画面は変わらない

#### Scenario: 知らないキー
- **WHEN** 同じ利用者が `{"v":1,"op":"open","home":"<同じ>","from":"cli","target":"acme/api:x","approve":true}` を送る
- **THEN** `bad_request` で断り、画面は変わらない

#### Scenario: 回数の上限は from ごと
- **WHEN** 1 分のうちに `from: "agent"` の `open` が 10 回届いたあと、`agent` の 11 回目と `cli` の 1 回目が届く
- **THEN** `agent` の 11 回目は `busy` で断られ、`cli` の 1 回目は渡る

#### Scenario: 死んだ TUI のソケットだけを片付ける
- **WHEN** 強制終了した TUI の `tui-<pid>.sock` と、同時に起動してまだ待ち始めていない TUI のソケットがあるフォルダで、新しい TUI が起動する
- **THEN** プロセスが無く、つないで断られる自分のソケットだけが消え、起動中の TUI のソケットとソケットでないファイルは残る

### Requirement: 起動のときに名前を付ける
`yugao tui --name <名前>` は、TUI に名前を付ける (MUST)。名前は英数字 (ASCII)・`-`・`_`・`.` の 1〜64 字で、大文字と小文字は別。形が違うとき、名前を付けられない形 (1 つのリポジトリの画面だけで動く) のときは終了コード 2、待つソケットを 1 つも作れないときは終了コード 1、同じ名前の TUI が動いているときは終了コード 4 で、どれも端末を取る前に終わる。
根拠: Issue #217 (質問者の追加、tui-open の design.md 0 章・2.1・2.2)

#### Scenario: 同じ名前
- **WHEN** `yugao tui --name prj-security` が動いている間に、もう 1 つ `yugao tui --name prj-security` を起動する
- **THEN** 後のほうは「prj-security という名前の TUI が動いています」を出して終了コード 4 で終わり、端末を取らない

#### Scenario: 形の違う名前
- **WHEN** `yugao tui --name prj/security` を起動する
- **THEN** 終了コード 2 で終わり、ロックもソケットも作らない

### Requirement: `yugao tui open` で動いている TUI に渡す
`yugao tui open [--name <名前>] [--approval] [--json] <target>` は、`<target>` (`<owner/name>:<change>` か `<owner/name>#<番号>`) を動いている TUI 1 つに渡して、すぐ終わる (MUST)。名指しがあれば、その名前の TUI だけに渡し、無ければ別の TUI につながない。名指しが無ければ、名前の無い TUI のうち、開く先のリポジトリの中で起動した TUI、次にリポジトリの外で起動した TUI を選び、同じ順位なら最後にキーが押されたものを選ぶ。ほかのリポジトリの中で起動した TUI には渡さない。TUI を新しく起動しない。
根拠: Issue #217 (合意の 2、tui-open の design.md 0 章・3 章)

#### Scenario: 名指しした TUI が無い
- **WHEN** `prj-a` の TUI だけが動いているときに `yugao tui open --name prj-b acme/api:x` を実行する
- **THEN** `prj-a` の TUI の表示は変わらず、終了コード 3 で終わる

#### Scenario: 名指しした TUI が答えない
- **WHEN** `prj-a` の TUI が `$EDITOR` を開いていて `who` に答えず、その名前のロックは持たれている状態で、`yugao tui open --name prj-a acme/api:x` を実行する
- **THEN** 終了コード 2 (`not_answering`) で終わり、3 にはならない

#### Scenario: リポジトリの中の TUI を先に
- **WHEN** acme/api の中で起動した TUI と、リポジトリの外で起動した TUI (こちらが後にキーを押された) が動いていて、どちらも名前が無く、`yugao tui open acme/api:x` を実行する
- **THEN** acme/api の中の TUI に渡る

#### Scenario: 名前の無い呼び出しは名前のある TUI を選ばない
- **WHEN** `--name prj-a` で起動した TUI だけが動いていて、`yugao tui open acme/api:x` を実行する
- **THEN** どの TUI にも渡さず、終了コード 3 で終わる

#### Scenario: ほかのリポジトリの中の TUI だけ
- **WHEN** acme/web の中で起動した TUI だけが動いていて、`yugao tui open acme/api:x` を実行する
- **THEN** どの TUI にも渡さず、終了コード 3 で終わる

### Requirement: `yugao tui open` の終了コードと `--json`
`yugao tui open` の終了コードは、渡した 0・断られた 2・受けられる TUI が無い 3 (`not_running`)・そのほか 1 とする (MUST)。`--json` は、渡したときに標準出力へ `{"v":1,"pid":…,"name":…,"scope":…,"state":"opened"|"held"}` を 1 行出し、tty は出さない。断ったときは標準出力に何も出さず、標準エラーに `<code>: <文>` を 1 行出す。
根拠: Issue #217 (合意の 3・4、tui-open の design.md 3・3.1)

#### Scenario: 形の誤り
- **WHEN** `yugao tui open add-limiter` (`owner/name` が無い) を実行する
- **THEN** どのソケットにもつながず、終了コード 2 で終わる

#### Scenario: JSON の答え
- **WHEN** リポジトリの外で `--name prj-security` で起動した TUI に `yugao tui open --name prj-security --json acme/api:x` で渡し、TUI が移る
- **THEN** 標準出力は `{"v":1,"pid":<TUI の pid>,"name":"prj-security","scope":"","state":"opened"}` の 1 行で、終了コードは 0

### Requirement: 受けた TUI は書きかけを壊さない
`cli` から開く先を受けた TUI は、書きかけ (入力欄が開いている、y/N を聞いている、字を入力として受けている、確認の画面にいる、入る途中・送っている途中) が無ければ、ダッシュボードに戻って起動時の `yugao tui <target>` と同じに開き、`H` でダッシュボードに戻れる (MUST)。書きかけがあれば移らず、下の行に「開く先が届いた: <target>」を出し、最後に届いた 1 つだけを持つ。書きかけが終わったら「<target> へ移りますか (y/N)」と聞き、`y` でだけ移る。TUI は `<target>` の形を自分でも確かめ直し、画面には termsafe を通して 80 字までで出す。開けるのは登録したリポジトリだけ。ソケットで画面が替わったあと 1 秒は、キーを受けない。
根拠: Issue #217 (合意の 5・6、tui-open の design-tui.md 3〜6 章)

#### Scenario: 返信を書いている間に届く
- **WHEN** 返信の入力欄に書いている TUI に `acme/web#42` が届く
- **THEN** 入力欄の本文は変わらず、下の行に「開く先が届いた: acme/web#42」が出て、呼ぶ側は `held` を受ける

#### Scenario: 閉じたら聞く
- **WHEN** 持っている TUI で入力欄を閉じ、「acme/web#42 へ移りますか (y/N)」に `n` を押す
- **THEN** 画面は移らず、下の行の印が残る

#### Scenario: 書きかけの無い別の画面
- **WHEN** 別のリポジトリの差分の画面を見ている TUI に `acme/api:add-limiter` が届く
- **THEN** ダッシュボードに戻ってから add-limiter のレビューの画面が開き、`H` でダッシュボードのその行に戻る

#### Scenario: 移った直後のキー
- **WHEN** ソケットで画面が移った 0.3 秒後に `y` が押される
- **THEN** そのキーは何もせず、下の行に「外から開きました (1 秒キーを受けません)」が出ている

#### Scenario: 制御文字を含む target
- **WHEN** 変更の名前にエスケープ文字を含む `open` が届く
- **THEN** TUI は `bad_target` で断り、画面にも下の行にも何も出さない

### Requirement: エージェントから届いたものは知らせるだけ
ソケットの `open` の `from` は、`yugao tui open` が `cli`、MCP の `open_in_tui` が `agent` を送る (MUST)。決めるのは送るコードの経路だけで、環境変数などから推さない。`agent` から届いたものと、TUI のループが止まっている間に届いたものは、書きかけが無くても表示を移さず、キーも取らず、下の行の右に印を出し、人が `ctrl+g` を押したときだけ移る。入力欄の中の `ctrl+g` は横取りせず入力欄に渡し、印の文で「入力欄を閉じてから ctrl+g」と知らせる。印は最後に届いた 1 つで、10 分で消える。
根拠: Issue #217 (質問者の追加、tui-open の design.md 0 章・2.3、design-tui.md 3・5 章)

#### Scenario: エージェントから届く
- **WHEN** 書きかけの無い TUI に `from: "agent"` の `open` が届く
- **THEN** 画面は移らず、次に押したキーはいつもどおりに効き、答えは `held`

#### Scenario: 入力欄の中の ctrl+g は入力欄のもの
- **WHEN** 印のある TUI で、返信の入力欄を開いたまま `ctrl+g` を押す
- **THEN** 画面は移らず、`ctrl+g` は入力欄に渡り (`[keys]` の `input_save` に設定されていれば保存が効く)、印は「入力欄を閉じてから ctrl+g」の文で残る

#### Scenario: ctrl+g で移る
- **WHEN** 印のある TUI で、入力欄を閉じて書きかけの無いときに `ctrl+g` を押す
- **THEN** 起動時と同じ開き方で移り、印が消える

### Requirement: `--approval` は確認の画面まで
`--approval` で届いた開く先は、その変更の承認の確認画面まで開く (MUST)。承認 (鍵の確かめを含む) は人だけがする。ソケットから開いた確認の画面は、開いてから 1 秒たつまで承認のキー `y` を受けず、「外から開きました」を出す。
根拠: Issue #217 (合意の 5・6、tui-open の design-tui.md 3・6 章)

#### Scenario: 打ちかけの y
- **WHEN** `--approval` で確認の画面が開いた 0.5 秒後に `y` が押される
- **THEN** 承認は始まらず、下の行に「1 秒待ってから y で承認してください」が出る

#### Scenario: ソケットからは承認しない
- **WHEN** `--approval` で確認の画面を開いたあと、何もキーを押さずに 1 分たつ
- **THEN** 承認待ちのまま、store に承認も送り出しも書かれない

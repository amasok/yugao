## MODIFIED Requirements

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

## ADDED Requirements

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

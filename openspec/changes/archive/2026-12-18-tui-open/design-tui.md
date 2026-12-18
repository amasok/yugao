# 設計: 開く先を受けた TUI の動き (`tui-open`)

全体・受け口・やりとり・選び方・CLI・MCP は design.md。ここは `internal/tui` の中の動き。前提は、起動時の開き方 (`start.go` の `startDue`・`resolveStart`・`startOpen`、external-tools の design-tui.md 1 章)。asagao の design.md 2 章と同じ決め方にし、違うところだけ書き分ける。

## 1. 移るか、届けるだけか (`CrossModel.remote`、`internal/tui/remote.go`)

`CrossModel` に `remoteMsg{target, approval, from, at, reply}` が届く (2 章)。`Update` が次の順に決め、`reply` に答える。

| # | 条件 | 動き | 答え |
|---|---|---|---|
| 1 | `ParseRemoteTarget` が断る | 何もしない (画面に何も出さない) | `bad target` |
| 2 | リポジトリの中で起動した TUI で、開く先のリポジトリが自分の `scope` と違う (大文字小文字を区別しない。自分の `scope` が `""` のときも) | 何もしない | `other repo` |
| 3 | 登録を読み終えていて、開く先のリポジトリが登録に無い (`startKey` が `""`) | 何もしない | `not registered` |
| 4 | 受けた時刻 `at` から 1.5 秒を過ぎて `Update` に届いた (`tea.Exec` の間はループが止まる) | 届けるだけ。y/N を聞くかは、`Update` に届いた時点の `typing()` で決める (`$EDITOR` が開いていた・書きかけがあれば、閉じたときに 3 章の y/N を聞く。無ければ聞かず印だけ) | (受け口がもう `queued` を答えている) |
| 5 | エージェントから (`from` が `mcp:<名前>`) | 届けるだけ | `held` |
| 6 | 書きかけがある (`typing()`、4 章) | 届けるだけ。書きかけが閉じたら y/N (3 章) | `held` |
| 7 | 操作の最中: 最後のキーから 2 秒以内、または `--approval` が届いたときに承認の確認画面かダッシュボードの「4 承認待ち」が開いている | 届けるだけ | `held` |
| 8 | 移ってから 1 秒以内に届いた | 届けるだけ (呼ぶ側が繰り返しても画面がちらつかない) | `held` |
| 9 | そのほか | 移る (5 章) | `opened` |

- `from` は呼ぶコードの経路だけで決める。`yugao tui open` は環境変数によらずいつも `cli`、MCP の道具は `mcp:<クライアントの名前>`。hub のような人のランチャーがエージェントの中から起こされても、画面が移らなくならないように (asagao と同じ)。
- 届けるだけのとき: 届いた先を `c.arrived` (1 つだけ。新しく届いたら置き換える) に覚え、下の行の右に印を出す (6 章)。`ctrl+o` で移り、印を消す。10 分たつと黙って捨てる。

## 2. 受け口 `tui.Remote`

- `tui.Remote` (新): `CrossOptions.Remote` に入れる値。`tuiopen.Serve` の `Desk` を満たす。`tui` は `tuiopen` を import せず、`tuiopen` も `tui` を import しない (`cmd/yugao` がつなぐ)。
  - `Deliver(target string, approval bool, from string, at time.Time) (state, code string)`: ソケットの goroutine から呼ばれ、`remoteMsg` をチャンネルでモデルに渡し、1.5 秒まで答えを待つ。過ぎたら `queued`。チャンネルは 1 つ分の余地で、まだ渡っていないものがあれば置き換える (最後に頼まれたものだけが届く)。答えのチャンネルも 1 つ分の余地を持ち、待ちきれずに去った後でもモデルが止まらない。
  - `Info() (inside bool, scope string, lastInput time.Time)`: 原子的に読む。`inside`・`scope` はモデルが登録を読むたびに書く (`CrossOptions.Here` か `StartRepo` があれば `inside`、その登録の `github`)。`lastInput` は `tea.KeyPressMsg`・マウスのクリック・`tea.FocusMsg` (tab を切り替えて前に出た) のたびに書く (同じ秒の 2 回目からは書かない)。
- `RunCross` は、`Remote` があれば、そのチャンネルを待つ `tea.Cmd` を始め、受けるたびに次を待ち直す。

## 3. 書きかけが閉じたときの y/N

1 の 6 (と、`$EDITOR` の間に届いた 4) で届けたものは、書きかけが閉じたとき (`typing()` が真から偽になったとき) に、下の行で聞く:

```
───────────────────────────────────────────────────────────────────────────────────
 開く先が届いています: acme/web#42 へ移りますか (y/N)                              ↪ (ctrl+o)
```

- `--approval` のときは「開く先が届いています: acme/web#42 の承認の確認画面へ移りますか (y/N)」。
- 聞き始めて 0.4 秒はキーを捨てる (返事を保存した `ctrl+s` に続けて打ったキーが答えにならないように)。
- `y` で移る (1 の 1〜3 の確かめをやり直す。登録が変わっていれば下の行に断るわけを出す)。`n`・`esc`・ほかのキーは「移らない」で、そのキーはほかの操作に使わない (今の「書きかけを捨てますか」と同じ)。印は残り、あとで `ctrl+o` で移れる。
- 聞いている間は y/N の問いなので書きかけに当たり、新しく届いたものは印を置き換えるだけ (問いの文は今のまま)。
- 5・7・8 で届けたもの (閉じる操作が無い) は聞かず、印と `ctrl+o` だけ。勝手に問いを出すと、打っている途中のキーが答えに吸われるため。

## 4. 書きかけ (`typing()`)

画面ごとに数え上げず、「字を入力として受けている・答えを待っている・途中」を表す状態の欄で決める。空の入力欄も、開いていれば書きかけ。

| どこ | 欄 (どれかが立っていれば真) |
|---|---|
| リポジトリの画面 (`Model.typing()`) | 入力欄 (`m.input`)・y/N の問い (`m.confirm`。`m.ask` のすべて)・キーを取っている `grabView` (`grabbing() bool` を足す)・`m.gh.pick`・`m.others`・積み上げにある確認の画面 (`busyView` を満たす画面と `sendAllView`)・送っている途中 (`sendingNow()`)・取り込みや書き込みの途中 (`syncingNow()`・`inflight > 0`。`leave` は途中の作業を止めるので、終わるまで持つ) |
| `CrossModel` | y/N の問い (`c.confirm`)・store を移すかの問い (`c.mig`)・ダッシュボードの絞り込みを打っている・`f` の画面 (`dash.pick`)・リポジトリの管理の絞り込み・登録の画面の入力欄・`W` (鍵の登録)・入る途中 (`c.opening`・`c.waitIn`)・離れる途中 (`c.leaving`)・`$EDITOR` を開いている (`c.editorOpen`: `tea.ExecProcess` を返したときに立て、終わりの msg (エラーの道も) で下ろす)・下見の画面が出ているときの下見の中の書きかけ (`c.peekTyping()`、`dash_peek.go`。中は `c.peek.m.typing()`) |

- テストに、欄の全部を「書きかけ」に分けた表を置き、新しく字を受ける・問いを出す欄を足したら表に足す。

## 5. 移る

1. リポジトリの画面の中なら、`esc` でダッシュボードに戻るときと同じ道 (`leave`・`leaveHere`) で離れる。リポジトリの管理 (`R`) のページなら、ダッシュボードのページに替える。
2. `c.start` に `StartAt` (と `Approval`、印 `remote`) を置き、`startDue` に任せる。ダッシュボードの最初の読みが済んでいなければ、起動時と同じく済んでから開く。
3. 開き方は起動時と同じ (`resolveStart`・`startOpen`)。見つからない・登録に無い・GitHub をまだ読めないは、起動時と同じ文を下の行に出す。文の頭を「外から開きました: 」にする。エージェントから届いた先を `ctrl+o` で移ったときは「claude から: 」のように書き手の名前 (termsafe、16 桁) を付ける。`H` (と `esc`) でダッシュボードの行に戻る。
4. `Approval` なら、`startOpen` は `dashEnter` の代わりに `dashSend` (承認の確認画面まで) を使う。`dashSend` が断るもの (変更でない・agent の番・まだ yugao に無いほかの人の PR) は、今の文を下の行に出す。
5. 移った直後 0.4 秒 (`remoteSettle`) は、キーとマウスのクリック・ホイールを捨てる (下の行に何も出さない)。
6. ソケットから開いた確認の画面 (`dashSend` の `enterThen` が積んだ画面。開くのが遅れることがある) は、`Model.confirmAfter` を「画面が開いた時刻 + 1 秒」にし、確定のキー (`pubView`・`sendAllView` の `y`) と承認の中身を変えるキー (`pubView` の `D`・`t`・`r`・`+`・`space`、`sendAllView` の `space`・`x`・`-`・`+`・`a`・`v`・`p`。実装のレビューで `v`・`p`・`r`・`+` を足した) をそれより前は受けず、「1 秒待ってから y で承認してください」を出す。上の帯に「外から開きました」を出す。手で開いた確認の画面には付けない。承認の中身 (鍵の確かめ・Touch ID・送り出し) は今のまま。
7. ソケットから移ったことで出た y/N の問い (入る途中の `askTheirs`・`askMine`、store を移す `enterState` の `c.mig`、worktree の確かめ。`c.confirm`・`c.mig`・`m.confirm` のどれか) にも、出てから 1 秒の守りを付ける (`confirmAfter` と同じ。それより前の `y` は受けず、同じ文を出す)。asagao には移った先で出る問いが無いので、yugao だけの守り (design.md 0.2)。

## 6. 印と `ctrl+o`

```
 ┌ 返信 (acme/api: add-limiter, thread 3) ─────────────────────────────────────┐
 │ ここは上限の値を設定から読むようにしました|                                    │
 └──────────────────────────────────────────────────────────────────────────────┘
───────────────────────────────────────────────────────────────────────────────────
                                      ↪ 開く先が届きました (入力欄を閉じてから ctrl+o)
```

- 印 `↪ 開く先が届きました (ctrl+o)` は、届いた先を持っている間ずっと右端に出す (下の行の文が長いときも消さない。幅が足りなければ `↪` だけ)。
- `ctrl+o` は今の「戻る」(`H` と同じ) から外し、届いた先へ移るキーにする (asagao と同じ)。`H` は「戻る」のまま。届いた先が無いときの `ctrl+o` は何もしない。
- 入力欄の中の `ctrl+o` は横取りしない。ここで「入力欄」は、#218 の `[keys]` (`input_save`・`input_editor`・`input_preview` など) が効く 3 か所: リポジトリの画面の入力欄 (`m.input`)・下見の画面の入力欄 (`c.peek.m.input`)・`@` の頼む画面 (`grabView` の入力)。この 3 か所では `ctrl+o` を今までどおり入力欄に渡す (入力欄はもともと使わないが、`[keys]` で割り当てられるため)。`cross_keys.go` では、下見にキーを渡したあと (今の 81 行目の後) で `ctrl+o` を見る。3 か所のどれかが開いている間は、印の文を「入力欄を閉じてから ctrl+o」にする。
- 入力欄の外で書きかけがある (問い・絞り込みなど) ときの `ctrl+o` は移らず、「書きかけを閉じてから ctrl+o で移ります」を出す。
- 届いた先の文は termsafe を通し、80 字で切る。

## 7. 文

組 (`i18n.New`) で足す。

| 組 | 日本語 | 英語 |
|---|---|---|
| `tRemoteMark` | ↪ 開く先が届きました (ctrl+o) | ↪ a place to open arrived (ctrl+o) |
| `tRemoteMarkInput` | ↪ 開く先が届きました (入力欄を閉じてから ctrl+o) | ↪ a place to open arrived (close the input, then ctrl+o) |
| `tRemoteAsk` | 開く先が届いています: %s へ移りますか (y/N) | a place to open arrived: go to %s? (y/N) |
| `tRemoteAskApproval` | 開く先が届いています: %s の承認の確認画面へ移りますか (y/N) | a place to open arrived: open the approval screen of %s? (y/N) |
| `tRemoteCloseFirst` | 書きかけを閉じてから ctrl+o で移ります | close what you are writing, then press ctrl+o |
| `tRemoteOpened` | 外から開きました: %s | opened from outside: %s |
| `tRemoteOpenedBy` | %s から: %s | from %s: %s |
| `tConfirmWait` | 1 秒待ってから y で承認してください | wait a second, then press y to approve |
| `tRemoteNoSocket` | 外から開く口を作れません: %s | cannot make the socket to open places from outside: %s |
| `tRemoteRemade` | 外から開く口 (%s) が置き換えられていたので作り直しました | the socket to open places (%s) had been replaced; it was made again |
| `tRemoteGaveUp` | 外から開く口 (%s) を作れないので、名前を手放しました。開き直してください | cannot make the socket to open places (%s); the name was let go. Start yugao tui again |
| `tHelpHistory` (直す) | H 戻る  L 進む  gh 移動の履歴  ctrl+o 届いた先へ | H back  L forward  gh the history of moves  ctrl+o go to what arrived |

CLI の側の文 (`cmd/yugao/tui_open.go`・`tui.go`: 名前のぶつかり・動いていない・断った・渡した・届けた・形の誤り) も組で書く。

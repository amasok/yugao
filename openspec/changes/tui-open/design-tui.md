# 設計: 開く先を受けた TUI の動き (`tui-open`)

全体・ソケット・`yugao tui open`・`open_in_tui` は design.md。ここは `internal/tui` の中の動き。前提は、起動時の開き方 (`start.go` の `startDue`・`resolveStart`・`startOpen`、external-tools の design-tui.md 1 章)。

## 1. 受け口 `tui.Remote`

- `tui.Remote` (新、`internal/tui/remote.go`): `CrossOptions.Remote` に入れる値。`tuiopen.Serve` の `Desk` を満たす。
  - `Deliver(target string, approval, fromAgent bool) (state, code string)`: ソケットの goroutine から呼ばれる。チャンネルでモデルに `remoteMsg{target, approval, fromAgent, reply}` を渡し、2 秒まで答えを待つ。待ちきれなければ (`tea.Exec` の間など)、`Remote` が最後の 1 つを `late` の印付きで自分で持って `held` を答える。モデルは、ループが戻ると `late` のものを受け、書きかけの有無によらず持つだけにする (5 章。移らない)。モデルの答えは 1 つ分の余地のあるチャンネルに書くので、待ちきれずに去った後でも止まらない。
  - `Who() (inside bool, scope string, last time.Time)`: 原子的に読む。`inside` と `scope` はモデルが登録を読むたびに書く (`CrossOptions.Here` か `StartRepo` があれば `inside`、その登録の `github`)。`last` は `CrossModel.Update` が `tea.KeyPressMsg` を受けるたびに書く。
- `RunCross` は、`Remote` があれば、そのチャンネルを待つ `tea.Cmd` を始め、受けるたびに次を待ち直す。プログラムが終われば待つのをやめる。

## 2. 形の検査を `readmodel` に移す

- `cmd/yugao/tui.go` の `parseTUITarget`・`cutScope`・`tuiNumber`・`tuiChangeName`・`tuiChangeMax` を、`internal/readmodel/tuitarget.go` (新) の `ParseTUITarget(arg string, approvals bool) (TUITarget, error)` に移す (shared の層。`cmd/yugao`・`tui`・`mcpserver`・`tuiopen` から使う)。振る舞いと文は変えない (`tStartBadTarget` などの組も移す)。`tui.StartAt` は `TUITarget` から作る。今のテストを移す。
- `ParseRemoteTarget(target string) (TUITarget, error)`: `ParseTUITarget(target, false)` を通し、`Scope` が無いもの (`<change>` 単独) と空を断る (`bad_target`)。
- `ValidTUIName(s string) bool`: design.md 0 章の形。

## 3. 受けたときの決め方 (`CrossModel.remote`、`internal/tui/remote.go`)

順に確かめ、最初に当たったもので答える。

| # | 条件 | 動き | 答え |
|---|---|---|---|
| 1 | `ParseRemoteTarget` が断る | 何もしない | `bad_target` |
| 2 | リポジトリの中で起動した TUI で、`Scope` が自分の `scope` と違う (大文字小文字を区別しない。自分の `scope` が `""` のときも) | 何もしない | `other_repo` |
| 3 | 登録を読み終えていて、`startKey` が `""` (登録に無い) | 何もしない | `not_registered` |
| 4 | `agent` から届いた | 持って印を出す (5.2) | `held` |
| 5 | 書きかけがある (`typing()`、4 章) | 持つ (5.1) | `held` |
| 6 | そのほか | 移る (下) | `opened` |

移り方 (6。5.1 の `y`・5.2 の `ctrl+g` も同じ):

1. リポジトリの画面の中なら、`esc` でダッシュボードに戻るときと同じ道 (`leave`・`leaveHere`) で離れる。リポジトリの管理 (`R`) のページなら、ダッシュボードのページに替える。
2. `c.start` に `StartAt` (と `Approval`、印 `remote`) を置き、`startDue` に任せる。ダッシュボードの最初の読みが済んでいなければ、起動時と同じく済んでから開く。
3. 開き方は起動時と同じ (`resolveStart`・`startOpen`)。見つからない・登録に無い・GitHub をまだ読めないは、起動時と同じ文を下の行に出す。ダッシュボードの場所 (行にカーソル) を残すので、`H` (と `esc`) でダッシュボードに戻る。前にいたリポジトリの画面には戻らない (起動時の開き方と同じ。移動の履歴はリポジトリごとで、リポジトリをまたがない)。
4. `Approval` なら、`startOpen` は `dashEnter` の代わりに `dashSend` (承認の確認画面まで) を使う。`dashSend` が断るもの (変更でない・agent の番・まだ yugao に無いほかの人の PR) は、今の文を下の行に出し、概要は開かない。
5. 画面が替わったら 6 章の 1 秒を始める。

## 4. 書きかけ (`typing()`)

`CrossModel.typing()` が真のとき、移らない。画面ごとに数え上げず、「字を入力として受けている・答えを待っている・途中」を表す状態の欄で決める。

| どこ | 欄 (どれかが立っていれば真) |
|---|---|
| リポジトリの画面 (`Model.typing()`) | 入力欄 (`m.input`。書き換えたかによらない: 開いたままの入力欄は、次に打つ字を本文として受ける)・y/N の問い (`m.confirm`。`m.ask` のすべて: 閉じる・捨てる・結んで取り込む・ほかの人の PR を始める、など)・キーを取っている `grabView` (`grabbing() bool` を足す)・`m.gh.pick`・`m.others`・積み上げにある確認の画面 (`busyView` を満たす画面と `sendAllView`)・送っている途中 (`sendingNow()`)・取り込みや書き込みの途中 (`syncingNow()`・`inflight > 0`。`leave` は途中の作業を止めるので、終わるまで持つ) |
| `CrossModel` | y/N の問い (`c.confirm`: ほかの人の PR を取ってくる・登録を外す・worktree・PR 予定、など)・store を移すかの問い (`c.mig`)・ダッシュボードの絞り込みを打っている・`f` の画面 (`dash.pick`)・リポジトリの管理の絞り込み・登録の画面の入力欄・`W` (鍵の登録)・入る途中 (`c.opening`・`c.waitIn`)・離れる途中 (`c.leaving`) |

- 新しく字を受ける・問いを出す欄を足すときは、この表に足す (`remote_test.go` が欄ごとに 1 つずつ確かめる)。

## 5. 持つ・印・y/N

### 5.1 書きかけで持ったとき (`cli` から)

```
 ┌ 返信 (acme/api: add-limiter, thread 3) ─────────────────────────────────────┐
 │ ここは上限の値を設定から読むようにしました|                                    │
 └──────────────────────────────────────────────────────────────────────────────┘
───────────────────────────────────────────────────────────────────────────────────
 開く先が届いた: acme/web#42 (入力欄を閉じてから ctrl+g)
                                                   ctrl+s 保存 ・ esc 閉じる
```

入力欄を閉じたあと (`typing()` が偽になった `Update` のあと):

```
───────────────────────────────────────────────────────────────────────────────────
 acme/web#42 へ移りますか (y/N)
```

- `--approval` のときは「acme/web#42 の承認の確認画面へ移りますか (y/N)」。
- 聞いている間は次のキーを 1 つだけここで受ける。`y` なら 3 章の移り方で移る (3 章の 1〜3 の確かめをやり直す。登録が変わっていれば下の行に断るわけを出す)。ほかのキーは「移らない」で、そのキーはほかの操作に使わない (今の「書きかけを捨てますか」と同じ)。印は残り、あとで `ctrl+g` で移れる。
- 聞く文を出してから (書き直してからも) 1 秒は `y` を受けない (打ちかけの `y` で、読んでいない行き先に移らない)。

### 5.2 印と `ctrl+g` (`agent` から・遅れて届いた・y/N に `y` 以外を答えた)

```
───────────────────────────────────────────────────────────────────────────────────
                                              ↪ 開く先が届いた (agent): acme/api:add-limiter (ctrl+g)
```

- 持つのは最後に届いた 1 つだけ (`c.arrived`)。新しく届けば置き換える。10 分たつと黙って捨てる (古い開く先に跳ばない)。
- 印は下の行の右に出し、ほかの知らせに消されない。キーを取らない (y/N を出さない)。
- 入力欄の外では、`ctrl+g` (新しいキー。今は使っていない) で移り、印を消す。入力欄の外で書きかけがある (問い・絞り込みなど) ときの `ctrl+g` は移らず、「書きかけを閉じてから ctrl+g で移ります」を出す。
- 入力欄の中の `ctrl+g` は横取りしない。今までどおり入力欄に渡す (#218 の `[keys]` で `input_save` などに設定されていれば、それが効く)。印は残り、入力欄を閉じたあとの `ctrl+g` で移れる。入力欄が開いている間は、印の文を「入力欄を閉じてから ctrl+g」の形 (`tRemoteHeldInput`・`tRemoteArrivedAgentInput`) にする。
- `--approval` の印は「↪ 承認の確認画面が届いた (agent): <target> (ctrl+g)」。
- TUI を終えると消える。保存しない。

## 6. 移った直後の 1 秒と、確認の画面

- ソケットで画面が替わったら (6 の移り方・5.1 の `y`・5.2 の `ctrl+g`)、1 秒はキーをすべて捨て、下の行に「外から開きました (1 秒キーを受けません)」を出す (`CrossModel.remoteQuiet`)。移った先で、手前で打っていたキーが確かめの `y` (取ってくる・移す) や `S`・`F`・`B` として効かないため。
- その上で、ソケットから開いた確認の画面 (`dashSend` の `enterThen` が積んだ画面。開くのが 1 秒より後になることがある) は、`Model.confirmAfter` を「画面が開いた時刻 + 1 秒」にし、承認のキー (`pubView`・`sendAllView` の `y`) をそれより前は受けず、「1 秒待ってから y で承認してください」を出す。
- ソケットから開いた確認の画面の上の帯に「外 (yugao tui open・agent) から開きました」を出す (人が自分で開いたのではないと分かるように)。
- 手で開いた確認の画面には付けない (今と同じ)。承認の中身 (鍵の確かめ・Touch ID・送り出し) は今のまま。

## 7. 文

組 (`i18n.New`) で足す。`<target>` は `termsafe.Clip` (80 字) を通してから組に渡す。

| 組 | 日本語 | 英語 |
|---|---|---|
| `tRemoteHeld` | 開く先が届いた: %s (ctrl+g) | a place to open arrived: %s (ctrl+g) |
| `tRemoteAsk` | %s へ移りますか (y/N) | go to %s? (y/N) |
| `tRemoteAskApproval` | %s の承認の確認画面へ移りますか (y/N) | open the approval screen of %s? (y/N) |
| `tRemoteArrivedAgent` | ↪ 開く先が届いた (agent): %s (ctrl+g) | ↪ the agent sent a place to open: %s (ctrl+g) |
| `tRemoteArrivedAgentApproval` | ↪ 承認の確認画面が届いた (agent): %s (ctrl+g) | ↪ the agent sent an approval screen: %s (ctrl+g) |
| `tRemoteHeldInput` | 開く先が届いた: %s (入力欄を閉じてから ctrl+g) | a place to open arrived: %s (close the input, then ctrl+g) |
| `tRemoteArrivedAgentInput` | ↪ 開く先が届いた (agent): %s (入力欄を閉じてから ctrl+g) | ↪ the agent sent a place to open: %s (close the input, then ctrl+g) |
| `tRemoteCloseFirst` | 書きかけを閉じてから ctrl+g で移ります | close what you are writing, then press ctrl+g |
| `tRemoteQuiet` | 外から開きました (1 秒キーを受けません) | opened from outside (keys are ignored for a second) |
| `tRemoteOpenedOutside` | 外 (yugao tui open・agent) から開きました | opened from outside (yugao tui open or an agent) |
| `tConfirmWait` | 1 秒待ってから y で承認してください | wait a second, then press y to approve |
| `tRemoteNoSocket` | 開く先を受ける口を作れませんでした: %s | could not make the socket to receive places to open: %s |

CLI の側の文 (`cmd/yugao/tui_open.go`・`tui.go`。名前のぶつかり・`not_running`・`not_answering`・`ambiguous_name`・渡した 1 行・「この形では名前を付けられません」) も組で書く。

# 設計: 開く先を受けた TUI の動き (`tui-open`)

全体・ソケット・`yugao tui open` は design.md。ここは `internal/tui` の中の動き。前提は、起動時の開き方 (`start.go` の `startDue`・`resolveStart`・`startOpen`、external-tools の design-tui.md 1 章)。

## 1. 受け口 `tui.Remote`

- `tui.Remote` (新、`internal/tui/remote.go`): `CrossOptions.Remote` に入れる値。`tuiopen.Serve` の `Desk` を満たす。
  - `Deliver(target string, approval, fromAgent bool) (state, code string)`: ソケットの goroutine から呼ばれる。チャンネルでモデルに `remoteMsg{target, approval, fromAgent, reply}` を渡し、2 秒まで答えを待つ。待ちきれなければ `("", "busy")`。モデルは `Update` の中で 1 回だけ答える (チャンネルは 1 つ分の余地を持ち、待ちきれずに去った後の答えで止まらない)。
  - `Who() (inside bool, scope string, last time.Time)`: 原子的に読む。`inside` と `scope` はモデルが登録を読むたびに書く (`CrossOptions.Here` か `StartRepo` があれば `inside`、その登録の `github`)。`last` は `CrossModel.Update` が `tea.KeyPressMsg` を受けるたびに書く。
- `RunCross` は、`Remote` があれば、そのチャンネルを待つ `tea.Cmd` を始め、受けるたびに次を待ち直す。プログラムが終われば待つのをやめる。
- 画面の外 (端末を開いていない・終わる途中) で届いたものは `busy`。

## 2. 形の検査を `tui` に移す

- `cmd/yugao/tui.go` の `parseTUITarget`・`tuiNumber`・`tuiChangeName`・`cutScope`・`tuiChangeMax` を `internal/tui/target.go` (新) の `ParseTarget(arg string, approvals bool) (StartAt, error)` に移す。振る舞いは変えない (`cmd/yugao` は呼ぶだけになる。今のテストを移す)。
- ソケットから来たものは `ParseRemoteTarget(target string) (StartAt, error)`: `ParseTarget(target, false)` を通し、`Scope` が無いもの (`<change>` 単独) と空を断る (`bad_target`)。`yugao tui open` も同じ関数で先に確かめる。

## 3. 受けたときの決め方 (`CrossModel.remote`、`internal/tui/remote.go`)

順に確かめ、最初に当たったもので答える。

| # | 条件 | 動き | 答え |
|---|---|---|---|
| 1 | `ParseRemoteTarget` が断る | 何もしない | `bad_target` |
| 2 | リポジトリの中で起動した TUI で、`Scope` が自分の `scope` と違う (大文字小文字を区別しない。自分の `scope` が `""` のときも) | 何もしない | `other_repo` |
| 3 | 登録を読み終えていて、`startKey` が `""` (登録に無い) | 何もしない | `not_registered` |
| 4 | 書きかけがある (`typing()`、4 章)、または `agent` から届いた (MCP の `open_in_tui`) | 保留する (5 章) | `held` |
| 5 | そのほか | 移る (下) | `opened` |

移り方 (5):

1. リポジトリの画面の中なら、`esc` でダッシュボードに戻るときと同じ道 (`leave`。同期の終わりを待つ `leaving` の間も含む) で離れる。リポジトリの管理 (`R`) のページなら、ダッシュボードのページに替える。リポジトリに入る途中 (`opening`・`waitIn`) なら、その入りをやめる (`gen` を進め、入りの結果を捨てる今の仕組み)。
2. `c.start` に `StartAt` (と `Approval`) を置き、`startDue` に任せる。ダッシュボードの最初の読みが済んでいなければ、起動時と同じく済んでから開く。離れるのが同期を待つ間は、`startDue` は `start` を落とさない (今は「ほかの画面へ移った」として落とす。ソケットから来た `start` には印 `remote` を付けて分ける)。
3. 開き方は起動時と同じ (`resolveStart`・`startOpen`)。見つからない・登録に無い・GitHub をまだ読めないは、起動時と同じ文を下の行に出す。ダッシュボードの場所 (行にカーソル) を残すので、`H` (と `esc`) でダッシュボードに戻る。前にいたリポジトリの画面には戻らない (起動時の開き方と同じ。横断の画面の移動の履歴はリポジトリごとで、リポジトリをまたがない)。
4. `Approval` なら、`startOpen` は `dashEnter` の代わりに `dashSend` (承認の確認画面まで) を使う。`dashSend` が断るもの (変更でない・agent の番・まだ yugao に無いほかの人の PR) は、今の文を下の行に出し、概要は開かない。

## 4. 書きかけ (`typing()`)

`CrossModel.typing()` が真のとき、移らない。合意の「入力欄を書き換えた、または画面が字を入力として受けている」を、次の 1 か所の一覧にする。

| 画面 | 真になるとき |
|---|---|
| リポジトリの画面 (`Model.typing()`) | 入力欄が開いている (書き換えたかによらない。開いたままの入力欄は、次に打つ字を本文として受けるため) / 「書きかけを捨てますか (y/N)」を聞いている / 上の画面が `grabView` で、今キーを取っている (一覧の絞り込みを打っている、など。`grabbing() bool` を足す) / 確認の画面 (`busyView` を満たす画面と `sendAllView`) が積み上げにある (0 章の決め: 選びと承認の途中を壊さない) |
| ダッシュボード | 絞り込み (`/`) を打っている / ほかの人の PR を取ってくる確かめ (`y`/`n`) を聞いている |
| リポジトリの管理 | 絞り込みを打っている / 登録の画面の入力欄が開いている / 何かを確かめている (`y`/`n`) |
| `W` (鍵の登録) | 開いている |

- 新しく字を受ける画面を足すときは、この一覧に足す (テストが画面ごとに 1 つずつ確かめる)。

## 5. 保留と y/N

```
 yugao ─ レビュー   GitHub: 今読んだ ・ agent: つながっている (MCP、30 秒前)
 …
 ┌ 返信 (acme/api: add-limiter, thread 3) ─────────────────────────────────────┐
 │ ここは上限の値を設定から読むようにしました|                                    │
 └──────────────────────────────────────────────────────────────────────────────┘
───────────────────────────────────────────────────────────────────────────────────
 開く先が届いた: acme/web#42
                                                   ctrl+s 保存 ・ esc 閉じる
```

入力欄を閉じたあと:

```
───────────────────────────────────────────────────────────────────────────────────
 acme/web#42 へ移りますか (y/N)
```

`--approval` のとき: 「acme/web#42 の承認の確認画面へ移りますか (y/N)」。

- 持つのは最後に届いた 1 つだけ (`c.held *StartAt`)。新しく届けば置き換え、下の行を書き直す。どちらにも `held` を答える。
- 届いた知らせは、書きかけが続く間、下の行に残す (ほかの知らせが出たら、その後ろに `・届いた: <target>` の形で添える)。`<target>` は `termsafe.Clip` で 80 字。
- 書きかけが終わった (`Update` のあとに `typing()` が偽になった) とき、ダッシュボードかどこかの画面かによらず、y/N を聞く。`agent` から届いて書きかけが無ければ、届いたときにすぐ聞く (下の行は「開く先が届いた (agent): acme/web#42 へ移りますか (y/N)」)。聞いている間は、次のキーを 1 つだけここで受ける: `y` なら 3 章の移り方で移る (届いたときの 1〜3 の確かめをやり直す。登録が変わっていれば下の行に断るわけを出す)。ほかのキーは「移らない」で、保留を捨てる (キーはほかへ渡さない。今の「書きかけを捨てますか」と同じ)。
- 聞いている間に新しく届いたら、聞く文を書き直す (`held`)。
- TUI を終えると保留は消える。保存しない。

## 6. 承認の確認画面の 1 秒

- ソケットから (y/N の `y` を含む) 確認の画面を開いたら、`Model.confirmAfter` を「画面が開いた時刻 + 1 秒」にする。開いたのは `dashSend` の `enterThen` (概要の `S`) が積んだ画面。
- 確認の画面の承認のキー (`pubView`・`sendAllView` の `y`) は、`confirmAfter` より前なら受けず、下の行に「1 秒待ってから y で承認してください」。ほかのキー (動く・選ぶ・閉じる) は受ける。
- 手で開いた確認の画面には付けない (今と同じ)。
- 承認の中身 (鍵の確かめ・Touch ID・送り出し) は今のまま。ソケットは確認の画面を開くまでしかしない。

## 7. 文

組 (`i18n.New`) で足す。`<target>` は `termsafe.Clip` を通してから組に渡す。

| 組 | 日本語 | 英語 |
|---|---|---|
| `tRemoteHeld` | 開く先が届いた: %s | a place to open arrived: %s |
| `tRemoteAsk` | %s へ移りますか (y/N) | go to %s? (y/N) |
| `tRemoteAskAgent` | 開く先が届いた (agent): %s へ移りますか (y/N) | the agent sent a place to open: go to %s? (y/N) |
| `tRemoteAskApproval` | %s の承認の確認画面へ移りますか (y/N) | open the approval screen of %s? (y/N) |
| `tConfirmWait` | 1 秒待ってから y で承認してください | wait a second, then press y to approve |
| `tRemoteNoSocket` | 開く先を受ける口を作れませんでした: %s | could not make the socket to receive places to open: %s |

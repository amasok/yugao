# 設計: 動いている TUI の版と様子を読み、書きかけが無ければ閉じる (`tui-quit`)

前提は `openspec/changes/archive/2026-12-18-tui-open/` の design.md (受け口・やりとり) と、`openspec/changes/archive/2026-12-23-open-approval-move/design.md` (覚えるだけの判定)。ここには足すところだけを書く。

## 1. 使う人から見た動き

```
$ yugao tui quit --lane prj-a
yugao tui (prj-a, pid 48213) を閉じました                                  → 0

$ yugao tui quit --lane prj-a
yugao tui (prj-a, pid 48213) は、書きかけか確認の途中のものがあるので閉じませんでした   → 2
```

閉じないとき、TUI の画面・下の行・印は何も変わらず、あとで閉じることもない。閉じるときも TUI には何も出さず、`q` を押したのと同じに端末へ戻る。

### 1.1 答え

| `state` | `reason` | 終了コード | いつ |
|---|---|---|---|
| `closed` | なし | 0 | プロセスが終わった |
| `kept` | `writing` | 2 | 閉じると消えるもの・決めている途中のものがある (3 章) |
| `kept` | `busy` | 2 | 送信・取り込み・書き込みなどの途中 (3 章) |
| `kept` | `recent_input` | 2 | 最後の操作から 2 秒以内 |
| `kept` | `off` | 2 | `[ui] remote_open = false` |
| `kept` | `not_answering` | 2 | TUI はいるが、時間のうちに答えない |
| `kept` | `old_tui` | 2 | 前の版の TUI で、`quit` を知らない |
| `kept` | `ambiguous` | 2 | どの TUI か 1 つに決まらない (5 章) |
| `closing` | なし | 1 | 終わると答えたが、10 秒たってもプロセスが残っている (4.3) |
| `not_running` | なし、か `lane_mismatch`・`other_home` | 3 | 動いていない。または別のレーン・別の設定の TUI が答えた (`tui open` と同じ) |

- 重なったら `off` → `writing` → `busy` → `recent_input` の順で先のもの。
- 形の誤り (`--lane` と `--to` の両方、負の `--to`、余分な引数) は終了コード 2 で、標準出力には何も出さない。答えの形が違うなど、そのほかの失敗は 1 で、これも標準エラーだけ。
- `old_tui`・`ambiguous`・`closing` は Issue の表に無い値。どれも、ほかの値にまとめると呼ぶ側を誤らせるので分ける。`old_tui` を `not_answering` にすると何度も試すことになる。`closing` を `kept` にすると「残っている」と読まれる。
- 呼ぶ側への決まり: `closed` のときだけ同じレーンで起こし直してよい。知らない `state`・`reason` は「閉じていない」とみなす。

```json
{"v":1,"state":"closed","pid":48213,"lane":"prj-a"}
{"v":1,"state":"kept","reason":"writing","pid":48213,"lane":"prj-a"}
{"v":1,"state":"kept","reason":"ambiguous","lane":"","candidates":2}
{"v":1,"state":"not_running","lane":"prj-a"}
```

`lane` はいつも出す (レーンの無い TUI は `""`)。`pid` は TUI が決まったときだけ、`candidates` は `ambiguous` のときだけ。

### 1.2 `--list --json`

```json
{"v":1,"tuis":[{"pid":48213,"ppid":48190,"lane":"prj-a","scope":"","started_at":"…","folder":"…","last_input_at":"…",
                "version":"0.21.0","activity":"writing"}]}
```

- `version` は `yugao version` が出す版と同じ文字列 (頭の `v` は付かない。手元のビルドは `dev` など)。呼ぶ側は `yugao version` の出力 (`yugao version 0.21.0 (…)`) の 3 語目と、そのまま比べられる。
- `activity` は `idle`・`writing`・`busy`。両方に当たれば `writing`。`idle` は「今閉じても失うものが無い」で、`tui quit` が必ず閉じるという意味ではない (2 秒の決まりと `off` がある)。
- 前の版の TUI と、様子を時間のうちに答えない TUI では、2 つの欄が無い。呼ぶ側は「分からない」とみなす。
- 欄が付くのは `tuis[]` だけ。`tui open --json` の `tui` と MCP の `open_in_tui` は今のまま。
- `remote_open = false` の TUI も答える (`info` と同じく読むだけ)。

### 1.3 人向けの文 (標準エラーに 1 行)

| とき | 日本語 | 英語 |
|---|---|---|
| closed | `yugao tui (%s) を閉じました` | `closed yugao tui (%s)` |
| writing | `yugao tui (%s) は、書きかけか確認の途中のものがあるので閉じませんでした` | `did not close yugao tui (%s): something is being written or confirmed in it` |
| busy | `yugao tui (%s) は、送信・取り込み・書き込みなどの途中なので閉じませんでした` | `did not close yugao tui (%s): it is sending, syncing or writing` |
| recent_input | `yugao tui (%s) は、2 秒以内に操作されたので閉じませんでした` | `did not close yugao tui (%s): it was used within the last 2 seconds` |
| off | `yugao tui (%s) は、外からの頼みを断っています ([ui] remote_open = false)` | `yugao tui (%s) takes nothing from outside ([ui] remote_open = false)` |
| not_answering | `yugao tui (%s) が答えません。閉じたか分かりません` | `yugao tui (%s) does not answer: whether it closed is not known` |
| old_tui | `yugao tui (%s) は古い版で、外から閉じられません。その画面で q を押して閉じてください` | `yugao tui (%s) is an older version that cannot be closed from outside: press q in it` |
| ambiguous | `yugao tui が %d 個動いています。--lane か --to で選んでください` | `%d yugao tui are running: choose one with --lane or --to` |
| 語の無い kept | `yugao tui (%s) は閉じませんでした` | `did not close yugao tui (%s)` |
| closing | `yugao tui (%s) は終わる途中ですが、まだ残っています` | `yugao tui (%s) is closing but has not ended yet` |
| not_running | 今の `TextNoLane`・`TextNone` | 同じ |

`%s` は今の `label` (`prj-a, pid 48213` か `pid 48213, ~/src/acme`)。フォルダが分からなければ `pid 48213`。相手の `info` が無いときは今の文を使う: 指し方なしで `off` だけなら `TextOff`、`--lane` で答えなければ `TextNotAnswering`。

## 2. ソケットのやりとりと版の組み合わせ

要求も答えも、知らないキーがあれば全体を断る (`DisallowUnknownFields`)。`info` の答えに欄を足すと、前の版の CLI から新しい TUI が一覧にも `tui open` にも出なくなる。そこで `where` を足したときと同じく、新しい `op` にする。`info`・`where`・`open` の要求と答えは 1 文字も変えない。

```
→ {"v":1,"op":"status","home":"…"}
← {"status":{"version":"0.21.0","activity":"idle"}}

→ {"v":1,"op":"quit","home":"…","until":1766534400123}
← {"state":"closing"}            (このあと、つなぎは TUI のプロセスが終わるまで開いたまま)
← {"state":"kept","why":"writing"}
← {"error":"off"}
```

- `until` は、この時刻 (UNIX ミリ秒) を過ぎたら閉じてはいけない、という締め切り。呼ぶ側は今から 1.5 秒後を入れる。TUI は 5 秒より先の値と、`quit` に無いキーを `bad request` で断る。わけは 3.3。
- 新しい 2 つの `op` の答えは、呼ぶ側が知らないキーを読み捨てる (`exchange` に選びを足す)。次に欄を足すとき、また新しい `op` が要らないように。ほかの `op` は今のまま断る。
- `status` は `List` のあとに、答えた TUI へもう 1 度つないで聞く (`Statuses`。同時に 8 つ、全部で 1 秒)。`--list --json` のときだけ。間に合わない TUI も一覧からは消さない。
- 前の版の TUI は、知らない `op` を回数に数えず、画面にも触れずに `bad request` で断る (`decodeRequest`)。呼ぶ側はこれを、`status` では「欄なし」、`quit` では `old_tui` とする。
- `status`・`quit` は 1 分 10 回の上限に数えない。閉じなければ何も変わらず、待って試し直すのがふつうの使い方なので。同時 4 本の上限は今のまま。

| CLI | TUI | `--list --json` | `tui open` | `tui quit` |
|---|---|---|---|---|
| 新 | 新 | 2 つの欄が出る | 今と同じ | 閉じる・残すを答える |
| 新 | 旧 | 一覧に出て、2 つの欄は無い | 今と同じ | `kept`・`old_tui` (2)。TUI は変わらない |
| 旧 | 新 | 今と同じ (欄は無い) | 今と同じ | コマンドが無い (下) |
| 旧 | 旧 | 今と同じ | 今と同じ | コマンドが無い (下) |

前の版の CLI で `yugao tui quit` を打つと、`quit` という名前の変更を開く意味になる (端末が無ければ 1、リポジトリの外なら 2 で終わり、端末があれば TUI が開く)。外の道具は、先に `yugao version` を見ると `docs/cli.md` に書く。

## 3. 閉じてよいかの判定

### 3.1 今の `typing()` では足りない

`typing()` (`asking()`・`working()`) は「移ってよいか」の判定で、閉じるときには次の漏れがある。コードで確かめた結果:

| 状態 | 今の `typing()` | 閉じると | 新しい判定 |
|---|---|---|---|
| 入力欄 (`Model.input`、保存中と `$EDITOR` を含む)、`@` の画面・参照の画面 (`askView`・`refsView`)、`:`・`/` の行、一覧の絞り込み、確認画面に足す名前 | 見る | 書いた字が消える | `writing` |
| 横断の画面の入力・問い・選択 (`unfinished()`: `confirm`・`mig`・`planAsk`・`mineAsk`・`getAsk`・`wtPick`・`place`・`places`・`ghReg`・`pick`・`filtering`・`remoteAsk`・`dash.typing`・`dash.pick`・下見の入力・`editorOpen`)、鍵の登録 (`wk`) | 見る | 選び・登録の途中が消える | `writing` |
| 確認画面 (`busyView`・`sendAllView`)。承認を送り始めた直後 (`busy`) も画面が残る | 見る | 選びが消える。承認の書き込みが止まる | `writing` |
| 組の画面 (`groupView`) | **漏れ** (`--approval` のときだけ見る) | 中の件の選びが消える | `writing` |
| まとめて送る画面から差分へ飛んだ間 (`Model.sendKept`。`H` で戻る) | **漏れ** | 送るものの選びが消える | 入っている画面にあれば `writing` (`esc` で一覧に戻っても `H` で戻れるので、変更は問わない) |
| 字を打ち終わるのを待つ問いと確認画面 (`late`・`lateScr`) | **漏れ** (待つ元はふつう見る) | 出るはずの問いが消える | `writing` |
| 入っている画面の送信・取り込み・書き込み (`working()`) | 見る | 途中で止まる | `busy` |
| 起動したリポジトリの画面が、ダッシュボードの裏で送信・取り込み・書き込み (`c.here`、`c.inner` でないとき) | **漏れ** | 途中で止まる | `busy` |
| 下見の画面の書き込み (`peek.m.working()`) | **漏れ** (4 への `--approval` のときだけ) | 途中で止まる | `busy` |
| 横断の自分の PR の取り込み (`syncBusy`) | **漏れ** | 途中で止まる | `busy` |
| merge のあとの片付け: `X` (`leftBusy`)、画面を移してから続ける片付け (`moveDue`・`goOn` のコマンド)、worktree から移る途中 (`moving`・`moveOut`) | **漏れ** (画面の中の `cleaning` だけ見る) | 片付けが半端になる | `busy` |
| 読み直しの書き込み (`rangeview.go` の `refreshThen`) | **漏れ** (`track` を通らない) | 途中で止まる | `busy` |
| 横断の画面の書き込み: 登録・登録を外す・置き場所・見つけた場所・頼みの取り消し | **漏れ** (登録の画面が開いている間だけ見る) | 書けたか分からない | `busy` |
| 画面に入る・出る途中、store を移す、`ghq get` (`onTheWay()`) | 見る | 途中で止まる | `busy` |
| 外から届いた確認画面が開くのを待つ間 (`approvalDue()`・`outsideDue()`) | 覚えるだけの判定では見る | `opened` と答えたものが開かない | `busy` |

「途中で止まる」は、`q` でも context が切れて止まる。store は取引 (Tx) なので壊れないが、したことが残らないので閉じない。

数えないもの (`q` で消えても失うものではない): カーソル・絞り込みの結果・差分の範囲の選び・キーの一覧 (`?`)・2 打鍵目待ち・覚えた開く先の印・裏の読み込み (store・GitHub の一覧・PR 予定。いつも動いている)・確認画面を開くための GitHub の読み。承認したが送れずに outbox に残っている操作も数えない (`q` と同じで、次に起動したときに送る。起こし直さなければ送られない)。確認画面を開くための読みは、`S` などを押して 2 秒より長く読んでいる間に閉じることがある。失うものは無く、`open-approval-move` の「残ること (2)」と同じ扱いにする。

### 3.2 作り方

`internal/tui/remote_activity.go` (新しいファイル) に置く。`typing()`・`remoteHeldFor()` の値は変えない (`tui open` の動きを変えないため)。

- `func (c *CrossModel) activity() string`: `writing()` なら `writing`、`underway()` なら `busy`、ほかは `idle`。上の表をそのまま書く。
- 横断の画面の書き込みは数える印が無いので、`Model.track` と同じ形の `CrossModel.track` (`writes` の数と `crossTrackedMsg`) を足す。`gen` を見る前に数を減らす。包むのは `askUnregister`・`registerHere`・`pickKey` の `enter`・`writeRepoPlace`・`writePlace`・`writeRegister`・`setFound`・頼みの取り消し (`dash_approvals.go`)・`moveDue`・`goOn`。
- `refreshThen` は `Model.refreshing` の印を立て、`underway()` だけが見る。`track` で包むと `tui open` の判定も変わるため。
- `CrossModel.Update` が終わるたびに (早い戻りでも) `Remote.setActivity(c.activity())` を書く。`status` はそれを読むだけで、TUI の画面の動きを待たせない。画面が動き出す前と、`ErrMove` で移る間 (`RunCross` が終わってから次が始まるまで) は `busy`。

### 3.3 判定と終了の間に届いたキー

**判定と、終わる決定は、`CrossModel.Update` の同じ 1 回の中で行う。** 受け口の goroutine では決めない。

1. 受け口は `Remote.Quit(until)` を呼ぶ。まず `setActivity` で書いてある値を見て、`idle` でなければ画面に渡さず、その語で `kept` を答える。`$EDITOR` と `ghq get` の間は Bubble Tea が子の終わりを待って `Update` を呼ばないので、ここで答えないと `not_answering` になる。残す側にしか決めないので、値が少し古くても安全。`idle` なら、開く先とは別の溜めない channel (`quits`) で画面へ渡す (溜めないのは、前の頼みや開く先を押し出さないため)。
2. `Update` は `quitMsg` を、ほかの処理 (`noteInput`・`startDue`・`moveDue` など) より前で受ける。まず頼みを「取った」と印を付ける (atomic の比べて替える)。受け口がもう時間切れで取り下げていれば、または `until` を過ぎていれば、閉じない。
3. `activity()` が `idle` で、最後の操作から 2 秒たっていれば、`c.quitting = true` にして `closing` を答え、`tea.Quit` を返して**すぐ戻る**。`moveDue` に進むと `moving` が立ち、`RunCross` が `ErrMove` を返して TUI が別の場所で開き直してしまうため。
4. 閉じると決めたとき以外 (残す・取り下げ済み・期限切れ) は、必ず `c.remoteWait()` を返して次を待ち直す。`Remote.next` は 1 件で終わるので、忘れると以後の `tui open` も届かなくなる。
5. `c.quitting` のあとの `Update` は、キー・貼り付け・クリックを含むすべてを捨てる。`tea.Quit` の知らせが届くまでに押されたキーで、入力欄が開いて字が消えることは無い。

これで、書きかけがあれば必ず判定に見え、判定のあとに書きかけは始まらない。残るのは、決めたのと同時に押した 1 打鍵ほどが効かないことと、そのあとに打ったキーが戻った端末 (シェル) に入ること。2 秒休んで打ち始めた字がシェルに入りうるので、`docs/tui.md` に注意を書く。

最後の操作 (`c.lastUse`) は、キー・貼り付け・クリック・ホイール。`tui open` の `lastKey` はキーだけなので別に持つ。端末のフォーカスは数えない (ペインを替えただけでは閉じるのを止めない。`last_input_at` は今どおりフォーカスも数えるので、2 つは少し違うことがある)。

「あとで終わることもしない」ための守りは 2 つ。画面が忙しければ、受け口は `until` で取り下げ、`not_answering` を答える。TUI が止められていて (SIGSTOP・計算機の休止) 要求をあとで読んだときは、`until` を過ぎているので閉じない。

### 3.4 `q` と同じ道

`q` は、ダッシュボードとリポジトリの管理では確認なしで `tea.Quit` を返す。確認が出るのは、書いた字のある入力欄の `ctrl+c` だけで、それは `writing` で先に残る。リポジトリの画面の `q` は 1 つ戻るだけのことがあるが、`tui quit` は中にいても `tea.Quit` で終わる。後片付けは `q` と同じ道を通り、足すものは無い: Bubble Tea が端末を戻す → `CrossModel.Close` (下見と入った画面の store、鍵の登録) → `saveLayout` (1 秒まで) → `tuiRun.close` (store、ソケット、レーンのロック) → `main` の後片付け。終了コードも `q` と同じ 0。

## 4. 終わるのを待つ

### 4.1 つなぎの切れ目でプロセスの終わりを知る

TUI は `closing` を書いたあと、そのつなぎを閉じずに、プロセスが終わるまで持つ (パッケージの変数に置き、GC に閉じさせない)。呼ぶ側は切れるのを待つ。

- 切れるのは、カーネルがプロセスの fd を閉じたとき。端末を戻し、store を閉じ、`main` を抜けたあとになる。
- pid を見張らないので、使い回された pid の別のプロセスを見誤らない。親が wait していないゾンビを「まだいる」と見誤ることも無い。
- 子のプロセスには渡らない (Go の fd は close-on-exec)。
- `Server.Close` は、受けている処理の終わりを待つ。持ち続けるつなぎは処理の外に移し (`handle` は戻る)、待ち合わせにしない。

### 4.2 レーンが空いたこと

切れたあと、レーンがあれば `l-<鍵>.lock` を `lockHeld` で 20 ms ごとに見て、空くまで 1 秒待つ。TUI は終わる前にロックを手放すので、ふつうは 1 回で済む。1 秒たっても持たれていれば、別の TUI がもう同じレーンで始まっている。相手のプロセスは終わっているので、これも `closed` と答える。

### 4.3 上限

| 待つもの | 上限 | 超えたら |
|---|---|---|
| つなぐ | 0.3 秒 | 断られれば `not_running`、つながらなければ `not_answering` (`ByLane` と同じ) |
| 答え | `until` (1.5 秒) + 2 秒 | `not_answering`。`until` のあとに閉じると決めることは無い |
| 終わる | `closing` から 10 秒 | `closing`、終了コード 1 |

後片付けで待つのは `saveLayout` の 1 秒と、受けている別の要求の 2 秒ほどなので、10 秒は足りる。答えの前に切れたら (利用者がちょうど `q` を押した、同時 4 本を超えた、など)、1 回だけつなぎ直して聞き直す。もういなければ `not_running`、また切れれば `not_answering`。

閉じると決めたことは `Remote` が覚え、そのあとに届いた別の `quit` にも `closing` を答える (同時に 2 つ呼んでも、どちらも終わりを待てる)。`closing` と決めた直後、答えを書く前に TUI が止められたときだけは、閉じるのに `not_answering` になる。文を「閉じたか分かりません」にするのはこのため。

## 5. どの TUI を閉じるか

`tui open` の選び方にそろえる。ただし、閉じる相手を「最後に使ったもの」で推し量らない。

| 指し方 | 相手 |
|---|---|
| `--lane` | そのレーンの TUI だけ (`ByLane`)。`YUGAO_LANE` は読まない |
| `--to` | pid がそれの TUI、無ければ親の pid がそれの TUI (`Choose`)。レーンのある TUI も。親が同じものが 2 つ以上なら `ambiguous` |
| どちらも無い | レーンの無い、`off` でない TUI が 1 つだけならそれ。2 つ以上なら `ambiguous` で、どれも閉じない。答えない TUI (下) も数え、それ 1 つだけなら `not_answering`。`off` のものだけなら `kept`・`off`。レーンのある TUI は選ばない |

- `<pid>.sock` があり、その pid のプロセスがいるのに `info` に答えないものを「答えない TUI」とする (`List` は黙って落とすので、`tuiopen.Silent` で別に数える)。`--to` がその pid なら `not_answering`、ほかで見つからなければ `not_running`。答えない TUI を「動いていない」と言わず、残りを「1 つだけ」とみなさないため。レーンのある TUI は pid からソケットを引けないので、`--lane` で指す。
- `info` で選んだ TUI と、`quit` を送る相手が入れ替わっていないかを、送る前に `PeerPID` で比べる。違えば送らずに `not_running` (選んだ TUI はもういない)。
- TUI の中から呼ばれたとき: TUI が動かす子のうち、人がコマンドを打てるのは `$EDITOR` だけで、その間は `writing` なので閉じない。`ghq get` の間は `busy`。agent のタブは store の会話で、エージェントは TUI の子ではない。`--to` に自分の親のシェルを渡しても、その子の TUI を探すだけで、シェルには触れない。
- ソケットの無い TUI (口を作れなかった・1 つのリポジトリの画面だけで開いた) は見えず、`not_running` になる。Windows も `tui open` と同じく `not_running` (3)。文書に書く。

## 6. 安全

- **呼べるのは**、フォルダ (0700) とソケット (0600) に届き、uid が同じで、設定のフォルダの印 (`home`) が合うプロセスだけ。今の受け口の守りをそのまま通る。同じ uid なら今も `kill` できるので、できることは増えない。TUI に送る signal と違い、書きかけは守られる。
- **エージェントから**: 端末を使えるエージェントは `yugao tui quit` を打てる。起きるのは、何もしていない TUI が閉じることだけで、承認・送り出し・store には触れない。嫌なら `remote_open = false`。MCP には出さず、`docs/mcp.md` に 1 行書く。
- **受け口の役目が広がる**: 今までは「表示を移すまで」だった。ここに「何もしていない TUI を終わらせる」が加わる。承認に人の `y` が要る境は変わらない。
- **漏らさない**: `activity` と `why` は決まった語だけ。入力の種類・画面の名前・リポジトリ・変更・字数は出さない。粗さは今の `held_reason` と同じ。
- **TUI の答えは信用しない**。
  - 1 行 4 KiB まで。相手の uid と pid を確かめる。
  - `version` は `^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$` に合うものだけ、`activity` は 3 つの語だけ。合わない欄は捨て、その TUI は一覧に残す。制御文字も改行も通らない。
  - `quit` の `state` は `closing`・`kept` だけで、ほかは答えの形の誤り (1)。`why` は `writing`・`busy`・`recent_input`・`not_answering` だけで、知らない語は捨てて `reason` なしの `kept` にする。
  - 偽の TUI は「閉じた」と見せかけられるが、同じ uid のプロセスがすることで、影響は呼ぶ側が起こし直すだけ。同じレーンが動いていれば、起こす側が今どおり 4 で止まる。
- **要求**: 1 KiB・2 秒・知らないキーを断る。`quit` は `home` と `until` だけ、`status` は `home` だけで、`target` などが付いていれば `bad request`。

## 7. 作り方

- `internal/tuiopen/tuiopen.go`: `Self.Version`、`request.Until`、`answer.Status`、`Desk` に `Activity() string` と `Quit(until time.Time) (closing bool, why string)`、語の定数、答えの検査。
- `internal/tuiopen/server.go`: `decodeRequest` の新しい `op`、`handle` の枝、`closing` のつなぎを持つ所 (テストで替えられるように `timing` に置く)。
- `internal/tuiopen/client.go`: `Statuses`・`Silent`・`Quit` (送る・答え・終わりを待つ)。`tuiopen_other.go` に空の版。`choose.go`: `ChooseQuit` (`Choose` を使い、`recent` と、親の同じものが複数なら `ambiguous`)。`text.go`: 1.3 の組。
- `internal/tui/remote.go`: `Remote` の `quits`・`Quit`・`Activity`・`setActivity`。`remote_activity.go`: 3.2。`cross.go`: `Update` の前と後ろ。
- `internal/readmodel/tuitarget.go`: `TUIInfo` に `Version`・`Activity` (`omitempty`)、`TUIQuit`。
- `cmd/yugao/tui_quit.go`: コマンド (`cli.MarkLane` で `--lane` だけ)。`tui.go`: `remoteDesk` と `Self.Version` (`buildVersion` の版)。`tui_open.go`: `list`。

ADR は書かない。新しい `op` で足すやり方は `where` と同じで、置き換える決まりが無いため。

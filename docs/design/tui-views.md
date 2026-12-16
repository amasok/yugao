# TUI の画面を view にする (#153)

TUI の画面は、列挙 `screen` と、`render`・`key`・`helpLines`・`showsMD`・`renderInput` の switch で振り分けてきた。画面ごとの状態は `Model` のフィールドにある。これを、画面ごとの値 (`internal/tui/view.go`) に 1〜2 画面ずつ移す。振る舞い (文字・キー・遷移・エラーの出し方) は変えない。

## 形

- `Model.stack` は `[]view`。画面は `view` を満たす: `title(m)`・`keys(m)`・`lines(m, w, room)`・`key(m, s)`・`help(m)`。`m` (`*Model`) からは共通の状態 (開いている変更・Markdown の描き手・`A` のキーなど) を読む。画面だけの状態は画面の値が持ち、閉じると消える。
- 画面の仕事が終わったとき (承認した・取り込んだ) は `m.drop(v)` で閉じる。間に別の画面が上に開いていても、その画面だけを積み上げから外す。
- 画面を読み直したとき (入力欄で直した・承認が変更を見て断られた) は `reopen(m, old, v)` で新しい値に入れ替える。古い画面が上にあればその場で、別の画面の下にあれば `drop` で外して新しい画面を上に積む (古い画面を読み込み中のまま残さない)。
- 上の画面がどれかは型で比べる (`onTop[*diffView](m)`)。Markdown の生と整形の切り替え (`m`) は画面の型ごとに持つ (`rawMD[T]`・`toggleRaw[T]`)。ヘルプの相談 (`A`) の行は、`agentView` (概要・差分・スレッド・対応) の画面にだけ出す。
- `render` と `key` は、上の画面に任せる。重ねて出るもの (入力欄・確認・ヘルプ・`W`・PR の選び) と、どの画面でも効くキー (`?`・`ctrl+r`) は、今までどおり `Model` が先に受ける。
- 画面の状態を外から触るとき (読み終わった知らせ・送っている最中か) は `viewOf[*xxxView](m)` で積み上げから探す。
- 画面の値だけを作って `lines`・`keys`・`title` を確かめ、`Model` (偽 `fake_test.go` の上) で `key` と遷移を確かめる (`view_test.go`)。

## 移す順

| 段 | 画面 | 足すもの |
|---|---|---|
| a (済) | 早送り (`scrFastForward`)・merge (`scrMerge`) | `view`・`screenView`・`legacy` |
| b (済) | ファイル一覧 (`scrFiles`)・スレッド一覧 (`scrThreads`) | なし (カーソルを画面の値へ) |
| c (済) | 相談の答え (`scrAsk`) | Markdown を描く画面の印 (`mdView`: `showsMD(m) bool` を持つ別の interface)。答えのスクロールを画面の値へ |
| d (済) | 返信を送る (`scrSend`)・レビューを送る (`scrReviewSend`) | 入力欄の保存先を画面の値へ (`draftView`: `drafted(m) tea.Cmd` を持つ別の interface。入力欄が GitHub の下書きを保存したとき、上の画面がこれなら読み直す) |
| e (済) | PR を出す確認 (`scrPublish`) | なし (`Model.pub` を画面の値へ。読み直しの結果が来たとき、別の画面の下に残った古い確認の画面は `drop` で外す) |
| f (済) | 差分 (`scrDiff`) | 入力欄の下に出す行 (`underView`: `under(m, w, room)` を持つ別の interface。`renderInput` は上の画面がこれならその行を出す)。範囲・`diffState` を画面の値 (`diffView`) へ。閉じて開き直しても場所と範囲が残るように、`Model.dview` に今の変更の画面を 1 つ持ち、`d` とスレッドからの `F` はそれを積む (別の変更を開くと、ポインタはそのままで中身を初めに戻す。積み上げに残った差分の画面も、いつも `Model.dview`) |
| g (済) | スレッド (`scrThread`)・対応 (`scrResponse`) | なし。`threadView`・`responseView` (どちらも `mdView`・`underView`) に、`Model.threadID`・`threadOf`・`resp` を移す。画面ごとにスレッドとスクロールを持つので、スレッドの画面の上に別のスレッドを開いて戻っても、下の画面は元のスレッドのまま。読み終わった知らせは、積み上げのどこにあっても頼んだ対応の画面へ届ける (元の位置のコードはそのスレッドの画面へ、修正の差分は `fixBusy` がその鍵の画面へ。`]` で別のスレッドに移った画面・閉じた画面には届かず捨てる)。入力欄を開いているときの `showsMD` は、上の画面が `underView` かつ `mdView` なら、その `showsMD` で決める。ヘルプの相談の行は、まだ `id()` で振り分ける (j で片付ける) |
| h (済) | プレビュー (`scrPreview`) | なし。`Model.prev` を `previewView` (`mdView`・`underView`) にし、差分と同じく `Model.pview` に今の変更の画面を 1 つ持つ (同じファイルを開き直すと場所が残る。別のファイル・別の変更ではポインタはそのままで中身を初めに戻し、読みの番号は残して途中の読みを捨てる) |
| i (済) | 概要 (`scrOverview`)・一覧 (`scrList`) | 一覧の絞り込みのキー: `?`・`ctrl+r` より前にキーを受ける画面の印 (`grabView`: `grab(m, k) (tea.Cmd, bool)` を持つ別の interface。一覧は絞り込みを打っている間だけ受ける)。`atTop`: `Model.atTop` は上の画面が `*listView` で、その `atTop` (絞り込みがない) のときだけ。`Model.list` を `listView` (積み上げの底、`m.theList()`) にし、`Model.ovOff` と `gh.sel`・`selLine`・`selMoved` を `overviewView` (`mdView`) へ。差分と同じく `Model.oview` に今の変更の画面を 1 つ持つ (別の変更を開くと場所と選んだスレッドを初めに戻す)。概要を読み直したときの選んだスレッドの詰めは、積み上げの概要すべてに。`stackOf` は一覧と概要を画面の値で作る。これで移していない画面はなく、`legacy` はテストの積み上げだけに残る |
| j (済) | 片付け | 列挙 `screen`・`legacy`・`id()`・`stackOf`・`push` を消し、`screenView` を `view` にまとめる。`cur() ==` は `onTop[T](m)` (型で比べる) に、生の Markdown の印は画面の型ごと (`rawMD[T]`) に、ヘルプの相談の行は `agentView` (`asksAgent()` を持つ別の interface) にする。`render` の使い捨ての一覧もなくす |
| k (済) | 横断の画面のファイル分け | なし。`CrossModel` の関数を、中身を変えずに置き場所だけ移す (下の「横断の画面のファイル」) |

依存の少ない画面から移す。Markdown・入力欄と結び付く画面 (c・d・f) は、そのつど interface を 1 つ足す。足す interface は、使う画面が移る段で決める。

## 横断の画面のファイル

`CrossModel` (横断の画面) は `view` の積み上げを使わない。ページはダッシュボード (`pageDash`、初めの画面) と、`R` のリポジトリの管理 (`pageRepos`、画面 1) の 2 つ。まとめの画面・1 つのリポジトリの画面 (画面 2) と、その段・畳み・`r`・`u` の絞り込みは tui-redesign 段階 12 で消した。

| ファイル | 置くもの |
|---|---|
| `cross.go` | 型・作り方・読み込みと同期・`Update`・リポジトリの画面に入る・戻る・入った画面へのメッセージの受け渡し |
| `cross_render.go` | 行 (`crossItem`・リポジトリの管理の行を並べる `layout`)・リポジトリの名前・見出し・`render`・`frame`・`View` |
| `cross_keys.go` | 画面のキー (`key`)・ページ送り・カーソルの保ち方 (`clamp`)・行の `enter` (`enterItem`。ダッシュボードの行も使う)・登録を外す確認・入った画面へのキー (`innerKey`) |
| `cross_filter.go` | リポジトリの管理の絞り込み (`/`) のキーと上の行、変更の行を集める `changeRows` |
| `cross_repos.go` | リポジトリの管理 (画面 1) の行・キーと、ページの切り替え (`toPage`) |
| `cross_repo.go` | 状態の行の確かめ (`enterState`: データなし・手元にない・版が違う) |
| `dash*.go` | ダッシュボード (段・絞り込み・のぞき・承認・結果) |

PR 予定・自分の PR・登録の選び方は、今までどおり `cross_planned.go`・`cross_mine.go`・`cross_pick.go`・`cross_register.go` にある。

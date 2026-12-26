# TUI の画面は view の値 (#153)

TUI の画面は、`internal/tui/view.go` の interface `view` を満たす値で、画面だけの状態は画面の値が持つ。前は列挙 `screen` と switch で振り分けていたが、#153 ですべての画面を移し、列挙と移行のための型 (`legacy`・`screenView`) は消した。

## 形

- `Model.stack` は `[]view`。画面は `view` を満たす: `title(m)`・`keys(m)`・`lines(m, w, room)`・`key(m, s)`・`help(m)`。`m` (`*Model`) からは共通の状態 (開いている変更・Markdown の描き手など) を読む。画面だけの状態は、閉じると消える。
- 変更のレビューの画面は、タブを持つ 1 つの画面 `tabsView` (`tabs.go`)。タブを替えても積み上げは伸びない。
- 今の変更の概要・差分・プレビューの画面は、`Model.oview`・`dview`・`pview` に 1 つずつ持ち、開き直すと元の場所に戻る。別の変更を開くと、ポインタはそのままで中身を初めに戻す。
- 上の画面がどれかは型で比べる (`onTop[*diffView](m)`)。画面の状態を外から触るとき (読み終わった知らせ・送っている最中か) は `viewOf[*xxxView](m)` で積み上げから探す。どちらもタブの中の画面も見る。
- 画面の仕事が終わったとき (承認した・取り込んだ) は `m.drop(v)` で閉じる。間に別の画面が上に開いていても、その画面だけを積み上げから外す。
- 画面を読み直したとき (入力欄で直した・承認が変更を見て断られた) は `reopen(m, old, v)` で新しい値に入れ替える。古い画面が上にあればその場で、別の画面の下にあれば `drop` で外して新しい画面を上に積む (古い画面を読み込み中のまま残さない)。
- 裏で読んだ結果は、頼んだ場所と合う画面にだけ渡す (`internal/tui/late`、#344)。
- Markdown の整形と原文の切り替え (`m`、`toggleRaw`) はプロセスで 1 つ (`Model.raw`)。送る前の確認の画面だけは、自分の選びを持つ。
- `render` と `key` は、上の画面に任せる。重ねて出るもの (入力欄・確認・ヘルプ・`W`・PR の選び) と、どの画面でも効くキー (`?`・`ctrl+r`) は、`Model` が先に受ける。
- 画面の値だけを作って `lines`・`keys`・`title` を確かめ、`Model` (偽 `fake_test.go` の上) で `key` と遷移を確かめる (`view_test.go`)。

## 画面の印

一部の画面だけが持つ性質は、`view` を広げずに別の interface にする。`Model` は型で調べて使う。置き場所は、書いていなければ `view.go`。

| interface | 意味 | 画面 |
|---|---|---|
| `mdView` | Markdown を描く (`showsMD`)。出ている間だけ描画を頼む | 概要・差分・スレッド・対応・確認の画面など |
| `hidesView` | `mdView` のうち、HTML のコメントを隠して数を出し、長い URL を縮める (`hidesMD`)。`m` で原文を見せられる画面だけが名乗る。名乗らない画面は何も隠さない | 概要・差分・コメント・スレッド・対応 |
| `draftView` | 入力欄が GitHub の下書きを保存したら読み直す (`drafted`) | 送るもの (`sendView`) と、その 1 件の中身 (`sendItemView`) |
| `underView` | 開いた入力欄の上に、自分の行を出し続ける (`under`) | 差分・プレビュー・スレッド・対応・題と本文・書き換えの確認 |
| `rowsView` | `underView` のうち、行のあいだにスレッドを挟む (`list`・`build`)。行やスレッドに書く入力欄は、その行の下に開く (`underAt`) | 差分 (`diffView`)・題と本文 (`bodyView`) |
| `grabView` | 文字を打っている間 (`grabbing`)、`?`・`ctrl+r` より先にキーを受ける (`grab`)。その間は、外から来た開く先に移らず、取っておくだけ | 一覧の絞り込み・頼みごとの欄 (`askView`)・外の参照 (`refsView`)・確認の画面のレビュアーの入力 |
| `agentView` | `A` で agent との会話を開ける。ヘルプに `A` の行を出す | 概要・差分・スレッド・対応 |
| `confirmScreen` (`confirm.go`) | 1 つの承認の確認の画面。変更と種類 (`screenOf`)、組に返す選び (`chosen`)、`y` を止める状態 (`base` の `confirmBase`: 承認中・読み直し中) を答える。その件が承認の組に入っていれば、上に組の帯が出る (`group_band.go`)。組の画面から開いたときは、選びを組の承認に渡す。種類ごとの違い (組の行の語・準備・1 行のまとめ) は `confirm_kinds.go` の表、読む → 開くか差し替える → `y` → 結果の流れは `confirm_flow.go` (`askConfirm`・`gotConfirmRead`・`confirmYes`・`gotConfirmDone`) で、種類ごとの動きは表の `flow` 欄 (`confirmFlow`) に置く。1 枚の PR で送るものは、すべて「送るもの」(`sendView`、下の節) で承認し、ここには専用の画面が要るものだけが残る | PR を 2 枚以上まとめて出す・結び付け・base を合わせる・merge (GitHub の stack も) |
| `busyView` (`busy.go`) | 承認したことが動いている間 (`approving`) は、`esc` と画面を移るキー (`H`・`L`・`gh`) を受けない | `confirmScreen` の画面と早送り (`ffView`) |

タブの画面 `tabsView` は、`mdView`・`hidesView`・`underView` をタブの中の画面に聞いて答える。`agentView` は、どのタブでも名乗る。

## 送るもの (`sendView`)

1 つの変更が GitHub に送るものを、種類を分けずに 1 枚に並べる画面 (`S`・`P`・`E`、#419)。`confirmScreen` ではなく、自分の `y` を持つ。承認は `app.Publish.ApproveAll` だけで、行ごとの「見た」の記録 (署名つき) が、いま送る中身と合うものだけが積まれる。

| ファイル | 置くもの |
|---|---|
| `send.go` | 一覧の読み込み・行・選び・`y` と、その結果 |
| `send_item.go` | 1 件の中身の画面 (`sendItemView`)。中身をぜんぶ出すと「見た」を記録する |
| `send_keys.go` | 一覧と中身のキーと、キーの案内 |
| `send_scenes.go` | PR を出す前と、他人の PR のときだけの行 |
| `send_together.go` | エージェントがまとめて頼んだ、ほかの PR の分 |
| `send_progress.go` | 一覧の描き方と、送った結果 |
| `send_jump.go` | 行から差分へ移ったときの見せ方 |

差分へ移るあいだ、画面は `Model.toSendKept` に取っておき、`H`・`esc` で戻す。

## 積んだ PR (重なり) のファイル

重なりは、画面を別に作らず、今の画面に足す。型は `readmodel.Stack` 1 つで、どの画面も「次にすること」を同じ値から文にする。承認の要らない新しい画面 (`view`) は、積み直しと base を変える画面の 2 つ。base を合わせる画面は、PR との結び付きに署名し直すので `confirmScreen`。

| ファイル | 置くもの |
|---|---|
| `dash_stack.go` | ダッシュボードの線・位置・薄い行・凡例と、プレビューの段の一覧と「次」 |
| `overview_stack.go` | タブの下の位置の行、`J`/`K` の移動、概要の段の一覧 (`dash_stack.go` と同じ描き方) |
| `diff_stack.go` | 段の差分の範囲の見出し、行の右の印 (`↑ #n`・`#n`)、`J`/`K` で同じ行へ。印は裏で読む (`late`) |
| `restack.go` | `b` の振り分け (`baseKey`: 合わせる → GitHub で変える案内 → 積み直す → 変える) と、積み直しの画面 (`restackView`) |
| `set_base.go`・`base_pick.go` | PR の前に base を変える画面 (`setBaseView`) と、base の選び。選びは PR 予定から始める画面 (`cross_planned.go`) と共通 |
| `align_base.go` | base を合わせる確認の画面 (`alignView`) |
| `auto_follow.go` | 取り込みのあとに base を自動で合わせる所 (始めない条件と一言)、概要の「yugao が合わせたもの」、merge の画面の base の注意 |
| `publish_stack.go` | PR を出す画面 (`publish.go`) のうち、2 枚以上を出すときの段の選びと「見た」の印 |
| `merge_stack.go`・`merge_cleanup.go` | merge の画面 (`merge.go`) のうち、GitHub の stack の段の選び・結果を待つ道と、片付け |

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

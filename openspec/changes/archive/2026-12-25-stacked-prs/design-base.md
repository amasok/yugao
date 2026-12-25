# 設計: base が GitHub で変わったとき (#367、`stacked-prs`)

段 1・2 の設計。言葉とデータは [design.md](design.md)、画面は [design-tui.md](design-tui.md) 8 章。

## 1. 今の姿

- `ghsync/importer.go` の `checkRead` が、PR の base の名前が結び付き (`PRLink.Base`) と違うと `BranchChangedError` で断る。取り込みが止まるので、状態が「開いている」から進まない。
- 閉じる (`X`): `CheckClosable` は、結び付きが正しく PR が開いていると `ErrPROpen` で断る。結び直す (`B`) も、`CheckLinkable` と TUI の条件 (PR が閉じた・結び付きを確かめられない) に当たらず、開けない。
- 結び付きの署名は base を含む。base を変えるには、ユーザーの鍵で署名し直すことになる。
- GitHub に送る直前の読み (`outbox.Seen`) は、PR の base を見ていない (merge だけ `MergeCheck` が見る)。

## 2. 「base が変わった」の持ち方

列は足さない。取り込みが書く `pr_snapshots.base_branch` (GitHub の base) が `changes.base_branch` (手元の記録) と違うとき、その変更は **base が変わった** 状態で、違う値を `RemoteBase` と呼ぶ (`review` の読む関数。設計の文では `remote_base`)。画面と JSON には `base_moved {from, to}` で出す。

## 3. 段 1: 取り込める・送らない・抜け出せる

- **取り込み**: `checkRead` は base の名前の違いを断らず、GitHub の base を `PRRead` に入れて返す。自分の PR もほかの人の PR も同じ。PR の番号・node id・head の名前・リポジトリの違いは、今までどおり断る。`app/sync.go` (`syncRead`・`apply`) は最後まで取り込み、snapshot に base を書く。結び付きの照合は「base 以外が合い、署名は前の base で合う」。
- **送らない (送る直前に GitHub を見る)**: 止める材料を store の値だけにしない (取り込みのあとに変わることがあり、store は書き換えられる前提)。
  - 送る直前の読み (`outbox.Seen` と、その問い合わせ) に PR の base の名前を足し、結び付きの base と違えば送らない。対象は、返信・コメント・解決・レビュー・題と本文・依頼・push (merge は今の `MergeCheck` が見ている)。
  - 送らなかった操作は、保留 (`held`) にも失敗 (`failed`) にもせず、**`discarded` にして、わけ「GitHub で base が変わりました」を残す**。同じ承認のまだ送っていない残りの操作も、同じトランザクションで `discarded` にする。`held`・`failed` は未完了に数えられ (`Unfinished`)、変更を閉じられなくなるため。merge も同じ: `MergeCheck` が base の違いで返す「変わった」は、保留でなく `discarded` にする。承認は、base を合わせたあとに作り直す。
  - `discarded` にするのは、GitHub で送信済みの印を探して**見つからなかった**操作だけ。base の照合は、今の「もう届いているか」の判定 (`respond_send.go`) の後ろに置く。応答が切れただけで届いていた返信を捨てると、書き直して二重に送れてしまうため。残りの操作をまとめて捨てるときも同じ。
  - 準備 (`PrepareRespond`・`PrepareReview`・`PrepareEdit`・`PrepareMerge`・依頼) も、base が変わった状態なら初めに断る (画面を開かせてから断らない)。こちらは store の値でよい (早く言うためのもの)。
- **抜け出せる**: base が変わった状態では、PR が開いたままでも、閉じる (`X`) を通す。`CheckClosable` に「base が変わった」を、結び付きを確かめられないとき (`LinkUnverified`) と同じ扱いで足し、TUI の条件 (`tui/github.go`) も合わせる。閉じるときの確かめの文は「GitHub の PR は開いたまま残ります」。閉じたあとは、同じブランチを新しい base で始め直せる (PR は今の「PR から始める」で結ばれる)。**結び直す (`B`) は段 1 では変えない** (`FindLink`・`link`・`linkGitHubGate` が手元の base で PR を探して照合するので、base が変わった PR を見つけられない。base を書き換えて読み直す仕事は、段 2 の `b` が受け持つ)。
- **知らせる**: 取り込みは止まらずに 1 行で言う。概要の GitHub の欄と一覧の行に `⚠ base が main に変わった`。CLI・MCP は `base_moved`。段 2 が入るまでの文は「base が変わったので送れません。閉じて、新しい base で始め直します」(`b` を言わない)。段 1 と 2 は同じリリースに入れる。

## 4. 段 2: `b` で合わせる

手元の記録を GitHub に合わせる。**GitHub には何も送らない**が、結び付きに署名し直すので、ユーザーの承認にする (結び直し `approve_link` と同じ扱い。TUI とブラウザ。agent はできない)。

1. **準備**: GitHub を読み直し、base がまだ違うことを確かめる (戻っていれば「合っています」で終わる)。**前の base での結び付きの署名が正しいこと**と、リポジトリが登録済みの owner・name であることを確かめる (確かめられなければ、合わせずに「閉じて始め直す」を案内する)。新しい base の参照を手元で引けなければ、fetch を案内して断る。
2. **画面** (design-tui.md 8 章): 前と後の base・head、わけ、合わせたあとの差分の大きさ (下の変更が混ざるならそう書く。5 章)、古くなるスレッド、作り直しになる承認。
3. **指紋**: owner・name・変更の id・PR の番号と node id・head の名前・**手元の head の oid と GitHub の head の oid**・**前の base と新しい base**・承認する人。
4. **承認** (1 つのトランザクション): GitHub をもう一度読み、base と head が画面と同じでなければ断る。画面が見せた影響 (合わせたあとの差分の起点のコミット、取り消す承認の並び) も、読み直した値と同じでなければ「変わった」と断る (#400。TUI もブラウザも同じ照合を通る)。前の署名 (`PRLinkSig`) が準備のときから変わっていないことを確かめる。そのうえで、`base_branch` を新しい base に、`base_oid` を計算し直し、スレッドの位置を今の差分で読み直し ([ADR 0105](../../../../docs/design/adr/0105-anchor-and-outdated.md))、この変更の送っていない承認を取り消し、結び付きに署名し直す。**`under_oid` は書き換えない** (5 章)。
5. 新しい base は GitHub が返したものだけで、ユーザーも agent も選べない。ブランチの名前として使う前に `CheckBranch` を通す。

**ほかの人の PR** も同じ画面と承認で合わせる (署名は v2 の形)。違うのは、差分の起点を今の theirs の取り込みと同じ道 (GitHub の base から取ってきた参照) で作り直すことと、「手元のブランチ」の案内を出さないこと。head が同じでも起点を作り直す (`followTheirs` は head が同じだと何もしないので、合わせる道では必ず作り直す)。

**ブラウザ**: 承認の記録の種類 (`web_approvals.kind` の CHECK) に `align_base` を足す。表の作り直しになるので、既にある行と署名が変わらないことをテストする。

## 5. 合わせたあとの差分と積み直し

base が main に変わっても、手元のブランチは前の下の段の上に載ったままのことが多い (下が squash・rebase で入った、GitHub が PR のブランチだけ積み直した)。このとき merge-base は前の main まで戻り、**差分に下の段の変更が混ざる**。

- 差分の起点は今までどおり merge-base (`refreshPlan`)。GitHub の PR の差分と同じ起点にしておく (左側の行番号がずれると、コメントの位置を取り違えるため)。
- `under_oid` は合わせても残す。「下が土台に入ったのに、この段がまだ前の下の段の上にある」を、`Stale` (わけ `lower_landed`) として見つける (design.md 3.1)。画面は「下の #364 が main に入りました。差分に #364 の分が混ざっています ・ b で積み直す」と言い、コマンドは `git rebase --onto <新しい base の追跡の参照> <under_oid>`。
- 積み直して push されると、`under_oid` は head の履歴から消えるので空にする。差分は「この段だけ」に戻る。
- GitHub が head も積み直していた (正式な stack) ときは、合わせる画面が「手元のブランチ」の枠で、GitHub の head に載せ直すコマンドを出す。早送り (`F`) は、履歴が分かれているので今までどおり断る。

## 6. テスト (偽の GitHub)

- base を変える → 取り込みが通る・`base_moved` が出る・準備が断られる・開いたままで閉じられる・閉じたあと新しい base で始め直せる。base を戻すと元に戻る。ほかの人の PR でも同じ。
- 取り込みの**あと**に base が変わる → 承認済みの返信・レビュー・題と本文・merge は送られず、`discarded` になる。操作が 2 つ以上ある承認 (push と返信など) は、残りも `discarded` になる。そのあと変更を閉じられる。
- 合わせる: 直前に base か head がまた変わると断る。前の署名が壊れていると断る。store の PR の番号を書き換えた行には署名しない。agent は承認できない。合わせたあと、取り込みと返信の準備が通り、前の承認は残っていない。指紋の固定値。
- (段 3 で足す) 下が squash で入ったあとに合わせる → `Stale` (`lower_landed`) になり、差分の大きさが「混ざる」と出る。積み直すと消える。
- どの確かめも、1 つずつ外すとテストが落ちる (`/mutation`)。

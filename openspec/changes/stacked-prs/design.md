# 設計: 積んだ PR (`stacked-prs`)

画面のモックは [design-tui.md](design-tui.md)、差分と base の選び方は [design-local.md](design-local.md)、GitHub の API・merge・PR を出す流れは [design-github.md](design-github.md)。ここは、言葉・データ・読む型・安全の決まり・段の分け方。

## 1. 言葉

| 言葉 | 意味 | コード・JSON |
|---|---|---|
| 重なり | 下の変更や PR の上に積んだもの全部。2 枚以上 | `Stack`・`stack` |
| 重なりの段 | 重なりの中の 1 枚。PR でも、PR を出す前の変更でもよい | `StackLayer`・`layers` |
| 下・上 | 取り込み先 (main など) に近いほうが下。一覧でも下に置く | `position` は下から 1 |
| 土台 | いちばん下の段の base (ふつう main) | `trunk` |
| GitHub の stack | GitHub の正式な stacked PR。実線 `│` | `link: "github"` |
| つないだだけ | 上の base を下の head にしただけ。点線 `┆` | `link: "base"` |
| 積み直し | 下が変わったあと、上の段を載せ直すこと (rebase) | `restack` |
| base を合わせる | GitHub で変わった base に、手元の記録を合わせること | `align_base` |

- 今の画面は「段」を、画面の中の区切り (レビュアーの段・対応案の段) の意味でも使う。紛れる所 (ヘルプ・エラーの文・文書) では **「重なりの段」** と書く。位置の行や段の一覧のように、重なりの話だと分かる所は「段」でよい。英語は layer (画面の区切りは今のまま section)。
- 「stack」は GitHub の正式なものだけに使う。yugao が見せるまとまりは「重なり」。

## 2. 重なりの決め方

### 2.1 つなぐ決まり

同じリポジトリの中で、**上の `base_branch` = 下の `head_branch`** のとき、上と下をつなぐ。材料は 3 つ。

| 材料 | 出どころ | 段になる条件 |
|---|---|---|
| 自分の変更 | store の開いている変更 (`LiveChangeByHead` と同じ範囲) | いつも |
| 取り込んでいない自分の PR | ダッシュボードの一覧の読み込み (`MinePR`) | 開いている |
| ほかの人の PR | 同じく (`OtherPR`)・取り込んだ変更 (role theirs) | 開いていて、head が同じリポジトリ (fork でない) |

- 同じ PR が変更と一覧の両方にあれば、変更を使う (今の一覧と同じ決まり)。
- merge 済み・閉じた段は、ダッシュボードが薄く残す間 (今の 24 時間) だけ段として数える。消えて 1 枚になれば、重なりの表示もなくなる。
- 土台は、いちばん下の段の base。既定のブランチでなくてもよい。
- 材料は、ダッシュボードと概要が既に読んでいるものだけ。重なりを作るために git も GitHub も呼ばない。

### 2.2 GitHub の stack

PR の読み込み (取り込み・一覧) で、PR が入っている stack の番号・位置・枚数・土台を一緒に読む (design-github.md 1 章)。上下の 2 枚が**同じ stack の番号で、位置が続いている**とき、そのつなぎ目は `github` (実線)。それ以外は `base` (点線)。重なり全体の見出しは、つなぎ目が全部 `github` なら「GitHub の stack」、混ざるなら「上の 1 枚はつないだだけ」のように、点線の枚数を言う。

GitHub の stack にあるのに base がつながらない (読み込みの途中でずれた) ときは、base の決まり (2.1) を優先する。あいまいなときに「正式」と見せない。

### 2.3 扱わない形

- **枝分かれ** (1 つの段の上に 2 つ以上): 重なりにつなぐのは 1 つだけ。選び方は、(1) 同じ GitHub の stack にある上の段、(2) 無ければ PR 番号の小さいもの、(3) PR が無ければ変更の作成が古いもの。残りの上の段は、別の重なりのいちばん下になり、その下に元の段を**薄い行**で 1 枚だけ出す (位置には数え、件数には数えない。2.4)。そこから下へは `J` で移れるが、まとめて出す・まとめて merge する相手にはしない。
- **fork をまたぐ**: つながない。
- **輪**: base と head をたどって同じ段に戻ったら、そこで切る (段の数の上限は 20。超えた分はつながず、注記を 1 つ出す)。

### 2.4 セクションをまたぐ段

重なりの段が別のセクションにあるとき (例: 手元の変更が自分の PR の上にある)、そのセクションの重なりに、ほかのセクションの段を薄い行で出す。件数・未読の数には数えない。選べて、`enter` でその変更を開ける。位置 (4/4) は薄い行も数える。

## 3. データ

### 3.1 足す列 (マイグレーション。番号は取り込む順にリーダーが決める。今は 35 まで)

| 表 | 列 | 中身 | 足す段 |
|---|---|---|---|
| `changes` | `remote_base` TEXT NOT NULL DEFAULT '' | 最後の取り込みで GitHub が返した base。手元の `base_branch` と同じなら空 | 1 |
| `changes` | `under_oid` TEXT NOT NULL DEFAULT '' | 下の段の head のうち、この段の履歴に入っていると最後に確かめたもの | 3 |
| `changes` | `stack_number` INTEGER NOT NULL DEFAULT 0・`stack_position`・`stack_size` | 最後の取り込みで読んだ GitHub の stack (無ければ 0) | 3 |
| `operations` | `request_ref` TEXT NOT NULL DEFAULT '' | 非同期の merge の依頼の番号 (uuid)。ほかの種類では空 | 8 |

- **親の列は足さない。** 上下は 2.1 の決まりで毎回引く。列で持つと、ブランチの名前を変えた・変更を閉じた・PR を結び直したときに直す所が増え、ずれたときにどちらが正しいか決められない。
- `under_oid` は「下が変わった」の判定と、積み直しのコマンドの材料。読み直し (`refresh`・取り込み) のとき、下の段の `head_oid` がこの段の head の祖先なら、その値に書き換える。祖先でなければ**前の値を残す**。
  - 下が変わった ⇔ 下の段の `head_oid` ≠ この段の `under_oid` (どちらも空でないとき)。git を呼ばずに比べられる。
  - 積み直しのコマンドは `git rebase --onto <下のブランチ> <under_oid>`。`base_oid` (merge-base) では足りない: 下が rebase・amend されると merge-base が前に戻り、前の下の段のコミットまで載せ直してしまう。
  - 下の段が store に無い (一覧だけの PR) ときは、一覧の `headRefOid` を下の head として使う。
- GitHub から来た値 (`remote_base`・stack の土台の名前) は、store の driver の termsafe を通る。ブランチの名前として使う前に `CheckBranch` を通す。

### 3.2 読む型 `readmodel.Stack`

TUI・CLI・MCP が同じ型を出す。文字列はすべて `termsafe.Text`。

```go
type Stack struct {
    Trunk    termsafe.Text // 土台
    Size     int           // 段の数 (薄い行も数える)
    Position int           // 見ている段の位置 (下から 1)
    GitHub   int           // 全部が 1 つの GitHub の stack ならその番号、ほかは 0
    Loose    int           // つないだだけのつなぎ目の数
    Layers   []StackLayer  // 上から下へ
    Next     StackNext     // 次にすること (見ている段から見て)
}
type StackLayer struct {
    Position int
    ChangeID string        // yugao にある変更なら
    Number   int           // PR があれば
    Title, Head termsafe.Text
    Section  string        // review / mine / local
    Link     string        // 下とのつなぎ: github / base / "" (いちばん下)
    State    string        // before_pr / open / approved / changes_requested / merged / closed
    CI       string
    Here, Elsewhere, Stale, BaseMoved bool // 見ている段 / 薄い行 / 積み直しが要る / base が変わった
    Counts   …             // 一覧の行と同じ印 (未読・自分の番・案)
}
type StackNext struct {
    Kind   string // 下の表
    Layer  int    // どの段の話か (位置)
    Number int    // その段の PR 番号 (あれば)
    Count  int    // 件数 (reply のとき)
}
```

「次にすること」は、上から見て初めに当てはまる 1 つ (カンプの順)。文は入り口が `Kind` から作る (言語で変えるため、型には文を入れない)。

| 順 | `Kind` | 条件 (自分の重なり) | 案内するキー |
|---|---|---|---|
| 1 | `align_base` | 見ている段の `remote_base` が空でない | `b` |
| 2 | `restack` | 見ている段か、その下の自分の段が `Stale` | `b` |
| 3 | `reply` | 見ている段に、返事をしていない指摘がある | `S`・`enter` |
| 4 | `publish` | 見ている段か、その下に PR を出していない段がある | `P` |
| 5 | `wait_lower` | 下の段が承認待ち・CI 待ち | なし |
| 6 | `merge` | いちばん下から見ている段まで merge できる (つないだだけなら、見ている段がいちばん下のとき) | `M` |
| — | `none` | どれでもない | |

ほかの人の重なりでは、あなたから見たものにする: `reply` (あなたの指摘に返事が来た)、`review_lower` (下にまだ見ていない段がある。勧めるだけで、どの段からでも見られる)、`none`。

### 3.3 どこに載せるか

| 入り口 | 載せる所 |
|---|---|
| TUI | `DashRow.Stack` (位置・つなぎ・印だけの小さい型 `StackPos`)、`Overview.Stack` |
| CLI | `yugao review status --json`・`yugao status --json --reviews` の変更ごとの `stack`。人向けの出力は、位置の 1 行と「次」の 1 行 |
| MCP | `get_review`・`get_status {reviews: true}` の変更ごとの `stack`。`start_review` の結果の `base_candidates` (design-local.md 2 章) |

重なりに入っていない変更では `stack` の欄を出さない (`omitempty`)。今の JSON は変わらない。`schema_version` は上げない (欄を足すだけ)。

## 4. #367: base が GitHub で変わったとき

### 4.1 段 1 (抜け出せるようにする)

- `ghsync/importer.go` の `checkRead`: base の名前の違いを `BranchChangedError` にしない。`PRRead` に GitHub の base (`RemoteBase`) を入れて返す。PR の番号・node id・head の名前・リポジトリの違いは、今までどおり断る。
- `app/sync.go` (`syncRead`・`apply`): 取り込みを最後まで進め (状態・スレッド・CI)、`changes.remote_base` に書く。base が戻っていれば空にする。
- **`remote_base` が空でない間は、GitHub に書く操作の準備と送信を断る** (返信・レビュー・題と本文・merge・依頼)。わけは「GitHub で base が `<新>` に変わりました。base を合わせてから送ります」。既に承認済みで送っていない操作も送らない (保留にして、合わせたあと作り直しを案内する)。前の base で見た差分に付けた承認を、別の base の PR に使わないため。
- 閉じる (`X`) は、取り込めるようになるので今の条件のまま通る (GitHub で閉じた・merge 済みなら閉じられる)。開いたままでも、ローカルの変更として閉じる道 (今の `X` の確かめ) は変えない。
- 画面: 概要の GitHub の欄と一覧の行に `⚠ base が main に変わった`。CLI・MCP は変更の `base_moved: {from, to}`。
- 署名した結び付き (`PRLink`。base を含む) は、この段では書き換えない。照合は「base 以外が合う」ことを確かめ、base の違いは `remote_base` として扱う。

### 4.2 段 2 (`b` で合わせる)

手元の記録を GitHub に合わせる。**GitHub には何も送らない**が、結び付きの署名を作り直すので、ユーザーの承認にする (結び直し `approve_link` と同じ扱い。TUI とブラウザ。agent はできない)。

1. 開くとき GitHub を読み直し、base がまだ違うことを確かめる (戻っていれば「合っています」で終わる)。
2. 画面に、前と後の base・head、わけ (下の PR が merge された / GitHub で変えられた)、合わせたあとの差分の大きさ、古くなるスレッド、使えなくなる承認を出す (design-tui.md 8 章)。
3. `y`: 1 つのトランザクションで、`base_branch` を新しい base に、`base_oid`・`under_oid` を計算し直し、スレッドの位置を今の差分で読み直し ([ADR 0105](../../../docs/design/adr/0105-anchor-and-outdated.md) の古くなる扱い)、この変更の送っていない承認を取り消し、結び付きに署名し直し、`remote_base` を空にする。
4. 指紋: 変更の id・PR の番号と node id・head の名前・**前の base と新しい base**・承認する人。承認の直前に GitHub をもう一度読み、新しい base が画面と同じでなければ断る。

新しい base は GitHub が返したものだけで、ユーザーも agent も選べない。手元にそのブランチの参照が無いときは、合わせる前に fetch を案内して断る (差分を作れないため)。

GitHub が積み直した (head も変わった) ときは、合わせたあとに「手元のブランチが前の下の段の上にある」ことを積み直しの画面と同じコマンドで案内する。早送り (`F`) は、履歴が分かれているので今までどおり断る。

## 5. 差分

[design-local.md](design-local.md) 1 章 (この段だけ・`↑ #n`・main から全部・同じ行へ)。

## 6. 承認と安全

| 操作 | 承認 | 指紋に入れるもの | 送る直前の照合 |
|---|---|---|---|
| base を合わせる | ユーザー (TUI・ブラウザ) | 4.2 の 4 | GitHub の base が画面と同じ |
| 2 枚以上を出す | 全部の段を見たあとの `y` 1 回 | 段ごとの今の指紋 (push 先・base と base の oid・head と head の oid・題・本文・draft) を下から順に並べたもの + stack にするか + 足す先の stack の番号 | 段ごとに今の PR を出す照合。上の段は、下の段が今できた PR であること |
| 正式な stack の merge | `y` 1 回 | stack の番号・土台・入れる段を下から順に (PR の番号・node id・head のブランチ・head の oid)・方法・片付け・承認する人 | GitHub の stack を読み直し、下から選んだ段までの並び・head・開いていることが同じ |
| つないだだけの merge | 今の merge (1 枚) | 今のまま | 今のまま + design-local.md 2 章の守り |

- 1 枚の merge・1 枚の PR を出す指紋は変えない (今ある固定値のテストがそのまま通る)。
- 途中で失敗したときと、状態があいまいなときの扱いは design-github.md 3・4 章。どれも GitHub を読んで自動で照合し、ユーザーに「送れましたか」と聞かない。
- 積み直し・base を変える (PR の前) は GitHub にも git にも書かないので、承認は要らない。

### 6.1 信用できない入力

- GitHub から来る文字列 (PR の題・ブランチの名前・stack の土台・merge の失敗の文) は、readmodel で `termsafe.Text` にする。エラーの文に入れるものは `clip` を通す。
- 積み直しの画面が出す**コマンドの文字列**は、`CheckBranch` を通ったブランチの名前と、`ValidOID` を通った oid だけで組み立て、シェルの 1 語として引用する。題やコメントの文は入れない。agent に頼む文 (`@`) も同じ材料だけで作る。
- REST のパスに入れるのは、登録済みの owner・name (今の検査を通ったもの) と整数だけ。応答の uuid は形 (16 進と `-`、36 文字) を確かめてから保存し、パスに入れる。宛先は今の client と同じホストだけ (design-github.md 2 章)。
- 一覧から読む stack の値は数だけ (番号・位置・枚数)。枚数が 20 を超える・位置が枚数より大きいものは、stack として扱わず、つないだだけにする。
- agent の入力: `start_review` の `base` と、PR の前の変更の base を変える操作は、今の `--base` と同じ検査 (ブランチの名前・手元にあること)。

### 6.2 今の決まりとの関係

- [ADR 0102](../../../docs/design/adr/0102-one-fix-one-commit.md) (公開した履歴は書き換えない): yugao は rebase も force push もしない。積み直しは、ユーザーが選んだときに agent に頼む・コマンドを写す・GitHub で開く、のどれか。agent に頼むのは手元の rebase までで、push はユーザーが打つ。ADR 0102 に、この例外 (ユーザーが積み直しを頼んだとき) を書き足す。
- [ADR 0103](../../../docs/design/adr/0103-github-api.md) (GitHub には GraphQL だけ): stack を作る操作と非同期の merge は REST にしか無い。ADR 0103 の「REST が要る操作が出たら書き直す」に従い、段 8 で書き直す (REST は、この 2 つの用途の決まったパスだけ)。
- ユーザーに判断を押し付けない: `b` がどの画面を開くか (合わせる / 積み直し / base を変える) は yugao が決める。

## 7. merge の守り・始めるとき・base を変える

[design-local.md](design-local.md) 2 章。

## 8. 段の分け方

1 段 = 1 PR。どの段も単独で main に入れられる。先に「読むだけ・見せるだけ」、あとから「出す・merge する」。細かい作業は tasks.md。

| 段 | 中身 | 書き込み | 大きさ |
|---|---|---|---|
| 1 | #367: 取り込みを止めない・送るのを止める・閉じられる・知らせる | store | 中 |
| 2 | #367: `b` で base を合わせる (承認の種類を 1 つ足す。TUI・ブラウザ) | store・署名 | 中〜大 |
| 3 | 重なりを読む: 2 章の決まり、`under_oid`・stack の列、GitHub の stack の読み込み、`readmodel.Stack`、CLI・MCP | store | 中 |
| 4 | 重なりを見せる (TUI): ダッシュボード・プレビュー・位置の行・概要・`J`/`K`・狭い幅 | なし | 大 |
| 5 | 差分: `↑ #n`・main から全部・同じ行へ | なし | 中 |
| 6 | 積み直しの画面 (`b`) と、merge の守り | なし | 中 |
| 7 | 始める画面の base の候補・一緒に始める・base を変える (TUI・CLI・MCP) | store | 中 |
| 8 | 正式な stack の merge (REST・非同期・片付け・merge のあとの知らせ・ブラウザ) | GitHub | 大 |
| 9 | 2 枚以上を出す・stack を作る (ブラウザも) | GitHub | 大 |
| 10 | 使う人向けの文書 (手引き・キー・CLI・MCP、日英) と archive | なし | 小 |

段 4 が大きすぎれば、4a (ダッシュボードとプレビュー) と 4b (タブ・概要・`J`/`K`) に分ける。段 8 と 9 は、段 3 が入っていれば順を入れ替えられる。

## 9. 選ばなかった案

- **親を列で持つ** (`parent_change_id`): 3.1 のとおり、ずれたときに正しいほうを決められない。
- **base の違いを取り込みで自動で合わせる** (確認なし): スレッドが古くなり、承認が消える。署名した結び付きも変わるので、ユーザーが 1 回見て `y` を押す形にする。違いを見つけて知らせる所までは自動。
- **agent が base を合わせる**: 結び付きの署名はユーザーの鍵。agent には状態 (`base_moved`) と「次」(`align_base`) を返すだけにする。
- **yugao が rebase する**: ADR 0102。ぶつかったときの直し方を yugao が持つことにもなる。
- **正式な stack でも `mergePullRequest` を 1 枚ずつ**: GitHub が断る (design-github.md 1 章)。
- **つないだだけの重なりを、下から順に 1 枚ずつ自動で merge**: 1 枚目のあと GitHub が上の base を付け替えるのを待って取り込み直す流れになり、途中で止まったときの状態が多い。ユーザーの決めたとおり、いちばん下の 1 枚だけにする。
- **段を移るキーを `]s`/`[s`**: 2 回押すことになる。ユーザーが `J`/`K` に決めた。
- **`↑ #n` を全部のファイルで先に計算**: 大きな変更で重い。開いたファイルだけにする。
- **つないだだけの PR をあとから stack にする操作・stack から外す操作**: GitHub の画面でできる。要る人が出てから足す。

## 10. まだ分からないこと (本物の GitHub では試していない)

実装する段の初めに、公式の文書をもう一度読んで確かめる。確かめられないものは、偽の GitHub に両方の動きを入れ、どちらでも安全に倒れることをテストする。

| 何が | 影響 | 分からないままのときの扱い |
|---|---|---|
| GraphQL の `PullRequest.stack`・`stackEntry` の欄の名前 | 段 3 | 欄の名前が違えば読む問い合わせだけ直す。読めなければ REST の一覧 (`GET …/stacks?pull_request=n`) に替える |
| stack の機能が使えないリポジトリで、作るときに返るもの | 段 9 | 404・422 は「stack にできなかった」として PR は残し、つないだだけにする |
| 非同期の merge が、下の段の head を何で照合するか (`sha` はいちばん上の段だけ) | 段 8 | 送る直前に全部の段の head を読み直す。merge のあと、段ごとの merge された head を承認した値と比べ、違えば目立つ形で知らせる (design-github.md 3.4) |
| 下の段を merge したあと、GitHub が残りのブランチを書き換える (head が変わる) かどうか・方法ごとの違い | 段 2・8 | head が変わっても変わらなくても、取り込みが `remote_base` と head の違いを見つけて `b` へ案内する |
| つないだだけのとき、下のブランチを消すと上の PR の base が付け替わること | 段 6・1 | 付け替われば 4 章、付け替わらなければ design-local.md 2 章の守りが止める |
| merge queue が必須のリポジトリ | 段 8 | 扱わない。直接の merge を頼み、断られたら失敗の文を出す |
| 非同期の merge の失敗の文の形 | 段 8 | `clip` と termsafe を通して、そのまま 1 行で出す。文で分岐しない |

## 11. 決めたこと (2026-12-25 ユーザー)

1. 段を移るキーは `J` (下) / `K` (上)。merge の確認では、入れる段を減らす・増やす。
2. 2 枚以上を出すときは、初めから GitHub の stack にする (`s` で外せる)。
3. セクションをまたぐ段は、薄い行で出す (件数に数えない)。
4. まとめて出す承認は、全部の段を見たあとの `y` 1 回。
5. つないだだけの重なりの merge は、いちばん下の 1 枚だけ。

## 12. 決めてほしいこと

| # | 何を | 選択肢 | おすすめ |
|---|---|---|---|
| A | PR の前の変更の base を、agent (CLI・MCP) も変えられるか | (1) 変えられる (2) ユーザーだけ | (1)。今も agent は始めるときに base を選べる。GitHub にも署名にも触れない |
| B | 枝分かれの見せ方 | (1) 2.3 のとおり片方だけつなぎ、もう片方は下を薄い行で出す (2) 枝分かれした所から上は重なりにしない | (1)。どの段も「下に何があるか」が分かる |
| C | merge の確認で、段を減らす・増やすのをブラウザ (`yugao web`) でもできるようにするか | (1) 段 8 で入れる (2) ブラウザは「今の段まで」の固定 | (1)。TUI とそろえる。片付けの選びと同じ仕組みで足せる |

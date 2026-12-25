# 端末に出す文字列の型 `termsafe.Text` (#155、C14)

端末に出す文字列が termsafe を通ったかを、型で分かるようにする。素の `string` のままだと、通したかどうかは読む人の注意だけが頼りで、二重に通す所 (無駄) と通し忘れ (端末の制御文字が出る) が混ざる。

## 決まり

- `termsafe.Text` は `string` を下に持つ型 (`internal/termsafe/text.go`)。JSON にはそのままの文字列で出るので、CLI の `--json`・MCP の結果の形は変わらない。
- 作れるのは `text.go` の関数だけ: `TextOf` (`String`)・`VisibleText` (`Visible`、コード・ブランチの名前)・`PathText` (`Path`、ファイルのパス)・`TextsOf`・`Text.Clip`。
- 本番のコードがほかの作り方をしていないことを `internal/archtest/termsafe_text_test.go` が型で確かめる。見つける抜け道は review の id (`ids_test.go`) と同じ: 変換 (`termsafe.Text(s)`、ポインタへ、型パラメータを通して)、`""` 以外の定数 (`c.Body = "x"`、`"x" + t`。汎用のコードで型パラメータの型になる定数 `func mk[T ~string]() T { return "x" }` も、どの型で使うかによらず断る)、一部 (`t[:4]`)、アドレス (`&c.Body`)・`new`、`unsafe.Pointer` から `Text` を持つ型のポインタへの変換。
- 2 つの `Text` をつなぐ (`a + b`) のは許す。`String` が落とすものはどちらにもなく、つないでも新しく落とすものはできない (U+FE0F が見える文字の後で残るのだけが前の文字で変わるが、`Text` の先頭に U+FE0F は来ない)。
- 見ないもの: `Text` を持つ構造体への JSON のデコード (reflect が変換なしで書く)。本番は readmodel の形をデコードしない (テストだけが MCP の結果を読み直す)。デコードする所を足すときは、ここを見直す。ほかの reflect の書き込み (`fmt.Sscan` に `Text` のアドレスを渡すのはアドレスとして見つかる) と、`unsafe.Slice` などの `unsafe` の細工のうちポインタの変換を通らないものも見ない (本番は `unsafe` を import していない)。
- テストのコードは `termsafe.Text("…")` で作ってよい (archtest は本番のファイルだけを見る)。

## 分け方

| 中身 | 型 | 例 |
|---|---|---|
| 外から来た文 (GitHub・git・store・エージェントが書いたもの) で、端末に出すもの | `termsafe.Text` | 本文・コメント・題・ブランチの名前・パス・login・URL・差分の行・コミットの件名・失敗したチェックの名前 |
| コードの値 (決まった語の 1 つ) | `string` のまま | `State`・`Kind`・`Turn`・`AuthorType`・`ReviewState`・`ClosedBy`・`ReviewDecision`・`Mergeable`・`MergeState`・`Checks.State` |
| エージェントが書いた名前で、形を確かめてから入れたもの | `string` のまま | `ChangeDetail.ProposedReviewers` (login の形を確かめてある) |
| id・oid | `string` (review の id は `review.ChangeID` など) | `ID`・`HeadOID`・`GitHubHeadOID` |
| アプリ自身の文だけ (i18n の組から作り、外の値を入れない) | `string` のまま | `NextAction` |
| アプリ自身の文と外の文が混ざるもの (エラーの文・理由・注記・警告) | `termsafe.Text` (組み立てる所で `TextOf` を 1 回通す。段 c) | `Note`・`Warnings`・`Reason`・`RepoNote.Text`・`FFGuide.Text` |

コードの値は、readmodel で `termsafe.String` を通したまま `string` にしている (表示する所は語として比べるだけ)。

## termsafe を呼んでいる所 (段 a の時点、本番のファイル)

`grep 'termsafe\.[A-Z]'` で数えて約 440 か所: readmodel 112・tui 111・app 79・ghsync 22・workspace 21・store 14・mcpserver 11・webui 11・cli 8。うち `termsafe.String(err.Error())` が 28。

- **入口で通す所** (残す): store の driver (`termsafe_driver.go`)、JSON 列のデコード (`termsafe.Unmarshal`)、GitHub のエラー (`internal/github` の `clip`)、CLI の writer (`termsafe.Writer`)、MCP の JSON。ここは `string` を返し、readmodel が `Text` にする所でもう一度通る (二重)。`String` は 2 回通しても同じなので振る舞いは変わらない。driver の後の二重を消すかは段 b 以降で決める (driver が `Text` を返す形は、store の型を広く変えるので急がない)。
- **readmodel で `Text` にする所**: 段 a で `TextOf`・`VisibleText`・`PathText` に替えた。
- **描く所で通している所** (tui の `termsafe.String(x)`・`Visible(x)`): `x` が `Text` なら要らない二重。段 b で消す。
- **エラーの文に入れる所** (`termsafe.String(err.Error())` など): 段 c。

### 段 b で済んだこと

- **readmodel**: `cross.go` (`CrossRow` の `Head`・`Base`・`Title`、`MinePR` の `Title`・`Head`・`Base`・`Worktree`、`OtherPR` の `Title`・`Author`・`Teams`・`ViewerTeams`)、`status_planned.go` (`PlannedRow` の `Branch`・`Worktree`・`Head`)、`status_reviews.go` (作り直す所を `Text` に)、`publish.go` (`PublishCommit.Subject`、`PublishPreview` の `Repo`・`Viewer`・`Remote`・`PushURL`・`Base`・`BaseRef`・`Head`・`Title`・`Body`・`BodyWithTask`、`PublishReviewer.Name`、`PushRun` の `Name`・`Value`・`Origin`、`PublishOp` の `Message`・`Warning`・`PRURL`・`Reviewers`、`SendResult.PRURL`)、`fastforward.go` (`FFCommit` の `Headline`・`Author`、`FFPreview` の `Repo`・`Branch`・`URL`・`Worktree`) を `Text` にした。登録の名前 (`Repo`・`Key`) は登録のキーなので `string` のまま。
- **`string` のままにしたもの** (段 b の時点。多くは段 c で `Text` にした): `approval.go` (TUI は描かない。`approval show` と Web が出す。段 c)、`results.go` (`NextAction`・`Warnings` はアプリ自身の文)、アプリ自身の文と外の文が混ざる `RepoNote.Text`・`CrossSyncNote.Text`・`CrossRepo.Reason`・`PlannedNote.Text`・`StatusReviews` の `DirectNote`・`TeamNote`・`FFGuide.Text`・`PublishReviewer.Why` (段 c で `i18n.Message` の出口と一緒に決める)。段 a・b の一覧にない readmodel のファイル (`respond.go`・`merge.go`・`review_send.go`・`webscreen.go` など) も `string` のまま。
- **tui**: 文を描く関数 (`oneLine`・`fit`・`cut`・`spread`・`expandTabs`・`wrap`、Markdown の `mdLines`・`mdText`) は `[S ~string]` の汎用にして、`Text` をそのまま受ける。アプリ自身の語とつなぐ所は `oneLine(x)` で 1 行にしてから足す (`"◆ " + oneLine(c.Author)`)。外の文を string で受ける所 (まだ `Text` でない readmodel の型・入力・エージェントの答え) は `shown`・`shownVisible` (`render.go`) が、`Text` ならそのまま、それ以外は `termsafe.String`・`Visible` を通す。パス・ブランチを比べる所 (`threadPath`・`unresolvedIn`・`inWholeDiff`・プレビューの `path`・`isMarkdown`) は `Text` どうしで比べる。段 a の `string(x)` と、`Text` を描く前の `termsafe.String`・`Visible` は tui から消えた。ユースケースに返す値 (コメントのパス・承認の入力・入力欄の初めの文・URL の確かめ) は `x.String()` で、描く所ではない。
- **型を合わせただけの所** (段 c で見直す): app (`PublishPreview`・`FFPreview` を作る所は `TextOf`・`VisibleText`、承認の入力 `ApproveInputOf` は `string(x)`)、cli (`oneLine` を汎用に、`status` の `string(x)`)、webui (`repoOf`。今は `readmodel` の `ScreenRepo`)。`approval.go` の `vis`・`textOf` は `Text` も受ける汎用にした。

### 段 c で済んだこと

- **エラーの出口**: `termsafe.ErrorText(err)` (nil なら空) を足し、本番の `termsafe.String(x.Error())` をすべて替えた。言語を選ぶ出口は `readmodel.MessageText(l, err)` (`i18n.Message` の文を 1 回だけ `TextOf` に通す。`readmodel/message.go`)。i18n はドメインの層、termsafe は共通の層で互いに import できないので、`i18n.Message` そのものは `string` のまま、通すのは readmodel・app・mcpserver の出口 (`toolError`・`wrappedSafe`) の 1 か所にした。`i18n.Message` に渡す引数を `Text` にする形は、i18n が termsafe を知らないためやらない (引数は呼ぶ側で通してから渡す決まりのまま)。
- **readmodel**: 混ざる欄を `Text` にした。`Status.Note`・`Diff.Note`・`RequestResult.Warnings` (`[]Text`)・`CrossRepo.Reason`・`RepoNote.Text`・`CrossSyncNote.Text`・`PlannedNote.Text`・`StatusPlanned.Reason`・`StatusReviews` の `DirectNote`・`TeamNote`・`FFGuide.Text`・`PublishReviewer.Why`・`PublishPreview.Warnings`・`FFResult.Warnings`。改行は 1 行の欄 (ブランチ・題) でも readmodel に残し (JSON を変えない)、描く側 (CLI の `status`・TUI の行) が `oneLine` で畳む。`approval.go` は表示の欄 (`Reason`・`Head`・`Base`・`WhyNot`・`Changed`・`Warnings`・`Repo`・`ApprovalPush`・`ApprovalCommit`・`ApprovalPushRun`・`ApprovalSend` の名前と文・`ApprovalText`・`ApprovalReviewer.Name`・`ApprovalRecordedOp`) を `Text` にし、oid・指紋・種類の値は `string` のまま。バイトで切る所は `Text.CutBytes` (文字の境目で切る) を使う。`webscreen.go` の `WebGitHub` の `Head`・`Base`・`Approvers`・`FailedChecks` も `Text` にした。指紋は ops の digest から計算するので JSON・指紋は変わらない。
- **cli**: `string(x)` は id・コード以外になくなった (`x.String()`)。`Text` に `Visible` をかけていた二重 (`status` の `Note`・`Reason`・行の `Head`・`Title`) を消した。
- **app・wire・mcpserver・tui・webui**: 型を合わせた。アプリ自身の文を入れる所は `TextOf` で包む。
- **tui の描く関数を `Text` だけにすること**: やらない。描く関数 (`oneLine` 113・`cut` 114・`fit` 46 か所など、約 340) はアプリ自身のラベル (i18n の組の `string`) も描き、`Text` だけにするには i18n の文にも型が要る (i18n は termsafe を import できない)。外の文の `string` は `shown`・`shownVisible` が通すので、`[S ~string]` のままにした。

## 段

| 段 | やること | 範囲 |
|---|---|---|
| a | `Text` 型と archtest。readmodel の `readmodel.go`・`github.go`・`board.go` の外から来た文を `Text` にする。作る側・使う側 (app・cli・mcpserver・tui) は型を合わせる最小限 (`string(x)`)。触った所の二重を消す | `internal/termsafe`・`internal/readmodel`・`internal/archtest` と、型を合わせた所 |
| b (済) | tui の `string(x)` と、`Text` を描く前の `termsafe.String`・`Visible` を消す。描く関数は `[S ~string]` の汎用にして `Text` をそのまま受ける (`Text` だけを受ける形にはしなかった。段 c で済んだことを見る)。readmodel のうち TUI が描く外の文 (`cross.go`・`status_planned.go`・`publish.go`・`fastforward.go`) を `Text` にする | `internal/tui`・`internal/readmodel` |
| c (済) | CLI の出力とエラーの出口 (`ErrorText`・`MessageText`)。CLI の `string(x)` を消す。`NextAction` は `string`、混ざる欄と `approval.go` は `Text` に決める | `internal/cli`・`internal/readmodel`・`internal/app` のエラー・`internal/mcpserver` と、型を合わせた tui・webui・wire |

## 確認の画面 (#356 `approval-flow` の段 5・6)

段 a〜c で残っていた確認の画面 (`merge.go`・`link.go`・`edit.go`・`publish.go` の残り、`respond.go`・`reviewsend.go`・`senditem.go`・`suggestion.go`) も、外から来た文を見せる欄は `Text` にした。

- **`Text` にした欄**: リポジトリ (`Repo`)・ブランチ・remote・push の URL・login (`Viewer`・`Author`・`RespondReviewer.Login`)・題・行のラベル (`SendItem.Label`)・書き手 (`WrittenBy`・`ReviewProposalView.By`)・本文 (`SendItem.Body`)・見えない部分の一覧 (`Hidden`)・理由と警告 (`Why`・`Warnings`・`ReviewProposalView.Reason`)。作る所 (app) が `TextOf`・`TextsOf`・`ErrorText` で詰める。
- **`string` のまま残す欄は一覧に書く**: `internal/readmodel/screen_text_test.go` が、6 つの画面と早送りの画面の `string` の欄を reflect で集め、わけ付きの一覧と照らす。わけは、id、oid・digest・指紋、決まった語 (コードの値、GitHub・git の語)、store と照合するだけの値 (`Owner`・`Name`、`ReviewItem.Path`)、承認が署名する値 (`CleanupItem` の `Path`・`Branch`)、yugao が gid の数字から作った URL (`TaskLink`)、yugao 自身の言葉だけの文 (`TaskNote`・`ApproveProposalRefused`) のどれか。一覧に無い `string` の欄を足すとテストが落ちる。
- **照合と署名は `.String()` で同じバイトを渡す**: 承認のときに store・git と比べる値 (ブランチ・push の URL・レビュアーの名前) と、署名のもとの `Viewer` の login は、画面の `Text` を `.String()` で戻して比べる。`Text` にして文が変わるものがあれば照合が合わず、断る側に倒れる。
- **送る本文は画面の値を使わない**: 画面の `SendItem.Body` は照合に使うだけで、送るのは照合を通った store の下書きから作り直した本文 (`app` の `sameDraft` が返す)。
- **`approval show` と Web** (`approval.go`・`webscreen.go`) は、これまでどおり出口で `vis`・`note`・`textOf` を通して長さも切る (`Text` を受けても同じ値)。

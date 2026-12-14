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
| アプリ自身の文 (i18n の組から作る) | `string` のまま (段 c で `i18n.Message` の出口と合わせて決める) | `NextAction`・`Note`・`Warnings` |

コードの値は、readmodel で `termsafe.String` を通したまま `string` にしている (表示する所は語として比べるだけ)。

## termsafe を呼んでいる所 (段 a の時点、本番のファイル)

`grep 'termsafe\.[A-Z]'` で数えて約 440 か所: readmodel 112・tui 111・app 79・ghsync 22・workspace 21・store 14・mcpserver 11・webui 11・cli 8。うち `termsafe.String(err.Error())` が 28。

- **入口で通す所** (残す): store の driver (`termsafe_driver.go`)、JSON 列のデコード (`termsafe.Unmarshal`)、GitHub のエラー (`internal/github` の `clip`)、CLI の writer (`termsafe.Writer`)、MCP の JSON。ここは `string` を返し、readmodel が `Text` にする所でもう一度通る (二重)。`String` は 2 回通しても同じなので振る舞いは変わらない。driver の後の二重を消すかは段 b 以降で決める (driver が `Text` を返す形は、store の型を広く変えるので急がない)。
- **readmodel で `Text` にする所**: 段 a で `TextOf`・`VisibleText`・`PathText` に替えた。
- **描く所で通している所** (tui の `termsafe.String(x)`・`Visible(x)`): `x` が `Text` なら要らない二重。段 b で消す。
- **エラーの文に入れる所** (`termsafe.String(err.Error())` など): 段 c。

## 段

| 段 | やること | 範囲 |
|---|---|---|
| a | `Text` 型と archtest。readmodel の `readmodel.go`・`github.go`・`board.go` の外から来た文を `Text` にする。作る側・使う側 (app・cli・mcpserver・tui) は型を合わせる最小限 (`string(x)`)。触った所の二重を消す | `internal/termsafe`・`internal/readmodel`・`internal/archtest` と、型を合わせた所 |
| b | TUI の描画が `Text` だけを受けるようにする。tui の `string(x)` と、`Text` を描く前の `termsafe.String`・`Visible` を消す。描く関数の引数を `Text` にする。readmodel の残り (`cross.go`・`status_reviews.go`・`status_planned.go`・`publish.go`・`approval.go`・`fastforward.go`・`results.go`) のうち TUI が描くものを `Text` にする | `internal/tui`・`internal/readmodel` |
| c | CLI の出力とエラーの出口。`i18n.Message` に渡す引数と、`termsafe.String(err.Error())` を `Text` で受ける形にする。CLI の `string(x)` を消す。`NextAction`・`Note`・`Warnings` の型を決める | `internal/cli`・`internal/i18n`・`internal/app` のエラー・`internal/mcpserver` |

段 a で `Text` にしなかった readmodel のファイル (上の段 b の一覧、`webscreen.go`・`merge.go` など) は、今は `string` に `termsafe` を通したまま。段 b・c で、描く所・出す所と一緒に替える。

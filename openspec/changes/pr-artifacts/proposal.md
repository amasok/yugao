# PR の artifacts を読む・付ける (`pr-artifacts`)

振る舞いを足す変更。Issue #387 に応える。artifacts の無い PR と、この機能を使わない人の画面・出力は変えない。store のマイグレーションは 3 つ (段 1・3・4。全部で 5 段と、初めの確かめの段 0。番号は取り込む順にリーダーが決める)。

## なぜ

GitHub の pull request artifacts (PR に付ける Markdown・HTML の文書。PR の Artifacts のタブに出る。2026-12-15 に public preview) を、yugao から扱えない。レビューの材料 (テストの報告・設計のメモ) が artifacts に置かれると、yugao の中のレビューから見えず、GitHub の画面と行き来することになる。自分の PR に付けるのも GitHub に書く操作なので、ほかの送るものと同じく、承認してから送りたい。

## 何を変えるか

1. **読む**: 変更を開いた画面での取り込みと MCP の `sync_reviews` で、その PR の artifacts を REST で 1 回読んで store に写す (design.md 2・3 章。ダッシュボードの取り込みでは読まない)。読めなくても取り込みは止めない。
2. **見る**: 概要の `a` で artifacts の画面を開き、一覧と本文を読む。Markdown は今の守りで整形し、HTML は動かさずソースの文字で見せ、`o` で GitHub の画面を開く (design-tui.md)。
3. **agent に見せる**: ほかの人が書いた artifact は、ユーザーが渡したものだけを CLI・MCP に出す (`external: true`)。渡していないものは数だけ (design.md 5 章)。
4. **付ける**: 自分の PR に付ける Markdown の artifact の案を、agent (CLI・MCP) かユーザー (TUI) が置き、ユーザーが確かめの画面で承認したものだけを送る。承認の指紋に PR・名前・本文・結ぶコミット・GitHub にあった版を入れ、送る直前に GitHub を読み直して照合する (design-write.md)。保留・失敗の artifact は、返信や merge を止めない。
5. preview の API なので、断られた・形が変わったときは、わけを artifacts の画面にだけ出し、ほかの動きを変えない (design.md 6 章)。

## やらないこと

- 画像・動画の添付 (公開の API が無い。文書に載っていないエンドポイントは使わない)。
- Issue の artifacts、GitHub Actions の artifacts (別のもの)。
- HTML の artifact を yugao の中で描く・動かすこと。HTML の artifact を付けること (design.md 10 章の 3)。
- artifact を消すこと、版の履歴を読むこと・前の版に戻すこと (GitHub の画面で行う)。
- ほかの人の PR に artifact を付けること。
- `yugao web`・承認の組での artifact の承認 (初めは TUI だけ)。
- 横断の一覧 (ダッシュボード) に artifacts の数を出すこと。

## 影響

- `internal/github` (REST の読み書きの口。今は GraphQL だけ)・`internal/ghsync`・`internal/app` (取り込み・案・承認・送り出し)・`internal/domain/review`・`internal/domain/outbox`・`internal/domain/actor`・`internal/store` (マイグレーション 3 つ)・`internal/readmodel`・`internal/tui`・`internal/cli`・`internal/mcpserver`・`internal/testsupport/fakegithub`
- 文書 `docs/tui.md`・`docs/cli.md`・`docs/mcp.md`・`docs/guide/` (キーの早見表を含む) と英語版、ADR 0103 の改訂 (REST を使う所)、ADR 0100 (送る操作の種類)

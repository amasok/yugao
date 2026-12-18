# 外の見回りに渡すもの: 送ったものの URL と、GitHub の新着のカーソル (`hub-feed`)

振る舞いを足す変更。Issue #214 と #215 に応える (どちらも、Issue のコメントで質問者と推し案に合意済み)。どちらも、ホストで動く見回り (watcher、以下 hub) が yugao を読む口を広げるもので、store の移行は無い。

## なぜ

- **#214: 送ったレビューを指せない。** hub は仕事を閉じる前に「GitHub に出たレビュー」を証拠にしたい。`approval_sent` の行と `get_approval` の記録には、どのレビュー・コメントかを指すものが無い。送ったときの GitHub の答え (`url`) は outbox の操作の結果に残っているが、「store の URL をそのまま出さない」決まりがあり、出していない。
- **#215: GitHub の新着をカーソルで取れない。** MCP で GitHub の一覧を読むには `get_status` の `reviews: true` しかなく、毎回の一覧なので、新着を知るには hub が前回との差を取る必要がある。CLI の `events --follow --reviews` は差を出すが、GitHub のトークンを使うので、MCP を通す呼び手には使えない。

## 何を変えるか

1. **`get_approval` と `yugao approval show` の記録 (`recorded.ops[]`) に、操作ごとの `url` か `pending: true` を足す (#214)。**
   - `url` は、store の値をそのまま出さず、読むときに組み直す: 登録 (`repos.toml`) の `owner/name` と、変更の PR の番号と、store の URL から取り出した印 (`pullrequestreview-数字`・`discussion_r数字`・`issuecomment-数字`) だけから作る。印が取り出せないときは `url` を出さない。
   - 保留中のレビューに積んだもの (まだ提出されていないもの) は、`url` を出さず `pending: true` にする。
   - `approval_sent` の行は今のまま。
   - 「URL を出さない」決まりの文を「store の URL をそのまま出さない」に直す。
2. **MCP の `list_events` に `reviews: true` を足す (#215)。**
   - 行の形は CLI の `events --follow --reviews` と同じ (`review_requested`・`pr_opened`・`my_pr_activity`)。カーソルは 1 本で、今のカーソルに GitHub の部分を足す。
   - 前回の一覧は MCP サーバーのメモリに持つ。基準が無いとき (初回・再起動・知らないカーソル) は取り直し、新着は出さずに GitHub の `gap` の行を 1 行出す。
   - 1 回の呼び出しで GitHub を読むのは始めの 1 回だけ。上限は `get_status` の `reviews` と同じ (60 秒に 1 回・1 時間 30 回、`sync_reviews` と分け合う)。上限なら `wait` の行。
   - 「GitHub の行にはカーソルを付けない」決まりを直す。
3. **文書**: `docs/cli.md`・`docs/mcp.md` とその英語版。

## やらないこと

- store の移行。events の表に承認の id を足すこと (#214 の案 3B は取らない)。
- CLI・TUI に GitHub の新着のカーソルを足すこと (CLI は今の `--follow --reviews`、TUI はダッシュボードで足りる)。
- 前回の一覧をファイルやカーソルに残すこと (再起動したら `gap`)。
- `create_pr` の PR の URL を記録に出すこと (印が無い。PR の番号は今の `change.pr_number` で分かる)。

## 影響

- 変えるパッケージ: `internal/domain/review`・`internal/readmodel`・`internal/app`・`internal/wire`・`internal/cli`・`internal/mcpserver`・`internal/archtest`。
- `get_approval` の版 (`schema_version`) は 2 のまま (キーを足すだけ)。`list_events` の行の版 `v` も 1 のまま。
- 信用できない入力: store の URL (sandbox から書き換えられる)・GitHub から来た題と名前・agent が渡すカーソル。

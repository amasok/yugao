# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。マイグレーションは無い。`internal/domain`・store は変えない (`internal/app` はコメントだけ)。テストは一時のリポジトリと一時の `HOME`・`XDG_CONFIG_HOME` だけで行い、固定の時間を待たない。

## 1. 受け口 (design.md 3 章・design-safety.md。中)

- [x] 1.1 `internal/chromehost/request.go`: `request` に `Hash`・`BaseOID`・`From` を足す。`fieldsOf` に `files` (`repo`・`pr`)・`lines` (`repo`・`pr`・`hash`・`base_oid`・`head_oid`・`from`) を足し、`ask` に `base_oid` を足す。`check()` に 2 つの命令の形と、`ask` の「`base_oid` があれば `rows` なし・無ければ `rows` 必須」を足す
- [x] 1.2 `internal/chromehost/match.go`: `place.valid()` を、`rows` の要る形 (花・`check`) と要らない形 (パネルの `ask`) に分ける。`diffIndex` に base を持たせ (`indexOf`)、行の文なしの確かめ (`path` → `outside`) の関数を足す。`diffFile` に、返すための並び (かたまりの見出しと行) を持たせる
- [x] 1.3 `internal/chromehost/difflist.go` (新しいファイル): `files` と `lines` の答えの型と組み立て。安全でないパスを数える・900 KiB に収める (`talksResult.fit` にならう)・2,000 項目と 900 KiB の切れ目と `next`・4 KiB で文字の途中を避けて切る `cut`。パスと文は termsafe を通す
- [x] 1.4 `internal/chromehost/host.go`: `do` に `files`・`lines` を足す。変更の引き方は `check` と同じ `readPR` (閉じた PR は `closed`)。差分は `diffOf` (`h.checking` を取る)。回数の上限 (`files`・`lines` 合わせて 1 分に 120 回。`takeCheck` と別の窓)。`ask` に、`base_oid` があるときの道 (base と head の両方を比べる → 1.2 の確かめ) を足す
- [x] 1.5 `internal/app/chrome_host.go`: `RawDiff` のコメントを直す (termsafe を通してパネルに見せる)。`internal/chromehost/kinds.go`・`frame.go`: 要る種類があれば足す (今の種類で足りる見込み)。パッケージコメントの命令の数と、差分の中身を返すことを直す
- [x] 1.6 テスト (`host_test.go`・`host_attack_test.go`): design.md 6 章の受け口
- [x] 1.7 `docs/design/adr/0120-chrome-extension-entry.md`: 6 の改訂と「結果」(design-safety.md 5.1・5.3)

## 2. 拡張と文書 (design.md 2 章・design-ext.md。中)

- [x] 2.1 `internal/chromeinstall/ext/worker.js`: `fromPanel` に `files`・`lines` (開いているタブの PR だけ。版はパネルが付けたものを形だけ確かめて渡し、働き手は持たない。`storage` に書かない)。パネルの `spot` の `check` (付いてきた版と `talks` の版を比べる・`openTalkAt` で今の会話に乗り換える) と `say` (`begin` を、ページの行を読む道と、`rows` なしで `base_oid` を付ける道に分ける。版を比べてから、同じときだけ `ask` の直前に `openTalkAt`)。`sent` の知らせにスレッドの id、`became` から拡張の画面への知らせ (design-ext.md の「できたスレッドに移る」)。`fromPage`・`fromFrame` には足さない
- [x] 2.2 `internal/chromeinstall/ext/panel.js`: 一覧の下のボタン (`foot`)、ファイルの一覧・行の一覧・選んだ行の画面 (`Talk` を `spot` で作る)、戻る、`↑`/`↓`・`⏎`・`esc`、花の印 (`view.talks` の `local` で解決していない会話)、「手元の差分が変わりました」と読み直し、`続きを読む`。差分の版を一覧と一緒に持って `lines`・`check`・`say` に付ける。遅れた答えを描かない。`sent`・乗り換えの知らせで `Talk.begun` (版が今と同じときだけ)。行の文は `textContent` だけで描く
- [x] 2.3 `internal/chromeinstall/ext/talk.js`: パネルの `spot` で、選んだ行と前後 1 行を欄の上に出せるようにする (要る分だけ)。`words.js`: 新しい文と、`foot`・`footUnread`・`unreadDo`・`part` の書き換え (日本語と英語)。`talk.css`: 行の一覧の見た目 (足した行・消した行の地、折り返し、選んでいる行)
- [x] 2.4 テスト (`internal/chromeinstall/testdata/browser/cases.mjs`・`cases_attack.mjs`、偽の受け口 `host.mjs` に 2 つの命令): design.md 6 章の拡張。`manifest.json` の権限が増えていないことの今のテストが通る
- [x] 2.5 文書: `docs/chrome.md` (サイドパネル・GitHub の画面が変わったとき・守り) と `docs/en/chrome.md`
- [x] 2.6 確かめ: `npm run -s chrome:test && npm run -s chrome:attack && npm run -s chrome:page`、`YUGAO_CHROME_TEST=1 go test ./internal/wire -run '^TestChromeBrowser$'`
- [ ] 2.7 仕上げ: archive と `npm run -s spec:validate`

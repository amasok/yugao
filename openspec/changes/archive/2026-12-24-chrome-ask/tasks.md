# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。1 段 1 PR。段ごとに担当を替える。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く (拡張の文は日本語と英語の組を 1 ファイルに置く)。文書は日本語版と `docs/en/` を同じコミットで。

## 0. 先に確かめる (コードは main に入れない)

- [x] 0.1 design.md 5 章の 1〜6 を、試作を直した拡張と本物のページで読むだけで確かめ、結果を design-page.md に書き足す。1 はログインした人のブラウザで行う。設計が変わるなら承認を取り直す (結果は design-page.md 2.4)

## 1. 質問だけのスレッドと `user:chrome` (design.md 3 章)

- [x] 1.1 `internal/domain/actor`: `UserChrome`・`chromeOps`・`Can` の表。`internal/archtest`: 使ってよいパッケージ
- [x] 1.2 `internal/store`: マイグレーション 33 (`threads.question`)、読み書き
- [x] 1.3 `internal/domain/review`・`internal/app`: `question` の印、`IsLineDraftThread`・`IsTalkThread`・`draftReachable`、`StartThread` を `theirs` の行に広げる、`ErrQuestionThread` の断り、送り出しで飛ばす、`Show` の断り、PR の番号から変更を引く (3.3)、送信の印から発言の id を決める (2.5)
- [x] 1.4 `internal/readmodel`・`internal/mcpserver`・`internal/cli`: `question: true`・`side: "LEFT"` と説明の文、`cmd/yugao` の parity の行
- [x] 1.5 `internal/tui`: 見出し「質問だけ (送りません)」・「あなた (Chrome)」、質問だけのスレッドの上の `r`・`i`、4 つの状態
- [x] 1.6 文書: `docs/tui.md`・`docs/mcp.md`・`docs/agents.md`
- [x] 1.7 テスト: design.md 6 章の domain・app・store

## 2. 受け口と `yugao chrome install` (design-bridge.md 2〜4 章)

- [x] 2.1 `internal/chromehost`: 長さを付けた JSON、8 つの命令、上限、照らし合わせ (design-page.md 2.3)、`changed`
- [x] 2.2 `internal/wire`: 登録から 1 つ開く (今の `[mcp] repos` と同じ確かめを共に使う。承認の鍵と GitHub のクライアントなし)
- [x] 2.3 `internal/chromeinstall`: 置く・外す、場所の確かめ、端末での確認、id と `key`、`manifest.json`
- [x] 2.4 `cmd/yugao`: `chrome install`・`chrome uninstall`・隠した `chrome host`。parity の行
- [x] 2.5 ADR 0120 を採用に。`internal/archtest` の表、`CLAUDE.md` のパッケージの表
- [x] 2.6 テスト: design-bridge.md 6 章と、通しの試験 (design.md 6 章)

## 3. サイドパネル (design.md 2.2〜2.4)

GitHub の HTML に頼らない側を先に作る。この段だけで、TUI で始めた会話をブラウザで読んで続けられる。

- [x] 3.1 `where.js`・`worker.js` (つなぎ・`storage`・送るのを 1 つにする)・`talk.js`・`panel.html`
- [x] 3.2 アイコンの数の印と説明文
- [x] 3.3 `playwright-core` と CI の試験の組 (変えたファイルが拡張か受け口のときだけ回す)
- [x] 3.4 文書: `docs/chrome.md` (新)・`docs/install.md`・`docs/cli.md`・`docs/troubleshooting.md`

## 4. 行の下の枠と表示の切り替え (design.md 2.1、design-page.md 2〜5.1)

- [x] 4.1 `github.js`: 読む・花・枠・置き直し・例外を受け止める。`frame.html` と引換券
- [x] 4.2 表示の切り替え (パネルのスイッチ・ショートカット・開いているタブ)
- [x] 4.3 `!` の印とパネルの知らせ
- [x] 4.4 略図 2 種と試験: design-page.md 6 章
- [x] 4.5 文書: `docs/chrome.md` (使い方・切り替え・画面が変わったとき・偽の枠の注意)

## 5. 毎日の確認と仕上げ (design-page.md 5.2)

- [x] 5.1 `.github/workflows/chrome-github.yml`
- [x] 5.2 リリースの前にログイン中の画面で人が確かめる一覧 (`docs/design/chrome-release-check.md`。`docs/chrome.md` は使う人向けでサイトにも載るので、分けた)
- [ ] 5.3 残る課題の Issue: パネルで行を選んで聞く (Q2)、TUI からほかの人の PR に質問だけのスレッドを作るキー (Issue はリーダーが作る)
- [x] 5.4 archive (`.claude/agents/yugao-coder.md` の 6.)

# GitHub の差分の行から手元の agent に質問する Chrome 拡張 (`chrome-ask`)

振る舞いを足す変更。段階 1「聞く」だけ。store のマイグレーションが 1 つある (33 の見込み)。

## なぜ

github.com で PR を読んでいて分からない行があっても、手元の agent に聞くには TUI に移って同じ行を探し直すことになる。読んでいる行からそのまま聞き、同じ場所で答えを読みたい。質問は GitHub に出したくない。

## 何を変えるか

1. **行の下の枠** (design.md 2 章): PR の差分の行に重ねると花のボタンが出る。押すと行の下に枠が開き、質問を書く。答えは同じ枠に返り、続けて聞ける。
2. **サイドパネル** (design.md 2.3): 拡張のアイコンから開く。今の PR の会話をファイルと行ごとに並べ、読む・続けて聞く。GitHub の HTML を読まずに動くので、行の下に出せないときの保険になる。
3. **表示の切り替え** (design-page.md 4 章): 花のボタンと枠をまとめて隠す・戻す。何も消さない。
4. **同じ会話** (design.md 3 章): 質問は今のスレッドの会話 (`threads` と `agent_messages`) に書く。TUI・CLI・MCP に同じものが出て、TUI で書いた会話も行の下に出る。答えるのは今の見張り中の agent。
5. **ほかの人の PR の「質問だけのスレッド」** (design.md 3.2): 今はほかの人の PR の行のスレッドが、GitHub に送る下書きの入れ物にしかならない。送る対象に決してならない印のスレッドを足す。
6. **つなぎ** (design-bridge.md): Chrome の Native Messaging。`yugao chrome install` / `uninstall` と、書き手 `user:chrome` (聞くことだけができる)。ポートは開けない。
7. **GitHub の画面の変化への備え** (design-page.md): 読む所を 1 ファイルに閉じ、読んだ行を手元の差分と照らし合わせ、合わなければ断る。毎日の確認を足す。

## やらないこと

- レビューのコメントにする・案を選ぶ・返信案・修正・GitHub へ送ること。先の段階のための表・列・命令も足さない。
- 拡張のために agent を起動すること。`[agent]` の設定のコマンドも動かさない。
- 拡張と、拡張が動かす yugao から GitHub (API を含む) に問い合わせること。PR の取り込みは今までどおり TUI か MCP。
- ストアでの配布、Firefox・ほかの Chromium 系のブラウザ・GitHub Enterprise・Windows。
- GitHub の画面を読めないときに、パネルで手元の差分から行を選んで新しく聞くこと (design.md 1 章の Q2。おすすめは後回し)。
- ログイン中の GitHub の画面を CI で確かめること。

## 影響

- 新しいパッケージ: `internal/chromehost` (受け口)、`internal/chromeinstall` (置く・外す。拡張のファイルを埋め込む)。`internal/archtest` の表に足す。
- `internal/domain/actor` (`UserChrome`)・`internal/domain/review` (質問だけのスレッド)・`internal/app` (`StartThread`・`Say`・下書きと送り出しの断り)・`internal/store` (マイグレーション)・`internal/wire`・`cmd/yugao` (`chrome`)・`internal/tui` (質問だけのスレッドの操作)・`internal/mcpserver` (`list_threads` の印・`list_messages` の `side` と説明)。
- `.github/workflows/` に毎日の確認を 1 つ。開発の依存に `playwright-core`。
- 文書: `docs/chrome.md` (新)・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md`・`docs/tui.md`・`docs/install.md`・`docs/troubleshooting.md` と `docs/en/`。
- ADR 0120 (案)。ADR 0101 の入り口に 1 つ足す。

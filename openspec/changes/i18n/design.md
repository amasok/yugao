# 設計: TUI と CLI の表示を英語でも出す (Issue #46)

兄弟の asagao の #184 (`asagao/openspec/changes/archive/2026-12-07-i18n/`、以下「asagao の設計」) の仕組みと進め方を写す。この文書は、写すものの要点と、yugao に特有のこと・段の分け方・決めることを書く。写すものの一覧と言語の決め方は `design-mechanism.md`、仕組みの細かい型と検査は asagao の設計の 3・4 章と、asagao の `internal/i18n`・`internal/archtest/texts*_test.go` をそのまま写す。

## 1. 今の様子 (調べたこと)

| もの | 今 |
|---|---|
| 日本語を含む文字列の行 (テスト以外) | tui 961、app 331、mcpserver 131 (うち道具の説明・instructions・プロンプトの説明が約 110)、cli 121、domain 161 (`review` 76・`outbox` 75・`anchor` 5・`actor` 5)、webui 74 (+ `assets/` の JS・HTML 84)、readmodel 66、ghsync 63、gitrepo 58、store 49、approvalkey 44、wire 42、workspace 38、agentask 26、privfile 15、config 14、webauthn 12、cmd/yugao 9、そのほか (github・browser・mdrender・filelock・termsafe) 約 20。合わせて約 2,300 行 |
| テストの日本語の行 | tui 約 950、wire 約 390、app 約 315、mcpserver 約 130、cli 約 120 |
| GitHub に送る、yugao が作る文 | 返信の `Fixed in [短い oid](URL)` (`outbox/respond.go` の `ReplyBody`)、PR の本文の末尾の `Asana: <URL>` (`outbox/tasklink.go` の `WithTaskLink`)、本文の末尾の印 `<!-- yugao:op=… -->` (`outbox/outbox.go` の `Marker`)。**どれも英語か記号で、日本語はない**。題・本文・コメント・返信・レビューの本文は利用者とエージェントが書いたもの (データ) |
| 承認の指紋 | `Fingerprint.Digest`・`RespondDigest`・`MergeDigest` はデータ (oid・題・本文・宛先) だけを持ち、表示の文を含まない |
| MCP | 道具の説明・instructions (`server.go`)・プロンプト `ask_review` の説明 (`prompt.go`)・サーバーの Title は**日本語** (asagao は英語だった)。結果とエラーの文も日本語 |
| `--json` と MCP の結果の文 | readmodel の人向けの文の項目 (`text`・`reason` の文・`why_not`・`changed`・`warnings`・`notes`・`message`・`why`・`next_action` など) が日本語。種類の値 (`kind`・`status`・`turn`・`state`) は英語の符号 |
| CLI のヘルプ | cobra の `Short`・`Long`・`Example` は英語。出力とエラーは日本語 |
| TUI のキーの案内 | 登録表はない。`render.go` の `helpLines` が画面ごとの `switch` で行を作り、フッターは各画面のファイルが直に書く |
| Web の承認 | `internal/webui` の Go のエラーと、`assets/` の `app.js`・`register.js`・`index.html`・`register.html` (`lang="ja"`) が日本語。描くのは `textContent` だけ |
| 表示の文で分岐する所 | `store/existing.go:223-233` (`strings.Contains(msg, "シンボリックリンク")` など、エラーの文で分岐)、`tui/agentask.go:107` (`strings.LastIndex(keys, "  q 戻る")`)、`tui/github.go:426` (`TrimSuffix(line, " ・")`) |
| 言語 | `LANG`・`LC_*` を読むコードはない。`gitrepo` は git の出力を読むために子プロセスに `LC_ALL=C` を置く (変えない)。設定の `[ui]` は `theme`・`editor` だけ |
| 入り口 | cobra の root は `cmd/yugao/main.go` の `newRoot`。`PersistentPreRunE` はない。設定は `tui.go`・`web.go`・`sendModeSetting`・`wire/approval.go` がそれぞれ `config.Load()` で読む。設定の誤りで止まるのは TUI と `yugao web` だけで、エージェントの入り口 (`review`・`thread`・`diff`・`status`・`approval`・`mcp`) は設定の誤りを無視する |
| テストの隔離 | `testguard.Vars` が HOME と XDG を一時の場所に向ける。言語は触らない |
| 文書の照合のテスト | ない (asagao の `docs_test.go` にあたるもの) |
| 文書 | docs/en の日本語を含む行は tui.md 136・github.md 35・troubleshooting.md 25 ほか約 270。README.md は「TUI は日本語、文書は日本語を引いて意味を添える」と書き、画面の写真は日本語 |

## 2. asagao から写すもの

`design-mechanism.md` の 1 章。asagao の `internal/i18n` と検査をそのまま写し (環境変数の名前は `YUGAO_LANG`)、asagao であとで直したこと (#201・#211・#212: `NewN`・`ErrorfN` を最初から、ビルドタグ付きのファイルも検査、組のエラーにも termsafe、設定が読めなくても言語を決める、英語のままのものを日本語に寄せない、1 段 1 PR) を最初から入れる。

## 3. 言語の決め方

`design-mechanism.md` の 2 章。`YUGAO_LANG` → `[ui] language` → `LC_ALL`・`LC_MESSAGES`・`LANG` → 英語 の順。決めるのは `cmd/yugao/main.go` の root の `PersistentPreRunE` の 1 か所で、TUI・CLI・MCP・Web に同じ言語を渡す。段 1〜13 は `auto` を日本語として扱う。

## 4. yugao に特有のもの

### 4.1 GitHub に送る文

- **yugao が作って GitHub に送る文 (`Fixed in`・`Asana:`・印) は、表示の言語によらず今の英語のまま** (10 章 1)。GitHub の PR を読むのは利用者でなくチームで、同じリポジトリでも人によって言語が変わると、PR の中で書き方がそろわない。印は yugao が読み返す (`markerRE`) ので、もともと訳せない。
- 題・本文・コメント・返信・レビューの本文は利用者とエージェントが書いたデータで、訳さない。
- **送るものと承認の指紋は言語で変わらない。** 承認したあとに言語を変えても (TUI は日本語、`yugao web` は英語、など)、指紋が同じなので承認し直しにならない。7 章のテストで確かめる。
- これらの文を作る関数 (`ReplyBody`・`WithTaskLink`・`Marker`・`CommitURL`) と、その中で使う `outbox.Short` は組を使わない。`Short` は oid が空のとき表示用の「なし」を返すので、段 3 で GitHub に送る本文用の言語によらない形 (空は空のまま) と、表示用の組 (`ShortLabel(l, oid)`) に分ける。段 3 のテストで、これらの関数と `Digest`・`RespondDigest`・`MergeDigest` を `Default()` が Ja と En の両方で動かし (空の oid を含む)、出力が同じことを比べる。

### 4.2 MCP

- **道具の説明・instructions・プロンプトの説明・サーバーの Title は英語に固定する** (10 章 2)。読むのはエージェントで、言語で変えると道具の一覧がプロセスごとに変わる。今の日本語は英語に書き換える (段 11)。asagao と同じ形になる。
- **結果の文とエラーは、表示の言語に従う** (TUI・CLI とそろえる)。ハンドラーのエラーは、道具を登録する 1 か所 (`server.go` の `mcp.AddTool` の包み、`toolError`) で `i18n.Message(s.Lang, err)` にする。
- `LANG` のない GUI のアプリから起こすと英語になる。日本語にしたい人は `[ui] language = "ja"` か `YUGAO_LANG=ja` (文書に書く)。

### 4.3 `--json` と MCP の結果の文の項目

- **キーと種類の値 (`kind`・`status`・`turn`・`state`・`role`・`outcome` などの符号) は言語で変えない。**
- **人向けの文の項目 (1 章の表の `text`・`why_not`・`changed`・`warnings`・`notes`・`message`・`why`・`next_action` など) は、表示の言語に従う** (10 章 3)。readmodel は言語を持たないので、文は `i18n.Default()` (= そのプロセスで決めた言語) で作る。本番では入り口の言語 (`Options.Lang`・`Server.Lang`) と `Default()` は同じ値 (root の `decideLang` が両方に置く) なので、入り口が readmodel の文 (`PublishNotes`・`RespondNotes`・`NextEvent` など) をそのまま出しても言語はそろう。`approval show` の `why_not` が TUI と同じ文であること (spec `approval-report`) は、同じ言語のプロセスどうしで保つ。
- 文でしか分からない項目がないことを段 4 で確かめる。エージェントが分岐に使いそうな文 (`fastforward` の `guide.text` には `guide.reason` の符号がある、など) には符号の項目が並んでいる。符号のない文の項目を見つけたら、段 4 で符号の項目を足すか、Issue にする (足すのは readmodel の型だけで、ほかの段に広げない)。

### 4.4 エラー・確認の画面・保存した文

- **エラーの文**は、層によらず組にし、表示する入り口の言語で文にする (asagao の設計 4 章)。`store/existing.go` のようにエラーの文で分岐している所は、段 4 で値 (sentinel・型) で比べる形に直す。
- **確認の画面** (`publish`・`review_send`・`respond`・`merge`・`fastforward`・`reviewers`) の項目名と、承認し直しの「変わったところ」(`outbox.RespondChanges`・`MergeChanges` の `"push 先"`・`"送り方"` など) は訳す。今の `[]string` を返す関数 (`Changes`・`RespondChanges`・`MergeChanges` など) は `Default()` の文を返す形で残し (今のテストを直さずに通すため)、組を返す `ChangesIn(l, …)` などを足して、入り口は `l` でそちらを使う。
- **保存した文** (outbox の結果 `Report.Message`、GitHub の休みの理由、ほかの人の PR の読みのエラー `RepoErrs` など) は、書いた時点の言語で保存し、読むときに訳し直さない (10 章 4)。日本語の TUI と英語の MCP が同じ store に書くと混ざるが、記録なので受け入れる。

### 4.5 Web の承認 (`yugao web`)

- 範囲に入れる (10 章 6)。`yugao web` のプロセスの言語で、Go が作る画面の文とエラーを作る。
- ページの決まった文 (`app.js`・`register.js`・HTML) は、JS の中に日本語と英語の組で持ち、サーバーが最初に渡す JSON の `lang` で選ぶ。`<html lang>` は go:embed の固定の HTML なので、JS が `document.documentElement.lang` を置く。TUI の `W` の鍵の登録 (`webui.Registrar`、TUI のプロセスで作る) は TUI の言語を渡す。描くのは今と同じ `textContent` だけ。
- 「画面を作り直して同じか」を JSON で比べる仕組み (`WebScreenAgain`) は、同じプロセスの中の比べなので、言語で崩れない。
- JS の組の抜けは、Go のテストが `assets/*.js` を読んで、組の両方の言語がそろい、英語に日本語の文字がないことを確かめる。

### 4.6 エージェントへの相談

- TUI の `A`・CLI の `review ask`・MCP の `ask_review` が作る、エージェントに渡す文章の見出し (`app/ask.go` の約 50 行) は、表示の言語に従う (答えの言語がそろう)。問いと答えの本文はデータ。

## 5. 訳すもの・訳さないもの

| もの | 扱い |
|---|---|
| TUI の文言、CLI の人向けの出力とエラー、MCP の結果の文とエラー、`--json` の人向けの文の項目、Web の承認の画面、domain・app・readmodel・adapter のエラーと表示の文、相談の文章の見出し | 訳す |
| GitHub のデータ (PR の題・本文・コメント・差分・ファイル名・login)、利用者とエージェントが書いた下書き | 訳さない |
| yugao が GitHub に送る文 (`Fixed in`・`Asana:`・印) | 英語のまま (4.1) |
| MCP の道具の説明・instructions・プロンプトの説明・Title | 英語に固定 (4.2) |
| `--json`・MCP のキーと種類の値 | 変えない (4.3) |
| 保存した文 | 書いた時点の言語 (4.4) |
| CLI のヘルプ (`Short`・`Long`・`Example`)、`version` の出力 | 英語のまま。日本語の版は作らない (10 章 7) |
| 設定のエラー (`config` の検査)・git の子プロセスの出力 | 今の言語のまま (多くは英語) |
| 開発者の道具 (`scripts/`)、テストの偽のサービス (`testsupport`) | 訳さない |

## 6. 画面のモック (幅 80)

TUI のフッター (一覧):

```
日本語: j/k 動く  enter 開く  / 絞り込み  ? ヘルプ  q 終わる
英語:   j/k move  enter open  / filter  ? help  q quit
```

確認の画面 (PR を出す):

```
 yugao ─ PR を出す                         yugao ─ Open a pull request
 送るもの                                  What is sent
   push_branch  feat/login → origin          push_branch  feat/login → origin
   create_pr    "Add login"                  create_pr    "Add login"
 承認し直し: 手元の head が a1b2c3d → …    Approve again: local head a1b2c3d → …
 y 承認して送る  e 直す  esc やめる        y approve and send  e edit  esc cancel
```

返信の確認の画面 (GitHub に送る本文は言語によらず同じ):

```
 返信の本文                                Reply body
   直しました。                              直しました。
   Fixed in [a1b2c3d](https://…)             Fixed in [a1b2c3d](https://…)
```

CLI:

```
日本語: $ yugao status
        feat/login  エージェントの番  スレッド 2 (未解決 1)
英語:   $ yugao status
        feat/login  agent's turn  2 threads (1 open)
```

Web の承認 (見出しとボタン): `承認して送る` / `Approve and send`、`この画面は古くなりました` / `This screen is out of date`。

## 7. テスト

- **今のテストは日本語のまま通る。** `Lang` の 0 は日本語、`Default()` の始めも日本語。root を動かすテスト (`cmd/yugao` の `newRoot`) は言語を決めるので、`testguard` が `YUGAO_LANG=ja` を置いて固定する (CI の `LANG` に左右されない。子プロセスにも `os.Environ()` で届く)。
- **英語のテスト**: 段ごとに、移したパッケージを英語で確かめる。下の層から移すので、TUI・CLI の段では、画面に出る domain・app のエラーと表示の文はもう英語になっている。言語は入り口の値 (`Options.Lang` など) と `Default()` の 2 つから来る (4.3) ので、**tui・mcpserver・webui の英語のテストも、入り口の値と一緒に `withLang` (`SetDefault(En)`、後始末で `Ja` に戻す) を使い**、本番と同じく 2 つをそろえる。
  - domain・readmodel・adapter・app: 代表のエラーで `i18n.Message(i18n.En, err)` に日本語の文字がなく、`errors.Is`・`As` が今のまま効く。
  - tui: `Options.Lang = i18n.En` で `Model` を作り、画面ごとに `View()` に日本語の文字がない (データは ASCII の名前で作る)。
  - cli・cmd/yugao: `t.Setenv("YUGAO_LANG", "en")` で root を動かし、stdout・stderr に日本語の文字がない。後始末で `i18n.SetDefault(i18n.Ja)` に戻すヘルパー `withLang` を置く。`Default` を変えるテストは並行させない。
  - mcpserver: `Server.Lang = i18n.En` で、結果の文とエラー (包みを通る) に日本語の文字がない。道具の説明・instructions は言語によらず同じで、日本語の文字がない。
  - webui: 英語のサーバーで、Go の画面とエラーに日本語の文字がない。JS の組の検査 (4.5)。
- **言語で変わらないもの**:
  - GitHub に送るもの: 偽の GitHub (`fakegithub`) で、日本語と英語のプロセスから同じ返信・PR を送り、届いた本文が同じ。承認の指紋 (`Digest`) が同じ。
  - `--json`: 日本語と英語で `yugao status --json`・`approval show --json` を動かし、人向けの文の項目を除いて、キーと値が同じ (除く項目の表をテストに持つ。表にない項目が変わったら落ちる)。
- **幅**: 英語で 80x24 に一覧・概要・差分・確認の画面を描き、どの行も `lipgloss.Width` が 80 以下で、フッターの案内が `…` で切れていない (TUI の段ごとに画面を足す)。ヘルプ (`?`) は今も 80 を超える行があるので、英語の行が日本語の行より広くならないことだけを確かめる。
- **登録表と呼び出し**: `archtest/texts_test.go` (2 章)。
- **全体の英語のテスト** (段 13): `YUGAO_LANG=en` で、`gitfixture` のリポジトリと偽の GitHub (ASCII のデータ) を相手に、レビューを始めて PR を出し、受けたレビューに返信して merge するまでの TUI の主な画面と CLI・MCP の出力に日本語の文字がない。TUI は端末でないと開けない (`cmd/yugao/tui.go`) ので、`tui.Model` を直に作って描く。

## 8. 文書

- 最後の段で、docs/en の日本語の表示の引用 (`「承認して送る」(approve and send)` の形) を英語の表示に直す。日本語が残るのはデータの例と、日本語の文書へのリンクだけ。README.md の「TUI は日本語」の行と、画面の写真の注記を直す。英語の画面の写真を `docs/images/en/` に足す (10 章 8)。
- docs/getting-started.md (と英語版) に `[ui] language`・`YUGAO_LANG`・決め方の順番を書く。docs/mcp.md に「道具の説明は英語、結果は表示の言語」を書く。
- 段 2 で、`docs/design/` のパッケージと層の表と CLAUDE.md の表に `internal/i18n` を足す。
- 照合のテストを足す (最後の段): docs/en/*.md に、例外 (データの例) を除いて日本語の文字がないこと。docs/en/tui.md のキーの表に、`helpLines` の英語の語があること。
- 段 1〜13 の間は `auto` が日本語なので、docs/en の今の書き方は正しいまま。最後の段で、文書と `auto` の切り替えを同時に入れる。

## 9. 段と大きさ

1 段を 1 PR にし、1 人の担当が終えられる大きさ (直す行が 350 行まで、ほかにテスト) にする。下の層から移す。どの段も `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通り、日本語の表示は今と同じ (今のテストを直さずに通る)。TUI の段 (7〜10) は並行させず順に進める (`render.go`・`input.go` を段 7 で済ませる)。触るファイルと関数は tasks.md。行の目安は cross-planned (#65) を取り込んだ main で数えた (1 章の数に `tui/cross_planned.go` 30・`cli/status.go` +8・`app/planned.go`・`wire/planned_start.go` などを足したもの)。

| 段 | 中身 | 直す行の目安 |
|---|---|---|
| 1 | 仕組みの写し (`internal/i18n` と archtest の検査。まだどこからも使わず、`SetDefault` も呼ばない) | 写す 約 500 + テスト |
| 2 | 入り口と設定 (`[ui] language`・root の `decideLang`・TUI・CLI・MCP・Web への受け渡し・MCP の包み・testguard・CLAUDE.md) | 約 200 |
| 3 | domain (`review`・`outbox`・`anchor`・`actor`) | 160 |
| 4 | readmodel・store・ghsync・github | 185 |
| 5 | ほかの adapter と wire (gitrepo・approvalkey・workspace・agentask・privfile・config・webauthn・browser・mdrender・filelock・termsafe) | 275 |
| 6 | app | 335 |
| 7 | TUI 1: 枠と読む画面 (render・input・list・overview・diff・thread・rangeview・preview・markdown) | 310 |
| 8 | TUI 2: 自分の PR (publish・review_send・merge・fastforward・reviewers・webkeys) | 235 |
| 9 | TUI 3: 横断 (cross_view・cross_pick・cross・cross_planned) | 135 |
| 10 | TUI 4: 受けたレビュー・ほかの人の PR・相談 (github・response・respond・theirs・agentask) | 315 |
| 11 | CLI・cmd/yugao と MCP (結果の文を組に、説明を英語に書き換え) | 270 |
| 12 | Web の承認 (webui の Go と assets) | 160 |
| 13 | 全体の英語のテストと、言語で変わらないもののテスト | テストだけ |
| 14 | 文書・英語の画面の写真・`auto` をロケールに従わせる | 文書 約 300 行 |

- **始める時期**: cross-planned (#65) は main に取り込み済み。i18n-design のブランチは origin/main から切ったので、実装の段は取り込み後の main から切る。
- **並行する機能**: 移し終えたパッケージ (archtest の表に載ったもの) に、ほかの Issue が日本語のリテラルを足すと archtest が落ちる。i18n の段の間に入る機能は、組で書く (CLAUDE.md の「守ること」に段 2 で足す)。

## 10. 決めること

1. **yugao が GitHub に送る文 (`Fixed in`・`Asana:`・印)**
   - A (おすすめ): 表示の言語によらず、今の英語のまま。PR を読むのはチームで、人によって書き方が変わらない。送るものと指紋も言語で変わらない。
   - B: 表示の言語に従う (`修正: [a1b2c3d](…)`)。同じ PR に日本語と英語の行が混ざりうる。
2. **MCP の道具の説明・instructions・プロンプトの説明**
   - A (おすすめ): 英語に固定する (今の日本語を英語に書き換える)。asagao と同じ。道具の一覧がプロセスの言語で変わらない。
   - B: 表示の言語に従い、両方の言語を持つ。約 110 行の組が増え、`LANG` のない GUI から起こすと説明が英語、ある端末からは日本語になる。
3. **`--json` と MCP の結果の、人向けの文の項目**
   - A (おすすめ): 表示の言語に従う。キーと種類の値は変えない。英語で使う人のエージェントが日本語の文を受け取らない。
   - B: 言語によらず今の日本語のまま。機械が読む出力は一切変わらないが、英語の画面と英語のエージェントの間で日本語の文が流れる。
4. **保存した文 (outbox の結果の文など)**
   - A (おすすめ): 書いた時点の言語のまま。マイグレーションは要らない。
   - B: 符号と引数で保存し、読むときに訳す。スキーマの変更とマイグレーションが要る。
5. **ロケールが日本語でない・ないときの既定**
   - A (おすすめ): 最後の段 (14) から英語にする。それまでは `auto` を日本語として扱う。今まで日本語で使っていて `LANG` が `en_US.UTF-8` や未設定の人は英語に変わるので、リリースの知らせと文書で `[ui] language = "ja"` を案内する。
   - B: `LANG` がないときだけ日本語にする。`LANG=C` の英語の人が日本語に出会う。
6. **Web の承認 (`yugao web`) を範囲に入れるか**
   - A (おすすめ): 入れる (段 12)。承認は人の入り口で、TUI と言語をそろえる。
   - B: 別の Issue にする。英語の TUI から開く Web の承認が日本語のまま残る。
7. **CLI のヘルプに日本語の版を作るか**
   - A (おすすめ): 作らない (今の英語のまま)。asagao と同じ。
   - B: 作る。ヘルプの文がおよそ倍になり、`help_test.go` の照合も 2 通りになる。
8. **英語の画面の写真**
   - A (おすすめ): 段 14 で英語の写真を `docs/images/en/` に足し、README.md と docs/en はそれを使う。
   - B: 今の日本語の写真のまま、注記だけ直す。
9. **設定の名前**
   - A (おすすめ): `[ui] language` と `YUGAO_LANG`。asagao と同じ形。
   - B: ほかの名前 (`[ui] lang`・`LANG` だけ見る、など)。

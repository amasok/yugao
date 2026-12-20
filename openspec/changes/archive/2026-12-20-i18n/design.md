# 設計: TUI と CLI の表示を英語でも出す (Issue #46)

兄弟の asagao の #184 (`asagao/openspec/changes/archive/2026-12-07-i18n/`、以下「asagao の設計」) の仕組みと進め方を写す。この文書は、写すものの要点と、yugao に特有のこと・段の分け方・決めたことを書く。写すものの一覧と言語の決め方は `design-mechanism.md`、GitHub に送る文は `design-github.md`、仕組みの細かい型と検査は asagao の設計の 3・4 章と、asagao の `internal/i18n`・`internal/archtest/texts*_test.go` をそのまま写す。

## 1. 今の様子 (調べたこと)

| もの | 今 |
|---|---|
| 日本語を含む文字列の行 (テスト以外) | tui 961、app 331、mcpserver 131 (うち道具の説明・instructions・プロンプトの説明が約 110)、cli 121、domain 161 (`review` 76・`outbox` 75・`anchor` 5・`actor` 5)、webui 74 (+ `assets/` の JS・HTML 84)、readmodel 66、ghsync 63、gitrepo 58、store 49、approvalkey 44、wire 42、workspace 38、agentask 26、privfile 15、config 14、webauthn 12、cmd/yugao 9、そのほか (github・browser・mdrender・filelock・termsafe) 約 20。合わせて約 2,300 行 |
| テストの日本語の行 | tui 約 950、wire 約 390、app 約 315、mcpserver 約 130、cli 約 120 |
| GitHub に送る、yugao が作る文 | 返信の `Fixed in [短い oid](URL)` (`outbox/respond.go` の `ReplyBody`)、PR の本文の末尾の `Asana: <URL>` (`outbox/tasklink.go` の `WithTaskLink`)、本文の末尾の印 `<!-- yugao:op=… -->` (`outbox/outbox.go` の `Marker`)。**どれも英語か記号で、日本語はない**。題・本文・コメント・返信・レビューの本文は利用者とエージェントが書いたもの (データ) |
| 承認の指紋 | `Fingerprint.Digest`・`RespondDigest`・`MergeDigest` はデータ (oid・題・本文・宛先) だけを持ち、表示の文を含まない |
| MCP | 道具の説明・instructions (`server.go`)・プロンプト `ask_review` の説明 (`prompt.go`)・サーバーの Title は**日本語** (asagao は英語だった)。結果とエラーの文も日本語 |
| `--json` と MCP の結果の文 | readmodel の人向けの文の項目 (`text`・`reason` の文・`why_not`・`changed`・`warnings`・`notes`・`message`・`why`・`next_action` など) が日本語。種類の値 (`kind`・`status`・`turn`・`state`) は英語の符号 |
| CLI のヘルプ | cobra の `Short` 24・`Long` 23 (約 230 行)・`Example` 23 (約 170 行)・フラグの説明 52 は英語。cobra の見出し (`Usage:`・`Flags:` など) も英語。照合は `cli/help_test.go`・`cmd/yugao/help_test.go`。出力とエラーは日本語 |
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

`design-mechanism.md` の 2 章。`YUGAO_LANG` → `[ui] language` → `LC_ALL`・`LC_MESSAGES`・`LANG` → 英語 の順。決めるのは `cmd/yugao/main.go` の `newRoot` の最初の 1 か所で (cobra は `--help` のとき `PersistentPreRunE` を動かさないので、コマンドを組み立てる前に決める)、TUI・CLI・MCP・Web に同じ言語を渡す。段 1〜16 は `auto` を日本語として扱う。

## 4. yugao に特有のもの

### 4.1 GitHub に送る文

`design-github.md` (決めたこと 1)。要点:
- 人が読む見出し (`Fixed in` → `修正:`、`Asana:` → `Asana のタスク:`) だけを訳す。印 (`<!-- yugao:op=… -->`)・oid・URL と、照合に使う値は言語で変えない。題・本文・コメントはデータで訳さない。
- **承認したときの言語で文を固める。** 承認の payload に `lang` を記録し (英語は空)、送るときはその言語で作る。返信は本文が、PR は `Fingerprint.Lang` が指紋と署名に入る。承認のあとに言語を変えても送るものは変わらず、承認し直しにならない。前の版の承認 (`lang` なし) は英語として扱い、指紋も今と同じ。
- yugao が GitHub から読み返すのは印だけなので、日本語の見出しで送ったものも前の版の英語のものも、同じに照合できる。見出しの行を読み返すコードは作らない。
- `Short` は段 3 で、送る本文用 (言語によらない) と表示用の `ShortLabel(l, oid)` に分ける。

### 4.2 MCP

- **道具の説明・instructions・プロンプトの説明・サーバーの Title は、サーバーを起こしたときの言語で出す** (決めたこと 2)。言語は段 2 で `yugao mcp` の起動のときに 1 回決め (`Server.Lang`)、サーバーが動いている間は変えない。説明を組にするのは段 14。英語の環境 (`LANG` のない GUI のアプリを含む) では英語、日本語の環境では今と同じ日本語。
- **結果の文とエラーも同じ言語** (TUI・CLI とそろえる)。ハンドラーのエラーは、道具を登録する 1 か所 (`server.go` の `mcp.AddTool` の包み、`toolError`) で `i18n.Message(s.Lang, err)` にする。
- 道具の名前・引数の名前・JSON のキーは言語で変えない。引数の schema の説明 (`jsonschema` の description) も説明と同じく組にする。
- 日本語の説明にしたい人は `[ui] language = "ja"` か `YUGAO_LANG=ja` (文書に書く)。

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

### 4.7 CLI のヘルプ

- 決めたこと 7。`Short`・`Long`・フラグの説明を組で持ち、コマンドを組み立てるときに既定の言語 (`i18n.Default()`) で選ぶ。既定の言語は、`cmd/yugao` の `decideLang` がコマンドを作る前に `i18n.SetDefault` で決めている (3 章)。コマンドにはまだ root がないので、`cli.Lang(cmd)` は読まない。
- `Example` はコマンドの行を共有し、中の説明の文 (`# …` の行と、例の本文の文) だけを組にする。
- cobra の決まった文は、日本語のときだけ置き換える: 使い方の見出し (`SetUsageTemplate` の `Usage:`・`Available Commands:`・`Flags:`・`Global Flags:` ほか)、`-h` の説明 (`help for <name>`)、`help`・`completion` のコマンドの `Short`。cobra の引数の誤りの文 (`unknown flag` など) は cobra の英語のまま。
- `help_test.go` の照合 (コマンドとフラグの一覧・本文の上限の書き方) を両方の言語で回す。docs/cli.md との照合はコマンドとフラグの名前だけなので、言語に関わらない。

## 5. 訳すもの・訳さないもの

| もの | 扱い |
|---|---|
| TUI の文言、CLI の人向けの出力とエラー、MCP の結果の文とエラー、`--json` の人向けの文の項目、Web の承認の画面、domain・app・readmodel・adapter のエラーと表示の文、相談の文章の見出し | 訳す |
| GitHub のデータ (PR の題・本文・コメント・差分・ファイル名・login)、利用者とエージェントが書いた下書き | 訳さない |
| yugao が GitHub に送る文の見出し (`Fixed in`・`Asana:`) | 承認したときの言語 (4.1) |
| 印・oid・URL など照合に使う値 | 変えない (4.1) |
| MCP の道具の説明・instructions・プロンプトの説明・Title | サーバーを起こしたときの言語 (4.2) |
| `--json`・MCP のキーと種類の値 | 変えない (4.3) |
| 保存した文 | 書いた時点の言語 (4.4) |
| CLI のヘルプ (`Short`・`Long`・フラグの説明・`Example` の説明の文・cobra の見出し) | 訳す (4.7) |
| コマンドとフラグの名前、`Example` のコマンド、cobra の引数の誤りの文 (`unknown flag` など)、`version` の出力 | 英語のまま |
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

返信の確認の画面 (見出しは承認する言語。本文はデータ):

```
 返信の本文                                Reply body
   直しました。                              直しました。
   修正: [a1b2c3d](https://…)                Fixed in [a1b2c3d](https://…)
```

CLI のヘルプ:

```
日本語: $ yugao thread --help                英語: $ yugao thread --help
        スレッドを読む・返信の下書きを書く         Read threads and draft replies
        使い方:                                    Usage:
          yugao thread [command]                     yugao thread [command]
        フラグ:                                    Flags:
          -h, --help   thread のヘルプ               -h, --help   help for thread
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
  - mcpserver: `Server.Lang = i18n.En` で起こし、道具の説明・instructions・プロンプト・結果の文とエラー (包みを通る) に日本語の文字がない。日本語で起こすと説明は今と同じ。道具の名前と schema のキーは両方で同じ。
  - CLI のヘルプ: 英語と日本語で全コマンドの `--help` を描き、英語に日本語の文字がなく、日本語の `Short`・`Long`・フラグの説明が空でない。
  - webui: 英語のサーバーで、Go の画面とエラーに日本語の文字がない。JS の組の検査 (4.5)。
- **言語で変わらないもの**:
  - GitHub に送るもの: `design-github.md` 4 章 (承認の言語で送る・言語を変えても承認し直しにならない・前の版の承認・印での照合)。
  - `--json`: 日本語と英語で `yugao status --json`・`approval show --json` を動かし、人向けの文の項目を除いて、キーと値が同じ (除く項目の表をテストに持つ。表にない項目が変わったら落ちる)。
- **幅**: 英語で 80x24 に一覧・概要・差分・確認の画面を描き、どの行も `lipgloss.Width` が 80 以下で、フッターの案内が `…` で切れていない (TUI の段ごとに画面を足す)。ヘルプ (`?`) は今も 80 を超える行があるので、英語の行が日本語の行より広くならないことだけを確かめる。
- **登録表と呼び出し**: `archtest/texts_test.go` (2 章)。
- **全体の英語のテスト** (段 16): `YUGAO_LANG=en` で、`gitfixture` のリポジトリと偽の GitHub (ASCII のデータ) を相手に、レビューを始めて PR を出し、受けたレビューに返信して merge するまでの TUI の主な画面と CLI・MCP の出力に日本語の文字がない。TUI は端末でないと開けない (`cmd/yugao/tui.go`) ので、`tui.Model` を直に作って描く。

## 8. 文書

- 最後の段で、docs/en の日本語の表示の引用 (`「承認して送る」(approve and send)` の形) を英語の表示に直す。日本語が残るのはデータの例と、日本語の文書へのリンクだけ。README.md の「TUI は日本語」の行と、画面の写真の注記を直す。英語の画面の写真を `docs/images/en/` に足す (10 章 8)。
- docs/getting-started.md (と英語版) に `[ui] language`・`YUGAO_LANG`・決め方の順番を書く。docs/mcp.md に「道具の説明と結果は起こしたときの言語」を、docs/github.md に「`修正:`・`Asana のタスク:` の見出しは承認したときの言語」を、docs/cli.md に「ヘルプも表示の言語」を書く。
- 段 2 で、`docs/design/` のパッケージと層の表と CLAUDE.md の表に `internal/i18n` を足す。
- 照合のテストを足す (最後の段): docs/en/*.md に、例外 (データの例) を除いて日本語の文字がないこと。docs/en/tui.md のキーの表に、`helpLines` の英語の語があること。
- 段 1〜16 の間は `auto` が日本語なので、docs/en の今の書き方は正しいまま。最後の段で、文書と `auto` の切り替えを同時に入れる。

## 9. 段と大きさ

1 段を 1 PR にし、1 人の担当が終えられる大きさ (直す行が 350 行まで、ほかにテスト) にする。下の層から移す。どの段も `go build ./... && go vet ./...` と変えたパッケージの `go test -race` が通り、日本語の表示は今と同じ (今のテストを直さずに通る)。TUI の段 (8〜11) は並行させず順に進める (`render.go`・`input.go` を段 8 で済ませる)。触るファイルと関数は tasks.md。行の目安は cross-planned (#65) を取り込んだ main で数えた (1 章の数に `tui/cross_planned.go` 30・`cli/status.go` +8・`app/planned.go`・`wire/planned_start.go` などを足したもの)。

| 段 | 中身 | 直す行の目安 |
|---|---|---|
| 1 | 仕組みの写し (`internal/i18n` と archtest の検査。まだどこからも使わない) | 写す 約 500 + テスト |
| 2 | 入り口と設定 (`[ui] language`・`newRoot` の最初の `decideLang`・TUI・CLI・MCP・Web への受け渡し・MCP の包み・testguard・CLAUDE.md) | 約 200 |
| 3 | domain (`review`・`outbox`・`anchor`・`actor`。`Short` を分ける) | 160 |
| 4 | readmodel・store・ghsync・github | 185 |
| 5 | ほかの adapter と wire | 275 |
| 6 | app | 335 |
| 7 | GitHub に送る文の言語 (`design-github.md`。outbox・app・ghsync・readmodel) | 約 100 + テスト |
| 8 | TUI 1: 枠と読む画面 | 310 |
| 9 | TUI 2: 自分の PR | 235 |
| 10 | TUI 3: 横断 | 135 |
| 11 | TUI 4: 受けたレビュー・ほかの人の PR・相談 | 315 |
| 12 | CLI の出力とエラー (cli・cmd/yugao) | 135 |
| 13 | CLI のヘルプ (`Short`・`Long`・フラグ・`Example` の説明・cobra の見出し) | 日本語を書く 約 310 |
| 14 | MCP (説明・instructions・プロンプト・schema の説明・結果の文) | 130 + 英語を書く 約 110 |
| 15 | Web の承認 (webui の Go と assets) | 160 |
| 16 | 全体の英語のテストと、言語で変わらないもののテスト | テストだけ |
| 17 | 文書・英語の画面の写真・`auto` をロケールに従わせる | 文書 約 300 行 |

- **始める時期**: cross-planned (#65) は main に取り込み済み。i18n-design のブランチは origin/main から切ったので、実装の段は取り込み後の main から切る。
- **並行する機能**: 移し終えたパッケージ (archtest の表に載ったもの) に、ほかの Issue が日本語のリテラルを足すと archtest が落ちる。i18n の段の間に入る機能は、組で書く (CLAUDE.md の「守ること」に段 2 で足す)。

## 10. 決めたこと (2026-12-09、ユーザー)

1. GitHub に送る文: **表示の言語に従う** (B)。人が読む見出しだけを訳し、承認したときの言語で固める。印と照合の値は変えない (4.1、`design-github.md`)。
2. MCP の道具の説明・instructions・プロンプトの説明: **表示の言語に従う** (B)。サーバーを起こしたときの言語で出す。言語は段 2、説明の組は段 14 (4.2)。
3. `--json` と MCP の結果の人向けの文: 表示の言語に従い、キーと種類の値は変えない (A、4.3)。
4. 保存した文: 書いた時点の言語のまま。マイグレーションは足さない (A、4.4)。
5. ロケールが日本語でない・ないとき: 段 17 から英語。それまで `auto` は日本語。リリースの知らせと文書で `[ui] language = "ja"` を案内する (A)。
6. Web の承認: 範囲に入れる (A、段 15)。
7. CLI のヘルプ: **日本語の版も作る** (B)。組で持ち、段 13 で行う (4.7)。
8. 英語の画面の写真: 段 17 で `docs/images/en/` に足す (A)。
9. 設定の名前: `[ui] language` と `YUGAO_LANG` (A)。

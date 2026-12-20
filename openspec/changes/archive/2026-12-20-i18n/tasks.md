# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。cross-planned (#65) を取り込んだ main から切る。1 段を 1 PR にし、ほかの作業と抱き合わせない。下の層から移す (design.md 9 章)。どの段も `go build ./... && go vet ./...` と、変えたパッケージの `go test -race ./<pkg>/...` が通り、日本語の表示は今と同じ (今のテストを直さずに通る)。段 1〜16 は `auto` を日本語として扱う。マイグレーションは足さない。下敷きは asagao の `openspec/changes/archive/2026-12-07-i18n/tasks.md` と、asagao の `internal/i18n`・`internal/archtest/texts*_test.go`・`internal/cli/lang_test.go`。

各段の共通の手順:
- 「残り」は `rg -g '!*_test.go' --pcre2 -n '"[^"\n]*[\p{Hiragana}\p{Katakana}\p{Han}・ー]' <パッケージ>` で拾う (コメントは対象外)。バッククォートの文字列 (`server.go` の instructions など) も同じく探す。
- 表示の文で分岐・入力を読む所 (`== "`・`TrimSuffix`・`HasPrefix`・`strings.Contains`・`LastIndex` と日本語の組み合わせ) も拾い、値で比べる形に直す。
- エラーの日本語の前置き `fmt.Errorf("…: %w")` は `i18n.Errorf` に。件数を持つ文は `NewN`・`ErrorfN`。エラーを表示する所は `i18n.Message(<言語>, err)`。GitHub から来た文字列は termsafe を通してから組に渡す。
- GitHub に送る文 (`ReplyBody`・`WithTaskLink`・`Marker`・`CommitURL`・本文用の `Short`) は段 7 まで触らない。段 7 でも印・oid・URL は組にしない (design-github.md)。
- 今の `[]string` や文字列を返す公開の関数は `Default()` の文で残し、組や `l` を取る版を足す (今のテストを直さずに通すため。design.md 4.4)。
- 段を終えたら、`archtest/texts_test.go` の「日本語のリテラルを書けないパッケージ」の表にそのパッケージを足す。
- 前の段で仮に置いた言語を拾う: `rg -n 'i18n\.Ja\b' <パッケージ> -g '!*_test.go'` で見つけ、言語を持つ入り口なら `m.lang`・`s.Lang` などに、下の層なら `l` を取る形にする。
- 英語のテストを足す (design.md 7 章)。

## 1. 仕組みの写し (design-mechanism.md 1 章)

触るファイル: `internal/i18n/i18n.go`・`detect.go`・`errors.go`・`i18n_test.go` (新、asagao から写す)、`internal/archtest/rules_test.go` (`layers` に `internal/i18n` を domain の層で)、`internal/archtest/texts_test.go`・`texts_tagged_test.go`・`texts_counted_test.go` (新、asagao から写す)。どこからもまだ使わず、`SetDefault` も呼ばない

- [x] 1.1 `i18n`: asagao から写す (`Weekday` は除く)。テスト: `%[2]s`・`%w` を含む引数の比べ方、`NewN`・`ErrorfN` の 1 と 2、`problems` が誤りを見つける、`HasJapanese` が `…`・`→`・`✓` を拾わない
- [x] 1.2 `Detect`: `YUGAO_LANG` (言語の部分を読む) → 設定 → `LC_ALL`・`LC_MESSAGES`・`LANG`。段 1〜16 は `auto` を `Ja` にする (切り替えは段 17 の 1 行)。テスト: 組み合わせ、`ja-JP`・`ja_JP.UTF-8`・`C`・空・知らない値
- [x] 1.3 archtest: `layers`、`SetDefault` を呼べるのは `cmd/yugao/main.go` だけ、登録表の検査、`New` の import の漏れ、`New`・`NewN` はパッケージの変数の宣言の中だけ、`.F`・`.N`・`Errorf`・`ErrorfN` の引数の数、日本語のリテラルを書けないパッケージの表 (空)、ビルドタグ付きのファイルも読む

## 2. 入り口と設定 (design-mechanism.md 2 章)

触るファイル: `internal/settings/settings.go` (`UIConfig.Language`、既定 `auto`)、`internal/config/config.go` (検査)、`cmd/yugao/main.go` (`newRoot` の最初に `decideLang`。コマンドを組み立てる前)、`cmd/yugao/tui.go` (`tui.Options.Lang`、`webui.Registrar` に TUI の言語)、`cmd/yugao/mcp.go` (`Server.Lang`)、`cmd/yugao/web.go` (webui のサーバーの `Lang`)、`internal/cli/cli.go` (コマンドが言語を持つ口)、`internal/tui/tui.go` (`Options.Lang`・`Model.lang`)、`internal/mcpserver/server.go` (`Server.Lang`、`mcp.AddTool` の包みと `toolError` で `i18n.Message`)、`internal/webui/server.go`・`register.go` (`Lang`)、`internal/testguard/testguard.go` (`YUGAO_LANG=ja`)、`docs/design/` のパッケージの表、`CLAUDE.md` (パッケージの表と「守ること」に「組で書く」)

- [x] 2.1 `[ui] language` (`auto`・`ja`・`en`・空) と検査のエラー。テスト
- [x] 2.2 root の `decideLang`: 設定が読めなくても止まらない。`SetDefault` と、TUI・MCP・Web・CLI に渡す。テスト: `YUGAO_LANG=en` で root を動かすと英語、設定 `ja` と `YUGAO_LANG=en` では英語、`language = "fr"` で `yugao tui` は今のとおり止まり、`yugao status` は止まらずロケールで決める
- [x] 2.3 MCP: `yugao mcp` の起動のときに決めた言語を `Server.Lang` に持ち、動いている間は変えない (説明の組は段 14)。包み: ハンドラーのエラーを `i18n.Message(s.Lang, err)` に。テスト
- [x] 2.4 テストのヘルパー `withLang` (`SetDefault` を置き、後始末で `Ja` に戻す) を、tui・mcpserver・webui・cli・cmd/yugao のテストで使える形で置く (design.md 7 章)
- [x] 2.5 文書の表と CLAUDE.md

## 3. domain

触るファイル: `internal/domain/outbox` (`outbox.go`・`respond.go` (`RespondChanges`・エラー)・`review.go`・`merge.go` (`MergeChanges`)・`tasklink.go` (`TaskUnreadable` ほか、`ErrBadTaskLink`)・ほか)、`internal/domain/review` (`reply.go`・`review.go`・`reviewers.go`・`limits.go`・`fixlink.go`・`theirs.go`・`github.go`・ほか)、`internal/domain/anchor`・`actor`、各パッケージの `text.go` (新)、呼ぶ側 (表示の語を返す関数を組にした分)

- [x] 3.1 エラーを `i18n.Errorf` に。「変わったところ」(`Changes`・`RespondChanges`・`MergeChanges` ほか) は今の `[]string` の関数を `Default()` の文で残し、組を返す `ChangesIn(l, …)` などを足す (入り口は TUI の段でそちらに移る)
- [x] 3.2 `Short` を、GitHub に送る本文用 (空の oid は空のまま、言語によらない) と、表示用の `ShortLabel(l, oid)` (空は「なし」/`none`) に分ける。`ReplyBody` は本文用を使う
- [x] 3.3 テスト: 英語で代表のエラーと語に日本語の文字がない。`errors.Is`・`As`。`ReplyBody`・`WithTaskLink`・`Marker`・`Digest`・`RespondDigest`・`MergeDigest` を `Default()` が Ja と En の両方で動かし (空の oid を含む)、出力が同じ

## 4. readmodel・store・ghsync・github

触るファイル: `internal/readmodel` (`readmodel.go` (`next_action` の文)・`fastforward.go`・`cross.go`・`approval.go`・`github.go`・`respond.go`・`reviewsend.go`)、`internal/store` (`existing.go`・`location.go` (`OpenNew` の文を含む)・`sendlock.go`・ほか)、`internal/ghsync` (`sender.go`・`respond.go`・`importer.go`・`pending.go`・`others.go`・`reviewsend.go`・`merge.go`)、`internal/github`、各 `text.go` (新)

- [x] 4.1 readmodel の人向けの文を組から作る (`i18n.Default()`)。文の項目の一覧を作り、符号の項目が並んでいるかを確かめる (design.md 4.3。ないものは符号を足すか Issue にする)
  - 確かめた結果: `reason` (`status`)・`why_not` (`opens`)・`changed` (`reapprove`)・`why` (`can_send`)・`message`・`warning` (`state`)・`next_action` (`state`・`turn`)・`guide.text` (`guide.reason`) は符号が並ぶ。符号がないのは `status --reviews` の `notes[].text` (読めなかったか、ほかにもあるか) と `direct_note`・`team_note` (権限が足りないか、検索の失敗か)。作るのは app (段 6) と ghsync なので、ここでは型を足さず、#103 にした
- [x] 4.2 `store/existing.go` のエラーの文での分岐 (`strings.Contains(msg, "シンボリックリンク")` ほか) を sentinel・型で比べる形に直してから、文を組に
- [x] 4.3 ghsync の `Report.Message`・`RepoErrs`・`TeamErr` など保存する文は、書く時点の `Default()` で作る (design.md 4.4)。`review.BranchChangedError.Why` (`importer.go` の連結、`app/theirs.go` も) は文字列のままだと `Localize(l)` で言語が混ざるので、組と引数 (または `i18n.Localizer`) にする (段 3 のレビューの申し送り)
- [x] 4.4 テスト: 英語で代表のエラーと文に日本語の文字がない。`existing.go` の分岐が英語でも同じに効く

## 5. ほかの adapter と wire

触るファイル: `internal/gitrepo` (`diff.go`・`repo.go`・`taskfile.go`・`pushruns.go`・`log.go`・`file.go`・`gitrepo.go`・`fastforward.go`・`pullfetch.go`)、`internal/approvalkey` (`approvalkey.go`・`webcreds.go`・`othersgate.go`・`agentsync.go`)、`internal/workspace` (`folders.go`・`scan.go`・`worktrees.go`)、`internal/agentask` (`command_unix.go`・`folder.go`・`agentask.go`・`command_other.go`)、`internal/privfile`、`internal/config` (検査は英語のまま。日本語の文だけ)、`internal/webauthn`、`internal/browser`・`mdrender`・`filelock` (Windows の版を含む)・`termsafe`、`internal/wire` (`cross.go`・`enter.go`・`approval.go`・`web.go`・`agent.go`・`registered.go`・`planned_start.go`)、各 `text.go` (新)

- [x] 5.1 エラーを組に。git の子プロセスの `LC_ALL=C` は変えない
  - フックの値 `sha256:…, N バイト` は承認の指紋に入るので組にしない (`quotedWords` の gitrepo)。`webauthn` は組を持つので層を common から shared にした。`filelock.LockOr` (組のエラーを返す) を足し、`privfile.Called` の名前と助言は組にした
  - 値に書く文 (`Registration.Refused`・`folders.toml` の見出し・`config` の `*Refused`・wire の `Reason`・`EnterError`・`PlannedError`・mdrender の画像の印) は、作る時点の `Default()` で書く。`EnterError`・`PlannedError`・`AuthenticatorName` の `l` を取る版は TUI の段で使う (`enterError`・`AuthenticatorNameIn`)
  - app のエラー (`app.ErrBranchChanged` など) が wire の文に混ざる所は、段 6 で英語になる
- [x] 5.2 テスト: 英語で代表のエラーに日本語の文字がない (ビルドタグ付きのファイルは archtest が見る)

## 6. app

触るファイル: `internal/app` のテスト以外 (多いのは `ask.go` (相談の文章の見出し、design.md 4.6)・`publish.go`・`merge.go`・`theirs.go`・`cross.go`・`review_send.go`・`diff.go`・`respond_send.go`・`sync.go`・`respond.go`・`reviewers.go`・`fastforward.go`・`webapprove.go`・`status_reviews.go`・`status.go`・`planned.go`)、`internal/app/text_*.go` (新)

- [x] 6.1 エラーを `i18n.Errorf` に。エラーの型は `Localize(l)` を持つ。相談の文章を作る関数は `l` を取る。表示の文で比べている所 (`respond_send.go` の `heldBodyWhy` の `outbox.ErrPendingNoBody.In(Default())`、`reviewers.go` の `WhyUnconfirmed.In(Default())`) は、domain に理由の値 (`Collation`・`FoundReviewer` の種類) を足して値で比べる形にする。`refresh.go` の `w.Add` は `AddText` に (段 3 の申し送り)
- [x] 6.2 テスト: 英語で代表のエラーと相談の見出しに日本語の文字がない。`errors.Is`・`As`
  - したこと: 文言は `internal/app/text_{ask,errors,send,read}.go`。相談の言語は `AskInput.Lang` (CLI は `Lang(cmd)`、TUI は `m.lang`)。read model・警告・送り出しの記録の文は作るときの `i18n.Default()` で書く。domain に `outbox.Collation.Hold` (`HoldWhy`) と `review.FoundReviewer.Kind` (`FoundKind`) を足した。merge の理由は sentinel のエラーで比べる。#103 (`status --reviews` の注の符号) はしていない

## 7. GitHub に送る文の言語 (design-github.md)

触るファイル: `internal/domain/outbox` (`respond.go` の `ReplyBody` に言語・`RespondPayload.Lang`、`tasklink.go` の `WithTaskLink` に言語、`outbox.go` の `Fingerprint.Lang`・`Digest`・承認の payload の `Lang`・`Changes` の「本文の言語」、`text.go` に見出しの組)、`internal/app` (`respond.go` の `approvalLocal.replyBody` に言語、`respond_send.go` の `respondNow` と `recordRespond` で承認の `lang`、`approval_local.go` の `BodyWithTask`、`publish.go` で `cur.Lang` を承認のものに、`tasklink.go` の長さの確かめ)、`internal/ghsync/sender.go` (`WithTaskLink` に承認の `Lang`)、`internal/readmodel/approval.go` (`recorded.lang`)

- [x] 7.1 承認の画面を作るときの `Default()` を payload の `lang` に記録し (英語は空)、送るときはその言語で本文を作る。`lang` が空の `Digest` は今と同じ値
- [x] 7.2 承認し直しのとき、言語が違えば「変わったところ」に出す
- [x] 7.3 テスト: design-github.md 4 章 (日本語で承認して英語で送る・英語で照合して下書きが送った状態になる・前の版の payload・`lang` の書き換えと知らない値で `Moved`・印での照合・日本語の見出しでの長さの上限)

## 8. TUI 1: 枠と読む画面

触るファイル: `internal/tui/render.go` (`helpLines`・`frame` の見出し)・`input.go`・`list.go`・`overview.go`・`diff.go`・`thread.go`・`rangeview.go`・`preview.go`・`markdown.go`・`tui.go`、`internal/tui/text_frame.go`・`text_read.go` (新)、`internal/tui/width_test.go` (新)

- [x] 8.1 文を組に。言語は `m.lang`。メソッドでない関数 (`helpLines` など) は引数で受け取る
- [x] 8.2 テスト: 英語で一覧・概要・差分・スレッドの `View()` に日本語の文字がない。幅 80x24 (design.md 7 章)

## 9. TUI 2: 自分の PR

触るファイル: `internal/tui/publish.go`・`review_send.go`・`merge.go`・`fastforward.go`・`reviewers.go`・`webkeys.go`、`internal/tui/text_publish.go` (新)

- [x] 9.1 確認の画面の項目名と「変わったところ」(`ChangesIn(m.lang, …)`) を `m.lang` で (「変わったところ」は app が `i18n.Default()` で作る `pv.Changed` のまま。本番では入り口の言語と同じ、design.md 4.3)
- [x] 9.2 テスト: 英語で確認の画面に日本語の文字がない。幅 80x24 に PR を出す確認の画面を足す

## 10. TUI 3: 横断

触るファイル: `internal/tui/cross_view.go`・`cross_pick.go`・`cross.go`・`cross_planned.go`、`internal/tui/text_cross.go` (新)

- [x] 10.1 文を組に
- [x] 10.2 テスト: 英語で横断の画面 (PR 予定の段と確かめの画面を含む) に日本語の文字がない

## 11. TUI 4: 受けたレビュー・ほかの人の PR・相談

触るファイル: `internal/tui/github.go` (`TrimSuffix(line, " ・")`)・`response.go` (`+ Fixed in … (送るときに yugao が足します)` の案内を、承認する言語の見出しで)・`respond.go`・`theirs.go`・`agentask.go` (`LastIndex(keys, "  q 戻る")`)、`internal/tui/text_respond.go`・`text_theirs.go` (新)

- [x] 11.1 文を組に。表示の文で位置を探す所は値で探す形に直す
- [x] 11.2 テスト: 英語で対応の画面・返信を送る画面・レビューを送る画面・相談の画面に日本語の文字がない。返信の確認の画面の見出しが、日本語なら `修正:`、英語なら `Fixed in`
- [x] 11.3 archtest の表に `internal/tui` を足す

## 12. CLI の出力とエラー

触るファイル: `internal/cli` (`thread.go`・`status.go`・`approval.go`・`review.go`・`cli.go`・`wait.go`・`ask.go`) の出力とエラー、`cmd/yugao` (`web.go`・`tui.go`)、`internal/cli/lang_test.go` (新、asagao から写す)、`internal/cli/text_*.go` (新)

- [x] 12.1 CLI の人向けの出力とエラーを組に (ヘルプは段 13)
  - したこと: 文言は `internal/cli/text_out.go`・`text_status.go` と `cmd/yugao/text.go` (#182 の `web.go`・`web_open.go`・`web_serve.go`・`mcp.go`・`tui.go` の文も)。`cmd/yugao` は archtest から import できないので、組の検査は `cmd/yugao/text_test.go` が自分のプロセスで `i18n.Problems` を回す (archtest の `mainPackage`)
- [x] 12.2 テスト: `withLang`・`noJapanese` (asagao の `lang_test.go`)。英語で `review`・`thread`・`status`・`approval show` の出力に日本語の文字がない。`status --json`・`approval show --json` が人向けの文の項目を除いて言語で変わらない (除く項目の表)

## 13. CLI のヘルプ (design.md 4.7)

触るファイル: `internal/cli` (`review.go`・`thread.go`・`status.go`・`approval.go`・`ask.go`・`wait.go`・`cli.go` の `Short`・`Long`・`Example`・フラグの説明)、`cmd/yugao/main.go`・`tui.go`・`mcp.go`・`web.go` (root と入り口のコマンド、日本語の使い方の見出し `SetUsageTemplate`・`-h` の説明・`help`・`completion` の `Short`)、`internal/cli/text_help_*.go` (新)、`internal/cli/help_test.go`・`cmd/yugao/help_test.go`

- [x] 13.1 `Short`・`Long`・フラグの説明を組に。`Example` はコマンドを共有し、説明の文だけを組に。日本語の文を書く
  - したこと: 13a で `internal/cli/text_help*.go` (言語は `i18n.Default()`)。13b で `cmd/yugao/text_help.go` (root・`version`・`tui`・`tui open`・`mcp`・`web`・`web open`)
- [x] 13.2 日本語のとき、cobra の見出し・`-h` の説明・`help`・`completion` を置き換える
  - したこと: `cmd/yugao/text_cobra.go` の `localizeCobra` (`newRootEnv` の最後)。使い方の雛形 (cobra v1.10 の `defaultUsageTemplate` の見出しを日本語に)、全コマンドの `-h`、root の `--version`、`help`・`completion` の `Short`・`Long`、`completion` のシェルごとの `Short` と `--no-descriptions`。シェルごとの `Long` (スクリプトの使い方) と、cobra の引数の誤りの文は英語のまま
- [x] 13.3 テスト: 両方の言語で全コマンドの `--help` を描き、英語に日本語の文字がなく、日本語の `Short`・`Long`・フラグの説明が空でない。今の照合 (`TestHelp`・`TestBodyFlagsShowTheLimits`・`TestDocsCLIMatchesCommands`・`TestHelpOfRootCommands`) を両方の言語で回す
  - したこと: `cmd/yugao/help_test.go` (`TestHelpOfRootCommands` を両方の言語で、`--lane` の照合も戻した。`TestHelpOfEveryRootCommandInBothLanguages`・`TestCobraWordsFollowTheLanguage`)。`TestDocsCLIMatchesCommands` は名前だけを比べるので言語に関わらない
- [x] 13.4 archtest の表に `internal/cli`・`cmd/yugao` を足す (段 12 で足した。ヘルプは英語なので日本語のリテラルはない)

## 14. MCP (design.md 4.2)

触るファイル: `internal/mcpserver` (`tools.go` (道具の説明と引数の schema の説明)・`server.go` (instructions・Title・結果の文)・`prompt.go`・`diffpage.go`)、`internal/mcpserver/text_*.go` (新)

- [x] 14.1 道具の説明・instructions・プロンプトの説明・Title・schema の説明を組にし、`s.Lang` (起こしたときの言語) で作る。英語の文を書く。結果の文も `s.Lang`
- [x] 14.2 テスト: 英語で起こすと説明・instructions・結果に日本語の文字がない。日本語で起こすと説明は今と同じ。道具の名前と schema のキーは両方で同じ
- [x] 14.3 archtest の表に `internal/mcpserver` を足す

## 15. Web の承認

触るファイル: `internal/webui` (`approve.go`・`screens.go`・`register.go`・`guard.go`・`server.go`)、`internal/webui/assets/app.js`・`register.js`・`index.html`・`register.html` (組と `lang` で選び、`document.documentElement.lang` を JS が置く)、`internal/webui/text_*.go` (新)、`internal/webui/assets_text_test.go` (新)

- [x] 15.1 Go の画面とエラーを `Lang` で。ページの組を JS に持ち、最初の JSON の `lang` で選ぶ。`textContent` だけで描くことは変えない
- [x] 15.2 テスト: 英語のサーバーで画面とエラーに日本語の文字がない。JS の組の両方がそろい、英語に日本語の文字がない。英語の Web で承認した返信の見出しが `Fixed in` で、payload の `lang` が空

## 16. 全体の英語のテストと、言語で変わらないもの

触るファイル: `cmd/yugao/lang_e2e_test.go` (新)

- [x] 16.1 `YUGAO_LANG=en` で、`gitfixture` と `fakegithub` (ASCII のデータ) を相手に、レビューを始めて PR を出し、受けたレビューに返信して merge するまでの TUI の主な画面 (`tui.Model` を直に作って描く)、CLI の出力とヘルプ、MCP の説明と出力に日本語の文字がない
  - したこと: `TestEnglishEndToEnd`。TUI は `repoOptions` で作った `tui.Model` を teatest で動かし、描いた画面をすべて取っておいて最後に確かめる。CLI (`review start`・`thread list`・`diff`・`review request`・`status`・`approval show`・`--help`) と、MCP (instructions・道具とプロンプトの説明と schema・`get_status`・`sync_reviews`・`list_threads`・`draft_reply` など) も英語。GitHub に届いた返信の見出しは `Fixed in`
- [x] 16.2 日本語の TUI で承認した返信・PR を英語のプロセスから送り、承認し直しにならず、偽の GitHub に届いた見出しが日本語で印が今の形
  - したこと: `TestJapaneseApprovalSentInEnglish`。TUI の GitHub クライアントだけを送る前に切って (NotSent で承認したまま残る)、英語のプロセスの `Publish.Send` で送る。PR の本文は `Asana のタスク:` と印、返信は `修正: [...]` と印で終わる
  - ついでに: スレッドの修正コミットの差分のキーの行から `esc 戻る` を外し、戻るキーを `q 戻る` の 1 つにした。`TestRangeLimits` は、画面が出てからキーを押すようにして、-race の負荷で落ちないようにした

## 17. 文書と `auto` の切り替え

触るファイル: `internal/i18n/detect.go` (`auto` をロケールに従わせる 1 行)、docs/en/*.md (日本語の表示の引用を英語の表示に)、docs/getting-started.md と英語版 (`[ui] language`・`YUGAO_LANG`)、docs/mcp.md と英語版 (説明と結果は起こしたときの言語)、docs/github.md と英語版 (見出しは承認したときの言語)、docs/cli.md と英語版 (ヘルプも表示の言語)、README.md・README.ja.md (「TUI は日本語」「CLI のヘルプは英語」の行と写真の注記)、`docs/images/en/` (英語の画面の写真)、`internal/archtest/docs_lang_test.go` (新、docs/en の照合)

- [x] 17.1 `auto` をロケールに従わせる。テスト: `LANG` がない・`en_US.UTF-8` で英語
- [x] 17.2 文書の直しと英語の画面の写真。リリースの知らせに「日本語で使う人は `[ui] language = "ja"`」を書く案を、PR の本文に置く
- [x] 17.3 照合のテスト: docs/en/*.md に、例外 (データの例) を除いて日本語の文字がない。docs/en/tui.md のキーの表に `helpLines` の英語の語がある

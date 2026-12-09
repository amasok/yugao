# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段で 1 PR、段は順に取り込む (同じファイルを書き換えるため並行させない)。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`。マイグレーションは足さない。新しい文は組 (design.md 7 章)。i18n の段 8・10・11 は、この変更の段 7 を取り込んだあとにする (design.md 7 章)。

## 1. 段の見出しと折り畳み (PR 1、#112)
- [ ] 1.1 `internal/tui/cross_sections.go` (新): 段の木 (design.md 1.1 の id と順)、見出しの行 (`itemSection`、`key()` は `h\x00<id>`)、件数、`▾`/`▸`。`layout` を段の木から描く形に直す (`cross_view.go`・`cross_planned.go` の `plannedLines`)
- [ ] 1.2 畳んだ状態 (`CrossModel` のメモリ、初めは `others/none` だけ畳む)、見出しの `enter`・`z`・`Z`、畳んだときのカーソル (1.3)
- [ ] 1.3 `internal/tui/cross_organize_text.go` (新): 見出しと案内の組。キーの案内・ヘルプ
- [ ] 1.4 テスト: 見出しにカーソルが止まる、開いたときと `home` のカーソルは最初の変更の行 (今の `home`→`enter` のテストが通る)、`Z` で隠れたカーソルが見出しに移る、`enter`・`z`・`Z`、リポジトリに入って戻っても畳んだまま、新しい `NewCross` では初めに戻る、読み直してもカーソルが同じ行、幅 80x24
- [ ] 1.5 文書: `docs/tui.md` の横断の画面とキーの表、`docs/en/tui.md`

## 2. TUI の絞り込み (PR 2、#108・#113)
- [ ] 2.1 `internal/readmodel/cross.go`: `FilterCross` (リポジトリ・作者・文字、design.md 2 章)、`Others.Viewer`。`internal/ghsync/others.go`: viewer を写す (design-read.md 3 章)
- [ ] 2.2 `internal/tui/cross_view.go`: `r`・`u`・`esc`・`/@login`、上の絞り込みの行、見出しの「合う数 / 全部」、合う行のない段を出さない、登録がなくなったら外す
- [ ] 2.3 テスト: 「変更なし」の行で `r`、`r` を 2 回、`u` を自分の行とほかの人の行で、`?` の作者で断る、`r`+`u`+`/`、`esc` で全部外れ畳んだ状態は残る、`x` で外したリポジトリの絞り込みが戻る、`/@ALI` が `alice` に合い題には効かない
- [ ] 2.4 文書 (日本語と英語)

## 3. CLI・MCP の絞り込み (PR 3、#108・#113)
- [ ] 3.1 `internal/app/status*.go`・`internal/readmodel/status_reviews.go`: `StatusAsk` に `Repo`・`Author`、`ReviewsOf` で切る前に `FilterCross` を呼ぶ。JSON の `filter`・`filter.before`
- [ ] 3.2 `internal/cli/status.go`: `--repo`・`--author` と確かめ (design-read.md 6 章)、説明。`internal/mcpserver`: `get_status` の `author` と説明
- [ ] 3.3 テスト: TUI と同じ絞り込みの結果、リポジトリの中の `--repo` はいつも止まる (終了コード 2)、上限 200 件の外の PR も絞れて `counts` は絞ったあと・`filter.before` は前、形の違う `--author`・`author` を断る、絞り込みで GitHub の問い合わせが変わらない
- [ ] 3.4 文書: `status` と `get_status` の説明 (日本語と英語)

## 4. チームの読み (PR 4、#111)
- [ ] 4.1 `internal/github/others.go`: `OthersSearch` に `$owner`・`$viewer`・`org`、`any` の PR だけの依頼 10 件の fragment (design-read.md 1 章)
- [ ] 4.2 `internal/ghsync/others.go`: viewer のチーム、`ViewerTeams`・`TeamsKnown`、全体の断り (`INSUFFICIENT_SCOPES`・`FORBIDDEN`) のときだけ同じ読みの中で 1 度だけ `org` なしで読み直す (design-read.md 4 章)
- [ ] 4.3 `internal/app`: `OthersPRs` に「`org` を付けるか」を渡し「断られた」を受け取る。`Cross` はメモリに持ち (`g` では付ける)、`Status` は `internal/approvalkey/othersgate.go` の `others-read.json` に入り口ごとの時刻 (24 時間) を書く
- [ ] 4.4 `internal/readmodel`: `OtherPR.ViewerTeams`・`TeamsKnown`、`ReviewPR` の `viewer_teams`、`StatusReviews.ViewerTeamsKnown`
- [ ] 4.5 `internal/cli/status.go`: 文のチームの小見出し。MCP の説明
- [ ] 4.6 テスト: design-read.md 7 章の 1・2・4、エージェントの読みの数が読み直しでも 1 つだけ増える、TUI は `others-read.json` がシンボリックリンクでも読み、ファイルに触らない
- [ ] 4.7 文書: `status`・`get_status` (日本語と英語)

## 5. チームの小見出し (PR 5、#111)
- [ ] 5.1 `internal/tui`: `others/team/<slug>` の小見出し、`+slug`、「どのチームか分かりません」、確かめられない owner の見出し (design.md 5 章)。小見出しにも折り畳み・`r`・`u`
- [ ] 5.2 テスト: 複数のチームの PR が 2 つの小見出しに出て「チームに依頼 n」は 1 回だけ数える、`チーム?` は今のまま、読み直しで消えたチームの畳んだ状態を捨てる、`u` で絞っても小見出しの件数が合う
- [ ] 5.3 文書 (日本語と英語)

## 6. 自分の PR の読み (PR 6、#109)
- [ ] 6.1 `internal/github/others.go`: `pullFields` に `headRefName baseRefName isCrossRepository`、検索 `mine` (`sort:updated-desc`)
- [ ] 6.2 `internal/ghsync/others.go`: `Mine`・`MineFork`・`MinePartial`・`MineErr` (design-read.md 2.1)
- [ ] 6.3 `internal/store/existing.go`: `CrossSummary` で `Linked` (1000 件、`LinkedFull`)。`internal/app`: `get_status` の読みでも同じ、同じ `owner/name` の登録の和
- [ ] 6.4 `internal/readmodel`: `MinePR`・`UnlinkedMine`・PR 予定との重なり (2.2・2.3)、`StatusReviews.Mine`・`Counts.Mine`・`MineNotes`、`MaxReviewMine`。`FilterCross` で `mine` も絞る
- [ ] 6.5 `internal/cli/status.go`: 文の「自分の PR (まだ yugao にない)」の段と「始めるには TUI」。MCP の説明
- [ ] 6.6 テスト: design-read.md 7 章の 1・3・4、`status --json --reviews` と `get_status` の `mine` が同じ、`--reviews --planned` で重なりが PR 予定から外れる、`--author alice` で `mine` が空・`--author @me` で残る
- [ ] 6.7 文書 (日本語と英語)

## 7. 自分の PR の段と始める流れ (PR 7、#109)
- [ ] 7.1 `internal/tui/cross_view.go`・`cross_sections.go`: `minepr` の段 (design.md 4.1)、上の右の「自分の PR n」、`r`・`u`・`/@` と折り畳み
- [ ] 7.2 確かめの画面 (`planAsk` と同じ作り) と `enterReq.mine`・`create`。`internal/app/review.go`: `CheckStart` に base を渡せるようにする
- [ ] 7.3 `internal/tui/github.go`・`tui.go`: 入ったあと `FindOpenPRs(owner, name, head, base)` で確かめて `StartFromPR`、始めないときのわけ (design-read.md 8 章)
- [ ] 7.4 テスト: 始める (データあり・データなしで作る・base が既定のブランチでない PR)、`n` で何も起きない、確かめのあとに PR が結ばれた・head が変わった・閉じた、手元にブランチが無い、開いた PR が 60 件あるリポジトリの古い PR、登録と違う remote、取り込み中に `enter`
- [ ] 7.5 文書: `docs/tui.md` の横断の画面と「PR から始める (`N`)」、英語版

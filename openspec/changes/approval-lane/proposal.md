# 承認待ちを、依頼のときに付けたレーン (lane) で絞って開く (`approval-lane`)

振る舞いを足す変更。Issue #221 に応える。asagao の #303 (`openspec/changes/approval-name/`、承認済み) に、呼び名・形・既定・絞りの見せ方をそろえる。store にマイグレーションを 1 つ足す。`yugao tui --name` を `--lane` に置き換える (別名は残さない。利用者の決定)。

## なぜ

- いくつかのプロジェクトのエージェントが同時に承認を頼むと、TUI のダッシュボードの 4 承認待ちと web の一覧に全部が混ざる。どの依頼がどのプロジェクトのものか見分けにくい。
- 書き手 (`agent:mcp:<名前>`) は、Claude Code ならどのセッションも `agent:mcp:claude-code` で分けられない。リポジトリ (`scope`) でも分けられない (1 つのプロジェクトが複数のリポジトリにまたがり、1 つのリポジトリで複数のエージェントが動く)。
- TUI には、ペインごとに付ける名前 `yugao tui --name` がもうある (#217)。同じ目印を承認の依頼に付ければ、「そのプロジェクトの TUI でそのプロジェクトの承認を見る」ができる。asagao は呼び名を `lane` にそろえた。

## 何を変えるか

1. **レーンを記録する** (design.md 4 章): 変更 (`changes.lane`) と承認の組 (`approval_groups.lane`) に列を足す (マイグレーション)。形は `^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$` (asagao と同じ)。変更のレーンは、エージェントが承認待ちにする呼び出し (`request_review`・`update_description`・`propose_review`・`start_review` の他人の PR と自分の PR の結び付けの案) のたびに、その呼び出しのレーンになる (空なら今のまま)。組のレーンは作ったときに決まり、変わらない。
2. **レーンを付ける道** (design.md 3 章): MCP は起動の `yugao mcp --lane <レーン>` (無ければ環境変数 `YUGAO_LANE`) を既定にし、承認待ちにしうる道具と `group_approvals` の引数 `lane` で 1 回ごとに上書きする。CLI は全体のフラグ `--lane` (無ければ `YUGAO_LANE`)。形の違うレーンは断り、何も書かない。
3. **読む道に出す** (design.md 5 章): `approval list --json`・`list_approvals` の件と組に `lane`、`approval list --lane`・`list_approvals {lane}` で絞る。`approval show --json`・`get_approval`・変更を返す答えに `lane`。
4. **TUI で絞る** (design-ui.md 1 章): ダッシュボードの絞り込み (`/`・`f`・`F`) に、4 承認待ちだけで使える `lane:<レーン>` を足す。`yugao tui --lane X` で起動した TUI は、4 承認待ちを `lane:X` で絞って始まる。`F` で外す。
5. **外から絞って開く** (design-ui.md 2 章): `yugao tui open --approvals [--approvals-lane <レーン>]`、`open_in_tui` の `approvals`・`approvals_lane`、`yugao web open --lane <レーン>` (`/l/<レーン>`)。
6. **web で絞る** (design-ui.md 3 章): 一覧のページ `/l/<レーン>`、帯 (「レーン X で絞っています」「ほかに N 件」「全部を見る」)。
7. **`--name` を `--lane` に置き換える** (design-rename.md): `yugao tui --name`・`yugao tui open --name`・`open_in_tui` の `name`・答えの `name`・`chosen_by: "name"`・`name_mismatch`・ソケットの `n-<鍵>.sock` を、`--lane`・`lane`・`l-<鍵>.sock` にする。別名は残さない。
8. **文書**: `docs/agents.md`・`docs/mcp.md`・`docs/cli.md`・`docs/tui.md`・`docs/web.md` と `docs/en/`。

## 変えないこと

- 承認の流れ・指紋・署名・取り消し・承認の組のまとめての承認と単独の承認の止め方。レーンは絞りと表示の目印だけ。
- `tui open`・`open_in_tui` の TUI の選び方 (名前がレーンに変わるだけ)。`yugao mcp --lane` は `open_in_tui` の渡す先を変えない。
- レーンの無い承認 (今までのものを含む) の扱い。あとからレーンは付かない (同じ変更に、次に承認待ちにする呼び出しが来るまで)。
- 出来事 (`events`・`list_events`) と `status`。

## やらないこと

- 出来事 (`approval_queued` など) にレーンを載せること (出来事の表は文を持たない決まり。外のツールは `approval list --json` で読める)。
- `status`・ダッシュボードの 1〜3 をレーンで絞ること (#221 の「先の案」と一緒に別の Issue にする)。
- レーンを `.git` の設定・フォルダ・登録から自動で決めること。
- 人がレーンを書き換える口 (TUI・web)。
- MCP の `open_approval_page` にレーンを足すこと (1 件の画面を開く道具で、絞りと関係ない)。

## 影響

- 仕様: 新しい `approval-lane`。`tui-open` (名前の要件をレーンに)・`agent-interface` (`open_in_tui`)。道具の数は変わらない (29、`repos` があれば 30)。
- store: マイグレーション 24 (列 2 つ)。前の版の store は今のとおり「古い版」。
- app: 承認待ちにする 5 か所 (`approvalQueued`) と組を作る口にレーン、一覧の絞り。`archtest/agentface_test.go` の面のメソッドの形が変わる。
- MCP: 5 つの道具と `group_approvals`・`list_approvals` の入力に `lane`、`open_in_tui` の `name` → `lane` と `approvals`・`approvals_lane`、`yugao mcp --lane`。入力の schema の golden が変わる。
- CLI: 全体の `--lane`・`YUGAO_LANE`。`tui --name`・`tui open --name` は無くなる (`unknown flag` で終了コード 1)。
- TUI・web: 4 承認待ちの絞り、`/l/<レーン>`。
- **外のツール (hub など)** が `yugao tui --name`・`tui open --name`・`open_in_tui` の `name`・`--json` の `name` を使っていれば、`lane` に直す (別名を残さない。版 `v` は上げない。決めること 5)。

## 決めること

**利用者の決定 (2026-12-19)**: 1 は案 A。2・3・4・6 は推しの案どおり (TUI の絞りは `lane:` の語)。5 は版を上げない (`--name` はまだ使っていないため。`v` は 1 のまま `name` を `lane` に置き換えるだけで、前の版の TUI を見分ける仕組みも入れない)。

1. **変更のレーンの決まる時** — 決定: 案 A。 エージェントが承認待ちにする呼び出しのたびに、その呼び出しのレーンにする (空なら今のまま)。案 B: 最初にレーンが付いた時に決まり、あとは変えない (asagao の「積むときに決まり、変わらない」に近い)。
   - 理由: yugao の承認待ちは積んだ行ではなく変更の今の状態で、ラウンドごとに頼み直される (asagao の 1 回の「積む」は yugao の 1 回の「頼む」)。B では誤ったレーンを直す口が無い (人の書き換え口は作らない)。A ならエージェントが正しいレーンで頼み直せば直る。
2. **組と件のレーンが違うとき** — 決定 (推しの案): 組に入って待っている件は、組のレーンで絞る (件の `lane` も組のレーンを出す)。組のレーンは `group_approvals` の呼び出しのレーンで、件の変更のレーンは変えない。
   - 理由: 組は 1 つの依頼で、人は組の画面でまとめて承認する。件ごとに別の絞りに散ると、組の承認ができない絞りが生まれる。ふだん (同じエージェントが同じ起動のレーンで頼む) は同じになる。
3. **CLI の `--lane` を、意味の無いコマンドで断るか** — 決定 (推しの案): 全体のフラグにするが、意味のあるコマンド (書く 4 つ・`approval list`・`tui`・`tui open`・`web open`・`mcp`) のほかで付けたら終了コード 2 で断る。
   - 理由: `yugao status --lane x` が絞ったように見えて絞っていない、を避ける。asagao は `asagao web` だけ断る。
4. **人が作った承認待ちと頼みごと** — 決定 (推しの案): (a) 4 承認待ちの頼みごとの行とその結果の行は、レーンで絞らずいつも出す (「ほかに N 件」にも数えない)。(b) レーンを付けた TUI での人の操作 (ほかの人の PR のレビューを始める・`E` の書き換え・番を取る など) が変更を承認待ちにするとき、変更のレーンが空ならその TUI のレーンを付ける (エージェントが付けたレーンは上書きしない)。web の人の操作は付けない。
   - 理由: asagao では承認待ちを作るのはいつもエージェントだが、yugao では人も作る。何もしないと、レーンを付けた TUI で利用者が今作った承認待ちや頼みごとが、始めから絞りで隠れる。
5. **版を上げるか** — 決定: 上げない。ソケットのやりとりと `tui open --json`・`--list --json`・`open_in_tui` の答えの `v` は 1 のまま、`name` を `lane` に置き換えるだけ。前の版の TUI を見分ける仕組み (`old_version`) は入れない。
   - 理由 (利用者): `--name` はまだ使っていない。
6. **レーンの無い承認だけを出す絞り** — 決定 (推しの案): TUI の `lane:-` だけ足す (`f` の「レーンなし」と同じ)。CLI・MCP・web には足さない (asagao と同じく外で `lane == ""` で分けられる。web はレーンの選びの「(レーンなし)」で選べる)。

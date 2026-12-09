# コンテキストマップ

yugao を、言葉と決まりがまとまる単位 (境界づけられたコンテキスト) に分け、その間の関係と、翻訳する場所を書く。仕様 (`openspec/specs/`) はこの単位に合わせて分ける。言葉は [用語集](glossary.md)、1 つのトランザクションで守る決まりは [集約と不変条件](aggregates.md) にある。

パッケージの名前は予定で、層の決まり (入り口・アプリ・ドメイン・adapter、依存の向き) は土台の ADR 0003〜0005 と `internal/archtest` に従う。ここに書くのは、yugao に固有の分け方だけ。土台の層の表にない新しいパッケージの層は、`internal/ghsync` = adapter、`internal/readmodel` = 共有の型、`internal/ui/format`・`internal/mdrender` = 入り口の共通 (入り口だけが import する)。archtest の表に足すのは実装のとき。

## 一覧

| コンテキスト | 何を決めるか | パッケージ (予定) | 段階 |
|---|---|---|---|
| **ローカルレビュー** (中心) | 変更・スレッド・コメント・下書き・番とラウンド・解決と対応済み・指摘と修正コミット | 決まり: `internal/domain/review` / ユースケース: `internal/app` (`Review`) / 表: `internal/store/review*.go` | 1 |
| **コードの位置** (中心) | 位置の形 (path・side・行・コミット)、差分の中の行か、head が変わったときの当て直しと outdated | `internal/domain/anchor` (外部依存なし) | 1 |
| **書き手** | 書き手の種類、入り口ごとの決め方、書き手ごとにできる操作 | `internal/domain/actor` | 1 |
| **送り出し** (中心) | GitHub への操作の種類、承認と指紋、状態の移り方、再送してよいか、照合、印 | 決まり: `internal/domain/outbox` / 表: `internal/store/outbox*.go` / 送る: `internal/ghsync` | 1 (PR の作成)、2・3 で操作を足す |
| **git 連携** (腐敗防止層) | git CLI の呼び出し、差分の解析、コミットと trailer の読み取り、ref の取得、fast-forward の push | `internal/gitrepo` | 1 |
| **GitHub 連携** (腐敗防止層) | GraphQL のクエリと mutation、トークン (`gh` から借りる)、上限、エラーの見分け、GitHub の JSON の型 | `internal/github` (型は `internal/github/model`) | 1 |
| **PR の同期** | PR・レビュー・スレッドの取り込み、GitHub のスレッドとローカルのスレッドの対応、取り込みの頻度 | `internal/ghsync` | 2 |
| **ローカルの保存** | リポジトリごとの SQLite (`<git の共通ディレクトリ>/yugao/`、ADR 0106)、置き場所の確かめ (権限・シンボリックリンク)、開き方・移行・排他、読み取りモデルへの写し。横断の画面のための、読むだけで開く口 (`OpenReadOnly`) と、既にある store を作らず移さずに開く口 (`OpenExisting`)、見せた版からだけ移す口 (`OpenMigrateFrom`) (ADR 0111) | `internal/store` (表示用の型は `internal/readmodel`)、登録と直下の探し方は `internal/workspace` | 1 |
| **エージェント向け** | MCP の道具、CLI の JSON、待ち受け、信用できない内容の示し方 | `internal/mcpserver`, `internal/cli` | 1 |
| **表示** (入り口) | TUI の画面とキー、差分の描き方、Markdown の整形とプレビュー、利用者への知らせ方 | `internal/tui` (入り口の共通: 日本語の表示名は `internal/ui/format`、Markdown は `internal/mdrender`) | 1 |
| 組み立て | store・gitrepo・github のクライアントを作って入り口に渡す | `internal/wire` | 1 |
| 共通の道具 | 端末の制御文字の除去、設定の置き場所 (XDG。store には使わない)、設定 | `internal/termsafe` (asagao から持ってくる), `internal/xdg`, `internal/config` | 1 |
| 表示の言語 | 日本語と英語の文言の組 (`New`・`NewN`)、組から作るエラー (`Errorf`・`Message`)、言語の決め方 (`YUGAO_LANG` → `[ui] language` → ロケール)。どの層からも使う (ドメインの層、標準ライブラリだけ) | `internal/i18n` (asagao から写す。決めるのは `cmd/yugao` の `decideLang` だけ) | #46 |

「中心」と書いた 3 つ (ローカルレビュー、コードの位置、送り出し) が、yugao がほかの PR レビューの道具と違うところ (ローカルでエージェントと往復し、承認したものだけを送る) で、設計の手間をかける場所。

## 関係の図

```
  ┌──────────────────────────── 表示・エージェント向け (入り口) ────────────────────────────┐
  │   TUI (tui)                 CLI (cli)                 MCP サーバー (mcpserver)   [Web UI] │
  │   書き手 = user:tui          書き手 = agent:cli         書き手 = agent:mcp:<名前>          │
  └────┬──────────────────────────┬─────────────────────────┬──────────────────────────────┘
       │ 書き込み: app のユースケース (書き手を引数で渡す) / 読み取り: app.Query → readmodel
       ▼
  ┌──────────────── ローカルレビュー (app + domain/review) ────────────────┐
  │ 変更・スレッド・コメント・番・指摘と修正コミット                         │
  │   ├─ コードの位置 (domain/anchor): 当て直し・outdated   ← 共有の核     │
  │   └─ 書き手 (domain/actor): できる操作の表                             │
  └──────┬─────────────────────┬──────────────────────────┬──────────────┘
         │ ReviewStore ポート    │ Git ポート                │ 承認 (TUI からだけ)
         ▼                     ▼                          ▼
  ┌─ ローカルの保存 ─┐   ┌─ git 連携 (gitrepo) ─┐    ┌──── 送り出し (domain/outbox) ────┐
  │ store (SQLite)   │◀─▶│ 差分・コミット・push  │    │ 承認と指紋・状態・照合・印         │
  │ review_* と      │同じ└──────────┬──────────┘    └──────────────┬────────────────────┘
  │ outbox は同じ     │ファイル       │ git CLI                       │ Sender ポート
  │ ファイル          │              ▼                               ▼
  └──────────────────┘          手元の git               ┌─ PR の同期 / 送る (ghsync) ─┐
                                                          └──────────────┬──────────────┘
                                                                         │ 腐敗防止層
                                                                         ▼
                                                          ┌─ GitHub 連携 (github) ─┐──▶ GitHub
                                                          └────────────────────────┘
```

## 関係ごとの説明

### 入り口 → ローカルレビュー: 顧客/供給者

- 入り口 (`tui`・`cli`・`mcpserver`) は `internal/store`・`internal/gitrepo`・`internal/github` を import しない。書き込みは `internal/app` のユースケースを呼び、読み取りは `app.Query` が返す `internal/readmodel` の型を使う。将来の Web UI も同じ口を使う。
- 書き手は入り口が決めてユースケースに渡す (`actor.Actor`)。ユースケースは書き手の種類で、できる操作を確かめる (`actor.Can`)。承認・解決・送り出しは `user:tui` だけ ([ADR 0101](adr/0101-actor-by-entry-point.md))。
- MCP と CLI は同じユースケースを呼び、出す JSON の型も同じにする (MCP の出力の型を CLI の `--json` でも使う)。

### ローカルレビュー ⇔ コードの位置: 共有の核

- スレッドの位置は `anchor.Anchor` の値で、ローカルレビューの表に一緒に書く。当て直しの判断 (`anchor.Map`) は外部依存のない関数で、差分の hunk (行の範囲の対応) を引数で受ける。git を呼ぶのは app で、gitrepo が解析した hunk を渡す。
- 位置の意味は GitHub の review comment と同じにしてある (`path`・`side`・`line`・`start_line`・`commit_id`)。第 3 段階で GitHub に送るときに翻訳が要らない ([ADR 0105](adr/0105-anchor-and-outdated.md))。

### ローカルレビュー ⇔ 送り出し・ローカルの保存: 同じファイル

- レビューの表 (`review_*`) と送り出しの表 (`outbox`) は同じ SQLite のファイルにある。「承認を記録する」と「送り出しに積む」、「送れた」と「変更に PR を結び付ける」は 1 つのトランザクションで行う。
- 送り出しの判断 (承認の指紋が合うか、再送してよいか、照合の結果の扱い) は `internal/domain/outbox` に置き、store と ghsync の両方が使う。

### ローカルレビュー → git 連携: 腐敗防止層

- git CLI の出力 (unified diff・`git log` の trailer・`git rev-parse`) は `internal/gitrepo` で型 (`gitrepo.FileDiff`・`Hunk`・`Commit`) に読み替える。app は git の出力の形を知らない。
- git の呼び出しは、引数の配列で行い (シェルを通さない)、ref とパスは `--` の後ろに置き、差分は `--no-ext-diff --no-textconv` で作る。他者の PR はチェックアウトせず、`refs/yugao/pr/<番号>` に取ってオブジェクトから読む (第 3 段階)。
- push は `git push` を使い、ユーザーの git の認証を使う。既定は fast-forward だけ ([ADR 0102](adr/0102-one-fix-one-commit.md))。

### 送り出し → GitHub 連携: 腐敗防止層

- GitHub の JSON は `internal/github/model` の型に読み替える。GraphQL だけを使い、クエリは固定の文字列、値は変数で渡す (asagao の `internal/github` の作りを持ってくる)。
- トークンは `gh auth token` から借りて保存しない。リダイレクトを拒み、応答の大きさに上限を置く ([ADR 0103](adr/0103-github-api.md))。
- 送れたか分からないときの見分け (届いていない / 断られた / 分からない) は `internal/github` のエラーの型で返し、照合は `internal/ghsync` が行う。

### PR の同期 → ローカルレビュー (第 2 段階)

- GitHub のスレッド・コメントは、ローカルのスレッドに写して取り込む (`Thread.Origin = github`、GitHub の node id を持つ)。書き手は `github:<login>` で、本文は信用できない入力の印 (`External`) を付ける。
- GitHub が持ち主のもの (他者のコメント、スレッドの解決の状態) は、取り込みで GitHub の値に合わせる。ローカルの下書き (返信・修正コミットの結び付け) は取り込みで消さない。

## 翻訳する場所のまとめ

| 境界 | 翻訳する場所 |
|---|---|
| git の出力 ⇔ 差分・コミットの型 | `internal/gitrepo` |
| 差分の hunk ⇔ 位置の当て直し | `internal/domain/anchor` (`Map`) |
| GitHub の JSON ⇔ 内側の型 | `internal/github` (型は `internal/github/model`) |
| GitHub のエラー ⇔ 送り出しの結果 | `internal/github` (エラーの型)、`internal/ghsync` (結果の記録) |
| GitHub のスレッド ⇔ ローカルのスレッド | `internal/ghsync` (第 2 段階) |
| 入り口 ⇔ 書き手 | 入り口 (TUI は `user:tui`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>`) |
| 表の行 ⇔ 表示の型 | `internal/store` (表示用の型は `internal/readmodel`) |
| 操作・状態 ⇔ 日本語の表示名 | `internal/ui/format` |

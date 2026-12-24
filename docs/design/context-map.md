# コンテキストマップ

yugao を、言葉と決まりがまとまる単位 (境界づけられたコンテキスト) に分け、その間の関係と、翻訳する場所 (腐敗防止層) を書く。仕様 (`openspec/specs/`) はこの単位に合わせて分ける。言葉は [用語集](glossary.md)、1 つのトランザクションで守る決まりは [集約と不変条件](aggregates.md) にある。

層の決まり (入り口・アプリ・ドメイン・adapter、依存の向き) は土台の ADR 0003〜0005 に従い、パッケージごとの層の表の原本は `internal/archtest/rules_test.go` にある。ここに書くのは、yugao に固有の分け方だけ。2026-12-11 の main に合わせた。リファクタリングで、どのコンテキスト・腐敗防止層の単位で分けるかは [ADR 0006](adr/0006-refactoring-with-aggregates-and-acl.md) にある。

## 一覧

| コンテキスト | 何を決めるか | パッケージ | 段階 |
|---|---|---|---|
| **ローカルレビュー** (中心) | 変更 (自分の・他者の PR)・スレッド・コメント・下書き・番とラウンド・解決と対応済み・指摘と修正コミット・返信の下書き | 決まり: `internal/domain/review` / ユースケース: `internal/app` (`Review`・`Sync`・`FastForward` と theirs.go・reply.go・addressed.go) / 表: `internal/store` (review.go・reply.go・fixlink.go) | 1〜3 |
| **コードの位置** (中心) | 位置の形 (path・side・行・コミット)、差分の中の行か、head が変わったときの当て直しと outdated | `internal/domain/anchor` (外部依存なし) | 1 |
| **書き手** | 書き手の種類 (`user:tui`・`user:web`・`agent:cli`・`agent:mcp:<名前>`・`github:<login>`)、書き手ごとにできる操作 (`actor.Check`)、自分の PR だけの操作 (`MineOnly`) | `internal/domain/actor` | 1、`user:web` は ADR 0112 |
| **送り出し** (中心) | GitHub への操作の種類、承認の種類と指紋、状態の移り方、再送してよいか、照合、印、承認の署名と取り消し | 決まり: `internal/domain/outbox` / ユースケース: `internal/app` (`Publish` と publish.go・respond*.go・review_send.go・merge.go・reviewers.go・webapprove.go) / 表: `internal/store/outbox.go` / 送る: `internal/ghsync` (`Sender`) / 鍵: `internal/approvalkey` | 1 (PR の作成)、2 (返信・解決・依頼・merge)、3 (レビューの提出) |
| **PR の同期** | PR・レビュー・スレッドの取り込み、GitHub のスレッドとローカルのスレッドの対応、取り込みの頻度と休み、PR の結び付きの署名 | 決まり: `internal/domain/review` (github.go) / ユースケース: `app.Sync` (sync.go) / 読む: `internal/ghsync` (`Importer`) | 2 |
| **横断** | 登録したリポジトリの一覧 (並べ方の型は `review/board.go`・`others.go`)、各リポジトリの store を読むだけで開く・確かめた移行、ほかの人の PR の一覧 (メモリだけ)、PR 予定の worktree | ユースケース: `app.Cross` (cross.go・planned.go・status*.go) / 登録: `internal/workspace` / ghq: `internal/ghq` / store の口: `store.OpenReadOnly`・`OpenExisting`・`OpenMigrateFrom` | ADR 0111・0113 |
| **Web の承認** | 本人確認 (WebAuthn) つきの承認、鍵の登録、challenge | 入り口: `internal/webui` / 確かめ: `internal/webauthn` (共有の型、標準ライブラリだけ) / ユースケース: `app` の web*.go / 鍵の一覧: `internal/approvalkey` (webcreds.go) | ADR 0112 |
| **git 連携** (腐敗防止層) | git CLI の呼び出し、差分の解析、コミットと trailer の読み取り、ref の取得、fast-forward の push、他者の PR と早送りの fetch | `internal/gitrepo` | 1 |
| **GitHub 連携** (腐敗防止層) | GraphQL のクエリと mutation、トークン (`gh` から借りる)、上限、エラーの見分け、GitHub の JSON の型 | `internal/github` (型はパッケージの各ファイル。`model` のサブパッケージはない) と、内側の型への翻訳の `internal/ghsync` | 1 |
| **ホストのファイル** (腐敗防止層) | 登録 (`repos.toml`・`folders.toml`)、承認の鍵と取り消し、Web の鍵、GitHub の読みの回数、設定 (`config.toml`)、共有フォルダ、ファイルのロック | `internal/workspace`・`internal/approvalkey`・`internal/config`・`internal/privfile`・`internal/filelock` | — |
| **外のコマンド** (腐敗防止層) | エージェントへの質問 (`[agent]` のコマンドか共有フォルダ)、`ghq root`、ブラウザ | `internal/agentask`・`internal/ghq`・`internal/browser` | — |
| **ローカルの保存** | リポジトリごとの SQLite (`<git の共通ディレクトリ>/yugao/`、ADR 0106)、置き場所の確かめ、開き方・移行・排他、送り出しのロック、読み取りモデルへの写し | `internal/store` (表示用の型は `internal/readmodel`) | 1 |
| **エージェント向け** (入り口) | MCP の道具、CLI の JSON、待ち受け、信用できない内容の示し方 | `internal/mcpserver`, `internal/cli` | 1 |
| **表示** (入り口) | TUI の画面とキー、差分の描き方、Markdown の整形とプレビュー、利用者への知らせ方 | `internal/tui` (入り口の共通: `internal/mdrender`) | 1 |
| 組み立て | store・gitrepo・ghsync・approvalkey・workspace・時計を作って入り口に渡す | `internal/wire` | 1 |
| 共通の道具 | 端末の制御文字の除去、設定の置き場所 (XDG。store には使わない) | `internal/termsafe`, `internal/xdg` | 1 |
| 表示の言語 | 日本語と英語の文言の組 (`New`・`NewN`)、組から作るエラー (`Errorf`・`Message`)、言語の決め方。どの層からも使う (ドメインの層、標準ライブラリだけ)。操作・状態の表示名も、各パッケージの text.go の組で持つ | `internal/i18n` (決めるのは `cmd/yugao` の `decideLang` だけ) | #46 |

「中心」と書いた 3 つ (ローカルレビュー、コードの位置、送り出し) が、yugao がほかの PR レビューの道具と違うところ (ローカルでエージェントと往復し、承認したものだけを送る) で、設計の手間をかける場所。集約はこの 3 つの中にだけある ([集約と不変条件](aggregates.md))。横断と Web の承認は集約を持たず、ローカルレビューと送り出しのユースケースを別の入り口・別の範囲から使うコンテキスト。

## 関係の図

```
  ┌──────────────────────────────── 入り口 ─────────────────────────────────────────────┐
  │ TUI (tui)          Web の承認 (webui)    CLI (cli)            MCP サーバー (mcpserver) │
  │ user:tui           user:web (承認だけ)    agent:cli            agent:mcp:<名前>          │
  └───┬────────────────────┬──────────────────┬──────────────────────┬──────────────────┘
      │ 書き込み: app のユースケース (書き手を引数で渡す) / 読み取り: app.Query など → readmodel
      ▼
  ┌──────────── ローカルレビュー・PR の同期・送り出し・横断 (app + domain) ──────────────┐
  │ domain/review: 変更・スレッド・番・PR の写し      domain/outbox: 承認・操作・指紋・印    │
  │   ├─ コードの位置 (domain/anchor)  ← 共有の核                                          │
  │   └─ 書き手 (domain/actor): できる操作の表                                              │
  └──┬────────────┬──────────────┬─────────────────┬──────────────┬───────────────────┘
     │ Store/Tx    │ Git ほか      │ Remote・PRReader │ Signer ほか   │ Registry・Peeker ほか
     ▼             ▼              ▼                  ▼              ▼
  ┌ store ──┐ ┌ gitrepo ─┐   ┌ ghsync ───────┐  ┌ approvalkey ┐ ┌ workspace / ghq ┐
  │ SQLite  │ │ git CLI  │◀──│ 送る・読む・   │  │ 鍵・取り消し │ │ repos.toml・     │
  │ review_*│ └──────────┘   │ 照合・翻訳     │  │ ・回数       │ │ folders.toml    │
  │ +outbox │                └──────┬────────┘  └─────────────┘ └─────────────────┘
  └─────────┘                       │ 腐敗防止層
                                    ▼
                           ┌ GitHub 連携 (github) ┐──▶ GitHub
                           └──────────────────────┘
```

ポート (interface) はすべて `internal/app` で、使う側として定義する (ADR 0005)。例外は `agentask.Asker` で、TUI (入り口) が直接持ち、エージェントへの質問のユースケース (`app/ask.go`) は質問の文章を組み立てるだけ。逆向きに、入り口の `internal/webui` が app のポート `app.WebRegistrar` (TUI の `W` の鍵の登録) を実装する。

adapter は app を import できない (archtest) ので、adapter の型・エラーから app の型・エラーへの最後の写しは `internal/wire` の小さな型が持つ: `wire.go` の `linkVerifier`・`agentCounter`・`keyAdapter`・`storeAdapter`、`status_reviews.go` の `othersGate`・`registryGate`、`cross.go` の `registryAdapter`・`registryPeeker`・`othersReader`・`syncers` など、`approval.go` の `readOnly`。例: `approvalkey.ErrNoKey` → `app.ErrNoKey`、`store.ErrSendLocked` → `app.ErrSendBusy`、承認の鍵がないときの `keyAdapter.Verify` は偽 (= 送らない)。これも腐敗防止層の一部で、安全に関わる写し (鍵がないときの扱い) を含む。

## 関係ごとの説明

### 入り口 → ローカルレビュー: 顧客/供給者

- 入り口 (`tui`・`webui`・`cli`・`mcpserver`) は `internal/store`・`internal/gitrepo`・`internal/github` を import しない。書き込みは `internal/app` のユースケースを呼び、読み取りは app が返す `internal/readmodel` の型を使う。
- 書き手は入り口が決めてユースケースに渡す (`actor.Actor`)。ユースケースは `actor.Check` で、できる操作を確かめる。承認は `user:tui` と本人確認つきの `user:web`、解決・送り出しの再試行と捨てるは `user:tui` だけ ([ADR 0101](adr/0101-actor-by-entry-point.md)・[0112](adr/0112-web-approval-with-user-verification.md))。`user:web` を名乗れるのは `internal/webui`、`user:tui` は `internal/tui` だけ (archtest)。
- MCP と CLI は同じユースケースを呼び、出す JSON の型も同じにする (MCP の出力の型を CLI の `--json` でも使う)。
- 今の形の注意: `wire.Services` は MCP にも `*app.Review`・`*app.Sync` を丸ごと渡し、エージェントが承認の系のメソッドを呼ばないことは archtest の名前の決まりで見ている。入り口ごとの面を型にするのは ADR 0006 の段 4。

### ローカルレビュー ⇔ コードの位置: 共有の核

- スレッドの位置は `anchor.Anchor` の値で、ローカルレビューの表に一緒に書く。当て直しの判断 (`anchor.Map`) は外部依存のない関数で、差分の hunk (行の範囲の対応) を引数で受ける。git を呼ぶのは app で、gitrepo が解析した hunk を渡す。
- 位置の意味は GitHub の review comment と同じにしてある (`path`・`side`・`line`・`start_line`・`commit_id`)。GitHub に送るときに翻訳が要らない ([ADR 0105](adr/0105-anchor-and-outdated.md))。

### ローカルレビュー ⇔ 送り出し・ローカルの保存: 同じファイル

- レビューの表 (`changes`・`threads`・`comments`・`gh_replies` など) と送り出しの表 (`outbox`・`web_approvals`) は同じ SQLite のファイルにある。「承認を記録する」と「送り出しに積む」、「送れた」と「変更に PR を結び付ける・スレッドを解決にする」は 1 つのトランザクションで行う。
- 送り出しの判断 (承認の指紋が合うか、再送してよいか、照合の結果の扱い) は `internal/domain/outbox` に置き、app と ghsync が使う。

### ローカルレビュー → git 連携: 腐敗防止層

- git CLI の出力 (unified diff・`git log` の trailer・`git rev-parse`) は `internal/gitrepo` で型に読み替える。app は git の出力の形を知らない。app の git のポートは `Git` (app.go) と、用途ごとの `PublishGit`・`FFGit`・`TheirsGit`。
- git の呼び出しは、引数の配列で行い (シェルを通さない)、ref とパスは `--` の後ろに置き、差分は `--no-ext-diff --no-textconv` で作る。他者の PR はチェックアウトせず、`refs/yugao/pr/<番号>` に取ってオブジェクトから読む。他者の PR と早送りの fetch は、リポジトリの外の一時の bare リポジトリで、フックと中の設定を使わずに行う ([ADR 0110](adr/0110-fast-forward-without-repo-commands.md))。
- push は `git push` を使い、ユーザーの git の認証を使う。既定は fast-forward だけ ([ADR 0102](adr/0102-one-fix-one-commit.md))。push は送り出しの一部なので、ghsync の `Sender` が gitrepo を通して行う。

### 送り出し・PR の同期 → GitHub 連携: 腐敗防止層

- 翻訳は 2 段。`internal/github` が GraphQL の JSON を github パッケージの型 (`PullRequest`・`ReviewThread` など) に読み、`internal/ghsync` がそれを内側の型 (`review.PRRead`・`review.OpenPR`・`outbox.Report`・`outbox.Lookup`) に写す。app は github の型を知らない。adapter で `github` と `gitrepo` を両方 import してよいのは ghsync だけ。
- app のポート: 送る側は `RemoteSender` (publish.go。`RespondRemote`・`ReviewRemote`・`MergeRemote`・`EditRemote` を埋め込む。持てるのは app の `sender` だけ、#338)、読む側は `RemoteReader` (publish.go。確認の画面と、送る前の確かめが読む。`ReviewerRemote` を埋め込む)・`PRReader` (sync.go)・`TheirsReader`・`OthersPRs`・`StatusReviewsReader`・`FFRemote`。
- GraphQL だけを使い、クエリは固定の文字列、値は変数で渡す。トークンは `gh auth token` から借りて保存しない。リダイレクトを拒み、応答の大きさに上限を置く ([ADR 0103](adr/0103-github-api.md))。
- 送れたか分からないときの見分け (届いていない / 断られた / 分からない) は `internal/github` のエラーの型で返し、ghsync が `outbox.Report` に写す。照合の判断は `internal/domain/outbox`、照合のための検索は ghsync。

### PR の同期 → ローカルレビュー

- GitHub のスレッド・コメントは、ローカルのスレッドに写して取り込む (`Thread.Origin = github`、GitHub の node id を持つ)。書き手は `github:<login>` で、本文は信用できない入力の印 (`External`) を付ける。
- GitHub が持ち主のもの (他者のコメント、スレッドの解決の状態) は、取り込みで GitHub の値に合わせる。ローカルの下書き (返信・修正コミットの結び付け) は取り込みで消さない ([ADR 0108](adr/0108-pr-sync-ownership.md))。

### 横断 → ローカルの保存・ホストのファイル

- 登録は `internal/workspace` が読み書きし、app は `Registry`・`PlannedRegistry`・`RepoRegistry` のポートで受ける。登録したリポジトリの store は `Peeker` (読むだけ) と `Syncers` (自分の PR の取り込みだけ書く) のポートで開く。横断の画面は GitHub に書かない ([ADR 0111](adr/0111-cross-repo-view.md)・[0113](adr/0113-global-registry-and-bare-worktrees.md))。
- 登録の読み書きは workspace の 1 つの interface `Book` (`book.go`: Load・Lookup・Scan・Add・Remove・Worktrees・SetWorktrees) を通す。実装 `CachedBook` は repos.toml (無い間は folders.toml を読むだけ。初めて書くときにロックの中で移す) を読み、設定のフォルダ・repos.toml・folders.toml の `Lstat` の印が変わらない間は読んだものを使い回す。`Registry` は `app.Registration` などの app の型を返し、`Syncers.Open` は `*app.Sync` を返すので、wire には app の型への写し (`internal/wire/cross.go` の `registryAdapter`・`registryPeeker`・`registrySyncers` の 1 組) だけを残す (見直しの報告の C11、#146)。作業ツリーの持ち主の確かめは git を動かすので `gitrepo.OwnTree` (`owntree.go`) にあり、wire の `checkOwnTree` はそれを `ErrForeignGitDir` にするだけ。

### Web の承認 → 送り出し

- Web の承認は、WebAuthn の確かめが成功したときだけ作れる証を受けて、送り出しの承認を作る。送る前の承認の鍵の確かめは TUI の承認と同じ。WebAuthn の確かめは `internal/webauthn` (共有の型の層、標準ライブラリだけ) で、challenge の新しさと sign count の保存は app と approvalkey ([ADR 0112](adr/0112-web-approval-with-user-verification.md))。

## 翻訳する場所のまとめ (腐敗防止層の一覧)

ポートは主なものだけを書く。全部は `grep -n 'interface {' internal/app/*.go` で見る (ほかに `HeadsPeeker`・`StatusPlannedReader`・`OthersReady`・`StatusRepos`・`ApprovalStore`・`DataVersioner`・`SendLock` など)。

| 境界 | 翻訳する場所 | app のポート |
|---|---|---|
| git の出力 ⇔ 差分・コミットの型 | `internal/gitrepo` | `Git`・`PublishGit`・`FFGit`・`TheirsGit`・`WorktreeFinder` |
| 差分の hunk ⇔ 位置の当て直し | `internal/domain/anchor` (`Map`) | (domain の関数) |
| GitHub の JSON ⇔ github の型 | `internal/github` | — (app は使わない) |
| github の型 ⇔ review・outbox の型、GitHub のエラー ⇔ 送り出しの結果 | `internal/ghsync` | `RemoteReader`・`RemoteSender`・`PRReader`・`TheirsReader`・`OthersPRs`・`StatusReviewsReader`・`FFRemote` |
| GitHub のスレッド ⇔ ローカルのスレッド | `app.Sync` の反映 (`apply`) と `internal/domain/review` (github.go) | — |
| repos.toml・folders.toml ⇔ 登録の型 | `internal/workspace` (と、今は `internal/wire/cross.go` の adapter) | `Registry`・`PlannedRegistry`・`RepoRegistry` |
| 鍵のファイル ⇔ 署名・取り消し・回数 | `internal/approvalkey` | `Signer`・`LinkVerifier`・`LinkSigner`・`TheirsSigner`・`WebCredentials`・`AgentSyncCounter`・`OthersGate` |
| adapter の型・エラー ⇔ app の型・エラー | `internal/wire` (`keyAdapter`・`storeAdapter`・`linkVerifier`・`agentCounter`・`othersGate`・`registryAdapter`・`syncers` など) | (上のポートの実装) |
| WebAuthn の応答 ⇔ 確かめた証 | `internal/webauthn` | (共有の型の関数) |
| エージェントのコマンドの出力 ⇔ 答え | `internal/agentask` | `agentask.Asker` (TUI が持つ) |
| 入り口 ⇔ 書き手 | 入り口 (TUI は `user:tui`、Web は `user:web`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>`) | — |
| 表の行 ⇔ 表示の型 | `internal/store` と app (表示用の型は `internal/readmodel`) | `Store`・`ReadTx`・`Tx` ほか |
| 操作・状態 ⇔ 表示名 | 各パッケージの text.go (`internal/i18n` の組) と `internal/readmodel` | — |

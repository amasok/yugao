# yugao の設計

DDD の考え方で、ドメイン・アプリケーション層・リポジトリ・外部依存の境界を決めておくための文書。ここに書くのは**構成** (どこに置くか、何に依存するか)。**振る舞い** (何をするか) は OpenSpec の仕様 `openspec/specs/` と、変更の提案 `openspec/changes/` にある。要件は [docs/requirements.md](../requirements.md) にある。

## 読む順番

1. [用語集](glossary.md) — コード・仕様・Issue で使う言葉
2. [コンテキストマップ](context-map.md) — まとまりの境界と、翻訳する場所
3. [集約と不変条件](aggregates.md) — 1 つのトランザクションで守る決まり
4. [段階の計画](stages.md) — 第 1〜3 段階 (ローカルの自己レビュー / 受けたレビューへの対応と merge / 他者の PR のレビュー) と、段階ごとの Issue の範囲
5. [依存の向きを守らせる方法](dependency-rules.md) — go list を使うテスト (`internal/archtest`)
6. [TUI の画面は view の値](tui-views.md) — 画面の値 (`internal/tui/view.go`) の形と、画面の印の interface (#153)
7. [端末に出す文字列の型](termsafe-text.md) — `termsafe.Text` の決まり、Text にする所の分け方と段 (#155)
8. [Chrome の拡張: リリースの前に人が確かめる一覧](chrome-release-check.md) — 毎日の確認では見られないログイン中の画面
9. [ADR](adr/) — 判断ごとの記録。0001〜 は開発の道具と構成の決まり、0100〜 は機能の設計の決まり

| ADR | 判断 |
|---|---|
| [0001](adr/0001-record-design-decisions.md) | 設計の判断は docs/design/adr に 1 件 1 ファイルで残す |
| [0002](adr/0002-openspec-tooling.md) | 仕様は OpenSpec 1.15.0 で書き、package.json と lock で版を固定し、CI で --strict で確かめる |
| [0003](adr/0003-layers-and-dependency-direction.md) | 入り口・アプリ・ドメイン・adapter の 4 層にし、依存の向きは go list のテストで守る |
| [0004](adr/0004-external-libraries-in-adapters.md) | 外部ライブラリは adapter と入り口と組み立てにだけ置き、ドメインとアプリは標準ライブラリだけにする |
| [0005](adr/0005-application-use-cases.md) | 入り口は app のユースケースを通して書き込み・読み取りをし、ユースケースは app で定義したポートで adapter を受ける |
| [0006](adr/0006-refactoring-with-aggregates-and-acl.md) | リファクタリングは集約と腐敗防止層の単位で分け、新しい層や仕組みは足さない |
| [0100](adr/0100-local-first-approval-gate.md) | レビューはローカルで行い、GitHub への書き込みはユーザーの承認のあと送り出し (outbox) からだけ行う |
| [0101](adr/0101-actor-by-entry-point.md) | 書き手は入り口が決め (TUI は user:tui、CLI は agent:cli、MCP は agent:mcp:<名前>)、承認・解決・送り出しはユーザー (TUI) だけができる |
| [0102](adr/0102-one-fix-one-commit.md) | 1 指摘 1 コミットは、修正を積んで trailer (Yugao-Thread:) で結び、公開した履歴は書き換えない (force push しない) |
| [0103](adr/0103-github-api.md) | GitHub には GraphQL だけで届き、差分は手元の git で作り、pending review は送り方で選んだときだけ使う |
| [0104](adr/0104-agent-interface.md) | エージェントとは番の受け渡しで往復し、MCP と CLI に同じ道具を同じ形で出す |
| [0105](adr/0105-anchor-and-outdated.md) | コードの位置は GitHub の review comment と同じ形にし、head が変わったら行を写して outdated を決める |
| [0106](adr/0106-local-store.md) | レビューのデータはリポジトリごとに、git の共通ディレクトリの下の SQLite に置く |
| [0107](adr/0107-markdown-preview-anchor.md) | Markdown のファイルのプレビューではブロックの単位でコメントし、元の行の範囲に写す |
| [0108](adr/0108-pr-sync-ownership.md) | 受けたレビューは読むだけで取り込み、GitHub が持ち主のものとローカルのものを分ける (提案) |
| [0109](adr/0109-respond-and-merge-outbox.md) | 返信・解決・再依頼・merge も送り出しの操作で送り、承認の種類を足す (提案) |
| [0110](adr/0110-fast-forward-without-repo-commands.md) | GitHub にだけあるコミットは yugao が早送りで取り込み、リポジトリの中の設定のコマンドを動かさない (提案) |
| [0111](adr/0111-cross-repo-view.md) | 横断の画面は、ホストに登録したリポジトリの store を読んで一覧にし、書くのは自分の PR の取り込みと確かめた移行だけ |
| [0112](adr/0112-web-approval-with-user-verification.md) | 人の入口に、本人確認 (WebAuthn) つきの手元の Web の承認 (`user:web`) を足す |
| [0113](adr/0113-global-registry-and-bare-worktrees.md) | 横断の画面を全体の登録 (`repos.toml`) に広げ、bare の形と worktree を扱う |
| [0120](adr/0120-chrome-extension-entry.md) | Chrome の拡張を、聞くだけの入り口 (`user:chrome`) として Native Messaging でつなぐ |
| [0121](adr/0121-agent-withdraws-stale-line-drafts.md) | 見直しの中でだけ、エージェントが自分の古い行の案を取り下げられる |
| [0122](adr/0122-suggest-withdrawing-accepted-drafts.md) | 受け入れた案には、エージェントは取り下げの提案だけを付けられる |
| [0123](adr/0123-no-sleep-in-tests.md) | テストは固定の時間を待たない (`sleep` を使ってよい所) |

## 仕様 (OpenSpec)

仕様は `openspec/specs/<名前>/spec.md` に、変更の提案は `openspec/changes/<名前>/` に置く。一覧は `npm run spec:list` で見る。

### 使い方

```sh
npm ci --ignore-scripts      # 初めてのとき (Node.js 20.19 以上)
npm run spec:validate        # openspec validate --all --strict
npm run spec:list            # 仕様の一覧
```

- 仕様は日本語で書く。要件の本文には `(MUST)` か `(SHALL)` を入れる (`--strict` が英語のキーワードを探すため)。
- 要件ごとに `根拠:` の行で、コードとテストの場所を書く。確かめられないことは、要件にせず「未確認」の節に書く。
- 振る舞いを変える PR は、`openspec/changes/<名前>/` に変更の提案 (`proposal.md`・`design.md`・`tasks.md` と、仕様の差分) を置く。ユーザーが承認したら、リーダーが `APPROVED` を置く (CLAUDE.md の「機能は、設計を承認してから実装する」)。
- 実装を取り込む前に、変更をアーカイブして (`openspec archive <名前>`) `openspec/specs/` に反映する。

## レビューの決まり

- レビュー役とテスト担当には、Issue と一緒に、関係する仕様を渡す。
- 振る舞いを変える PR は、仕様も直す。構成だけを移す PR は、`git diff main -- openspec/specs` が空であること。
- 構成を変える PR は、関係する ADR を説明に書く。ADR と違う形にするときは、先に ADR を足す。

# ADR 0002: 仕様は OpenSpec 1.15.0 で書き、package.json と lock で版を固定し、CI で --strict で確かめる

- 状態: 採用
- 日付: 2026-12-04

## 背景

yugao は、機能ごとに振る舞いを OpenSpec の仕様 (要件と場面、WHEN / THEN) に書き、ユーザーが承認してから実装する。OpenSpec は Node.js の CLI (`@fission-ai/openspec`) で、開発でだけ使う。アプリ (Go のバイナリ) には入れない。

兄弟のリポジトリ asagao で、同じ道具を 1.15.0 に固定して使っている。そこで確かめられていること:

- `openspec init --tools none` が作るのは `openspec/config.yaml`、`openspec/specs/`、`openspec/changes/archive/` だけ。
- 仕様の形: `## Purpose` (50 文字以上。短いと警告)、`## Requirements`、`### Requirement: <名前>`、`#### Scenario: <名前>` と `- **WHEN**` / `- **THEN**` / `- **AND**`。
- 要件の本文に英語の `SHALL` か `MUST` がないと警告になる。`--strict` では警告も失敗になる。日本語の本文でも `(MUST)` と書けば通る。
- 要件の本文は 500 文字を超えると警告になる。
- 使用状況の送信 (telemetry) は既定で有効。`OPENSPEC_TELEMETRY=0` で止まり、CI では自動で止まる。

## 決めたこと

1. **版は 1.15.0 に固定する。** npm の公開直後の版は、乗っ取りなどの問題が見つかる前に入ってしまうおそれがある。公開から 2 週間以上たった版を選ぶ。上げるときは、別の PR で `npm install -D -E @fission-ai/openspec@<版>` を実行し、`npm run spec:validate` が通ることを確かめる。
2. **入れ方は、リポジトリ直下の `package.json` の devDependency と `package-lock.json` にする。** lock ファイルなら、依存も含めて版と integrity (ハッシュ) が固定される。lock は asagao と同じ解決結果にしてある。
   - 実行は `npm run spec:validate` を使う。`npm run` は `node_modules/.bin` にあるものしか使わない。`npx openspec` は、入っていないと npm にある別のパッケージ `openspec` を取りに行くので使わない。
   - `npm ci --ignore-scripts` で入れる。依存のインストール時スクリプトは動かさない。
   - `package.json` の scripts で `OPENSPEC_TELEMETRY=0` を付ける (macOS / Linux のシェルを前提にする)。
   - `node_modules/` は `.gitignore` に入れる。`go.mod` には何も足さない。
3. **AI 向けの設定は作らない (`--tools none`)。** このリポジトリには役割ごとのエージェントとスキル (`/land` `/issue` `/mutation`) があり、手順が二重になる。
4. **CI で `openspec validate --all --strict` を回す** (`.github/workflows/ci.yml` の `spec` ジョブ。ubuntu だけ。Node 22)。形が崩れた仕様 (場面のない要件、キーワードの抜け) が main に入ると、承認とレビューの基準として使えなくなる。
5. **仕様の書き方の決まり** (`openspec/config.yaml` の `context` にも書く)
   - 日本語で書く。要件の本文の最初の文の終わりに `(MUST)` か `(SHALL)` を付ける。
   - `openspec/specs/` は今の振る舞いの基準 (baseline)。要件ごとに `根拠:` の行で、コードとテストの場所を書く。
   - 確かめられないことは「未確認」と書き、要件にはしない。
   - 仕様は DDD のコンテキストごとに分ける (`docs/design/context-map.md`)。

## 結果

- 開発者は、仕様を直すときだけ Node.js 20.19 以上が要る。Go だけでビルドとテストはできる。
- 版を上げるのは手で行う。Dependabot などで自動にはしない。
- 仕様がまだ 1 つもないとき、`npm run spec:validate` は「No items found to validate.」と出して成功する。

## 選ばなかった案

- **新しいメジャー版 (2.x) を使う**: asagao と道具の版をそろえ、確かめた動きのまま使う。上げるときは両方で考える。
- **`tools/openspec/` の下に package.json を置く**: コマンドが長くなる。openspec はカレントディレクトリの `openspec/` を探すので、ルートに置くほうが素直。
- **単体の実行ファイル**: ダウンロードしたバイナリの版の固定とハッシュの検証を、別に用意する必要がある。lock ファイルなら npm がそれを行う。

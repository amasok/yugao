## MODIFIED Requirements

### Requirement: store を開く前の確かめ
yugao は、store を開く前に、共通ディレクトリ・`yugao/`・`yugao.db` の種類 (シンボリックリンクでないこと)・持ち主 (今の利用者)・権限 (共通ディレクトリは `mode & 0022 == 0`、`yugao/` は `mode & 0077 == 0`) を確かめ、起動した場所が作業ツリーの中かを確かめ、合わなければ開かずに理由を出す (MUST)。bare のリポジトリにつないだ worktree の中は作業ツリーとして開き、store はその共通ディレクトリ (bare のフォルダ。名前は `.git`・`.bare`・`<name>.git` を問わない) の下に置く。bare のリポジトリの中 (作業ツリーなし) では開かない。開いたあとにもう一度確かめ、開く前と同じものでなければ閉じて断る。
根拠: 実装で書く (ADR 0106、ghq-anywhere の design-bare.md 4 章)

#### Scenario: 権限が広い
- **WHEN** `.git/yugao` の権限が 0755 の状態で `yugao` を起動する
- **THEN** 「`.git/yugao` の権限が広すぎます (0700 にしてください)」と出し、開かない

#### Scenario: bare につないだ worktree
- **WHEN** `repo/.git` が bare で、worktree `repo/main` と `repo/feat` のそれぞれで `yugao review list` を動かす
- **THEN** どちらも開き、store は 1 つの `repo/.git/yugao/yugao.db` で、同じ変更が出る

#### Scenario: bare リポジトリ
- **WHEN** bare のリポジトリの中 (作業ツリーなし) で `yugao review list` を動かす
- **THEN** 「bare のリポジトリです。worktree の中で開いてください」と出し、`yugao/` を作らない

#### Scenario: submodule
- **WHEN** submodule のディレクトリで `start_review` を呼ぶ
- **THEN** 変更は `<親>/.git/modules/<名前>/yugao/yugao.db` にでき、親のリポジトリの store には出ない

#### Scenario: store の置き場所がシンボリックリンク
- **WHEN** `.git/yugao` が別のディレクトリへのシンボリックリンクの状態で `yugao` を起動する
- **THEN** 「`.git/yugao` がシンボリックリンクなので開きません」と出し、リンク先に何も書かない

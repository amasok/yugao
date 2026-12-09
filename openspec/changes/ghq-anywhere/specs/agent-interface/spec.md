## MODIFIED Requirements

### Requirement: エージェントがほかの人の PR を読む先は登録したリポジトリだけ
エージェントが始めるときは、読む先の owner/name を、利用者が登録したもの (`repos.toml`、無ければ `folders.toml`。どちらも sandbox が書けない) と照らす。照らすのは、サーバーのリポジトリの共通ディレクトリが、登録のどれかの手元の場所 (ghq の root から組み立てたものか登録の `path`) で見つけた共通ディレクトリと同じファイルかどうかで、bare につないだ worktree では bare のフォルダで比べる。登録がないか、store の `repo_meta`・`.git/config` の名前と違えば、GitHub を読む前に「TUI で始めてください」で断る (MUST、#50)。TUI から利用者が始めるときは、この照らし合わせをしない。
根拠: #50 (store と `.git/config` は sandbox から書ける)、ghq-anywhere の design-cli.md 1 章

#### Scenario: 読む先を書き換えたリポジトリ
- **WHEN** 登録が `octo/hello` のリポジトリで、`repo_meta` か `.git/config` の remote を別のリポジトリに書き換えて、エージェントが `start_review` に `pr` を渡す
- **THEN** GitHub に問い合わせず、何も取ってこずに断る

#### Scenario: 登録していない同じ名前のリポジトリ
- **WHEN** `acme/api` を ghq の下に登録し、別の場所に clone した `acme/api` (登録していない) の中で MCP サーバーを動かして `start_review` に `pr` を渡す
- **THEN** GitHub に問い合わせずに断る

#### Scenario: bare の worktree
- **WHEN** 登録した bare の `acme/infra` (`infra/.git` が bare) の worktree `infra/main` の中で MCP サーバーを動かして `get_status` を `reviews: true` で呼ぶ
- **THEN** `acme/infra` のレビューを頼まれた PR を読み、store は `infra/.git/yugao/yugao.db` を読む

## ADDED Requirements

### Requirement: MCP に登録と取ってくる道具を出さない
MCP サーバーは、全体の登録を読む・書く道具、GitHub の owner のリポジトリを探す道具、`ghq get` で取ってくる道具を持たない (MUST)。`get_status` は今までどおりサーバーのリポジトリだけを読み、登録したほかのリポジトリの名前・場所を返さない。道具の説明に「登録と取ってくるのは利用者が TUI か yugao repos で行います」と書く。
根拠: ADR 0111 (エージェントに、ほかのリポジトリを見せない・利用者のトークンで読む先を広げさせない)、ghq-anywhere の design-cli.md 1 章

#### Scenario: 道具の一覧
- **WHEN** MCP の `tools/list` を呼ぶ
- **THEN** 登録・検索・取ってくる道具はなく、`get_status` の説明に「yugao repos」が出る

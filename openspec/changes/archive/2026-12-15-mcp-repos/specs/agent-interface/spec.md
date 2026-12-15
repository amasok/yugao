## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は stdio の MCP サーバーとして、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page` の 17 の道具を出し、起動のときに `[mcp] repos` が空でなければ `list_repos` を足す (MUST)。出さない道具は「MCP に承認と送り出しの道具を出さない」に書く。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、web-anywhere の design-open.md 5 章、mcp-repos の design.md 4・9 章)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 17 の道具 (`repos` があれば 18) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 17 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: エージェントの書き込みの回数の上限
yugao は、MCP サーバーからのエージェントの書き込み (コメント・返信・対応済み・説明・始める・頼む) を、1 つのプロセスで 1 時間に 600 回までにし、超えたら書かずに断る (MUST)。`repo` でほかのリポジトリに書くときも、同じ 600 回から数える。同時に動かせる `wait_for_review` 4 つ・`get_diff` 2 つも、リポジトリをまたいでサーバーで数える。
根拠: 実装で書く (design.md 8 章、mcp-repos の design.md 5 章)

#### Scenario: 止まらないエージェント
- **WHEN** 1 つの MCP サーバーから 1 時間に 601 回目の `reply` を呼ぶ
- **THEN** 「書き込みが多すぎます。しばらく待ってください」で断り、コメントを作らない

#### Scenario: リポジトリをまたいだ書き込み
- **WHEN** `acme/api` と `acme/web` を許した MCP サーバーで、1 時間に `repo: "acme/api"` の `reply` を 300 回、`repo: "acme/web"` の `reply` を 300 回呼んだあと、どちらかに 601 回目を呼ぶ
- **THEN** 断られ、コメントを作らない

### Requirement: 状態の道具はそのリポジトリだけを読む
MCP の `get_status` は引数 `reviews`・`planned`・`author` (`[mcp] repos` があれば `repo` も) だけを持ち、サーバーのリポジトリ (`repo` を渡せばそのリポジトリ) の store だけを読むだけの開き方で読み、CLI の `yugao status --json` と同じ形 (`mode` は `repo`) を返す (MUST)。外で起動したときの例外は「リポジトリの外で起動した MCP サーバー」。許していない登録したリポジトリの名前・変更・PR は返さない。store に書かず (`reviews` なしでは state のファイルも書かない)、書き込みの回数に数えない。
根拠: 実装で書く (status-json の design 6a 章、status-reviews の design.md 1 章、cross-organize の design.md 6 章、mcp-repos の design-mcp.md 1 章)

#### Scenario: CLI と同じ形
- **WHEN** 同じリポジトリで、MCP の `get_status` と `yugao status --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持ち、`mode` は `repo`

#### Scenario: ほかのリポジトリを見せない
- **WHEN** `folders.toml` でそのリポジトリの親のフォルダに別のリポジトリ `web` を登録し、`[mcp] repos` に `web` を書かない状態で、`get_status` を `reviews: true` で呼ぶ
- **THEN** 結果の `repos` と `reviews.prs` と `reviews.mine` は MCP サーバーのリポジトリのものだけで、出力のどこにも `web` の名前や変更や PR が出ない

#### Scenario: 何も書かない
- **WHEN** 起動した MCP サーバーで `get_status` を `reviews` を付けずに 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらず、偽の GitHub には何も届かない

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` の `reviews` の読みだけで、どの道具も GitHub に書かない。`propose_reviewers` の案も承認まで届かない。`get_approval`・`list_approvals` は読むだけ、`open_approval_page` は画面を開くだけで、承認・却下・編集の道具はない。`list_approvals` はサーバーのリポジトリ (`repo` を渡せばそのリポジトリ) だけ。
根拠: 実装で書く (ADR 0104・0108・0115、request-reviewers・approval-show・status-reviews・approval-list・web-anywhere の design)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `get_approval` と `list_approvals` と `open_approval_page` と `reviews: true` の `get_status` を含む 17 のすべての道具を呼び、ユーザーは確認の画面で承認しない
- **THEN** 偽の GitHub に mutation は届かない

#### Scenario: 承認待ちの一覧にほかのリポジトリが出ない
- **WHEN** `acme/api` と `acme/web` を登録し、両方に承認待ちがある状態で、`acme/api` の中で起動した MCP サーバーの `list_approvals` を `repo` なしで呼ぶ
- **THEN** `approvals` と `repos` は `acme/api` のものだけで、出力のどこにも `acme/web` が出ない

### Requirement: MCP に登録と取ってくる道具を出さない
MCP サーバーは、全体の登録を読む・書く道具、GitHub の owner のリポジトリを探す道具、`ghq get` で取ってくる道具を持たない (MUST)。`list_repos` は利用者が `[mcp] repos` で許したもののうち使えるものだけを返し、登録の全体・場所・数を返さない。`get_status` はサーバーのリポジトリ (と、許したリポジトリ) のほかの、登録したリポジトリの名前・場所を返さない。道具の説明に「登録と取ってくるのは利用者が行います」と書く。
根拠: ADR 0111・0115 (エージェントに、許していないリポジトリを見せない・利用者のトークンで読む先を広げさせない)、ghq-anywhere の design-cli.md 1 章

#### Scenario: 道具の一覧
- **WHEN** MCP の `tools/list` を呼ぶ
- **THEN** 登録・検索・取ってくる道具はなく、`get_status` の説明に「登録と取ってくるのは利用者が行います」が出る

### Requirement: 承認の画面を利用者のブラウザで開く道具
MCP の `open_approval_page` (`change`、`[mcp] repos` があれば `repo` も) は、サーバーのリポジトリ (`repo` を渡せば、許したそのリポジトリ) の承認待ちの変更の画面を、動いている横断の `yugao web` に頼み、web のプロセスが利用者のブラウザで開くだけにする (MUST)。トークンは MCP のプロセスに来ず、結果に URL・トークンを入れない。`yugao web` が動いていなければ起こさずに断る。`[web_approval] enabled` が無い・承認待ちでない変更・そのリポジトリの `scope` が決まらない (登録が無い・重なる・bare) ときは断る。1 つのサーバーで 1 分に 1 回まで (リポジトリをまたいで数える)。書き込みの回数には数えない。
根拠: 実装で書く (web-anywhere の design-open.md 5 章、mcp-repos の design.md 9 章)

#### Scenario: URL をエージェントに渡さない
- **WHEN** 横断の `yugao web` が動いている状態で、承認待ちの変更について `open_approval_page` を呼ぶ
- **THEN** web のプロセスの差し替えたブラウザを開く処理に `/c/<scope>/<change>?t=` の URL が 1 回渡り、MCP のプロセスはソケットでトークンを受け取らず、道具の結果には `http` も `t=` も入らない

#### Scenario: 動いていなければ起こさない
- **WHEN** `yugao web` が動いていない状態で `open_approval_page` を呼ぶ
- **THEN** 断られ、`yugao web` のプロセスは起こされず、ソケットも作られない

#### Scenario: 許したリポジトリの画面
- **WHEN** `acme/api` の中で起動し `acme/web` を `[mcp] repos` で許した MCP サーバーで、`acme/web` の承認待ちの変更について `open_approval_page` を `repo: "acme/web"` で呼ぶ
- **THEN** 開くよう頼む画面は `/c/acme%2Fweb/<change>` で、`repo` なしで同じ変更を渡すと断られる

## ADDED Requirements

### Requirement: 設定で許したリポジトリを repo で扱う
`[mcp] repos` (`config.toml`、`owner/name` の一覧) が起動のときに空でなければ、すべての道具と prompt `ask_review` は引数 `repo` (spec `repo-scope` の `scope`) を持つ (MUST)。省けばサーバーのリポジトリ。渡すと、`repos` にあり登録で 1 項目に決まるもの (かサーバーのリポジトリ自身) だけを扱い、その store に書く。`repos` と登録は呼び出しのたびに読み直す。使えない名前は、store も git も読まずにどれも同じ文で断り、形の違う値は引数のエラーにして値を文に入れない。書き手は `agent:mcp:<名前>` のまま。
根拠: 実装で書く (mcp-repos の design.md 2・3 章、ADR 0115)

#### Scenario: 許したリポジトリに書く
- **WHEN** `acme/api` と `acme/web` を登録して `[mcp] repos = ["acme/api", "acme/web"]` とし、`acme/api` の中で起動した MCP サーバーで `repo: "ACME/Web"` を付けて `start_review` と `reply` を呼ぶ
- **THEN** 変更とコメントは `web` の store に書かれ、`api` の store は変わらず、コメントの書き手は `agent:mcp:<名前>`

#### Scenario: 許していないリポジトリ
- **WHEN** `acme/secret` を登録しているが `repos` に書いていない状態で、`repo: "acme/secret"` を付けて `get_review` を呼ぶ
- **THEN** `repos` に無い名前・登録の無い名前と同じ文で断られ、`secret` の `.git/yugao` は作られず、そのリポジトリで git は動かない

#### Scenario: 呼び出しのあいだに外した
- **WHEN** 起動したあとで `repos` から `acme/web` を消し、`repo: "acme/web"` で `get_review` を呼ぶ
- **THEN** 同じ文で断られる

#### Scenario: bare と手元に無いもの
- **WHEN** `repos` に bare の形で登録した `acme/infra` と、`path` の無い `acme/new` を書き、それぞれを `repo` に渡して `get_review` を呼ぶ
- **THEN** `acme/infra` は「bare の形で登録したリポジトリは扱えない」、`acme/new` は「手元にない」で断られる

### Requirement: 許したリポジトリの一覧の道具
`[mcp] repos` があるとき、MCP サーバーは読むだけの道具 `list_repos` (引数なし) を持ち、`repos` のうち使えるリポジトリの `scope` と、`missing` (手元に無い)・`bare` (bare の形の登録) だけを `schema_version` 1 で返す (MUST)。パス・登録の数・許していない登録があるか・`repos` に書いたのに使えない名前は返さない。store も git も GitHub も読まず、書き込みの回数に数えない。
根拠: 実装で書く (mcp-repos の design-mcp.md 2.1、Issue #170 の質問 8)

#### Scenario: 使えるものだけ
- **WHEN** `repos = ["acme/api", "acme/old", "acme/dup"]` で、`acme/old` は登録が無く、`acme/dup` は 2 つの項目で登録している状態で `list_repos` を呼ぶ
- **THEN** `repos` は `[{"scope":"acme/api"}]` だけで、出力のどこにも `acme/old`・`acme/dup`・パスが出ず、標準エラーに `acme/old` と `acme/dup` を使わない旨が 1 回ずつ出る

### Requirement: 許す設定を確かめられるときだけ使う
yugao は、次のどれかのとき `[mcp] repos` を空と同じにし、標準エラーにだけわけを 1 回出す (MUST): `config.toml` を自分のほかが書ける (読んだファイルの持ち主と権限)、`config.toml` を読むまでに通ったリンクの場所か実体のどれかが、登録したリポジトリの作業ツリー・共通ディレクトリ・worktree の場所の中にある、設定のフォルダか state のフォルダが許したリポジトリ (とサーバーのリポジトリ) のどれかの中にある、101 件以上、形の違う名前 (`*`・owner だけ・パターンを含む) が 1 つでもある。
根拠: 実装で書く (mcp-repos の design.md 1・6 章、Issue #170 の質問 6)

#### Scenario: dotfiles のリポジトリの中の設定
- **WHEN** `config.toml` を、登録したリポジトリ `acme/dotfiles` の中のファイルへのシンボリックリンクにし、そこに `[mcp] repos = ["acme/web"]` を書いて MCP サーバーを起動する
- **THEN** `repo: "acme/web"` は許していない名前と同じ文で断られ、`list_repos` は空で、標準エラーに「config.toml が登録したリポジトリの中にあります」がパスなしで出る

#### Scenario: リンクを重ねてすり抜ける
- **WHEN** 登録した `acme/dotfiles` の中の `config.toml` を、さらに登録していないフォルダのファイルへのリンクにし、`~/.config/yugao/config.toml` はその `acme/dotfiles` の中のファイルへのリンクのままで起動する
- **THEN** `repos` は使われない

#### Scenario: まとめての指定
- **WHEN** `repos = ["acme/api", "*"]` で起動する
- **THEN** `acme/api` も使われず、標準エラーにわけが出る

#### Scenario: ほかの人が書ける設定
- **WHEN** 権限 0666 の `config.toml` に `repos` を書いて起動する
- **THEN** `repos` は使われない

### Requirement: リポジトリの外で起動した MCP サーバー
`[mcp] repos` が起動のときに空でなければ、`yugao mcp` はリポジトリの外 (リポジトリでないフォルダ) でも起動する (MUST)。そのとき `get_status` は `repo` を省くと、許したリポジトリのすべてを CLI のリポジトリの外の `yugao status --json` と同じ形 (`mode: "folder"`、手元に無いものは `status: "missing"`、bare は `bare: true`) で返し、`reviews: true` は 1 回 100 リポジトリまでをエージェントの GitHub の読み (1 時間 30 回) から数える。ほかの道具と prompt は `repo` を省くと引数のエラーにする。`repos` が空なら、今までどおりリポジトリの外では起動を断る。
根拠: 実装で書く (mcp-repos の design.md 4 章、Issue #170 の質問 4)

#### Scenario: 外で状態を読む
- **WHEN** `acme/api` と `acme/web` を許し、`acme/secret` も登録した状態で、ホームで MCP サーバーを起動して `get_status` を引数なしで呼ぶ
- **THEN** `mode` が `folder` で、`repos` は `scope` が `acme/api` と `acme/web` の 2 行だけ

#### Scenario: 外で repo を省く
- **WHEN** リポジトリの外で起動した MCP サーバーで、`repo` なしで `get_review` を呼ぶ
- **THEN** 「repo を渡してください」の引数のエラーになる

### Requirement: 許したリポジトリの store は作るが移さない
yugao は、`repo` で開くリポジトリの store が無ければ書く道具のときだけ作り (読む道具は作らない)、版がこのビルドと違えば移さずに断る (MUST)。開くときのエラーは決まった文で返し、パスを出さない。開くときは、登録の `path` から見つけた共通ディレクトリと、git が見つけた共通ディレクトリが同じで、作業ツリーの `.git` がそのリポジトリのものであることを確かめ、違えば開かない。view か trigger のある store は開かない。サーバーのリポジトリは今までどおり起動のときに移す。
根拠: 実装で書く (mcp-repos の design.md 3 章、Issue #170 の質問 2、ADR 0111 の 5)

#### Scenario: 古い版の store
- **WHEN** 許したリポジトリの store が古い版のとき、`repo` を渡して `get_review` を呼ぶ
- **THEN** 断られ、store の `user_version` は変わらず、写し (`backups/`) も作られない

#### Scenario: store が無い
- **WHEN** 許したリポジトリに `.git/yugao` が無い状態で、`repo` を渡して `get_review` を呼び、次に `start_review` を呼ぶ
- **THEN** `get_review` は「まだ yugao の変更がありません」で断られて `.git/yugao` はできず、`start_review` で store が作られて変更がそこに書かれる

#### Scenario: .git の付け替え
- **WHEN** 許したリポジトリの `.git` を、ほかのリポジトリの `.git` へのシンボリックリンクにして、`repo` を渡して `get_review` を呼ぶ
- **THEN** どちらの store も開かずに断る

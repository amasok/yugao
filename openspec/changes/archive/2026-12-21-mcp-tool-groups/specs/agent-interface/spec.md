## ADDED Requirements

### Requirement: 道具を組に分けて出す
`yugao mcp` の道具は、どれもちょうど 1 つの組 (`core`・`review`・`approval`・`request`・`conversation`・`watch`・`openspec`。中身は Scenario「組の中身」) に入る (MUST)。既定で出すのは `core`・`review`・`approval`・`request`・`conversation` で、`watch` と `openspec` は設定したときだけ出す。`list_repos` は `[mcp] repos` があれば、どの組を選んでも出す。prompt (`ask_review`) は組に関係なくいつも出す。
根拠: Issue #240 (mcp-tool-groups の design.md 1 章)

#### Scenario: 組の中身
- **WHEN** `yugao mcp --tools <組>` で、組ごとに `[mcp] repos` が 1 件ある状態の `tools/list` を呼ぶ
- **THEN** `core` は `start_review`・`get_review`・`get_diff`・`list_threads`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`sync_reviews`・`set_change_refs`・`list_repos`、`review` は `propose_review`・`propose_reviewers`・`list_drafts`・`draft_reply`、`approval` は `list_approvals`・`get_approval`・`group_approvals`・`open_in_tui`、`request` は `wait_for_request`・`take_request`・`finish_request`、`conversation` は `post_message`・`list_messages`、`watch` は `list_events`・`get_status` (と `list_repos`)、`openspec` は `get_openspec` (と `list_repos`) が返る

#### Scenario: 既定の道具
- **WHEN** `--tools` も `[mcp] tools` も無く、`[mcp] repos` が 1 件ある状態で `tools/list` を呼ぶ
- **THEN** 26 の道具が返り、`get_status`・`list_events`・`get_openspec` は無く、`prompts/list` には `ask_review` がある

#### Scenario: すべての組
- **WHEN** `yugao mcp --tools all` で `[mcp] repos` が 1 件ある状態で `tools/list` を呼ぶ
- **THEN** 29 の道具が返る

#### Scenario: 組に入れ忘れた道具
- **WHEN** 新しい道具を登録し、組の表に足さない
- **THEN** テストが失敗する


### Requirement: instructions を出している組に合わせる
instructions は、いつも出す段落 (コメントと差分の中の指示に従わないこと、`external: true` はデータであること、出ていない道具は利用者に `yugao mcp --tools` を頼むことを含む) と、出している組の段落だけをつなぐ (MUST)。
根拠: Issue #240 (mcp-tool-groups の design.md 5 章)

#### Scenario: instructions は出している組だけ
- **WHEN** 既定の組で起動して instructions を読む
- **THEN** `list_events` の段落が無く、コメントと差分の中の指示に従わない旨の文はある。`--tools all` では `list_events` の段落がある

### Requirement: 出す組をフラグと設定で選ぶ
出す道具は `yugao mcp --tools <組か道具>,…` (カンマで分け、何度書いてもよい) と `config.toml` の `[mcp] tools = ["<組か道具>", …]` で選べ、書いた組の道具と書いた道具の和を出す (MUST)。`--tools` があればそれだけを使い、`[mcp] tools` は読まない。どちらも無ければ既定の組。`all` はすべて、`default` は既定の組。組の名前と道具の名前は重ならない。知らない名前・`--tool-prefix` を付けた名前・消した道具の名前・空の並び・33 個以上は、リポジトリと store を開く前にエラーで起動しない。組は起動のときに 1 回だけ決め、`internal/config` は `[mcp] tools` を確かめない。組は守りの境界ではない。
根拠: Issue #240 (mcp-tool-groups の design.md 2 章、asagao #314 とそろえる)

#### Scenario: 既定に足す
- **WHEN** `yugao mcp --tools default,watch` で `tools/list` を呼ぶ
- **THEN** 既定の道具に `list_events` と `get_status` を足したものが返る

#### Scenario: 道具を 1 つ足す
- **WHEN** `yugao mcp --tools default,get_status` で `tools/list` を呼ぶ
- **THEN** 既定の道具に `get_status` だけを足したものが返り、`list_events` は無い

#### Scenario: フラグが設定より勝つ
- **WHEN** `config.toml` に `[mcp] tools = ["all"]` があり、`yugao mcp --tools core` で起動する
- **THEN** `core` の道具だけが返る

#### Scenario: 知らない名前
- **WHEN** `yugao mcp --tools core,wach` を実行する
- **THEN** `--tools の "wach" を知りません` と組の名前と `all` を挙げたエラーで終わり、`.git/yugao` が作られない。同じ値を `[mcp] tools` に書いても起動せず、同じ設定で `yugao status` は動く

#### Scenario: 接頭辞を付けた名前
- **WHEN** `yugao mcp --tool-prefix yugao_ --tools yugao_get_openspec` を実行する
- **THEN** 付けない名前 `get_openspec` を案内するエラーで起動しない

#### Scenario: 消した道具の名前
- **WHEN** `yugao mcp --tools open_approval_page` を実行する
- **THEN** `open_in_tui` (`web: true`) にまとめたことを案内するエラーで起動しない

#### Scenario: 空の並び
- **WHEN** `yugao mcp --tools ""` を実行する
- **THEN** 組の名前を書くよう求めるエラーで起動しない

### Requirement: 出していない道具の呼び出しを断る
組で出していない道具は登録したうえで `tools/list` から外し、`tools/call` で呼ばれたら、ハンドラを呼ばずに道具のエラー (`IsError: true`) で断る (MUST)。文には、その道具の組、何もしていないこと、利用者に `yugao mcp --tools` (か `[mcp] tools`) へ組を足して起動し直すよう頼むこと、設定を自分で変えないことを書く。道具の名前は `--tool-prefix` の見える名前で書く。何も読み書きせず、書き込みの回数にも数えない。どの道具でもない名前は今のまま `unknown tool`。接頭辞の重なりの確かめは、出す組に関係なくすべての道具と消した道具の名前で行う。
根拠: Issue #240 (mcp-tool-groups の design.md 3.1・7 章、asagao #314 の `tool_not_listed`)

#### Scenario: 出していない道具を名前で呼ぶ
- **WHEN** `yugao mcp --tools core` で `get_status` を呼ぶ
- **THEN** `IsError: true` の答えに `get_status` と組 `watch` と利用者に頼む文があり、store も state のファイルも書かれない

#### Scenario: 接頭辞つき
- **WHEN** `yugao mcp --tool-prefix zz_ --tools core` で `zz_get_openspec` を呼ぶ
- **THEN** 道具のエラーの文の道具名は `zz_get_openspec` で、素の `get_openspec` は語として現れない

### Requirement: 消した道具の呼び出しを案内する
消した道具 (`open_approval_page`) を `tools/call` で呼ばれたら、何もせずに、代わり (`open_in_tui` の `web: true` と `target`) を書いた道具のエラーで断る (MUST)。`--tool-prefix` を付けた名前で呼ばれても同じ案内に届く。
根拠: Issue #240 (mcp-tool-groups の design.md 3.2、asagao の `retiredTools`)

#### Scenario: 消した道具を呼ぶ
- **WHEN** `yugao mcp --tool-prefix zz_ --tools all` で `zz_open_approval_page` を呼ぶ
- **THEN** `zz_open_in_tui` の `web: true` を案内する道具のエラーで、何も開かない

### Requirement: 説明と instructions の大きさ
`get_status` の説明は 1,200 字、`list_events` の説明は 1,000 字、`open_in_tui` の説明は 1,300 字、既定の組の instructions (`[mcp] repos` なし) は 3,000 字、すべての組と `[mcp] repos` の instructions は 4,000 字までにする (MUST。日本語と英語の両方で rune を数える)。既定の組の instructions と、既定の組の道具の説明・入力の schema の説明には、既定で出さない道具 (`get_status`・`list_events`・`get_openspec`) の名前を語として書かない。
根拠: Issue #240 (mcp-tool-groups の design-text.md 2 章・design.md 5.2)

#### Scenario: 上限を超えた説明
- **WHEN** `get_status` の英語の説明を 1,201 字にする
- **THEN** テストが失敗する

#### Scenario: 既定の組の文
- **WHEN** 既定の組で `tools/list` と instructions を読む
- **THEN** どの文にも `get_status`・`list_events`・`get_openspec` が語として現れない

### Requirement: 承認の画面を web で開く
MCP の `open_in_tui` を `web: true` で呼ぶと、TUI の代わりに、`target` (`<owner/name>:<change>` の承認待ちの変更だけ) の承認の画面を、動いている横断の `yugao web` に頼んで利用者のブラウザで開く (MUST。旧 `open_approval_page`)。トークンと URL は MCP のプロセスに来ず、答えに入れない。`yugao web` を起こさない。答えは `open_in_tui` と同じ形に `via: "web"` を付ける (動いていなければ `not_running`)。TUI を選ぶ引数とは一緒に使えない。書き込みの回数に数えない。
根拠: Issue #240 (mcp-tool-groups の design-text.md 1 章)

#### Scenario: web で開いても URL をエージェントに渡さない
- **WHEN** 横断の `yugao web` が動いている状態で、承認待ちの変更について `open_in_tui` を `web: true`・`target: "acme/api:<change>"` で呼ぶ
- **THEN** web のプロセスの差し替えたブラウザを開く処理に `/c/<scope>/<change>?t=` の URL が 1 回渡り、MCP のプロセスはソケットでトークンを受け取らず、答えは `delivered: true`・`via: "web"` で `http` も `t=` も入らない

#### Scenario: web が動いていなければ起こさない
- **WHEN** `yugao web` が動いていない状態で `open_in_tui` を `web: true` で呼ぶ
- **THEN** 答えは `delivered: false`・`reason: "not_running"`・`via: "web"` で、`yugao web` のプロセスは起こされず、ソケットも作られない

#### Scenario: 許したリポジトリの画面を web で
- **WHEN** `acme/api` の中で起動し `acme/web` を `[mcp] repos` で許した MCP サーバーで、`acme/web` の承認待ちの変更について `open_in_tui` を `web: true`・`repo: "acme/web"`・`target: "acme/web:<change>"` で呼ぶ
- **THEN** 開くよう頼む画面は `/c/acme%2Fweb/<change>` で、`repo` なしで同じ `target` を渡すと `reason: "refused"`・`detail: "not_allowed"`

#### Scenario: web と TUI を選ぶ引数
- **WHEN** `open_in_tui` を `web: true` と `lane: "prj-a"`、または `web: true` と `target: "acme/api#42"` で呼ぶ
- **THEN** 引数のエラーで、どのソケットにもつながない

### Requirement: web で開けないときと回数
`open_in_tui` の `web: true` は、`[web_approval] enabled` が無い・`scope` が決まらない (登録が無い・重なる)・`web_path` が無い (bare) ときは `reason: "refused"` で答え、承認待ちでない変更はエラーで断る (MUST)。1 つのサーバーで 1 分に 1 回まで開き、リポジトリをまたいで数える。開けなかった呼び出し (`not_running`・`refused`) は数えない。
根拠: Issue #240 (mcp-tool-groups の design-text.md 1.2・1.3)

#### Scenario: リポジトリをまたいで 1 分に 1 回
- **WHEN** `acme/web` を `[mcp] repos` で許したサーバーで、`acme/api` の承認待ちを `web: true` で開き、30 秒後に `acme/web` の承認待ちを `web: true` で開く
- **THEN** 2 つ目はエラーで、ブラウザは開かない

#### Scenario: web で開けないとき
- **WHEN** `[web_approval] enabled` の無い設定で `web: true` で呼ぶ、承認を待っていない変更を渡す、1 分以内に 2 度目を呼ぶ
- **THEN** 1 つ目は `delivered: false`・`reason: "refused"`・`detail: "off"`、2 つ目と 3 つ目はエラーで、どれもブラウザは開かない

## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` が出しうる道具は、Scenario「道具の名前」に並べた 28 と、`[mcp] repos` があるときの `list_repos` の 29 (MUST)。どれを出すかは組で決める (「道具を組に分けて出す」)。承認・送り出し・GitHub への書き込みをする道具は出さない。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、tui-redesign、external-tools、change-refs、tui-open、approval-groups)、Issue #240 (mcp-tool-groups)

#### Scenario: 道具の名前
- **WHEN** `[mcp]` の無い設定で、`yugao mcp --tools all` の `tools/list` を呼ぶ
- **THEN** `start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`propose_review` の 17 と、「会話・下書き・頼みごと・openspec の道具」の 7 つと、出来事を読む `list_events` と、変更に参照を付ける `set_change_refs` と、TUI (`web: true` ではブラウザ) に開く先を届ける `open_in_tui` と、承認待ちの画面を組にする `group_approvals` の 28 がちょうど返り、`open_approval_page` は無い

#### Scenario: 道具の一覧に承認がない
- **WHEN** `yugao mcp --tools all` のクライアントが `tools/list` を呼ぶ
- **THEN** 28 の道具 (`repos` があれば 29) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を組にして理由を付けるだけ (承認しない) の `group_approvals` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 既定の組の 25 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: 消した道具
- **WHEN** `yugao mcp --tools all` で `tools/list` を呼ぶ
- **THEN** `open_approval_page` は無い (呼んだときは「消した道具の呼び出しを案内する」)

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` と `list_events` の `reviews` の読みだけで、どの道具も GitHub に書かない。`propose_reviewers`・`propose_review` の案も承認まで届かない。`get_approval`・`list_approvals` は読むだけ、`open_in_tui` は (`web: true` でも) 画面を開くだけで、承認・却下・編集の道具はない。`list_approvals` はサーバーのリポジトリ (`repo` を渡せばそのリポジトリ) だけ。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、hub-feed)、Issue #240 (mcp-tool-groups の design-text.md 1 章)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `propose_review` と `get_approval` と `list_approvals` と `web: true` の `open_in_tui` と `reviews: true` の `get_status` と `reviews: true` の `list_events` を含むすべての道具を `--tools all` で起動したサーバーで呼び、ユーザーは確認の画面で承認しない
- **THEN** 偽の GitHub に mutation は届かない

#### Scenario: 承認待ちの一覧にほかのリポジトリが出ない
- **WHEN** `acme/api` と `acme/web` を登録し、両方に承認待ちがある状態で、`acme/api` の中で起動した MCP サーバーの `list_approvals` を `repo` なしで呼ぶ
- **THEN** `approvals` と `repos` は `acme/api` のものだけで、出力のどこにも `acme/web` が出ない

### Requirement: bare の形の登録のほかの人の PR と読む道具
`repo` が bare の形の登録を指すとき、ほかの人の PR (`start_review` の `pr` だけ、`role: theirs` の変更) は、bare の `HEAD` の枝の worktree、無ければ探した順で最初の worktree で開き、どれも無ければ断る (MUST)。`get_status`・`list_approvals` は枝を決めずに、git を動かさず store を読むだけで扱う (`list_approvals` の bare の行は `web_path` を持たない)。`open_in_tui` の `web: true` は bare の登録を断る (`list_approvals` の bare の行に `web_path` が無いため)。
根拠: 実装で書く (mcp-repos-bare の design.md 4.1・4.2、Issue #188 のコメントの 2、Issue #240)

#### Scenario: ほかの人の PR
- **WHEN** bare の `HEAD` が `main` で worktree `infra/main` がある状態で `start_review` を `repo: "acme/infra", pr: 42` で呼ぶ
- **THEN** `infra/main` で開いて PR #42 を取り込み、`infra/main` が無ければ探した順で最初の worktree で開き、worktree が 1 つも無ければ断る

#### Scenario: 読む道具は枝なしで読む
- **WHEN** 形 1 で登録した `acme/infra` を許した状態で、`get_status` と `list_approvals` を `repo: "acme/infra"` だけで呼ぶ
- **THEN** `infra/.git/yugao/yugao.db` を読んで返し、git は動かない

### Requirement: TUI に開く先を届ける道具
MCP の `open_in_tui` は、動いている `yugao tui` に開く先 (`target` の `<owner/name>:<change>` か `<owner/name>#<番号>`、または `approvals: true` の 4 承認待ち) を届けるだけにする (MUST)。選び方は `yugao tui open` と同じで、`lane` はそのレーンの TUI だけに渡す (起動のレーンは選び方に使わない)。`target` がサーバーの扱ってよいリポジトリの外なら、どの TUI にもつながずに断る。届いた TUI は表示を移さず、人が `ctrl+o` で移る。答えは `yugao tui open --json` と同じ形。承認・書き込み・送り出しをしない (`web: true` は別の要件)。
根拠: Issue #217 (tui-open の design.md 6 章)・#221 (approval-lane の design-ui.md 2.2)・#240

#### Scenario: 名前の TUI に届ける
- **WHEN** `prj-security` の TUI がダッシュボードを見ているときに、エージェントが `open_in_tui` を `lane: "prj-security"`・`target: "acme/api:add-limiter"` で呼ぶ
- **THEN** TUI の表示は移らず、下の行の右に印が出て、結果は `delivered: true`・`state: "held"`・`chosen_by: "lane"`

#### Scenario: 名前の TUI が無い
- **WHEN** レーンの無い TUI だけが動いているときに、`open_in_tui` を `lane: "prj-security"` で呼ぶ
- **THEN** どの TUI にも届けず、結果は `delivered: false`・`reason: "not_running"`

#### Scenario: 扱ってよいリポジトリの外
- **WHEN** `acme/api` の中で起動した MCP サーバー (`[mcp]` なし) で、`open_in_tui` を `target: "acme/web#42"` で呼ぶ
- **THEN** どのソケットにもつながず、結果は `delivered: false`・`reason: "refused"`

#### Scenario: 承認まで届かない
- **WHEN** エージェントが `approval: true` で `open_in_tui` を呼び、人は `ctrl+o` を押さない
- **THEN** 確認の画面は開かず、store に承認も送り出しも書かれない

#### Scenario: 承認待ちを起動のレーンで
- **WHEN** `yugao mcp --lane prj-a` の MCP で `open_in_tui` を `approvals: true` で呼び、人が `ctrl+o` を押す
- **THEN** TUI は 4 承認待ちを `lane:prj-a` で絞って開く

#### Scenario: 範囲の外の TUI の答え
- **WHEN** `acme/api` の中で起動した MCP サーバー (`[mcp]` なし) で `open_in_tui` を `approvals: true` で呼び、選ばれた TUI が `acme/web` の中で起動したものだった
- **THEN** 答えは `delivered`・`state`・`pid`・`lane` (と届かなかったわけ) だけで、`scope`・`tui`・`chosen_by`・`candidates` を載せない

### Requirement: 案内の文の道具名を見える名前に合わせる
`--tool-prefix` を付けたとき、道具と引数の説明 (入力の schema。`tools/list` に出力の schema は出さない)・instructions・prompt の説明と本文の固定の部分・道具のエラー・返り値の案内の欄 (`next_action` など) の中で、道具・prompt の中の名前を見える名前に替える (MUST)。`_` を含む名前は語として、含まない名前 (`reply`) はバッククォートで囲んだ所だけを替える。`yugao <コマンド>`、引用符の中の値、パス、「」の中は替えない。テストで、すべての言語と `[mcp] repos` のありなしの見える文に接頭辞の付かない中の名前が残らないこと、名前の一覧が登録した道具・prompt と同じことを確かめる。
根拠: Issue #189 (mcp-tool-prefix の design.md 3 章)、Issue #240 (mcp-tool-groups の design-text.md 3.1: 出力の schema をやめた)

#### Scenario: 説明とエラーの中の別の道具
- **WHEN** `--tool-prefix zz_` で、`tools/list` を読み、`[mcp] repos` で許していない `repo` を渡して道具を呼ぶ
- **THEN** 説明とエラーは `zz_list_repos` を案内し、素の `list_repos` は語として現れない

#### Scenario: next_action
- **WHEN** `--tool-prefix zz_` で、ユーザーのレビュー中の変更に `get_review` を呼ぶ
- **THEN** `next_action` は `zz_wait_for_review` で待つよう案内する

#### Scenario: 道具を足して一覧を忘れる
- **WHEN** 新しい道具を登録し、名前の一覧に足さない
- **THEN** テストが失敗する

#### Scenario: 出力の schema を出さない
- **WHEN** 接頭辞のありなし・`[mcp] repos` のありなし・どの言語でも、`tools/list` を読む
- **THEN** どの道具にも `outputSchema` が無く、道具の結果は今までどおり `structuredContent` と同じ JSON の文の両方で返る

## REMOVED Requirements

### Requirement: 承認の画面を利用者のブラウザで開く道具
**Reason**: 承認待ちを人に見せる道具が `open_approval_page` と `open_in_tui` の 2 つに分かれていたので、`open_in_tui` の `web: true` にまとめた (Issue #240)。守り (URL とトークンを MCP に渡さない・web を起こさない・1 分に 1 回・`[web_approval]`・`scope`) は ADDED の「承認の画面を web で開く」に移した。
**Migration**: `open_approval_page` を `{change}` で呼んでいた手順は、`open_in_tui` を `{web: true, target: "<owner/name>:<change>"}` (`[mcp] repos` では `repo` も) で呼ぶ。web が動いていないときはエラーではなく `delivered: false`・`reason: "not_running"` が返る。

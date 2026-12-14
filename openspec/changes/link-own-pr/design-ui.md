# 設計: 取り込みの案の入口と出力 (TUI・Web・MCP・CLI・`approval show`)、文書、テスト

design.md の続き。文はすべて i18n の組 (`internal/i18n`) で書き、GitHub から来た文字列 (題・作者) は termsafe を通してから組に渡す。

## 1. TUI

### 1.1 概要の行と `L`

案がある変更の概要 (`internal/tui/overview.go`) に 1 行足す。

```
 取り込みの案: PR #42「Fix cache eviction」(agent:mcp:claude-code・12/15 10:02)  L で確かめる
```

- `L` は、案があれば確認の画面 (`linkView`、新 `internal/tui/link.go`) を開く。案が無ければ今の `FindLink` の道 (今のまま)。
- 画面を開くと「PR を読んでいます…」を出し、`Sync.PrepareLink` を呼ぶ。開かないときは、わけを並べた問いを出す (`d` で案を捨てる・`esc` で戻る)。
- `P` は案がある間は開かず、ステータスに「取り込みの承認待ちです。L で確かめてください」。

### 1.2 確認の画面

```
┌ PR を取り込む (link_pr) ───────────────────────────────────────┐
│ リポジトリ   acme/api                                            │
│ PR           #42「Fix cache eviction」                            │
│ ブランチ     fix-cache → main                                    │
│ head         def5678 (GitHub の今)                               │
│              ! 案の後に push されています (案 abc1234)           │
│ 作った人     octocat (あなた)                                    │
│ 案           agent:mcp:claude-code・2026-12-15 10:02             │
│                                                                  │
│ GitHub には何も送りません。この変更と PR #42 を結び (署名)、     │
│ すぐ取り込みます。                                               │
│                                                                  │
│ y 承認して結ぶ   d 案を捨てる   esc 戻る                          │
└──────────────────────────────────────────────────────────────────┘
```

- 値は `LinkPreview` から (GitHub の読み)。題は 1 行に畳む。
- `y`: `Sync.ApproveLink`。指紋が違うと「PR が画面を開いた後に変わりました。L で開き直してください」。成功すると概要に戻り、取り込みの結果を出す (今の `L` の後と同じ `syncMsg`)。
- `d`: 「案を捨てます (y/N)」→ `Sync.DiscardLinkProposal`。変更は `open` のまま残る。
- `ports.go` の Sync の interface に `PrepareLink`・`ApproveLink`・`DiscardLinkProposal`、`fake_test.go` の偽に同じもの。

## 2. Web (`yugao web`)

- `app.Publish.WebScreens` の `kindsOf`: `open` の自分の変更で未承認の案があれば `[link_pr]` だけ (`publish_pr` は作らない)。番がエージェントでも作る (決めること 2 の A。`NotYourTurn` に入れない)。
- `WebScreenAgain` と `webScreen` の switch に `link_pr` (`p.sync.PrepareLink(ctx, user:web, change)`)。`readmodel.ApprovalScreenIn` に `Link *LinkPreview`、`WebScreen` に `link`。
- `WebScreen.Link` には読むたびに変わる値 (読んだ時刻など) を入れない。`begin` は画面の JSON の hash を比べるので、入れると毎回外れる。
- 画面 (`internal/webui/assets/app.js`、`textContent` だけ): 1.2 と同じ値の行と注記、「GitHub には何も送りません」。選び (#168) は持たない。承認は今の一覧の選びと本人確認でまとめてできる。
- 承認の後、サーバーは `Publish.SyncLinked` で同じ変更を取り込み (design.md 5.4)、一覧を作り直す。取り込みが失敗したら、その画面に「結びました。取り込みに失敗しました: …」を出す。
- 案を捨てる口は Web に作らない (TUI だけ)。

## 3. `approval show --json` と MCP の `get_approval` (版 2)

`screens` に `link_pr` の画面を出す (store と git だけ、GitHub に問い合わせない)。

```json
{
  "schema_version": 2,
  "change": {"change_id": "c_01…", "role": "mine", "head": "fix-cache", "base": "main",
             "turn": "agent", "state": "open"},
  "screens": [
    {"kind": "link_pr", "tui_key": "L", "opens": true,
     "as_of": "2026-12-15T01:02:03Z", "checked_on_github": false,
     "left_to_tui": ["viewer", "pr_author", "pr_head"],
     "repo": "acme/api", "pr_number": 42,
     "link": {"title": "Fix cache eviction", "head": "fix-cache", "base": "main",
              "head_oid": "abc1234…", "author": "octocat",
              "proposed_by": "agent:mcp:claude-code", "proposed_at": "2026-12-15T01:02:03Z"}},
    {"kind": "publish_pr", "tui_key": "P", "opens": false,
     "why_not": ["取り込みの承認待ちです。TUI の L か yugao web で承認してください"]}
  ]
}
```

- `readmodel`: `ScreenLink = "link_pr"`、`ScreenKey` の `L`、`LeftPRAuthor = "pr_author"`・`LeftPRHead = "pr_head"`、`ApprovalScreen.Link *ApprovalLink` (値は案の行。`title`・`author` は `termsafe.Text`、`head_oid` は案のときの値)。`as_of` は案の `proposed_at`。
- 開かないとき (`linkGate` のわけ) は `why_not` だけ。
- 承認の後の `recorded` (design.md 5.5):

```json
"recorded": {"kind": "link_pr", "approved_by": "user:web", "approved_at": "…",
             "fingerprint": "<64 桁>", "ops": []}
```

- 版 1 (`--schema-version 1`、MCP の `schema_version: 1`): `link_pr` の画面を出さず `hidden_screens` に数える。`recorded` は outbox の最後の承認 (今のまま)。`kindsAt(1)` に `link_pr` を入れない。
- `approval list --json` (`list_approvals`): `gatesOf` に `link_pr` の行 (`opens` は store の段)。項目の名前は「PR #42 を取り込む」。版 1 では外して `hidden` に数える。`internal/store/readonly_approval.go` の `ApprovalCandidates` に案の列 (未承認か・番号・書き手・時刻) を足す。
- `approval show` の文の出力 (`--json` なし) にも同じ画面を 1 段で出す。

## 4. MCP と CLI の出力

- `readmodel.ChangeSummary` に `link_proposal` (未承認の案があるときだけ): `{"pr_number": 42, "head": "fix-cache", "base": "main", "proposed_by": "…", "proposed_at": "…", "state": "awaiting_approval"}`。`Query.Summary`・`Detail` が埋める。CLI の `review show --json`・`review list --json` にも同じキーが出る (キーの追加だけ)。
- `next_action` (`mcpserver.nextAction`・CLI の同じ文): 案があれば「取り込みの承認待ちです。ユーザーが TUI の L か yugao web で承認するまで、GitHub の指摘は読めません。手元の差分は読めます」。
- `start_review` の説明 (`internal/mcpserver/tools.go`) と instructions (`server.go`): 「`pr` に自分が出した PR の番号を渡すと、取り込みの案を作ります (結ぶのはユーザーの承認の後。手元に head のブランチが要ります。fork と 1,000 コミットを超える PR は断ります)」。道具の数は変えない。
- エラーの文は design.md 3.2・4.2 の組。`sync_reviews` の `ErrLinkAwaiting` は道具のエラーで返す。
- CLI に `review start --pr` は作らない。`cmd/yugao/parity_test.go` の表に「`start_review` の `pr` は MCP だけ (トークンが要る)」の行を足す。

## 5. 文書 (日本語と英語)

- `docs/mcp.md`・`docs/en/mcp.md`: `start_review` の `pr` に自分の PR (案・承認待ち・できること・断るとき)。
- `docs/tui.md`・`docs/en/tui.md`: 概要の案の行と `L` の確認の画面、`d`。
- `docs/web.md`・`docs/en/web.md`: `link_pr` の画面 (何も送らない・本人確認・承認の後の取り込み)。
- `docs/cli.md`・`docs/en/cli.md`: `approval show` の `link_pr`・`left_to_tui` の 2 つ・`recorded` の `link_pr`。
- `docs/workflow.md`・`docs/en/workflow.md`: 「yugao の外で出した PR をエージェントに頼む」の流れ。
- `docs/design/adr/0117-agent-proposed-pr-link.md` (新、design.md 7 章)、ADR 0101・0108・0112 の状態の行。
- `CLAUDE.md`: `internal/mcpserver` の行 (`start_review` の `pr` が自分の PR なら案)、`internal/webui` の行 (承認の種類 `link_pr`)。

## 6. テスト

GitHub は `fakegithub` (`PullRequestForLink` の query を足し、作者・head の oid・state・fork・コミットの数を外から変える口)、リポジトリは `gitfixture`、`XDG_CONFIG_HOME` とホームは `testenv`。

| まとまり | 確かめること |
|---|---|
| ドメイン | `NewLinkProposal` が形の違う値を断る。`LinkFingerprint` は 9 つの値 (固定の印を除く) のどれが変わっても変わる |
| マイグレーション | 13 の store を 14 に移すと、今の `web_approvals` の行は `kind = 'outbox'`・`fingerprint` NULL。CHECK が承認の欄の片方だけの行を断る |
| GitHub の読み | `PullRequestForLink` が形の違う node id・ブランチ・oid・login を断り、題を 256 文字で切る。トークンは api.github.com だけ |
| 案を作る (受け入れ 1) | MCP の `start_review {pr}` (自分の PR) で `open` の変更と案ができ、`approval show --json` に `link_pr` (`opens: true`) が出る。偽の GitHub に mutation が届かず、refs が増えない |
| 案を作れない | fork・fork が消えた PR・形の違う head・1,001 コミット・閉じた PR・手元にブランチなし・ほかの変更に結ばれている・同じ head の変更の base が違う → 変更も案もできない。同じ head の `open` の変更には案が付く (質問 4)。2 回呼んでも (同時でも) 1 つ。TUI の書き手では今のまま `ErrOwnPR` |
| 承認の前 (受け入れ 2) | `publish_pr` が開かない (TUI の `P`・`approval show`・`approval list`・Web)。`sync_reviews` は `ErrLinkAwaiting` で、偽の GitHub に問い合わせが届かず回数も増えない |
| TUI の承認 (受け入れ 3) | `L` → `y` で結び付きの署名が合い (`linkVerified`)、取り込まれ、エージェントの `request_review` の後に `respond_pr` が開き、承認すると `reply_thread` が偽の GitHub に届く (wire を通す 1 本) |
| Web の承認 (受け入れ 3) | 本人確認つきで承認すると署名が合い、`web_approvals` に `kind = 'link_pr'` と指紋の行、`recorded` が `link_pr`。outbox の行は増えない |
| Web の取り込みの失敗 | 承認の後の取り込みが失敗しても、画面に「結びました」と出て、署名は残る |
| 承認できない (受け入れ 4) | 開いたときに作者が自分でない → 開かない。開いた後に head の oid が変わる・viewer が変わる → `y` も Web も承認せず、署名も案の承認も書かない。Web は challenge の指紋と違えば `ErrChangedSinceProof` |
| 信用しない (受け入れ 5) | DB に直に足した結び付き (署名なし) は取り込みに使われない (今のテストのまま通る)。DB で案の番号・head を書き換えると画面が開かない。承認の直前の読みと書き込みの間に案の番号を書き換えると結ばず、署名は読んだ PR のものにしかならない。`repo_meta` を登録と違うリポジトリに書き換えると、Web の一覧も `L` も GitHub を読まない。今の `L` で結ぶと、その変更の未承認の案が消える。DB に直に足した案 (エージェントの入口を通らない) でも、GitHub の値が合わなければ開かず、合えば人の承認を通るまで結ばれない |
| 書き手 | エージェント (`agent:mcp`・`agent:cli`) は `ApproveLink`・`PrepareLink`・`DiscardLinkProposal` を断られる。`user:web` は `FindLink`・`LinkPR`・`StartFromPR`・`StartMine`・`DiscardLinkProposal` を断られる。`agentface_test.go` の面に新しいメソッドが出ない |
| 出力の形 | 版 1 で `link_pr` が `hidden_screens` に数えられる。`get_review` の `link_proposal` と `next_action`。題の制御文字が出力に残らない |

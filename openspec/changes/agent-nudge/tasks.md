# 作業: 待っているエージェントがいないとき、端末に一言を貼る (`agent-nudge`)

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 = 1 PR。ブランチは `agent-nudge-<段>`。段 1 は画面を変えない。段 2 は段 1 のあと、段 3 は段 2 のあと。`send-all` の段 4・6 が `@` の窓と `internal/tui` の同じ所を触るので、始める前に main を取り込む。

どの段も、終わりの条件に次を含める。
- `gofmt -l ./cmd ./internal` が空、`go build ./... && go vet ./...` と `GOOS=windows go vet ./...`、変えたパッケージのテスト (`internal/tui`・`internal/wire` は `-run` で絞る) が通る。
- テストは偽の `herdr`・`rex` だけを使い、本物と sleep を使わない。
- 人に見せる文は `internal/i18n` の組。文書は日本語版と英語版を同じコミットで。
- レビューにセキュリティの観点を入れる (外のプログラム・端末に入る文字・設定の出どころ)。

## 1. 設定・貼る口・判断 (design.md 1〜5・8 章、design-agents.md。大きめの中)

- [x] 1.1 design.md 8 章を、使い捨ての herdr のセッションで確かめ、結果を design.md に書く。**貼った文字が確認の画面の答えになるなら、4.3 のとおりに直して利用者に確かめ直すまで進まない。**`sbx` を確かめられなければ「未確認」のまま使い方の文書にも書く
- [x] 1.2 `internal/settings/settings.go`: `AgentConfig.Notify`・`Terminal` と値、`NotifyRefused` (段 3 までは、`"rex"` と書いたときも、省いて rex の中にいるときも「rex はまだ使えません」と出し、貼る手段が無いときと同じにする)。`internal/config`: 値の誤り・持ち主と書き込み権。`internal/wire/agent_notify.go` (新): `settingsOutside` と、端末の見分け (design-agents.md 1.1)
- [x] 1.3 `internal/herdr` (新): サーバーの場所・一覧 3 つ・状態・前面のプログラム・貼る・貼って送る、時間切れ・上限・エラーの種類。`TestMain`、`internal/testguard`、CLAUDE.md の表、`internal/archtest/rules_test.go`
- [x] 1.4 `internal/approvalkey/agenttargets.go` (新): `agent-targets.json` の読み書き・忘れる・上限 (変更ごと)
- [x] 1.5 `internal/app/nudge.go` (新): `AgentPanes` の口、文を作る、2 章の判断、4.3 の判断、相手の決め方と yugao の場所 (design-agents.md 1 章・1.1)、手がすくまでの待ち (同 2 章)。渡したあとに待ちが中身を受け取ったかの読み (`Watch.Ended`・`Idle`)。`internal/approvalkey/agentwatch.go` の `key` に `Via` と画面、記録に画面とソケットと最後に受け取った時刻 (`internal/wire/agent_watch.go` が `HERDR_*` を読む) (表示では、同じ書き手・同じ範囲の行を今までどおり 1 つにまとめる)
- [x] 1.6 `internal/archtest`: 貼る口を渡してよい入り口は TUI だけ
- [x] 1.7 テスト: design.md 9 章の「画面」のほかと、design-agents.md 3 章

終わり: 偽の `herdr` で、渡した変更から引数まで届く。画面は変わらない。

## 2. 画面と文書 (design.md 6 章、design-agents.md 1.4・2.1。中)

- [ ] 2.1 `internal/tui/nudge.go` (新): 渡した・頼んだあとの待ち ・貼る・結果。待ちは `cross.go` の `CrossModel` が持ち、`leave` のあとは `Peek` と `Watches` で読む。`overview.go` の `askHandOff`、`ask_agent.go` の `gotAsk` から呼ぶ。新しい `…Msg` を `late_msgs_test.go` の表に
- [ ] 2.2 `internal/tui/nudge_view.go` (新): `gn` の窓と選ぶ窓。`text_nudge.go` (新)。`motion.go` の `twoKeys` に `gn`、`help_text.go`・`key_table.go`
- [ ] 2.3 `internal/tui/watch.go` と agent のタブ: 貼る先と最後の結果の行。`overview.go` の `m.paste`: 貼る手段が無いときは、公開の前の変更でも写せるように。`@` は `ask_agent.go` の `gotAsk` から、頼んだときの文で
- [ ] 2.4 `cmd/yugao`・`internal/wire`: TUI に口と設定を渡す。断ったわけを起動のときの 1 行に
- [ ] 2.5 テスト: design.md 9 章の「画面」
- [ ] 2.6 文書: 「記録は表示のためだけ」を直す (`docs/agents.md`・`docs/mcp.md`、`watch.go`・`agentwatch.go` のコメント)。`docs/agents.md` (設定・`HERDR_AGENT`・`/usr/bin/script`・`sbx`・相手の決め方・端末の外・Codex の `env_vars`・残る危なさ・限界)・`docs/tui.md`・`go run -C scripts/helpkeys .` と英語版
- [ ] 2.7 使い捨ての herdr のセッションで、貼る・送る・確認待ち・画面が変わったときを通しで確かめる。カンプと照合する。**rex でも、使い捨ての session で `gn` からの通しを確かめる** (段 3 は画面より先に作ったので、口だけを確かめた)

終わり: 待っているエージェントがいないとき、`s` → `y` のあと、近くのエージェントの入力欄に一言が入る。設定を書かない人の画面は変わらない。

## 3. rex (design-rex.md。中)

- [x] 3.1 design-rex.md の「まだのこと」を、使い捨ての session で確かめ、結果を書く。Claude Code・Codex が状態を申告しないなら、自動では貼れないことを利用者に伝えてから進む
- [x] 3.2 `internal/rex` (新): design-rex.md のコマンドと 3 つの表。`TestMain`、`internal/testguard` (`REX_`)、CLAUDE.md の表、`internal/archtest/rules_test.go`
- [x] 3.3 `internal/wire/agent_notify.go`: `"rex"` を通す。`agent_watch.go`: `REX_BLOCK` の印
- [x] 3.4 テスト: design-rex.md の「テスト」
- [x] 3.5 `docs/agents.md` と英語版に rex を足す

終わり: `terminal = "rex"` か rex の中で、herdr と同じ決め方で一言が入る。

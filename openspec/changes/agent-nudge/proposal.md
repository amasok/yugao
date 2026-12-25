# 待っているエージェントがいないとき、端末に一言を貼る (`agent-nudge`)

振る舞いを足す変更。Issue #433 に応える。store のマイグレーションは無い。設定は 1 つで、初期値は今の動きのまま。

## なぜ

エージェントは `wait_for_review`・`wait_for_request` で yugao を見に来る。待っているエージェントがいないと、指摘や依頼を渡しても、人が端末で声をかけるまで誰も気付かない。

## 何を変えるか

1. **伝え方を設定で選ぶ。** `[agent] notify` は `"wait"` (見に来るのを待つ。今のまま、初期値)・`"paste"` (待っているエージェントがいないとき、端末の入力欄に一言を貼る)・`"submit"` (貼って Enter まで押す)。
2. **貼るのは決まった 1 行だけ。** 変更の ID と PR の番号のほかは固定の文で、指摘の中身・ブランチ名は入れない。中身は今までどおり MCP・CLI で渡す。
3. **貼る先は人が 1 度選び、作業フォルダごとに覚える。** 同じフォルダにエージェントが 2 つ以上いるときは、変更ごとに 1 度選んでもらう。相手が作業中なら、手がすくまで待って貼る。 画面が無くなった・別のものに変わったときは、貼らずに選び直してもらう。
4. **貼れなくても、渡したことは成功のまま。** わけを画面に出し、`gn` でやり直せる。

## 変えないこと

- `wait_for_review`・`wait_for_request`・`list_messages` の動きと、`"wait"` のときの画面。
- エージェントのプロセスを起動しない。動かすのは端末の道具 (`herdr`) だけ。
- エージェント (MCP・CLI) からは、貼る先を変えることも、貼らせることもできない。

## やらないこと

- herdr のほかの端末 (tmux など)。足せる境目だけを作る。
- 利用者の書いた任意のコマンドで伝えること (design.md 7 章)。
- 会話の質問・自動の依頼 (`[agent] auto_request`)・ブラウザと Chrome の拡張からの操作で貼ること。自動で貼るのは、TUI で人が渡した・頼んだあとだけ。
- 画面を作る・閉じる・切り替える・中身を読むこと。

## 影響

- 新しいパッケージ `internal/herdr` (import は `internal/wire` だけ)。`internal/app` (判断)・`internal/approvalkey` (覚えるファイル)・`internal/settings`・`internal/config`・`internal/wire`・`internal/tui`・`internal/archtest`
- 仕様 `agent-nudge` (新)・`agent-interface` (見張りの記録の使い道)
- 文書 `docs/agents.md`・`docs/tui.md`・`docs/guide/keys.md` と英語版、CLAUDE.md のパッケージの表

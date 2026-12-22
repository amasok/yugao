# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。1 段 1 PR。文言は `internal/i18n` の組で書き、文書は日本語版と `docs/en/` を同じコミットで直す。マイグレーションは 28。`pr-followup` の段 4 より先に入れる (同じ表を作り直すため)。

## 1. 発言と対応案の受け入れの出来事 (design.md 1〜5 章)

- [x] 1.1 `internal/domain/review/event.go`: `EventUserMessage`・`EventPlanAccepted`・`Event.Message`・`ValidEvent` (ほかの種類では空)
- [x] 1.2 `internal/store/schema.go` の末尾: `events` の作り直し (`user_message`・`plan_accepted`・列 `message`。26 と同じ手順)。`internal/store/events.go` の `AddEvent`・`Events` に `message`
- [x] 1.3 `internal/app/events_write.go`: ユーザーの `say` のときだけ書く関数 (レーンが空なら付ける)。`internal/app/converse.go` の `Say`・`sayOnThread` と `internal/app/review.go` の `StartThread` から、`InsertMessage` と同じ Tx で呼ぶ。`internal/app/plan.go` の `AcceptPlan`・`EditPlan` は、`keepPlan` の記録の id で `plan_accepted` を書く
- [x] 1.4 `app.SayInput`・`app.CommentInput` に `Lane` (`checkLane` で確かめ、ユーザーでなければ断る)。`internal/tui/input.go` の 2 か所 (`Say`・`StartThread`) が TUI のレーンを渡す。`AcceptPlan`・`EditPlan` にもレーンを足し、`internal/tui/agent.go` と `internal/tui/input.go` の呼び出しが渡す
- [x] 1.5 `internal/readmodel/events.go`: `EventLine.Message` (`message,omitempty`)・`EventLineOf`・`eventSummary`。`internal/readmodel/text.go` に文の組
- [x] 1.6 説明文: `internal/mcpserver/text_tools.go` の `dListEvents` (`testdata` の golden も)・`internal/cli/text_help_status.go` の `events`
- [x] 1.7 文書: `docs/cli.md` (種類の表・欄・知らない `kind` は飛ばす・本文の読み方)、`docs/mcp.md` の `list_events`、受け入れた案の読み方 (design.md 3.1)、`docs/usecases.md` (発言・受け入れ・頼みごとを拾い `lane` で起こす例。`after` に渡す id と `start`。既に見張っているエージェントがいれば二重に起こさないよう、先に `yugao status --watchers` か `get_status` の `watchers` を見る)、`docs/en/`
- [x] 1.8 テスト (design.md 6 章)
- [ ] 1.9 archive して `npm run -s spec:validate`

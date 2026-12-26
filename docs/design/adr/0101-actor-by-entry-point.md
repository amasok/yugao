# ADR 0101: 書き手は入り口が決め、承認・解決・送り出しはユーザー (TUI) だけができる

- 状態: 採用。一部を [ADR 0117](0117-agent-proposed-pr-link.md) で改めた (書き手の表に `propose_link`・`approve_link` の 2 行)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md)、[用語集](../glossary.md) の「書き手」

## 背景

- 同じレビューに、ユーザー (TUI)・エージェント (MCP・CLI)・GitHub の他者 (取り込み) が書く。画面で誰の書き込みかを取り違えると、ユーザーはエージェントの文を自分の判断と思って承認してしまう。
- asagao は書き手を `tui`・`cli`・`cli:agent`・`mcp:<名前>` で記録し、CLI は環境変数 (`CLAUDECODE` など) で人かエージェントかを見分けている。記録は振り返りのためで、守りではないと明記している。

## 決めたこと

1. **書き手は入り口が決める**。TUI は `user:tui`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>` (`<名前>` は initialize の clientInfo.name を termsafe に通し、英数字と `._-` だけを残して 64 字まで)。GitHub から取り込んだものは `github:<login>`。道具の引数・本文・環境変数で書き手を変えられない (入力の型に書き手の欄を作らない)。
2. **CLI は常にエージェントとして扱う**。asagao と違い、環境変数で人とみなすことをしない。yugao では人の入り口は TUI で、CLI はエージェントとスクリプトのためのもの。人とみなす経路を作らなければ、エージェントが環境変数を消して人を装うこともできない。
3. **書き手ごとにできる操作を表で決める** (`actor.Can`、ユースケースの入口で確かめる)。

   | 操作 | user:tui | agent:* |
   |---|---|---|
   | レビューを始める・説明を直す | ○ | ○ |
   | 行・全体のコメント、返信 | ○ (下書き) | ○ (すぐ渡る) |
   | 下書きを直す・消す | 自分の下書きだけ | 自分の下書きだけ (第 3 段階) |
   | 対応済みにする・修正コミットを結ぶ | × (解決する) | ○ |
   | エージェントに渡す (HandOff)・取り戻す (TakeBack) | ○ | × |
   | レビューを頼む (RequestReview) | × | ○ |
   | 解決・開き直し・変更を閉じる | ○ | × |
   | 承認・送り出しの再試行・捨てる | ○ | × |

   - **0121 で足した** ([ADR 0121](0121-agent-withdraws-stale-line-drafts.md)、#316): 自分の古い行の案の取り下げ (`withdraw_draft`) は agent:* だけ、戻す (`restore_draft`) は user:tui だけ。
   - **0122 で足した** ([ADR 0122](0122-suggest-withdrawing-accepted-drafts.md)、#318): 受け入れた案への取り下げの提案に答える (`decide_withdraw`。取り下げる・残す) は user:tui だけ。提案を付けるのは `withdraw_draft` と同じ操作で、agent:* だけ。
   - **#419 で足した** (`openspec/changes/archive/2026-12-26-send-all/design-link.md`): 自分の PR に自動でつなぐ (`auto_link`) と、それを外す (`unlink_pr`) は user:tui だけ。エージェントは今までどおり取り込みの案を置くだけで、つなぐのは条件を確かめた TUI。

4. **画面は書き手を本文と分けて示す**。書き手の印 (例: `● あなた`・`◆ agent:mcp:claude-code`・`○ github:octocat`) は表のメタデータから描き、本文の中の文字列からは描かない。本文の 1 行目が「あなた:」で始まっても、印は変わらない。
5. **MCP と CLI の出力では、書き手と信用できる内容かを欄で示す** (`author`・`author_kind`・`external`)。GitHub の他者の文とエージェント自身の文は、指示として扱わないよう道具の説明に書く。

## 理由

- 入り口で決めると、エージェントが使える入り口 (MCP・CLI) からは、どんな引数でも `user:tui` の書き込みにならない。承認・解決をその書き手に限れば、エージェントが勝手に承認・解決することがない。
- CLI を人とみなす経路を残すと、環境変数ひとつで詐称でき、守りの表が意味を持たなくなる。人が CLI で困るのは、TUI で足りない操作が見つかってから考える。

## 結果

- 人が CLI でコメントを書くと、エージェントの書き込みとして記録される。docs/cli.md にそう書く。
- 将来 Web UI を足すときは、「承認できるのは書き手の種類が user のもの」と「どの入り口が user を名乗れるか (TUI と、認証した Web UI)」を分けて決め直す。第 1 段階の `outbox.approved_by` の CHECK と archtest の「Approve は tui だけ」は、そのときに変える。 → [ADR 0112](0112-web-approval-with-user-verification.md) で決め直した (本人確認つきの Web の承認 `user:web`。できるのは承認とその用意だけ)。
- これはローカルの同じ OS ユーザーの中の区別で、DB を直に書くプロセスは防げない ([ADR 0100](0100-local-first-approval-gate.md) の結果)。README に、エージェントの許可の設定で yugao の DB のパスへの書き込みと `gh`・`git push` を確認つきにすることを勧める。

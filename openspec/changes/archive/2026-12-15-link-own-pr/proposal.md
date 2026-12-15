# yugao の外で出した自分の PR を、エージェントの案と人の承認で取り込む (`link-own-pr`)

振る舞いを足す変更。Issue #169 (本文と、Issue のコメントで決まった質問 1〜9。すべて推奨案) に応える。今の取り込み (TUI の `L`・`N`、`openspec/changes/archive/2026-12-04-review-response/` の design.md 2.5、ADR 0108 の 7)、ほかの人の PR のレビュー (`openspec/changes/archive/2026-12-06-review-others/`)、ブラウザの承認 (`openspec/changes/archive/2026-12-07-web-approval/`、ADR 0112)、承認の中身の版 2 (`openspec/changes/archive/2026-12-15-pr-edit/`) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

- yugao を使う前や yugao の外で出した自分の PR を取り込めるのは、TUI の `N`・`L` と横断の画面だけ。MCP の `start_review` に自分の PR の番号を渡すと `ErrOwnPR` で断る。
- エージェントに既存の PR の指摘への対応を頼むたびに、人が TUI に移って取り込む。ほかの承認はダッシュボードから Web で済ませているので、ここだけ TUI に移ることになる。

## 何を変えるか

1. **取り込みの案** (質問 1 の A): MCP の `start_review` に `pr` を渡し、その PR が viewer の、登録のリポジトリの、fork でない開いた PR なら、断らずに自分の変更 (`role = mine`、`open`) を作り、新しい表 `link_proposals` に案 (PR の番号・node id・head・base・head の oid・作者・題) を置く。結び付きには署名しない (`changes.pr_number` は空のまま)。手元に head のブランチがなければ断る (質問 3 の A)。同じ head の開いた変更があれば、その変更に案を付ける (質問 4 の A)。
2. **承認の前** (質問 2 の A): 変更は `open` のままで、手元の読み (`get_review`・`get_diff`・`list_threads`) と手元の相談は今までどおり使える。`sync_reviews` は「取り込みの承認待ち」で断り、GitHub を読まない (ADR 0108 の 7 のまま)。案がある間は PR を出す画面 (`publish_pr`) を開かない。
3. **確認の画面 `link_pr`** (TUI の `L`・`yugao web`): 開くときに GitHub から PR を読み直し、PR の番号・題・head・base・head の oid・作者が自分であることを出す。指紋 (質問 5) はリポジトリ・PR の番号と node id・head と base・head の oid・作者が viewer であること・viewer の id・変更の id。承認の直前にもう一度読み、指紋が違えば承認しない。承認すると、今の `L` と同じ署名で結び (変更は `published`)、取り込む。GitHub には何も書かない。
4. **書き手**: 案を置くのはエージェントだけ (新しい Op `propose_link`)。承認は `user:tui` と `user:web` だけ (新しい Op `approve_link`)。`user:web` は今の `L`・`N` (`link_pr`) はできないまま。
5. **Web の承認の記録** (質問 6): `web_approvals` に種類 `link_pr` と指紋を残す。承認した案は `link_proposals` に承認の id・書き手・時刻・指紋とともに残し、`approval show` の `recorded` に `kind: "link_pr"` で出す。
6. **`approval show --json` の版 2** (質問 8): `screens[].kind` に `link_pr` (`tui_key` は `L`)、`left_to_tui` に `pr_author`・`pr_head` を足す。#166 で上げた版 2 にまとめ (まだリリースしていない)、版 1 では `link_pr` を出さず `hidden_screens` に数える。`approval list` も同じ。
7. **マイグレーション 14**: 表 `link_proposals` を作り、`web_approvals` に `kind`・`fingerprint` の列を足す。outbox は作り直さない。
8. **ADR 0117** (質問 7): ADR 0112 の表の「取り込み」の `user:web` を「本人確認つきの `link_pr` の承認だけ ○」に、ADR 0101 の表に `propose_link` (agent だけ) と `approve_link` (user だけ) を足す。
9. CLI に `review start --pr` は作らない (質問 9)。CLI には GitHub のトークンがない。

詳しくは design.md (流れ・データ・案・画面と指紋・承認・守り・段・決めること) と design-ui.md (TUI・Web・MCP・CLI・`approval show` の形とモック、文書、テスト)。

## やらないこと

- fork からの PR・1,000 コミットを超える PR・閉じた PR の取り込み (今と同じく断る)。
- エージェントの入口から refs を書くこと (手元にないブランチを GitHub から取ってくる、など)。
- 承認の前に GitHub のスレッドを読むこと、GitHub のスレッドへの `draft_reply`。
- エージェントが案を承認・署名する口。CLI から案を置く口。
- 今の `L`・`N`・横断の画面の「自分の PR」の行の振る舞いを変えること (案があるときの `L` だけが確認の画面を開く)。
- 横断の画面に案の印を出すこと。

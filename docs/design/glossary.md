# 用語集 (ユビキタス言語)

コード・仕様・Issue・レビューで同じ言葉を使うための一覧。日本語の用語を文書と画面で使い、英語の名前をコード (型・関数・表・JSON のキー) で使う。「コードの名前」は予定の名前で、実装で変わったらここも直す。

## レビューの対象

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| リポジトリ | repository / `repo` | レビューするコードの置き場所。レビューのデータ (store) はリポジトリごとに、git の共通ディレクトリの下の `yugao/` に置く (ADR 0106)。GitHub の `owner/name` は store の `repo_meta` に持つ |
| store | store / `store.Store` | レビューのデータの SQLite (`<git の共通ディレクトリ>/yugao/yugao.db`)。同じリポジトリの worktree は同じ store を使う |
| 変更 | change / `review.Change` | レビューの対象のまとまり。リポジトリ・base のブランチ・head のブランチ (または PR の head) を持つ。流れ 1 で作った変更は、PR を出すと同じ変更のまま PR に結び付く |
| 閉じる | close / `Close` | 変更をやめること。スレッドは残り、同じブランチで始め直せる。ユーザーだけができる |
| 役割 | role / `Change.Role` | 変更が誰のものか。`mine` (自分のブランチ。流れ 1・2) と `theirs` (他者の PR。流れ 3) |
| base / head | base / head | 差分の左 (元) と右 (新)。base は base のブランチと head の merge-base のコミット |
| PR | pull request / `PullRef` | GitHub の pull request。変更に、番号と node id で結び付く |
| 見た head | reviewed head / `Change.ReviewedOID` | ユーザーが最後に「エージェントに渡す」をしたときの head のコミット。「前回から」の差分の左になる |

## スレッドとコメント

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| スレッド | thread / `review.Thread` | 1 つの話題のコメントの列。位置を持つもの (行のスレッド) と持たないもの (全体のスレッド) がある |
| 指摘 | finding | 直すことを求めるスレッド。画面と文書の言葉で、型は `Thread` と同じ |
| コメント | comment / `review.Comment` | スレッドの中の 1 つの書き込み。書き手・本文・状態を持つ |
| 下書き | draft / `CommentDraft` | まだ相手に渡していないコメント。ユーザーの下書きは「エージェントに渡す」で渡り、エージェントが GitHub 向けに書いた下書きは承認で送られる |
| 返信 | reply | 既にあるスレッドへのコメント |
| 解決 | resolve / `ThreadResolved` | スレッドを閉じること。ユーザーだけができる |
| 対応済み | addressed / `ThreadAddressed` | エージェントが「直した」と示した印。解決ではない。ユーザーが見て解決するか、返信して戻す |
| 修正コミット | fix commit / `FixLink` | 指摘を直したコミット。コミットメッセージの trailer `Yugao-Thread: <スレッドの id>` か、`mark_addressed` で結ぶ |
| ブロック | block | Markdown の段落・見出し・リストの項目・コードブロック・表・引用・区切り線。Markdown のファイルのプレビューでコメントを付ける単位 ([ADR 0107](adr/0107-markdown-preview-anchor.md)) |
| 整形 / 生 | rendered / raw | Markdown を glamour で描いた表示と、元の文字のままの表示。`m` で切り替える |
| 外部のコメント | external comment / `Comment.External` | GitHub から取り込んだ他者のコメント。信用できない入力として扱う (第 2 段階から) |

## 受けたレビューへの対応 (第 2 段階)

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 取り込み | sync / `app.SyncPR` | GitHub の PR の状態・レビュー・スレッド・コメントを読んで、ローカルに写すこと。GitHub には書かない ([ADR 0108](adr/0108-pr-sync-ownership.md)) |
| GitHub のスレッド | GitHub thread / `Thread.Origin = github` | GitHub の review thread を写したスレッド。GitHub の node id を持つ |
| 会話のスレッド | conversation / `gh_subject = conversation` | PR の会話 (PR へのコメントとレビューの本文) を、1 つの変更に 1 つだけのスレッドにまとめたもの |
| 返信の下書き | reply draft / `GHReply` | GitHub のスレッド (と会話のスレッド) に送るための下書き。エージェントかユーザーが書き、ユーザーが承認して送る。ローカルのやりとりのコメント (`sent_local`) とは別のもの |
| 取り下げ | withdraw / `WithdrawDraft` | 頼まれた見直しの中で、エージェントが自分の古い行の案を送るものから外すこと。文と理由は残る。人が案を消す「捨てる」(`Discard`) とは別の操作 ([ADR 0121](adr/0121-agent-withdraws-stale-line-drafts.md)) |
| 戻す | restore / `RestoreDraft` | 取り下げられた案を、人が受け入れ待ちに戻すこと。受け入れるのは別の操作 |
| 取り下げの提案 | suggested withdrawal / `WithdrawSuggestion` | 人が受け入れて送っていない案に、書いたエージェントが理由を付けて「取り下げてはどうか」と示すこと。案は動かず、決めるのは人 ([ADR 0122](adr/0122-suggest-withdrawing-accepted-drafts.md)) |
| 残す | keep / `KeepSuggested` | 取り下げの提案を人が断ること。案は送るものに入ったままで、同じ案にはもう提案できない |
| 送るもの | picked | ユーザーが対応の画面で「送る」に入れた返信の下書き。確認の画面の初めの選択になる |
| 渡さない | hold | ユーザーが「エージェントに渡さない (対応しない)」と決めた GitHub のスレッド。関係者でない人と bot だけのスレッドは初めから渡さない |
| 返事がまだ | awaiting / `gh_awaiting` | 解決されておらず、GitHub の最後のコメントが viewer 以外の人のものである GitHub のスレッド。GitHub の値だけで決まる |
| PR の結び付き | PR link / `pr_link_sig` | ローカルの変更と GitHub の PR の対応。ユーザーが結んだ (PR を作った・`L` で結んだ) ときに承認の鍵で署名する |
| 早送り | fast-forward / `app.FastForward` | GitHub のブランチにだけあるコミットを fetch し、手元のブランチ (と、それをチェックアウトしている作業ツリー) を進めること。手元にだけあるコミットがあるとき (分かれた) はしない ([ADR 0110](adr/0110-fast-forward-without-repo-commands.md)) |
| 対応の画面 | respond view | GitHub のスレッドごとに「指摘 → ローカルのやりとり → 返信の下書き → 修正の差分」を縦に並べて見る画面 |

## コードの位置

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 位置 | anchor / `anchor.Anchor` | 行のスレッドが指す場所。ファイルのパス・side・行 (と始めの行)・そのときのコミットの組。GitHub の review comment と同じ意味にする ([ADR 0105](adr/0105-anchor-and-outdated.md)) |
| side | side / `anchor.Side` | 差分のどちら側の行か。`LEFT` (base の側、消した行) と `RIGHT` (head の側、足した行と前後の行) |
| 元の位置 | original anchor | スレッドを作ったときの位置。あとから変えない |
| 今の位置 | current anchor | 今の head に当て直した位置。head が変わるたびに計算し直す |
| 当て直し | re-anchor / `anchor.Map` | 元の位置を、新しい head の行に写すこと |
| outdated | outdated / `Anchor.Outdated` | 指していた行そのものが変わった・消えたため、今の head に写せない印。元のコミットの差分で表示する |

## 番とラウンド

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 番 | turn / `Change.Turn` | 今どちらが動く番か。`user` (ユーザーがレビューする番) と `agent` (エージェントが直す番) |
| エージェントに渡す | hand off to agent / `HandOff` | ユーザーの下書きをまとめて渡し、番をエージェントにすること (ローカルの提出) |
| レビューを頼む | request review / `RequestReview` | エージェントが直し終えて、番をユーザーに戻すこと |
| ラウンド | round / `Round` | 1 回の「渡す → 直す → 頼む」。番号で数える |
| 待ち受け | wait / `WaitForTurn` | エージェントが自分の番になるまで待つこと (MCP の `wait_for_review`) |

## 書き手

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 書き手 | actor / `actor.Actor` | 書き込みをした者。入り口が決める ([ADR 0101](adr/0101-actor-by-entry-point.md)) |
| ユーザー | user / `user:tui` | TUI から書いた人 |
| Web の承認 | web approval / `user:web` | 本人確認 (WebAuthn) を通って、手元のブラウザから承認した人。できるのは承認とその用意だけ ([ADR 0112](adr/0112-web-approval-with-user-verification.md)) |
| エージェント | agent / `agent:cli`・`agent:mcp:<名前>` | CLI か MCP から書いたもの。`<名前>` は MCP の initialize の clientInfo.name を洗ったもの |
| GitHub の利用者 | GitHub user / `github:<login>` | GitHub から取り込んだコメントの書き手 (第 2 段階から) |

## GitHub への送り出し

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 送り出し | outbox / `outbox.Op` | GitHub への書き込み (push・PR の作成・返信・レビューの提出・merge) を、送る前に溜めておく表と、その 1 行 |
| 承認 | approval / `Approval` | ユーザーが TUI で「この内容を送ってよい」と決めた記録。内容の指紋 (digest) を持つ |
| 承認の関門 | approval gate | 承認がなく、または承認の指紋と今の内容が合わない操作を送らない決まり ([ADR 0100](adr/0100-local-first-approval-gate.md)) |
| 指紋 | digest / `Approval.Digest` | 送る内容 (本文・head の oid・送り先) から作る SHA-256。承認のあとに内容が変わったことを見つける |
| 送れたか分からない | unknown / `verify` | タイムアウトなどで、GitHub に届いたか分からない状態。次に送る前に照合する |
| 照合 | reconcile | 送れたか分からない作成について、GitHub に既にあるかを探して決めること |
| 印 | marker / `outbox.Marker` | 照合のために、PR の本文や投稿の末尾に入れる HTML のコメント `<!-- yugao:op=<乱数 22 字> -->`。書き手が自分 (viewer) のものだけを信じる |
| fast-forward だけの push | fast-forward push | リモートのブランチを書き換えない push。yugao の既定 |

## 入り口

| 用語 | 英語 / コードの名前 | 意味 |
|---|---|---|
| 入り口 | entry point | TUI (`internal/tui`)・Web の承認 (`internal/webui`)・CLI (`internal/cli`)・MCP サーバー (`internal/mcpserver`) |
| ユースケース | use case | 入り口が呼ぶ app 層の操作 (`internal/app`)。入り口に依存しない |
| 読み取りモデル | read model / `readmodel` | 入り口が表示に使う型。app の読み取り (`Query` など) が返す |
| 集約 | aggregate | 1 つのトランザクションで守る決まりのまとまり。変更・ラウンド・スレッド・PR の写し・承認と送り出しの操作 ([集約と不変条件](aggregates.md)) |
| 腐敗防止層 | anti-corruption layer | 外 (git・GitHub・ホストのファイル・外のコマンド) の形を内側の型に読み替える adapter。`gitrepo`・`github` と `ghsync`・`workspace`・`approvalkey` など ([コンテキストマップ](context-map.md)) |
| 横断の画面 | cross-repo view / `app.Cross`・`tui.CrossModel` | リポジトリの外のフォルダで TUI を開いたときの画面。全体の登録のリポジトリの store を読むだけで開いて、変更を 1 つの一覧に出す。書くのは自分の PR の取り込みと、利用者が確かめた移行だけ (ADR 0111・[0113](adr/0113-global-registry-and-bare-worktrees.md)) |
| 登録 | registration / `workspace.Registry`・`app.Registration` | 横断の画面に出すリポジトリの一覧。全体で 1 つの `$XDG_CONFIG_HOME/yugao/repos.toml` に、GitHub の `owner/name` と実体のパスを持つ (無い間は古いフォルダごとの `folders.toml` を読むだけで使う、ADR 0113)。フォルダとリポジトリには何も置かない |

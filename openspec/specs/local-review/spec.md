# local-review Specification

## Purpose
ローカルのレビューの振る舞いの基準。変更 (ブランチ) のレビューを始める、行・範囲・全体のコメントとスレッド、下書きと番の受け渡し (ラウンド)、対応済みと解決、修正コミットの結び付け (trailer `Yugao-Thread:`)、head が変わったときの位置の当て直しと outdated、リポジトリごとの store の置き場所と守り、PR を出したあとの往復 (GitHub のスレッドを渡す・渡さない、返信の下書き) を書く。コンテキストは「ローカルレビュー」「コードの位置」「ローカルの保存」(docs/design/context-map.md)。今の実装は `internal/domain/review`・`anchor`・`actor`、`internal/app`、`internal/store`、`internal/gitrepo`。第 1 段階の変更 `local-self-review` (archive) から作り、第 2 段階の変更 `review-response` (archive) で足した。

## Requirements

### Requirement: 変更のレビューを始める
yugao は、手元のリポジトリのブランチについて、題と head・base のブランチを受けて変更 (`chg_…`) を、そのリポジトリの git の共通ディレクトリの下の store に作り、始めたときの head を記録し、番をユーザーにする (MUST)。head は作業ディレクトリの HEAD でなく `refs/heads/<head>` から読む。head のブランチが base のブランチと同じとき、head に base にないコミットがないとき、同じリポジトリと head のブランチの開いた変更か PR を出した変更が既にあるとき、ブランチの名前が `git check-ref-format --branch` を通らない・`-` で始まる・termsafe に通すと変わるときは、作らずに断る。head の既定は今のブランチ、base の既定はリポジトリの既定のブランチ。
根拠: 実装で書く (design.md 2・4・5 章)

#### Scenario: エージェントが実装を終えて始める
- **WHEN** `feat/x` に main にないコミットが 3 つある状態で、エージェントが `yugao review start --title "X を足す"` を実行する
- **THEN** 番がユーザー、ラウンドが 0、`head_oid` が `feat/x` の今の oid の変更ができ、TUI の一覧に「あなたの番」で出る

#### Scenario: worktree で実装したブランチを、ルートから始める
- **WHEN** ルートのディレクトリで起動した MCP サーバーに、エージェントが `.worktrees/feat-x` で実装した `feat/x` を `start_review` の `head: "feat/x"` で渡す
- **THEN** `head_oid` が `refs/heads/feat/x` の oid の変更ができる

#### Scenario: worktree の中で head を省いて始める
- **WHEN** `.worktrees/feat-x` (ブランチ `feat/x`) の中で、`--head` を付けずに `yugao review start --title "X"` を実行する
- **THEN** head のブランチが `feat/x` の変更ができる (メインの作業ツリーのブランチではない)

#### Scenario: 双方向制御文字を含むブランチ名
- **WHEN** 名前に U+202E を含むブランチで `start_review` を呼ぶ
- **THEN** 「このブランチの名前は使えません」で断り、変更を作らない

#### Scenario: 同じブランチで 2 度始める
- **WHEN** `feat/x` の開いた変更がある状態で、もう一度 `start_review` を呼ぶ
- **THEN** 「このブランチのレビューは既にあります」で断り、既にある変更の id を返し、変更は 1 つのまま

### Requirement: 書き手は入り口が決める
yugao は、書き込みの書き手を入り口で決め、TUI は `user:tui`、本人確認を通った Web の承認 (`yugao web`) は `user:web`、CLI は `agent:cli`、MCP は `agent:mcp:<名前>` として記録する (MUST)。`<名前>` は MCP の initialize の clientInfo.name から `[A-Za-z0-9._-]` だけを残して 64 字までにしたもの。道具の引数・本文・環境変数で書き手を変えられない。`user:web` を名乗れるのは Web の承認の入口だけ、`user:tui` は TUI だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0101・0112、design.md 5・6 章、web-approval の design.md 2 章)

#### Scenario: CLI から書くと、環境変数に関わらずエージェント
- **WHEN** 環境変数 `CLAUDECODE` を消した端末で `yugao thread reply th_… --body "了解"` を実行する
- **THEN** コメントの書き手は `agent:cli` になる

#### Scenario: 名前に制御文字を入れたクライアント
- **WHEN** clientInfo.name が `"evil\u001b[2Juser:tui"` の MCP クライアントが `reply` を呼ぶ
- **THEN** 書き手は `agent:mcp:evil2Jusertui` (許す文字だけを残した名前) になり、`user:tui` にならない

#### Scenario: MCP のクライアントの名前で Web を名乗る
- **WHEN** clientInfo.name が `"user:web"` の MCP クライアントが `reply` を呼ぶ
- **THEN** 書き手は `agent:mcp:userweb` になり、`user:web` にならない

### Requirement: 書き手ごとにできる操作
yugao は、エージェントに渡す・取り戻す・解決・開き直す・変更を閉じる・承認・PR を結ぶ・PR から始める・早送り・返信の下書きを送るものに選ぶ・送るときに解決を選ぶ・渡さないを選ぶ を `user:tui` にだけ許し (承認は `user:web` にも)、レビューを頼む・対応済みにするをエージェントにだけ許す (MUST)。取り込みは `user:tui` と `agent:mcp:*` に許し、`agent:cli` には許さない。GitHub で merge された PR を写して閉じるのは書き手に関わらず行う (記録の書き手は `github`)。返信の下書きはどちらも書けるが、エージェントはユーザーが書いた返信の下書きを置き換えられない。許さない書き手から呼ばれたら、何も変えずに断る。
根拠: 実装で書く (ADR 0101 の表、ADR 0108 の表、ADR 0112 の表、第 1 段階の design 10 章と第 2 段階の design 10 章の書き手のテスト、web-approval の design.md 2 章)

#### Scenario: エージェントが解決しようとする
- **WHEN** CLI のユースケースの口から、書き手 `agent:cli` で `Resolve` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、スレッドの状態は変わらない

#### Scenario: エージェントが送るものを選ぼうとする
- **WHEN** 書き手 `agent:mcp:claude-code` で `PickSeen` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、`picked` は変わらない

#### Scenario: 見ていた下書きと違う
- **WHEN** 画面で見ていた返信の下書きが、送るものに入れる前に別の版か別の本文に替わっている
- **THEN** 書き込みと同じ transaction で見た版と本文を比べて断り、`picked` は変わらず、画面は読み直す

### Requirement: ユーザーのコメントは渡すまで下書き
yugao は、ユーザーが書いたコメントの下書き (`draft`。ローカルのスレッドを会話にする前に書いたもの) を、エージェントに渡すまで、MCP と CLI の読み取り (スレッド・概要・待ち受けの結果) に出さない (MUST)。下書きは書いた本人だけが直せて消せる。ただ 1 つの下書きを消すと、そのスレッドも消える。PR を出す前の自分の変更で人が新しく書くものは下書きにせず、ローカルのスレッドの会話にする。
根拠: 実装で書く (aggregates.md のスレッドの 5)。会話にすることは review-layout の design-local.md 3 章

#### Scenario: 書きかけの指摘はエージェントに見えない
- **WHEN** 渡していない下書きだけのローカルのスレッドがある状態で、エージェントが `list_threads` を呼ぶ
- **THEN** そのスレッドもコメントも出力に含まれない

### Requirement: エージェントに渡す
yugao は、番がユーザーで、下書きか `needs_agent` のスレッドが 1 つ以上あるとき、ユーザーの「エージェントに渡す」で、下書きをすべて `sent_local` にし、渡す GitHub のスレッドのコメントをエージェントに見えるようにし、見た head を今の head にし、ラウンドを 1 つ進め、番をエージェントにすることを 1 つのトランザクションで行う (MUST)。`needs_agent` の決め方は「needs_agent のスレッド」。変更が `open` か、PR が開いている `published` のときに渡せる。
根拠: 実装で書く (aggregates.md の変更の 4、第 2 段階の design 4.2・4.3)。ローカルのスレッドの `needs_agent` は review-layout の design-local.md 6.2

#### Scenario: 指摘をまとめて渡す
- **WHEN** 下書きが 3 つある状態で、ユーザーが TUI で `s` を押して y で確かめる
- **THEN** 3 つのコメントがラウンド 1 の `sent_local` になり、番がエージェントになり、エージェントの `wait_for_review` の結果にその 3 つのスレッドが `needs_agent: true` で含まれる

#### Scenario: 会話で書いたスレッドを渡す
- **WHEN** ローカルのスレッドに人が会話で書き、agent がまだ答えていない状態で、ユーザーが `s` を押して y で確かめる
- **THEN** 番がエージェントになり、`wait_for_review` の結果にそのスレッドが `needs_agent: true` で含まれる

#### Scenario: 渡すものがない
- **WHEN** 下書きも `needs_agent` のスレッドもない状態 (未解決のスレッドの最後の動きはどれもエージェントのもの) で、ユーザーが `s` を押す
- **THEN** 「渡す指摘がありません」と出し、番もラウンドも変わらない

#### Scenario: 取り込んだ指摘を渡す
- **WHEN** PR を出した変更に、関係者の octocat の未解決の GitHub のスレッドが 2 つ取り込まれた状態で、ユーザーが `s` を押して y で確かめる
- **THEN** 番がエージェントになり、`wait_for_review` の結果にその 2 つのスレッドが `needs_agent: true`・`origin: "github"` で含まれる

#### Scenario: bot と外部の人の指摘は渡らない
- **WHEN** bot のコメントだけの会話のスレッドと、`authorAssociation: NONE` の人のスレッドと、関係者のスレッドがある状態で `s` を押す
- **THEN** 確かめに「外部の人の指摘 1 件と bot 1 件は渡しません」と出て、関係者のスレッドだけが渡る

#### Scenario: 自分で答えると決めたスレッド
- **WHEN** ユーザーが自分で返信の下書きを書いた GitHub のスレッドと、「送るときに解決」を選んだ GitHub のスレッドだけがある状態で、ユーザーが `s` を押す
- **THEN** 「渡す指摘がありません」と出る

### Requirement: レビューを頼む・取り戻す
yugao は、番がエージェントのとき、エージェントの「レビューを頼む」で、head を読み直してからラウンドを閉じ、頼んだときの head とまとめの文を記録し、番をユーザーにする (MUST)。番がユーザーのときの頼みは、「番が自動で戻ったあとのレビューの頼み」に当たるもののほかは断る。番がエージェントのとき、ユーザーは「取り戻す」で番をユーザーに戻せ、そのラウンドは取り戻したとして閉じる。
根拠: 実装で書く (aggregates.md の変更の 4、ADR 0104)

#### Scenario: 直し終えて頼む
- **WHEN** エージェントが修正コミットを 2 つ積み、`request_review` に `message: "2 件直しました"` を付けて呼ぶ
- **THEN** 番がユーザーになり、TUI の概要に「エージェントのまとめ (ラウンド 1): 2 件直しました」と出る

#### Scenario: 番でないときに頼む
- **WHEN** 番がユーザーで、今のラウンドが自動で戻したものでない状態で、エージェントが `request_review` を呼ぶ
- **THEN** 「いまはユーザーの番です」で断り、何も変えない

### Requirement: スレッドの状態
yugao は、スレッドの状態を `open`・`addressed` (対応済み)・`resolved` (解決) で持ち、エージェントは `open` を `addressed` にでき、ユーザーは `resolved` にする・`open` に戻すことができる (MUST)。ユーザーが `addressed` か `resolved` のスレッドに返信すると `open` に戻る。エージェントの返信は状態を変えない。`addressed` にするには、修正コミットの結び付けか返信が 1 つ以上要る。
根拠: 実装で書く (aggregates.md のスレッドの 4・6)

#### Scenario: 何もせずに対応済みにしようとする
- **WHEN** エージェントが `commits` も `body` も付けずに `mark_addressed` を呼ぶ
- **THEN** 「修正コミットか返信が要ります」で断り、状態は `open` のまま

#### Scenario: 対応済みに納得しない
- **WHEN** `addressed` のスレッドに、ユーザーが「まだ境界が違う」と返信して渡す
- **THEN** スレッドは `open` に戻り、次の `wait_for_review` の結果に含まれる

### Requirement: 行のスレッドの位置は差分の中の行に限る
yugao は、行のスレッドの位置を `path`・`side` (`LEFT`・`RIGHT`)・`start_line`・`line`・`commit_oid` で持ち、作るときの head の差分の hunk の中の行だけを指せるようにする (MUST)。範囲は同じ hunk・同じ side の中に限り、`start_line` は `line` 以下。元の位置はあとから変えない。
根拠: 実装で書く (ADR 0105、design.md 4 章)

#### Scenario: 差分の外の行
- **WHEN** エージェントが、変わっていないファイルの 10 行目に `add_comment` を呼ぶ
- **THEN** 「差分の中の行だけにコメントできます」で断り、スレッドを作らない

### Requirement: 位置の当て直しと outdated
yugao は、head が変わったとき、行のスレッドの元の位置を新しい head に写して今の位置を書き、指していた範囲の行が変わった・消えた・今の差分の hunk の外に出たときは outdated にする (MUST)。範囲の外だけが変わったときは、ずらした行番号を今の位置にする。一度 outdated になったスレッドは、head が戻っても outdated のまま。
根拠: 実装で書く (ADR 0105、`anchor.Map` の表のテスト)

#### Scenario: 上に行を足すとずれて付き直る
- **WHEN** 42 行目のスレッドがある状態で、エージェントが同じファイルの 10 行目に 3 行足すコミットを積み、レビューを頼む
- **THEN** スレッドの今の位置は 45 行目になり、outdated にならない

#### Scenario: 指していた行を書き換える
- **WHEN** 42 行目のスレッドがある状態で、エージェントが 42 行目を書き換えるコミットを積む
- **THEN** スレッドは outdated になり、TUI では元のコミットの差分で「outdated (元のコミット …)」と出る

### Requirement: 修正コミットの結び付け
yugao は、変更の範囲 (`base_oid..head_oid`) のコミットのメッセージの trailer `Yugao-Thread: <スレッドの id>` と、`mark_addressed` で渡した oid から、スレッドに修正コミットを結ぶ (MUST)。merge のコミット、範囲の外のコミット、形の合わない trailer の値、別の変更のスレッドの id は結ばず、警告に出す。履歴の書き換えで oid が変わったとき、trailer の結び付けは新しい oid に付け直し、明示の結び付けで範囲から消えたものは `lost` の印を付けて残す。
根拠: 実装で書く (ADR 0102、aggregates.md のスレッドの 6)

#### Scenario: trailer で結ぶ
- **WHEN** エージェントが `Yugao-Thread: th_01J…` を書いたコミットを積み、レビューを頼む
- **THEN** そのスレッドの修正コミットにそのコミットが `source: trailer` で出て、TUI の `F` でそのコミットだけの差分を見られる

#### Scenario: rebase で oid が変わる
- **WHEN** trailer で結んだコミットと明示で結んだコミットがある状態で、ブランチを rebase して oid を変える
- **THEN** trailer のものは新しい oid に付き直り、明示のものは `lost: true` で残る

### Requirement: 前回からの差分
yugao は、直前に閉じたラウンドの見た head から今の head までの差分 (「前回から」) を出す (MUST)。見た head が今の head の履歴にないときは、その旨を出して全体の差分を出す。
根拠: 実装で書く (aggregates.md のラウンドの 2、design.md 3.3)

#### Scenario: 2 ラウンド目のレビュー
- **WHEN** ラウンド 1 を渡したあと、エージェントが 2 コミット積んで頼み、ユーザーが差分の範囲を「前回から」にする
- **THEN** その 2 コミットの変更だけが差分に出る

### Requirement: 差分は手元の git から外部のコマンドを動かさずに作る
yugao は、差分を手元の git の `diff` に `--no-ext-diff --no-textconv` を付けて作り、git を引数の配列で呼び (シェルを通さない)、`-` で始まる ref と `git check-ref-format` を通らない ref を断る (MUST)。差分の出力が 16 MiB を超えたとき、または 200,000 行を超えたときは、解析せずに「差分が大きすぎるので読みません」で止める。
根拠: 実装で書く (design.md 4 章)

#### Scenario: リポジトリが外部の diff を設定している
- **WHEN** `.gitattributes` と `.git/config` で外部の diff ドライバーを設定したリポジトリの変更の差分を開く
- **THEN** 外部のコマンドは動かず、git の通常の差分が出る

### Requirement: 大きさの上限
yugao は、コメントの本文を 1〜65,536 バイト、題を 1 行の 256 字まで、説明を 65,000 バイトまで、1 つの変更のスレッドを 2,000 まで、1 つのスレッドのコメントを 500 までに限り、超えるものは保存せずに断る (MUST)。
根拠: 実装で書く (design.md 8 章)

#### Scenario: 長すぎる本文
- **WHEN** エージェントが 65,537 バイトの本文で `reply` を呼ぶ
- **THEN** 「本文が長すぎます (65,536 バイトまで)」で断り、コメントを作らない

### Requirement: 変更を閉じる
yugao は、ユーザーの「閉じる」で変更の状態を `closed` にし、閉じた変更のスレッドとコメントは残して編集できなくする (MUST)。終わっていない送り出しの操作がある変更は閉じない。閉じた変更と同じブランチで、新しい変更を始められる。
根拠: 実装で書く (design.md 3.6)

#### Scenario: やめた変更を閉じて始め直す
- **WHEN** `feat/x` の開いた変更をユーザーが TUI の `X` で閉じ、エージェントが `feat/x` で `start_review` を呼ぶ
- **THEN** 新しい変更ができ、閉じた変更は一覧の「閉じた」にスレッドごと残る

### Requirement: 読み直し
yugao は、変更の head と merge-base を、store のある共通ディレクトリの `refs/heads/<head>` と base の remote 追跡の ref から読み直し、読み始めたときの `head_oid` と同じであることを条件に書き込む (MUST)。条件が合わなければ読み直してやり直し、古い head で新しい head を上書きしない。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 2 つの読み直しが重なる
- **WHEN** head が A のときに読み直しを始め、書く前に head が B になって別の読み直しが B を書く
- **THEN** 最初の読み直しは A を書かず、変更の `head_oid` は B のまま

### Requirement: store の置き場所
yugao は、レビューのデータを `git rev-parse --path-format=absolute --git-common-dir` の実体のパスの下の `yugao/yugao.db` に置き、`yugao/` と `yugao/backups/` を 0700、`yugao.db`・`-wal`・`-shm`・ロック・写しのファイルを 0600 で作る (MUST)。git を呼ぶときは `GIT_DIR`・`GIT_COMMON_DIR`・`GIT_WORK_TREE`・`GIT_NAMESPACE` などの環境変数を外す。同じリポジトリの worktree は同じ store を使い、submodule はそれ自身の共通ディレクトリの store を使う。
根拠: 実装で書く (ADR 0106)

#### Scenario: worktree で同じ store
- **WHEN** ルートで `start_review` した変更があり、`.worktrees/feat-x` の中で `yugao review list --json` を実行する
- **THEN** その変更が出る

#### Scenario: エージェントの環境に GIT_DIR がある
- **WHEN** 環境変数 `GIT_DIR` に別のリポジトリの `.git` を入れて、リポジトリ A のディレクトリで `yugao review list --json` を実行する
- **THEN** リポジトリ A の store の変更が出て、別のリポジトリに `yugao/` はできない

### Requirement: store を開く前の確かめ
yugao は、store を開く前に、共通ディレクトリ・`yugao/`・`yugao.db` の種類 (シンボリックリンクでないこと)・持ち主 (今の利用者)・権限 (共通ディレクトリは `mode & 0022 == 0`、`yugao/` は `mode & 0077 == 0`) を確かめ、起動した場所が作業ツリーの中かを確かめ、合わなければ開かずに理由を出す (MUST)。bare のリポジトリにつないだ worktree の中は作業ツリーとして開き、store はその共通ディレクトリ (bare のフォルダ。名前は `.git`・`.bare`・`<name>.git` を問わない) の下に置く。bare のリポジトリの中 (作業ツリーなし) では開かない。開いたあとにもう一度確かめ、開く前と同じものでなければ閉じて断る。
根拠: 実装で書く (ADR 0106、ghq-anywhere の design-bare.md 4 章)

#### Scenario: 権限が広い
- **WHEN** `.git/yugao` の権限が 0755 の状態で `yugao` を起動する
- **THEN** 「`.git/yugao` の権限が広すぎます (0700 にしてください)」と出し、開かない

#### Scenario: bare につないだ worktree
- **WHEN** `repo/.git` が bare で、worktree `repo/main` と `repo/feat` のそれぞれで `yugao review list` を動かす
- **THEN** どちらも開き、store は 1 つの `repo/.git/yugao/yugao.db` で、同じ変更が出る

#### Scenario: bare リポジトリ
- **WHEN** bare のリポジトリの中 (作業ツリーなし) で `yugao review list` を動かす
- **THEN** 「bare のリポジトリです。worktree の中で開いてください」と出し、`yugao/` を作らない

#### Scenario: submodule
- **WHEN** submodule のディレクトリで `start_review` を呼ぶ
- **THEN** 変更は `<親>/.git/modules/<名前>/yugao/yugao.db` にでき、親のリポジトリの store には出ない

#### Scenario: store の置き場所がシンボリックリンク
- **WHEN** `.git/yugao` が別のディレクトリへのシンボリックリンクの状態で `yugao` を起動する
- **THEN** 「`.git/yugao` がシンボリックリンクなので開きません」と出し、リンク先に何も書かない

### Requirement: 渡すスレッドの中の外部のコメント
yugao は、渡す GitHub のスレッドの中でも、関係者でない人と bot のコメントをエージェントに見せず、viewer と関係者 (bot でない) のコメントだけを見せる (MUST)。ユーザーが「渡す」(`give`) を選んだスレッドだけ、すべてのコメントを見せる。
根拠: 実装で書く (第 2 段階の design 4.3、#18)

#### Scenario: 渡すスレッドの中の外部の人と bot のコメントは見せない
- **WHEN** 関係者の octocat が始めたスレッドに、bot と `authorAssociation: NONE` の人がコメントを足した状態で、ユーザーが `s` で渡す
- **THEN** エージェントの出力のそのスレッドには octocat のコメントだけが出て、bot と外部の人のコメントは出ない。ユーザーがそのスレッドを `n` で「渡す」にしてから渡すと、すべて出る

### Requirement: PR を出したあとの往復
yugao は、PR が開いている `published` の変更で、ローカルのコメントと返信・渡す・取り戻す・レビューを頼む・対応済みにする・返信の下書き・渡さないの選びを使えるようにする (MUST)。説明を直す (`UpdateDescription`) は、自分の変更では変更の題と本文を書き換えずに、GitHub に送らない書き換えの案を置き (spec agent-interface)、ほかの人の PR では断る。GitHub のスレッドの解決と開き直しはローカルではせず、送り出しで解決する。変更を閉じるのは、PR が閉じているときだけ。`closed` の変更では、第 1 段階のとおりどれも断る。
根拠: 実装で書く (第 2 段階の design 4.1、pr-edit の design.md 3.2)

#### Scenario: PR を出したあとに対応済みにする
- **WHEN** 番がエージェントの `published` の変更で、エージェントが GitHub のスレッドに修正コミットを付けて `mark_addressed` を呼ぶ
- **THEN** スレッドが `addressed` になり、修正コミットが結ばれる

#### Scenario: PR を出したあとに説明を直す
- **WHEN** `published` の自分の変更で、エージェントが `update_description` を呼ぶ
- **THEN** 変更の題と本文は変わらず、書き換えの案が置かれ、偽の GitHub には何も届かない

### Requirement: 渡さない
yugao は、GitHub のスレッドと会話のスレッドに「渡さない」の選び (`auto`・`hold`・`give`) を持ち、`auto` では viewer 以外のコメントがどれも関係者でない人か bot のもののときに渡さず、`hold` は渡さず、`give` は渡す (MUST)。選びを変えられるのは `user:tui` だけで、取り込みで viewer 以外の新しいコメントが入ったら `hold` を `auto` に戻す。
根拠: 実装で書く (第 2 段階の design 4.2)

#### Scenario: 対応しないと決めた会話
- **WHEN** 会話のスレッドで `n` を押して「渡さない」にする
- **THEN** そのスレッドは未対応に数えられず、渡しても含まれない

#### Scenario: 新しい指摘で戻る
- **WHEN** 「渡さない」にした GitHub のスレッドに、octocat が新しいコメントを付けてから取り込む
- **THEN** 選びが `auto` に戻り、未対応に数えられる

### Requirement: GitHub への返信の下書き
yugao は、GitHub のスレッドと会話のスレッドに、送っていない返信の下書きを 1 つだけ持たせ、`DraftReply` でなければ作り、あれば本文を置き換える (MUST)。本文は 1〜65,000 バイトにする。エージェントが書くと、`open` のスレッドを `addressed` にし、`picked` と「送るときに解決」を外す。ユーザーが書き直したときは外さない。エージェントが書いた下書きは受け入れ待ちの提案で、人が受け入れる (`accepted_at`) まで送るの選びの初めに入らず、受け入れたあとはエージェントが書き換えられない。ユーザーが書いた下書きは初めから送るに入れる (`picked = 1`)。返信できない (GitHub で返信が許されていない・消えた) スレッド、ローカルのスレッド、エージェントに渡していないスレッド (エージェントが書くとき) には作れない。下書きを送る操作が送れていない (`pending`・`sending`・照合待ち) 間は、直すことも消すこともできない。
根拠: 実装で書く (第 2 段階の design 4.4)

#### Scenario: エージェントが返信を下書きする
- **WHEN** エージェントが、渡された `open` の GitHub のスレッドに `draft_reply` で「直しました」を書く
- **THEN** 返信の下書きができ、スレッドは `addressed` になり、偽の GitHub には何も届かない

#### Scenario: ユーザーが書いた下書きは置き換えない
- **WHEN** ユーザーが TUI で書き直した返信の下書きに、エージェントが `draft_reply` を呼ぶ
- **THEN** 「ユーザーが書いた返信の下書きがあります」で断り、本文は変わらない

#### Scenario: 選んだあとにエージェントが書き換えた
- **WHEN** ユーザーが `a` で送るに入れ `t` で解決も選んだ返信の下書きを、エージェントが `draft_reply` で書き換える
- **THEN** `picked` と「送るときに解決」が両方外れる

#### Scenario: ユーザーが直しても選びは残る
- **WHEN** ユーザーが送るに入れた返信の下書きを、対応の画面の `e` で直して保存する
- **THEN** `picked` は外れない

#### Scenario: 送っている途中
- **WHEN** 返信の操作が照合待ち (`pending` と `verify`) の間に、エージェントがその下書きに `draft_reply` を呼ぶ
- **THEN** 「送っている途中です」で断り、本文は変わらない

#### Scenario: ローカルのスレッドには作れない
- **WHEN** エージェントが `origin = local` のスレッドに `draft_reply` を呼ぶ
- **THEN** 「GitHub のスレッドではありません」で断る

### Requirement: ほかの人の PR の変更
yugao は、ほかの人の PR を `role = theirs` の変更として持ち、1 つの PR に開いた変更を 1 つにし、PR の作者が viewer の PR では `theirs` の変更を作らない (MUST)。作者が viewer の PR は、エージェントの `start_review` では取り込みの案 (自分の変更と未承認の案) にし、TUI では「自分の PR は、自分の変更として扱います」で断る。`theirs` の変更では、説明の更新・レビュアーの案・PR を出す・merge・早送り・結び付け直し・取り込みの案と承認を「ほかの人の PR では使えません」で断り、ローカルのコメント・返信・渡す・頼む・閉じるは第 1 段階のまま使える。差分は `merge-base(base, head)...head` で、第 1 段階の差分の作り方と位置の決まりのまま。根拠: 実装で書く (design-theirs.md 1 章、link-own-pr の design.md 3 章)

#### Scenario: 自分の PR を始めようとする
- **WHEN** TUI のほかの人の PR の道で、作者が viewer の PR の番号で始めようとする
- **THEN** 変更は作られず「自分の PR は、自分の変更として扱います」と出る

#### Scenario: 自分の PR をエージェントが始める
- **WHEN** エージェントが MCP の `start_review` に、作者が viewer の PR の番号を渡す
- **THEN** `theirs` の変更はできず、`role = mine` の `open` の変更と未承認の取り込みの案ができる

#### Scenario: 説明を直そうとする
- **WHEN** `theirs` の変更で `update_description` を呼ぶ
- **THEN** 「ほかの人の PR では使えません」で断られ、何も変わらない

### Requirement: ほかの人の PR の結び付きと移行
yugao は、ほかの人の PR の結び付きを `role` を含む新しい版 (`yugao-pr-link-v2`) で結び付きの鍵で署名し、`mine` は今の版のままにして、それぞれの確かめは自分の版だけを受け付ける (MUST)。`changes` の作り直しの移行は、接続を 1 つに固定して外部キーを止め (止まったことを確かめてから)、commit の前に `foreign_key_check` が空なことを確かめ、同じ接続で戻す。
根拠: 実装で書く (design-theirs.md 1.2・1.3)

#### Scenario: role を書き換える
- **WHEN** store で `theirs` の変更の `role` を `mine` に書き換える
- **THEN** 結び付きが合わず、PR を出す画面・merge の画面・確認の画面のどれも開かない

#### Scenario: 移行で行が変わらない
- **WHEN** 第 2 段階の変更・スレッド・送り出しの行がある store を移行する
- **THEN** すべての行の値が前と同じで、`foreign_key_check` は空

### Requirement: GitHub に送る行の下書き
yugao は、`theirs` の変更で、位置 (差分の中の行) を指定した下書きから、コメントのないローカルのスレッドと GitHub に送る下書き (`gh_replies`) を作れ、会話のスレッドの下書きをレビューの本文として扱う (MUST)。ローカルのやりとりのコメントは GitHub に送らない。書き手の決まり (エージェントはユーザーの下書きを置き換えない、エージェントが本文を変えると送るの選びを外す) は返信の下書きと同じ。行の下書きは 1 つの変更に 100 まで。
根拠: 実装で書く (design-review.md 1 章)

#### Scenario: エージェントが行の下書きを書く
- **WHEN** エージェントが `draft_reply` に `path`・`line` と本文を渡す
- **THEN** その位置のローカルのスレッドと下書きができ、偽の GitHub には何も届かない

#### Scenario: 差分の外の位置
- **WHEN** 差分の hunk の外の行で `draft_reply` を呼ぶ
- **THEN** 「差分の中の行だけを指せます」で断られる

#### Scenario: 会話にコメントのない PR で本文を書いて送る
- **WHEN** 会話にまだコメントのない、ほかの人の PR のレビューを始め、エージェントかユーザーが会話のスレッドに本文を下書きし、ユーザーが行のコメントなしで種類 (コメント・承認・変更を求める) を選んで承認する
- **THEN** 会話のスレッドは初めからあり (取り込み直しても 1 つ)、偽の GitHub には本文だけのレビューが 1 つ届く

#### Scenario: 本文も行のコメントもないコメント・変更を求める
- **WHEN** 本文も行のコメントも選ばずに、種類をコメントか変更を求めるにして承認する
- **THEN** 手元で「本文か行のコメントが要ります」で断られ、偽の GitHub には何も届かない (承認だけは空で送れる)

### Requirement: Web の書き手にできるのは承認だけ
yugao は、書き手 `user:web` に承認の 4 つ (PR を出す・返信を送る・merge・ほかの人の PR のレビュー) を本人確認の証を受け取る承認の口 (`ApproveVerified`) からだけ許し、ほかに許すのは確認の画面を作るときの読み直しと送る前の取り込み (承認の用意) だけにする (MUST)。本人確認の証を受け取らない承認の口は `user:web` を断り、本人確認の証を受け取る口は `user:web` 以外を断る。
根拠: 実装で書く (ADR 0112、web-approval の design.md 2 章)

#### Scenario: Web の書き手が承認のほかをする
- **WHEN** 書き手 `user:web` で `Resolve` か `HandOff` を呼ぶ
- **THEN** 断り、スレッドと番は変わらない

#### Scenario: 本人確認の証なしに Web の書き手で承認する
- **WHEN** 書き手 `user:web` で、本人確認の証を受け取らない `Approve` を呼ぶ
- **THEN** 断り、送り出しの行は増えない

### Requirement: PR のある変更では書いたものをすべて下書きにする
yugao は、PR のある変更 (`theirs` と、`mine` の `published`) で人が書く行のコメント・GitHub のスレッドへの返事・レビュー全体のコメント・会話のコメントを、すべて GitHub に送る下書き (`gh_replies`) として持ち、人が書いた下書きを初めから送るに入れる (MUST)。送る前の確認で外して承認した下書きはローカルのメモ (`memo = 1`) として消さずに残し、次の確認で入れ直せるようにする。PR の前の自分の変更で人が書くものはローカルのスレッドの会話にし、ローカルのスレッドへの書き込みは PR を出したあとも会話のままにする (GitHub に送らない)。自分の PR の差分の新しい行のコメントは、送れないのでローカルのスレッドの会話にする (今までのローカルのメモは消さずに残す)。
根拠: 実装で書く (tui-redesign の design-send.md 1 章)。ローカルのスレッドは review-layout の design-local.md 3・7 章

#### Scenario: 外して承認するとメモになる
- **WHEN** 下書き 3 つのうち 1 つを送る前の確認で外して `y` で承認する
- **THEN** 偽の GitHub には 2 つだけが届き、外した 1 つは store にローカルのメモとして残る

#### Scenario: メモを入れ直す
- **WHEN** 次の送る前の確認で、そのメモを `space` で入れて承認する
- **THEN** そのメモが送られ、メモの印が外れる

### Requirement: agent の提案は人が受け入れるまで送らない
yugao は、agent が置いた行のコメント・スレッドへの返事・レビュー全体のコメントを受け入れ待ちの提案 (`picked = 0`、`accepted_at` なし) として持ち、人 (書き手 `user:*`) が受け入れる・直して受け入れる・捨てるを選べるようにする (MUST)。受け入れても書き手の記録 (agent) は残し、直して受け入れたときは書き手を人にする。捨てた提案は送らず、会話の記録として残す。agent は受け入れ・捨てるを行えず、受け入れた下書きを書き換えられない。
根拠: 実装で書く (design-agent.md 2 章)

#### Scenario: agent が自分の提案を受け入れようとする
- **WHEN** MCP の agent が、自分の置いた提案を受け入れる操作を呼ぼうとする
- **THEN** そのような道具は無く、CLI の `agent:cli` からも受け入れられない

#### Scenario: 受け入れた下書きを agent が書き換える
- **WHEN** 人が受け入れた返信案に、agent が `draft_reply` を呼ぶ
- **THEN** 「受け入れた下書きは書き換えられません」で断り、文は変わらない

### Requirement: agent との会話を store に残す
yugao は、変更ごとの agent との会話を `agent_messages` に持ち、書き手を入り口が決め (人・MCP の agent・CLI の agent・設定のコマンドの答え)、1 つの発言を 1〜65,536 バイト、1 つの変更に 2,000 件までにし、行を指す発言は差分の中の行だけを受け付ける (MUST)。会話は GitHub に送らない。agent が読む会話には、人が渡していない他者の文を含めない。
根拠: 実装で書く (design-agent.md 1 章、design.md 7.3)

#### Scenario: 差分の外の行を指す
- **WHEN** agent が `post_message` で差分の hunk の外の行を指す
- **THEN** 「差分の中の行だけを指せます」で断る

#### Scenario: 相談の答えが残る
- **WHEN** 差分の横の agent の欄で聞き、答えを受け取ってから画面を閉じて開き直す
- **THEN** 問いと答えが agent のタブの会話に残っている

### Requirement: agent に頼みごとをする
yugao は、人が自分の PR では返信案 (`reply`) と指摘を直す (`fix`)、PR の前の自分の変更では `fix` とレビュー (`review`)、他人の PR では `review`、どの変更でも `ask` を、対象のスレッドと 2 KiB までの一言を添えて頼めるようにし、`agent_requests` に積む (MUST)。頼めるのは書き手 `user:*` だけで、1 つの変更に開いた頼みごと (`queued`・`taken`) は 3 つまで。対象は agent に渡したことにする。agent は受け取り (`taken`)、終えたこと (`done`・`failed`・`withdrawn`) と 4 KiB までの申告を書け、理由を添えて `queued` に戻せるが、頼みごとを作れない。結果の文と戻した理由は申告として出す。
根拠: design-agent.md 3・4 章、#242・#243 (agent-watch)、#262 (local-canvas)

#### Scenario: 返信案を頼んで受け取る
- **WHEN** 人が自分の PR で `@r` を選び、未返信のスレッド 2 つと一言を添えて頼み、MCP の agent が `take_request` のあとに `draft_reply` を 2 つ置いて `finish_request` を呼ぶ
- **THEN** ダッシュボードの承認待ちに返信案が 2 つ受け入れ待ちで出て、偽の GitHub には何も届いていない

#### Scenario: agent が頼みごとを作ろうとする
- **WHEN** CLI の `agent:cli` が頼みごとを作る操作を試みる
- **THEN** そのような命令は無く、`agent_requests` に行は増えない

#### Scenario: 戻された頼みごと
- **WHEN** agent が頼みごとを `release`・`note: "prj-b の担当です"` で戻す
- **THEN** 4 承認待ちの頼みごとの行に「戻されました (agent の申告: prj-b の担当です)」と出る

### Requirement: 指摘を直す worktree
yugao は、PR のある変更の `fix` の頼みごとで、自分の PR (head のリポジトリが同じもの) の今の head から、メインの作業ツリーの下の `.worktrees/yugao-fix-<owner>-<name>-<PR>` にブランチ `yugao/fix-<PR>` の worktree を、フックを動かさず、global・system・リポジトリ・worktree の設定のどこかに外のコマンドを動かす設定 (filter・fsmonitor など) があれば作らずに断って作る (MUST)。作ったあとにその worktree で git を動かすとき (書きかけの確かめ) は、毎回その設定を確かめ直し、消すときは worktree の中で git を動かさない。yugao が作った印のない worktree・シンボリックリンクは使わず、消さない。PR の前の変更の `fix` では worktree もブランチも作らない。
根拠: 実装で書く (design-agent.md 5 章、design.md 7.4)

#### Scenario: fork の PR
- **WHEN** head のリポジトリが fork の自分の PR で `@f` を頼む
- **THEN** 「fork の PR は直せません」で断り、worktree を作らない

#### Scenario: 作ったあとに worktree の設定を足す
- **WHEN** agent が worktree の `config.worktree` に `filter.x.clean` を足したあとで、人が受け入れる
- **THEN** yugao はその worktree で git を動かさず、「worktree の設定が変わりました」と出す

#### Scenario: フィルターの設定がある
- **WHEN** リポジトリの設定に `filter.lfs.smudge` がある状態で `@f` を頼む
- **THEN** worktree を作らずに断り、わけを出す

### Requirement: 指摘を直す worktree は確かめた設定だけで扱う
`fix` の worktree のファイルを読み書きする git には、1 回だけ読んで確かめた設定だけを渡し、確かめたあとに書き足されたものを読ませない (MUST)。
根拠: ADR 0118 (#258)

#### Scenario: 作っている間に書き足された設定
- **WHEN** worktree を作っている間に、リポジトリの設定か属性に filter が書き足される
- **THEN** その filter は動かない

### Requirement: 指摘を直した結果を確かめる
yugao は、worktree を作った `fix` の頼みごとを agent が終えたとき、ブランチの先が頼んだときの head の子孫で、コミットが 20 まで、差分が 200 ファイル・2 MiB までであることを、メインの共通ディレクトリの git のオブジェクトで確かめてから結果にし、合わなければ `failed` にする (MUST)。
根拠: 実装で書く (design-agent.md 5.2)

#### Scenario: 子孫でないコミット
- **WHEN** agent が、頼んだときの head の子孫でないコミットで `finish_request` を呼ぶ
- **THEN** 頼みごとは `failed` になり、そのコミットは送る前の確認に出ない

### Requirement: 一言で頼む
yugao は、頼みごとの種類 `ask` を、開いたどの変更 (PR の前の自分の変更・自分の PR・他人の PR) にも積めるようにしなければならない (MUST)。`ask` はスレッドを取らず、一言は 1 バイト〜2 KiB の UTF-8 で空は断る。同じ変更に開いた `ask` は 1 つまで。レーンの付いた TUI で頼んだときは (`ask` に限らず)、変更のレーンが空ならその TUI のレーンを付ける。
根拠: Issue #243・#242 (agent-watch の design-ask.md 5 章・design-wait.md 3.3、決めること Q4・Q5)

#### Scenario: PR の前の変更に一言で頼む
- **WHEN** 人が PR を出す承認を待っている自分の変更 (PR の前) で `@` を開き、`a` で「コミットを 2 つに分けて」と頼む
- **THEN** `kind: "ask"` の頼みごとが積まれ、`wait_for_request` で返り、`events` の `agent_request` の行は `request_kind: "ask"` で一言を持たない

#### Scenario: 空の一言
- **WHEN** 人が `a` を選んで一言を書かずに頼む
- **THEN** 「一言を書いてください」で断り、行は増えない

### Requirement: ローカルのスレッドは agent との会話
yugao は、PR を出す前の自分の変更で人が差分の行と変更全体に立てるスレッドの初めの書き込み (PR のあとの自分の PR の新しい行も) と、ローカルのスレッド (自分の変更の、GitHub に結んでいないスレッド) に人が書くものを、下書きにせずそのスレッドの agent との会話 (`say`、スレッドに結ぶ) として 1 つのトランザクションで書き、すぐ agent に見えるようにする (MUST)。書いても番とラウンドは変えず、解決・対応済みのスレッドに書くと開き直す。まだ渡していない人の下書きのあるスレッドに書くときは、下書きも agent に見せるかを人に確かめ、見せるときは同じトランザクションで下書きを送ったものにする。書いた発言は直せず消せない。ローカルのスレッドとその会話は、PR を出したあとも GitHub に送らない。
根拠: review-layout の design-local.md 3・5・7 章 (2026-12-21 の見直し)

#### Scenario: 行に書くとすぐ agent に届く
- **WHEN** PR を出す前の自分の変更で、人が差分の行に `c` で「ここは nil でよい?」と書き、agent が `list_messages` を `wait_sec` で待っている
- **THEN** スレッドとその発言 (`thread` 付き) が 1 つのトランザクションで書かれ、待ちがその発言で返り、コメントの下書きはできず、番もラウンドも変わらない

#### Scenario: 下書きのあるスレッドに書く
- **WHEN** 今まで書いて渡していない下書きのあるローカルのスレッドに、人が `r` で書いて確かめに N と答える
- **THEN** 何も書かれず、下書きは下書きのまま

#### Scenario: 解決したスレッドに書く
- **WHEN** 解決したローカルのスレッドに人が `r` で書く
- **THEN** スレッドが開き直り、発言がそのスレッドの会話に入る

### Requirement: 案の版を残す
yugao は、agent が受け入れ待ちの自分の返信案か対応案を書き直すとき、前の文を版として残し (スレッドと案の種類ごとに番号を 1 から上げ、20 版まで。超えたら古い版から消す)、今の版の番号を案と一緒に持つ (MUST)。人の受け入れ・直して受け入れは版を増やさない。捨てた版と、人が消した返信の下書きも版として残し、捨てた・消した・送ったあとに置いた案は前の版の続きの番号にする。捨てた・受け入れた記録には案の種類と版を持つ。前の版の文は人の画面にだけ出し、agent の道具には版の番号だけを出す。
根拠: review-layout の design-thread.md 3・6 章 (#248)

#### Scenario: 書き直すと版が上がる
- **WHEN** agent が同じスレッドに `draft_reply` を 3 回呼ぶ
- **THEN** 今の返信案は版 3 で、版 1 と 2 の文が残っている

#### Scenario: 捨てたあと置き直す
- **WHEN** agent が置いた返信案の版 1 を人が捨て、agent がもう一度返信案を置く
- **THEN** 新しい返信案は版 2 で、捨てた版 1 の文が残っている

#### Scenario: 21 回書き直す
- **WHEN** agent が同じスレッドの返信案を 22 回置く
- **THEN** 残る前の版は 20 で、一番古い版 1 は消えている

### Requirement: 対応案の受け入れは人だけ
yugao は、対応案を受け入れる・直して受け入れる・捨てるを人 (`user:tui`) にだけ許し、人が読んだ版と今の版が違えば断り、そのまま受け入れるときは読んだ本文と今の本文が違っても断り、受け入れた時刻と書き手を残し、捨てた文を会話に記録として残す (MUST)。受け入れた対応案も (題・本文のスレッドの書き換え案を除く)、人は受け入れ済みと確かめたうえで捨てられ (確かめを経ない捨て方は断る。文は版として残す)、そのあと agent は新しい対応案を置ける。対応案を受け入れたあとに結ばれた修正コミットは、その対応案のあとの修正として読めるようにする (結び付けの記録は今の修正コミットのまま)。
根拠: review-layout の design-thread.md 4 章 (#248)、#253

#### Scenario: 読んだあとに書き直された案
- **WHEN** 人が対応案の版 2 を読んで受け入れる前に、agent がその対応案を版 3 に書き直し、人が版 2 を読んだとして受け入れる
- **THEN** 受け入れは断られ、対応案は版 3 の受け入れ待ちのまま

#### Scenario: agent が対応案を受け入れようとする
- **WHEN** `agent:cli` の書き手で対応案を受け入れる操作を呼ぼうとする
- **THEN** そのような命令と道具は無く、app の操作も書き手を断る

#### Scenario: 受け入れた対応案を捨てる
- **WHEN** 人が受け入れた対応案 (版 1) を `x` で捨て、そのあと agent が `plan` を付けて `draft_reply` を呼ぶ
- **THEN** 版 1 の文は版として残り、新しい対応案が版 2 の受け入れ待ちで置かれる

#### Scenario: 受け入れたあとの修正
- **WHEN** 人が対応案を受け入れ、そのあと trailer `Yugao-Thread:` でそのスレッドを名指したコミットが取り込まれる
- **THEN** スレッドの読みで、そのコミットが対応案のあとの修正として返る

### Requirement: needs_agent のスレッド
yugao は、`needs_agent` のスレッドを、ローカルのスレッドでは TUI の「agent の返事待ち」(review-tui の「ローカルのスレッドの状態は 4 つ」) のもの、GitHub のスレッドと会話のスレッドでは第 2 段階の design 4.2 の条件 (開いている・消えていない・渡さないでない・ユーザーが書いた返信の下書きも解決の選びもない・最後の書き手がユーザーか viewer 以外の bot でない人) を満たすものとし、エージェントに渡す・`wait_for_review`・`list_threads --needs-agent` で同じ決め方を使う (MUST)。
根拠: 実装で書く (第 2 段階の design 4.2)。ローカルのスレッドは review-layout の design-local.md 6.2

#### Scenario: 会話の発言を数える
- **WHEN** agent が最後にコメントしたローカルのスレッドに、人が会話で書く
- **THEN** そのスレッドは `list_threads --needs-agent` に出る

### Requirement: PR の前の変更で直すを頼む
yugao は、PR の前の自分の変更の `fix` を、その変更の解決していないローカルのスレッド 1〜50 を対象に積み、worktree を作らず、受け取った agent に変更のブランチの名前を渡す (MUST)。agent は変更のブランチに直接コミットし、コミットは `Yugao-Thread` の行で対象のスレッドに結ぶ。この `fix` を commit を付けて終えることは断り、人が受け入れる結果は作らない。別の変更のスレッド・GitHub のスレッド・解決したスレッド・題と本文を指すスレッドは対象にできない。渡していない下書きのあるスレッドは、人に確かめてから下書きも渡す。
根拠: #262 (カンプ 2)、local-canvas の design-ask.md 4 章、#253

#### Scenario: 未解決のスレッドを直す
- **WHEN** 人が PR の前の変更で `@` の `f` を選んで未解決のスレッド 2 つを頼み、agent が受け取って、それぞれに `Yugao-Thread` の行を書いた 2 つのコミットを変更のブランチに積んで終える
- **THEN** 2 つのスレッドに修正コミットが結ばれ、`.worktrees/` にもブランチにも yugao が作ったものは無く、GitHub には何も届いていない

#### Scenario: commit を付けて終える
- **WHEN** agent が PR の前の `fix` を `commit` を付けて `finish_request` で終えようとする
- **THEN** 断られ、頼みごとは作業中のままで、commit なしで終えられる

#### Scenario: 頼む間に PR が結ばれる
- **WHEN** PR の前の変更で `fix` を積む間に、その変更に PR が結ばれる
- **THEN** 頼みごとは積まれず、変更が変わったことが出る

#### Scenario: 本文を指すスレッドは頼めない
- **WHEN** 本文を指すスレッドを対象にして `fix` を積もうとする
- **THEN** 断られ、頼みごとは積まれない

### Requirement: PR の前の変更でレビューを頼む
yugao は、PR の前の自分の変更に、スレッドを取らない `review` の頼みごとを積めるようにし、agent が見つけたことは agent が立てるローカルのスレッドとして出す (MUST)。PR を出したあとの自分の変更の `review` と、PR の前の変更の `reply` は断る。
根拠: #262 (カンプ 2)、local-canvas の design-ask.md 3 章

#### Scenario: 出す前にレビューを頼む
- **WHEN** 人が PR の前の変更で `@` の `r` を選んで頼み、agent が受け取って `add_comment` で行のスレッドを 1 つ立てて終える
- **THEN** 差分のその行の下に agent の書いたスレッドが未解決で出て、ダッシュボードのその変更の行に `●1` が出て、`…` は出ず、差分でそのスレッドの枠にカーソルを乗せて戻ると「未解決 1」に替わる

#### Scenario: PR の前の返信案
- **WHEN** PR の前の変更に `reply` の頼みごとを積もうとする
- **THEN** 「返信案は PR を出したあとに頼めます」で断り、行は増えない

### Requirement: 送り終えた行の下書きのスレッドを人の一覧に出さない
yugao は、`theirs` の変更の行の下書きのために作ったローカルのスレッドを、下書きを送り終えて解決になり、中身 (コメント・生きている下書き・対応案・会話・修正のリンク) が無く、送った下書きが GitHub の下書きのレビューに積んだままでも消えてもおらず、viewer が最初のコメントを書いた同じ文 (yugao の印と末尾の空白を除く) の GitHub のスレッドが手元にあるときだけ、人が見る一覧と数から外す (MUST)。それまでは「送った」と出す。agent の読み (`list_threads`・`yugao thread list`) と承認の記録は変えず、store からも消さない。
根拠: review-parity の design.md 3.2 (#278)

#### Scenario: 送って取り込んだ
- **WHEN** 行の下書き 2 つをレビューとして送り、そのあと取り込む
- **THEN** TUI の概要とコメントのタブに出るのは GitHub のスレッド 2 つだけで、空の「解決」のスレッドは出ない

#### Scenario: 取り込みの途中で送り終わった
- **WHEN** 同じファイルに前から viewer のスレッドがある PR で、送る前に GitHub を読んだ取り込みが、行の下書きを送ったあとに書かれる
- **THEN** 送った行のスレッドは「送った」と出て残り、次の取り込みで GitHub のスレッドが入ると外れる

#### Scenario: agent には送ったことが見える
- **WHEN** agent が書いた行の下書きを送って取り込んだあと、agent が `list_threads` を呼ぶ
- **THEN** 送った下書きのスレッドが、送った (`posted`) 下書きの文とともに今までどおり返る

#### Scenario: 積んだ下書きのレビューが消えた
- **WHEN** GitHub の下書きのレビューに積んだ行のコメントが、Submit されずに GitHub で消されたあとに取り込む
- **THEN** スレッドは外れず、今と同じく開き直して出る

### Requirement: 下書きを書いたときの head を持つ
yugao は、GitHub に送る下書き (`gh_replies`) に、本文を書いた・書き直したときの変更の head を記録し、受け入れるだけでは変えない (MUST)。この記録が無い前の下書きは、head が分からないものとして扱う。
根拠: review-parity の design.md 3.5 (#278)

#### Scenario: 受け入れても head は変わらない
- **WHEN** agent がレビュー全体のコメントの案を書いたあとに作者が push し、取り込んでから人が案を `a` で受け入れる
- **THEN** 下書きの head は、agent が書いたときの head のまま

### Requirement: 題と本文を指すスレッド
yugao は、自分の開いている変更 (PR のあとも) で、人が PR の題か本文の行 (範囲も) を指すローカルのスレッドを、初めの書き込みと 1 つのトランザクションで立てられるようにする (MUST)。指す先は今の題と本文 (PR の前は変更のもの、PR のあとは書き換えの案があればその値、なければ GitHub の写し) で、画面が読んだ題と本文が今と違えば断って何も書かない。ほかの人の PR・閉じた変更・本文の範囲の外の行・書き手が agent のときは断る。このスレッドは agent との会話で、GitHub には送らず、`fix` の頼みごとの対象にしない。
根拠: body-threads の design.md 3 章 (#253)

#### Scenario: 本文の行に書く
- **WHEN** PR を出す前の自分の変更で、人が本文の 3〜5 行目を指して「長すぎる」と書き、agent が `list_messages` を `wait_sec` で待っている
- **THEN** スレッドと発言が一緒に書かれ、待ちがその発言で返り、番とラウンドは変わらない

#### Scenario: 読んだあとに本文が変わった
- **WHEN** 人が本文の画面を開いたあとに本文が書き換わり、前の画面の行を指して書く
- **THEN** 「本文が変わりました。読み直してください」で断られ、スレッドも発言も残らない

#### Scenario: PR を出しても GitHub に載らない
- **WHEN** 題と本文にスレッドのある変更の PR を出す
- **THEN** 偽の GitHub に届く題・本文・コメントのどれにも、スレッドの文が無い

### Requirement: 題と本文のスレッドは書き換えに追随する
yugao は、題か本文がどの口から書き換わっても、読むときに前の本文と今の本文の行の差からスレッドの今の行を求める (MUST)。指した行が変わっていなければ、増えた・減った行の分だけ動かす。指した行が変わったか消えたときは「書き換わった行」とし、書き換わった所の終わりの行 (いつも本文の行数の中) に元の文を添えて出し、スレッドを解決にも消しもしない。
根拠: body-threads の design.md 3.3 (#253)

#### Scenario: 上に行が足される
- **WHEN** 本文の 5 行目を指すスレッドがあり、本文の先頭に 2 行足される
- **THEN** スレッドは 7 行目を指し、「書き換わった行」にはならない

#### Scenario: 指した行が書き換わる
- **WHEN** 本文の 5 行目を指すスレッドがあり、5 行目の文が変わる
- **THEN** スレッドは「書き換わった行」になり、元の 5 行目の文と一緒に未解決のまま読める

#### Scenario: 本文が大きく縮む
- **WHEN** 40 行の本文の 30〜38 行目を指すスレッドがあり、本文が 5 行に書き換わる
- **THEN** スレッドは 1〜5 行目のどれかで「書き換わった行」として読め、画面から消えない

### Requirement: 書き換え案の受け入れで題と本文を書き換える
yugao は、題・本文のスレッドの書き換え案を、人 (`user:tui`) が受け入れるか直して受け入れたときにだけ題と本文に入れる (MUST)。人が見た版・案の文・もとの題と本文を、書き込みと同じトランザクションで store の今の値と比べ、1 つでも違えば断って何も変えない。通れば、題と本文の書き換え・会話の記録・待つ agent への出来事・スレッドの解決 (解決済みならそのまま) を一緒に行う。PR のあとは GitHub に送らず、人が書いた書き換えの案として置く。受け入れた書き換え案は捨てられない。
根拠: body-threads の design.md 4.3・4.5 (#253)

#### Scenario: 受け入れる
- **WHEN** PR を出す前の変更で、人が書き換え案 v2 を見て受け入れる
- **THEN** 変更の本文が v2 の文になり、スレッドは解決になり、会話に受け入れた記録が残る

#### Scenario: 見たあとに agent が書き直した
- **WHEN** 人が v2 を見ている間に agent が v3 を置き、人が v2 を見たとして受け入れる
- **THEN** 断られ、題と本文は変わらず、v3 が受け入れ待ちのまま

#### Scenario: 同じ本文に 2 つの案
- **WHEN** 2 つのスレッドに同じ本文をもとにした案があり、人が片方を受け入れてから、もう片方を受け入れようとする
- **THEN** もう片方は「もとの本文が変わりました」で断られ、本文は初めに受け入れた文のまま

### Requirement: 全部に答えたら番を戻す
yugao は、PR を出す前の自分の変更で番がエージェントのとき、エージェントがスレッドに答える書き込み (返信・会話・対応済み・案・頼みごとの終了) か、ユーザーの解決・頼みごとの取り消しのあとに「agent の返事待ち」のローカルのスレッドが 1 つも無ければ、同じトランザクションでラウンドを閉じて番をユーザーに戻す (MUST)。渡したあとに足されたスレッドも数える。頼まれた head・まとめ・「前回から」の起点は書かない。修正コミットの trailer が結ばれただけでは戻さない。ほかの人の PR と PR を出したあとの変更では戻さない。
根拠: 実装で書く (#254、turn-return の design.md 2・3 章)

#### Scenario: 会話だけで答える
- **WHEN** 2 つのスレッドを渡した変更で、エージェントが両方に `post_message` の `thread` で答え、`request_review` を呼ばない
- **THEN** 2 つ目の答えで番がユーザーになり、承認待ちの一覧にその変更が出る

#### Scenario: 渡したあとにユーザーが書き足す
- **WHEN** 1 つのスレッドを渡したあと、ユーザーが別の行にスレッドを足し、エージェントが初めのスレッドだけに答える
- **THEN** 番はエージェントのままで、足したスレッドにも答えると番がユーザーになる

#### Scenario: 残りをユーザーが解決する
- **WHEN** 渡した 2 つのスレッドの 1 つにエージェントが答え、もう 1 つをユーザーが解決する
- **THEN** 番がユーザーになる

#### Scenario: 答え終えたあとに待つ
- **WHEN** 番が自動で戻ったあと、エージェントが `wait_for_review` を呼ぶ
- **THEN** すぐには返らず、次にユーザーが `s` で渡すと `your_turn` が返る

#### Scenario: 頼まれていないコミットの印が残る
- **WHEN** エージェントがコミットを積んで会話で答え、番が自動で戻ったあとに、ユーザーが PR を出す確認の画面を開く
- **THEN** そのコミットに、まだ頼まれていないコミットの ⚠ が付いて出る

### Requirement: 番が自動で戻ったあとのレビューの頼み
yugao は、自動で戻したラウンドに、PR を出す前の間、あとから来たエージェントの「レビューを頼む」を 1 回だけ受け、番を動かさずに頼まれた head とまとめを記録する (MUST)。次のラウンドを渡したあとに届いたときは、返事待ちのスレッドが残っていれば、前のラウンドの頼みとして 1 回だけ記録し、番をエージェントのままにする。
根拠: 実装で書く (#254、turn-return の design.md 5 章)

#### Scenario: まとめがあとから届く
- **WHEN** ラウンド 2 が自動で戻ったあと、エージェントが `request_review` に `message: "2 件答えました"` を付けて呼び、もう 1 度呼ぶ
- **THEN** 1 回目は受け、概要に「エージェントのまとめ (ラウンド 2): 2 件答えました」と出て、2 回目は「いまはユーザーの番です」で断る

#### Scenario: 次を渡したあとに前の頼みが届く
- **WHEN** ラウンド 1 が自動で戻り、ユーザーが新しいスレッドを書いてラウンド 2 を渡したあとに、エージェントがラウンド 1 のスレッドを `mark_addressed` にして `request_review` を呼ぶ
- **THEN** まとめはラウンド 1 に入り、番はエージェントのままで、次の `wait_for_review` が新しいスレッドを `needs_agent: true` で返す

### Requirement: 取り戻して渡し直す
yugao は、番がエージェントのとき、ユーザーの確かめた「渡し直す」で、今のラウンドを取り戻したとして閉じることと次のラウンドを渡すことを 1 つのトランザクションで行う (MUST)。このとき「前回から」の起点は動かさない。確かめたときとラウンドが違えば断る。番がもうユーザーに戻っていれば、ふつうに渡す。渡すものが無ければ何も変えない。
根拠: 実装で書く (#254、turn-return の design.md 4 章)

#### Scenario: 止まったエージェントに渡し直す
- **WHEN** ラウンド 1 の 2 つのスレッドの 1 つに答えたままエージェントが止まり、ユーザーが `s` を押して `y` で確かめる
- **THEN** ラウンド 1 は取り戻したとして閉じ、ラウンド 2 で番がエージェントになり、`wait_for_review` が残りのスレッドを `needs_agent: true` で返す

#### Scenario: 確かめている間に渡し直された
- **WHEN** `s` の確認を出している間に、別の TUI が取り戻してラウンド 2 を渡し、そのあと `y` を押す
- **THEN** 断って何も変えず、もう一度確かめるよう出す

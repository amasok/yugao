# pr-sync Specification

## Purpose
GitHub の PR の状態・レビュー・スレッド・コメント・CI の結果の要約を読み、ローカルのスレッドに写す (取り込む) 振る舞いの基準。GitHub には書かない。あわせて、既にある PR を変更に結ぶことと、GitHub にだけあるコミットの早送りを書く。コンテキストは「PR の同期」(docs/design/context-map.md)。今の実装は `internal/app` の取り込み (`sync`・`refresh`)、`internal/ghsync` の `Importer`、`internal/github` のレビューの読み取り、`internal/store` の PR の側の表、`internal/approvalkey` の結び付きの署名。第 2 段階の変更 `review-response` (archive) から作った。

## Requirements

### Requirement: 取り込みは TUI と MCP の読むだけの道具が動かし、GitHub には書かない
yugao は、PR の取り込みを TUI (書き手 `user:tui`) と MCP の `sync_reviews` (書き手 `agent:mcp:<名前>`) から動かし、取り込みでは GitHub に読む問い合わせだけを送る (MUST)。CLI には取り込みの口を作らない。TUI が取り込む時は design.md 2.1 のとおりにし、同じ変更は 10 秒以内にくり返さない。GitHub が 429 か二次の上限を返したら、60 秒から倍々で最大 15 分、TUI と MCP のどちらからも取り込まない。
根拠: 実装で書く (design.md 2.1、ADR 0108)

#### Scenario: 取り込んでも何も書かない
- **WHEN** `published` の変更の概要で `g` を押す
- **THEN** 偽の GitHub には query だけが届き、mutation は 1 つも届かない

#### Scenario: エージェントの取り込みは読むだけ
- **WHEN** MCP のクライアントが `sync_reviews` を含むすべての道具を呼ぶ
- **THEN** 偽の GitHub には `sync_reviews` の query だけが届き、mutation は 1 つも届かない

#### Scenario: GitHub の上限
- **WHEN** 偽の GitHub が二次の上限のエラーを返す状態で `g` を押す
- **THEN** 取り込みをやめ、「GitHub の上限のため n 分休みます」と出て、その間は自動の取り込みも動かない

### Requirement: エージェントの取り込みは間隔を空け、他者の文を出さない
`sync_reviews` は、PR の結び付きの署名が合う `published` の変更だけを取り込み、宛先を道具の入力で変えさせない (MUST)。同じ変更は、前の取り込み (TUI のものも含む) から 60 秒たつまで GitHub に問い合わせずに前の結果を返し、エージェントの取り込みはリポジトリの外で数えて 1 時間 30 回まで、GitHub の残りが 2 割を切ったら断る。出力は PR の様子と取り込んだ数だけで、他者の文を含めず、取り込んだコメントはユーザーが渡すまでエージェントの道具に出さない。トークンは出力・エラーに出さない。番は変えない。
根拠: 実装で書く (design.md 2.1・7.1、ADR 0108)

#### Scenario: 続けて呼ぶ
- **WHEN** エージェントが同じ変更に `sync_reviews` を 2 回続けて呼ぶ
- **THEN** 2 回目は偽の GitHub に問い合わせず、`fresh: false` と `retry_after_sec` を返す

#### Scenario: 取り込んだ指摘はまだ見えない
- **WHEN** octocat の新しいスレッドがある PR で、エージェントが `sync_reviews` を呼び、続けて `list_threads` を呼ぶ
- **THEN** `sync_reviews` は `new_threads: 1`・`not_handed: 1` を返し、`list_threads` にそのスレッドは出ない

#### Scenario: 起動し直しても上限は戻らない
- **WHEN** エージェントの取り込みを 1 時間に 30 回したあと、`synced_at` と `gh_backoff` を DB で消し、MCP のプロセスを起動し直して `sync_reviews` を呼ぶ
- **THEN** 「取り込みの上限です」で断り、偽の GitHub に問い合わせは届かない

#### Scenario: 未来の時刻で止められない
- **WHEN** `gh_backoff.until_at` を 9999 年にしてから、TUI で `g` を押し続ける
- **THEN** 15 分以内に取り込める

#### Scenario: 結び付きの署名が合わない
- **WHEN** `pr_number` を DB で直に書き換えた変更に、エージェントが `sync_reviews` を呼ぶ
- **THEN** 「PR の結び付きが確かめられません」で断り、偽の GitHub に問い合わせは届かない

### Requirement: PR の結び付きに署名し、取り込みの前に確かめる
yugao は、ローカルの変更と PR の結び付き (`owner/name`・PR の番号と node id・head と base のブランチ・変更の id) に、ユーザーが結んだとき (PR の作成が済んだとき・`B`・`N`・取り込みの案の承認) と、条件がそろって自動でつないだとき (「条件がそろえば自分の PR に自動でつなぐ」) と、base を合わせたとき (人の承認か、「base が変わったら手元の記録を自動で合わせる」) だけ承認の鍵で署名し、取り込み・返信を送る承認・merge の承認の前に必ず確かめて、合わなければ何もしない (MUST)。署名のない (第 1 段階で PR を出した) 変更は、`B` でつなぎ直すまで取り込まない。条件のそろわないエージェントの取り込みの案は署名せず、案の間は取り込まない。
根拠: 実装で書く (design.md 2.5、8 章の sandbox、link-own-pr の design.md 5 章)

#### Scenario: DB の PR の番号が書き換えられた
- **WHEN** `published` の変更の `pr_number` と `repo_meta` を、別のリポジトリの PR を指すように DB で直に書き換えてから TUI を起動する
- **THEN** その変更は取り込まれず、偽の GitHub にその PR の問い合わせは届かず、「どの PR の変更かを確かめられません。B でつなぎ直してください」と出る

#### Scenario: 第 1 段階で出した PR
- **WHEN** 第 1 段階で PR を出した変更のある store を移行して TUI を起動する
- **THEN** その変更は取り込まれず、概要に `L` で確かめ直すよう出て、`L` で確かめると取り込まれる

#### Scenario: 取り込みの案を承認する
- **WHEN** エージェントが作った取り込みの案のある変更で、TUI の `L` の確認の画面を開いて `y` を押す
- **THEN** 結び付きの署名が合い、変更が `published` になり、取り込まれる

### Requirement: GitHub のスレッドとコメントを写す
yugao は、PR の review thread を 1 つずつ `origin = github` のスレッドに、そのコメントを書き手 `github:<login>` のコメントに、GitHub の node id で突き合わせて写す (MUST)。元の位置は GitHub の元の位置 (design.md 2.4 の 4) から作り、outdated は GitHub の `isOutdated` をそのまま書き、`Refresh` を含むローカルの計算で上書きしない。解決の状態は GitHub に合わせ、`addressed` のスレッドは、この取り込みで新しく入った viewer 以外のコメントがあれば `open` に戻す。PENDING のレビューのコメントは写さない。同じ内容を 2 回取り込んでも、行は増えない。
根拠: 実装で書く (design.md 2.4、ADR 0105 の結果、ADR 0108)

#### Scenario: 行の指摘を取り込む
- **WHEN** 偽の GitHub に、octocat が `map.go` の 41〜42 行 (RIGHT) に付けた未解決のスレッドがある状態で取り込む
- **THEN** `origin = github` のスレッドが 1 つでき、位置は `map.go`・RIGHT・41〜42、コメントの書き手は `github:octocat` になる

#### Scenario: 2 回取り込む
- **WHEN** 同じ PR を、何も変わらないまま 2 回取り込む
- **THEN** スレッドとコメントの数は 1 回目と同じ

#### Scenario: 対応済みのあとに追加の指摘
- **WHEN** `addressed` のスレッドに、前の取り込みの最中に octocat が付けたコメントを、次の取り込みで初めて写す
- **THEN** そのスレッドは `open` に戻る

#### Scenario: 読み直しで outdated が変わらない
- **WHEN** GitHub で `isOutdated` が偽のスレッドを取り込んだあと、その行を変える修正コミットを積んで `ctrl+r` で読み直す
- **THEN** そのスレッドの outdated は偽のままで、「手元の修正で変わった行」の印が付く

### Requirement: PR の会話を 1 つのスレッドにまとめる
yugao は、PR へのコメントと、本文のあるレビューを、変更に 1 つだけの会話のスレッド (`gh_subject = conversation`、位置なし) に、GitHub の作った時刻の順のコメントとして写す (MUST)。レビューの本文のコメントには、レビューの種類 (`APPROVED`・`CHANGES_REQUESTED`・`COMMENTED`) を付ける。会話のスレッドは解決できない。
根拠: 実装で書く (design.md 2.4 の 6)

#### Scenario: 変更の依頼の本文
- **WHEN** octocat が本文「全体として…」で Request changes のレビューを出した PR を取り込む
- **THEN** 会話のスレッドに、書き手 `github:octocat`・種類 `CHANGES_REQUESTED` のコメントが 1 つ足される

### Requirement: GitHub から来た値を写す前に確かめる
yugao は、取り込む PR の node id が結び付きのもので、head と base のリポジトリが結び付きの `owner/name` で、`headRefName`・`baseRefName` が変更のブランチと同じときだけ取り込む (MUST)。書き手の種類は `__typename` で、関係者かは `authorAssociation` で分け、login・oid・node id・パス・行は design.md 2.3 の形のものだけを使い、合わないものは写さずに数を知らせる。URL は分解して確かめた部品から作り直したものだけを持つ。本文は termsafe を通し、65,536 バイトを超えたら切って印を付ける。数と問い合わせの回数は design.md 2.2・2.3 の上限までにし、応答が 8 MiB を超えたらページを半分にして読み直す。
根拠: 実装で書く (design.md 2.2・2.3、8 章)

#### Scenario: PR が fork のブランチに変わった
- **WHEN** 偽の GitHub の PR の `headRepository` が `someone/yugao` を返す状態で取り込む
- **THEN** 何も写さず、「PR のブランチが変わりました」と出る

#### Scenario: 形の違う login とパスと URL
- **WHEN** login が `bad name`、パスが U+202E を含み、URL が `https://github.com/amasok/yugao/pull/12/../../../login` のスレッドを取り込む
- **THEN** 書き手は `github:ghost` になり、そのスレッドは位置なしで写り、URL は持たず、取り込みの警告に数が出る

#### Scenario: 長いコメントが並ぶ PR
- **WHEN** 60,000 バイトのコメントが 200 ある PR を取り込む
- **THEN** 取り込みは失敗し続けず、ページを小さくして読み、読めたところまでが写る

#### Scenario: 大きすぎる PR
- **WHEN** review thread が 2,100 ある PR を取り込む
- **THEN** 2,000 までを写し、「大きいので一部だけ取り込みました」と出て、消えたものの判定はしない

### Requirement: GitHub が持ち主のものとローカルのものを分ける
yugao は、取り込みで GitHub が持ち主のもの (他者のコメント・解決・outdated・PR の状態) を GitHub に合わせ、ローカルが持ち主のもの (`origin = local` のスレッドとコメント・返信の下書き・修正コミットの結び付け・送ると渡さないの選び) を変えない (MUST)。全部読めたときだけ、GitHub にない GitHub のスレッドに `gh_gone` の印を付け (スレッドとコメントは残す)、ほかのスレッドで GitHub にない `origin = github` のコメントを消す (送り出しが読み始めよりあとに足したものは消さない)。読み始めの時刻がすでに書かれたものより古い取り込みは、何も書かない。
根拠: 実装で書く (design.md 2.4 の 3・7、ADR 0108)

#### Scenario: GitHub でスレッドが消えた
- **WHEN** ローカルのやりとりと返信の下書きを持つ GitHub のスレッドが GitHub で消えてから、全部読めた取り込みをする
- **THEN** そのスレッドには `gh_gone` の印が付き、GitHub のコメント・ローカルのやりとり・返信の下書きは残る

#### Scenario: DB に書き足された偽のコメント
- **WHEN** GitHub のスレッドと会話のスレッドに、GitHub にない `origin = github` のコメントを DB に直に書き足してから、全部読めた取り込みをする
- **THEN** そのコメントは消える

#### Scenario: 送ったあとに古い読みが書く
- **WHEN** 取り込みが GitHub を読み終えたあと、書く前に、送り出しが返信を送ってスレッドを解決する
- **THEN** 取り込みが書いたあとも、送った返信は残り、スレッドは `resolved` のまま

### Requirement: PR の状態で変更を閉じる
yugao は、取り込んだ PR が `MERGED` なら、終わっていない送り出しの操作がないときだけ変更を `closed` にし、あれば `published` のまま知らせる (MUST)。`CLOSED` なら `published` のままにして送り出しの確認の画面を開かず、ユーザーが `X` で閉じられるようにする。閉じる処理は、既に閉じていても失敗しない。閉じた PR の変更も、起動時と `g` では取り込む。
根拠: 実装で書く (design.md 2.1・2.4 の 10)

#### Scenario: GitHub で merge された
- **WHEN** PR がブラウザで merge されてから取り込む
- **THEN** 変更は `closed` になり、一覧に「merge 済み」と出る

#### Scenario: 閉じた PR が開き直された
- **WHEN** 一度 `CLOSED` で取り込んだ PR が GitHub で開き直されてから `g` を押す
- **THEN** PR の様子が開いているに戻り、`S` が使える

### Requirement: 返事がまだのスレッドを列で引ける
yugao は、GitHub のスレッドと会話のスレッドごとに、解決されておらず、消えておらず、GitHub の最後のコメントが viewer でも bot でもない (会話のスレッドでは、本文のない・承認のレビューの本文を数えない) ことを `gh_awaiting` に書き、書くのは取り込みと送り出しの結果だけにする (MUST)。リポジトリの store を読むだけで、`published` の変更ごとの返事がまだのスレッドの数を 1 つの問い合わせで数えられる。
根拠: 実装で書く (design.md 2.4 の 9、3.4)

#### Scenario: 返信を送ると数が減る
- **WHEN** 返事がまだのスレッドが 2 つある変更で、1 つに返信を送る
- **THEN** design.md 3.4 の問い合わせの数が 2 から 1 になる

### Requirement: 既にある PR を変更に結ぶ・PR から始める
自動でつながらなかったとき、yugao は、`open` の変更 (と署名の合わない `published` の変更) の概要の `B` (書き手 `user:tui` だけ) で、同じ head の開いた PR と、自動でつながなかったわけを並べて出し、同じリポジトリの、変更の head と base の開いた PR で、ほかの閉じていない変更につながれていないものを人が選んだときだけ、つないで署名し、`published` にしてすぐ取り込む (MUST)。1 つも無ければそのわけを出す。一覧の `N` では、viewer の開いた PR のうち、同じリポジトリのブランチで手元にあり、まだつながれていないものを選んで、変更を作ってつなぐ。fork の PR はつながず、GitHub には書かない。
根拠: Issue #419 (send-all の design-link.md 5.3)、第 2 段階の design.md 2.5

#### Scenario: ブラウザで作った PR
- **WHEN** GitHub のほうが 1 コミット先の PR #20 がある `feat/x` の変更の概要で `B` を押し、#20 を選んで `y` を押す
- **THEN** コミットが違うわけが出たうえで、変更が PR #20 につながって `published` になり、スレッドが取り込まれ、偽の GitHub に mutation は届かない

#### Scenario: PR から始める
- **WHEN** 変更のない `feat/y` の PR #21 がある状態で、一覧の `N` で PR #21 を選ぶ
- **THEN** `feat/y` の変更が書き手 `user:tui` で作られ、PR #21 に結ばれる

#### Scenario: 同じブランチに PR が 2 つ
- **WHEN** `feat/x` から `main` と `develop` への開いた PR が 2 つある状態で `B` を押す
- **THEN** 自動ではつながらず、2 つがわけと一緒に並び、base の同じほうだけを選べる

### Requirement: GitHub にだけあるコミットを早送りで取り込む
yugao は、`published` の変更で GitHub のブランチにだけコミットがあるとき、概要の `F` (書き手 `user:tui` だけ) で、取り込むコミット・取り込み先のブランチと作業ツリー・取り先・動くものを確認の画面に出し、`y` で fetch して手元のブランチを早送りする (MUST)。確認の画面を出さないのは「Update branch に手元を追従させる」のときだけ。取り先は PR の結び付きから作った GitHub の URL だけにし、受け取った head が画面に出した GitHub の head と同じで、手元の head がその祖先のときだけ進める。ブランチをチェックアウトしている作業ツリーがあれば、それがきれいで、途中の操作がなく、取り込むコミットで足されるパスに手元のファイルがないときだけ進める。進められないときは、何も変えずに状態ごとの案内を出す。GitHub には書かない。
根拠: 実装で書く (design.md 5.7・5.2)

#### Scenario: 提案を反映されたブランチを取り込む
- **WHEN** GitHub で提案を反映されてコミットが 1 つ増え、手元に未 push のコミットがないブランチを、作業ツリーがきれいな worktree でチェックアウトしている状態で、`F` を押して `y` を押す
- **THEN** 手元のブランチと作業ツリーが GitHub の head に進み、偽の GitHub に mutation は届かない

#### Scenario: 分かれたブランチ
- **WHEN** GitHub にだけあるコミットと、手元にだけある修正コミットがある状態で、`F` を押して `y` を押す
- **THEN** ブランチも作業ツリーも変わらず、「<worktree のパス> で `git pull --rebase`」と出る

#### Scenario: 作業ツリーが汚い
- **WHEN** ブランチをチェックアウトしている worktree に commit していない変更がある状態で `F` を押す
- **THEN** 作業ツリーは変わらず、変更を片付けてから取り込むよう案内が出る

#### Scenario: ignore された手元のファイル
- **WHEN** 手元で ignore している `.env` があり、取り込むコミットが `.env` を足す状態で、`F` を押して `y` を押す
- **THEN** `.env` は変わらず、ブランチも進まず、案内が出る

#### Scenario: エージェントは早送りできない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 早送りの道具はない

### Requirement: 早送りでリポジトリの中の設定のコマンドを動かさない
yugao は、早送りの通信を、リポジトリの外に作った一時のリポジトリでだけ動かし、手元のリポジトリでは fetch せずに pack を流して oid を名指しで書く (MUST)。リポジトリの中の値が複数になる設定と `remote.*` は使わず、値が 1 つの通信の設定は、確認の画面に出した値だけを `-c` で固定して使う。どの手順でもフックを動かさず、コマンドを名指す設定を `-c` で止める。リポジトリの中に `filter.*`・`lfs.*`・`hook.*` があれば作業ツリーを動かさない。作業ツリーは、指し返しと持ち主を確かめ、`--work-tree` で場所を固定して使う。
根拠: 実装で書く (design.md 5.7、8 章の sandbox、第 1 段階の design 7.5)

#### Scenario: sandbox が書き足した設定とフック
- **WHEN** `.git/config` に `core.fsmonitor`・`remote.origin.uploadpack`・`credential.helper`・`core.alternateRefsCommand` のコマンドを、`.git/hooks` に `post-merge`・`post-checkout`・`reference-transaction`・`pre-auto-gc` を書き足してから早送りする
- **THEN** どのコマンドも動かず (印のファイルができず)、早送りは済む

#### Scenario: リポジトリの中の filter
- **WHEN** `.git/config` に `filter.x.smudge` のコマンドを、`.gitattributes` に `* filter=x` を書き足してから、worktree でチェックアウトしているブランチで `F` を押す
- **THEN** 作業ツリーは変わらず、filter のコマンドも動かず、手で `git pull --ff-only` をするよう案内が出る

#### Scenario: 別の場所に向く URL
- **WHEN** `.git/config` に `url.https://example.com/.insteadOf = https://github.com/` を書き足してから早送りする
- **THEN** リポジトリの中の `insteadOf` は使われず、取り先は GitHub のまま

#### Scenario: ローカルのパスを書き換える insteadOf
- **WHEN** `.git/config` に `url.ssh://evil/x.insteadOf = /` と、印のファイルを作る `core.sshCommand` を書き足してから早送りする
- **THEN** 印のファイルはできず、ブランチは画面に出した GitHub の head に進む

#### Scenario: リポジトリの中の LFS の設定
- **WHEN** `~/.gitconfig` に `filter.lfs` があり、`.git/config` に `lfs.customtransfer.x.path` を書き足してから、worktree でチェックアウトしているブランチで `F` を押す
- **THEN** 作業ツリーは変わらず、そのコマンドも動かず、案内が出る

#### Scenario: 作業ツリーの位置の設定
- **WHEN** `.git/config` に、別のフォルダを指す `core.worktree` を書き足してから早送りする
- **THEN** 別のフォルダには何も書かれない

#### Scenario: 画面のあとに設定が変わった
- **WHEN** 早送りの確認の画面を開いたあとに、`.git/config` の `core.sshCommand` を書き換えてから `y` を押す
- **THEN** 何も動かさずに「設定が変わりました」と画面を開き直す

#### Scenario: 作業ツリーの場所の書き換え
- **WHEN** `.git/worktrees/<id>/gitdir` を、リポジトリの外のフォルダを指すように書き換えてから早送りする
- **THEN** そのフォルダには何も書かれず、作業ツリーを動かさずに案内が出る

### Requirement: 早送りは確かめた設定だけで git を動かす
作業ツリーを読み書きする git と ref を書く git は、1 回だけ読んで確かめた設定から作った一時の git ディレクトリで動かし、確かめたあとに書き足されたリポジトリの設定を読ませない (MUST。ref を書く git は Windows を除く)。作業ツリー・index・ブランチは、途中で失敗したら元のままにするか、残ったファイルの名前を出す (ブランチは動かさない)。submodule の中では git を動かさない。
根拠: ADR 0118 (#258)

#### Scenario: 確かめている間に書き足された設定
- **WHEN** 早送りの確かめから終わりまでのどこかで、リポジトリの設定・include の先・属性にコマンドを動かすものが書き足される
- **THEN** そのコマンドは動かない

#### Scenario: 途中で別のブランチに移る
- **WHEN** 早送りがファイルを書いている間に、その作業ツリーで別のブランチに移ろうとする
- **THEN** 移れないか、早送りが何も変えずに止まり、`HEAD` と index とファイルは食い違わない

#### Scenario: 途中でブランチが動く
- **WHEN** 早送りの途中で、手元のブランチが別のコミットに動く
- **THEN** 作業ツリーも index も変わらず、動いたことを出す

### Requirement: 積んだ返信を取り込みで見分ける
yugao は、pending review に積んだ返信を `on_pending = 1` で記録し、GitHub のコメントとしてスレッドに足さず、`gh_awaiting` を変えない (MUST)。取り込みで、そのコメント (本文の分は記録したレビューの node id) が PENDING でない状態で見つかったら `on_pending = 0` にし、全部読めた取り込みで pending review も、そのコメントもなければ `on_pending = 2` にして表示だけ変え、送り直さない。積んだ返信のあるスレッドは `needs_agent` にしない。
根拠: 実装で書く (design-pending.md 5 章)

#### Scenario: GitHub で Submit された
- **WHEN** 積んだ返信のある PR で、偽の GitHub の pending review を提出して取り込む
- **THEN** その返信は `on_pending = 0` になり、スレッドに viewer のコメントとして写る。本文に積んだ会話の返事も `on_pending = 0` になる

#### Scenario: GitHub で消された
- **WHEN** 積んだ返信のある PR で、偽の GitHub の pending review を消して取り込む
- **THEN** その返信は `on_pending = 2` になり「GitHub の下書きのレビューから消えました」と出て、何も送られない

### Requirement: ほかの人の PR を取ってくるときにリポジトリのコマンドを動かさない
yugao は、ほかの人の PR の head と base を、リポジトリの外の一時の bare リポジトリで、登録の `owner/name` から作った URL に向けて fetch し、手元には `index-pack --strict` で object を入れて `refs/yugao/pr/<番号>/head` と `base` を名指しで書くだけにする (MUST)。チェックアウトせず、作業ツリー・index・ブランチ・HEAD に触らず、フックを動かさず、リポジトリの中の値が複数になる通信の設定・filter を使わない。受け取った oid が GitHub から読んだ値と違えば ref を書かない。コミットは 1,000、pack は 512 MiB、時間は 120 秒まで。
根拠: 実装で書く (design.md 2.3、design-theirs.md 2 章、ADR 0110)

#### Scenario: リポジトリの中のフックと設定
- **WHEN** 手元のリポジトリに post-checkout と reference-transaction のフック、`url.*.insteadOf`・`filter.x.smudge` を置いて PR を取ってくる
- **THEN** どのフックも filter も動かず (印のファイルができず)、作業ツリーと HEAD は変わらず、`refs/yugao/pr/<番号>/head` が GitHub の head を指す

#### Scenario: 読んでいる間に push された
- **WHEN** 受け取った head が、読んだ `headRefOid` と違い、読み直しでも違う
- **THEN** ref は書かれず「GitHub の PR が進みました」と出る

### Requirement: リポジトリの中の通信の設定は確かめたときだけ使う
yugao は、ほかの人の PR を取ってくるとき、リポジトリの中の値が 1 つの通信の設定を、TUI で利用者が始めたとき・`F` を押したときの 1 回ごとの確かめの画面で見せてから使い、確かめのない経路 (MCP・自動の取り込み) では一切使わず、そのときは取ってこない (MUST)。
根拠: 実装で書く (design-theirs.md 2 章の 3、ADR 0110)

#### Scenario: 自動の取り込みとリポジトリの中の sshCommand
- **WHEN** `.git/config` に `core.sshCommand` がある状態で、作者が push した `theirs` の変更を 5 分ごとの取り込みが見つける
- **THEN** そのコマンドは動かず、取ってこず、概要に「新しい push があります。F で取ってきます」と出る

### Requirement: ほかの人の PR の head が進んだら取ってきて当て直す
yugao は、`theirs` の変更の取り込みで GitHub の head が手元と違えば取ってきて、第 1 段階の位置の当て直しで `head_oid` を進め、ローカルのスレッドの `commit_oid` と `reviewed_oid` の oid を `refs/yugao/pr/<番号>/keep/<oid>` に 50 まで残す (MUST)。PR が閉じたら変更を閉じ、`refs/yugao/pr/<番号>/` の下を消す。
根拠: 実装で書く (design-theirs.md 2.1・2.2)

#### Scenario: force push のあと
- **WHEN** 作者が force push した PR を取り込む
- **THEN** ローカルのスレッドは新しい head に当て直され、前の head の差分は `keep` の ref で読める

### Requirement: 自分が立てたスレッドの返事を数える
yugao は、`theirs` の変更で、viewer が立てて開いている GitHub のスレッドのうち、最後のコメントが viewer でない人のものに、取り込みで `gh_awaiting = 1` を書く (MUST)。
根拠: 実装で書く (design-review.md 4.1)

#### Scenario: 作者が返信した
- **WHEN** viewer が立てたスレッドに作者が返信した PR を取り込む
- **THEN** そのスレッドは `gh_awaiting = 1` になり、概要に「返事あり 1」と出る

### Requirement: PR の題と本文を写す
取り込みは、読んだ PR の題と本文を、自分の変更でもほかの人の変更でも store の PR の写しに書く (MUST)。本文は 65,536 バイトを超えたら切って印を付ける。マイグレーションの前からある写しは「題と本文をまだ読んでいない」とし、次の取り込みで埋める。写しを出すときは termsafe を通す。題と本文の書き換えを送り、GitHub の応答を受けたときは、応答の題と本文で写しを直す (MUST)。送った値ではなく応答の値を、取り込みと同じ形で書く。
根拠: 実装で書く (pr-edit の design.md 2・3.3・6.2)

#### Scenario: 書き換えを送ったあとに続けて案を置く
- **WHEN** 自分の PR の本文の書き換えを承認して送り、取り込みをしないまま、送ったあとの本文に 1 行足した案を置く
- **THEN** 写しの本文は GitHub の応答の本文になっていて、2 つ目の案は「案を作った後に変わりました」にならずに承認できる

#### Scenario: 移したあとの最初の取り込み
- **WHEN** マイグレーション 12 の store を 13 に移し、PR を出した後の変更を取り込む
- **THEN** 写しの題と本文が偽の GitHub のものになり、書き換えの案を置けるようになる

### Requirement: 取り込みの案の確認の画面 `link_pr`
yugao は、取り込みの案の確認の画面 (TUI の `L`、`yugao web`) を開くときに GitHub から PR を読み直し、PR の番号・題・head・base・head の oid・作者が viewer であることを出し、リポジトリ・PR の番号と node id・head と base・head の oid・作者が viewer であること・viewer の id・変更の id から指紋を作る (MUST)。開いた PR が開いていない・fork・作者が viewer でない・番号か node id か head か base が案や変更と違う・1,000 コミットを超える・手元に head のブランチが無い・ほかの変更に結ばれているときは開かない。承認の直前に読み直して指紋が違えば承認せず、署名も記録も書かない。承認は `user:tui` と本人確認を通った `user:web` だけで、エージェントはできない。案を捨てるのは TUI だけ。GitHub には書かない。
根拠: 実装で書く (link-own-pr の design.md 4・5 章)

#### Scenario: 開いた後に push された
- **WHEN** `L` で画面を開いた後に、偽の GitHub の head の oid を変えてから `y` を押す
- **THEN** 承認されず「PR が画面を開いた後に変わりました」と出て、結び付きの署名も案の承認も書かれない

#### Scenario: 作者が自分でない
- **WHEN** 案の PR の作者を偽の GitHub で別の人にしてから `L` を押す
- **THEN** 画面は開かず「PR の作者があなたではありません」と出る

#### Scenario: DB で書き換えた案
- **WHEN** 案の `pr_number` を DB で別の PR に書き換えてから `L` を押す
- **THEN** 画面は開かず、結び付きは書かれない

#### Scenario: エージェントは承認できない
- **WHEN** 書き手 `agent:mcp:x` で `ApproveLink` を呼ぶ
- **THEN** 断られ、何も書かれない

### Requirement: 新しいコメントを見張りの agent に自動で頼む
設定 `[agent] auto_request` が `"reply"` のとき、取り込みはコミットのあとに別の Tx で、PR を出した自分の変更 (開いている PR) の GitHub のスレッドのうち、解決していない・渡さない印が無い・最後のコメントが関係者 (`OWNER`・`MEMBER`・`COLLABORATOR`) の他者のもの・そのコメントが新しい・開いている頼みごとに入っていない、を満たすものを、書き手 `user:auto` の返信案の頼みごと (`reply`) にする (MUST)。積んだスレッドのコメントだけを agent に見えるようにし、番とラウンドは動かさない。設定が `"off"` (既定) なら何もしない。`"reply"` の間と設定を読めないときの取り込みは、`hold` のスレッドに新しいコメントが入っても `auto` に戻さない (戻すと、人が渡さないと決めたスレッドが確かめなしに渡るため)。
根拠: pr-followup の design-respond.md 2 章 (#257)

#### Scenario: 関係者の新しいコメントで頼みごとが積まれる
- **WHEN** `auto_request = "reply"` で、開いている頼みごとが無い自分の PR に、関係者 octocat の新しいコメントが 1 つ入る取り込みをする
- **THEN** `created_by = 'user:auto'`・`kind = 'reply'`・そのスレッド 1 つの頼みごとができ、出来事 `agent_request` が 1 行増え、そのスレッドのコメントが agent に見える

#### Scenario: bot と外部の人のコメントでは積まない
- **WHEN** 同じ設定で、bot と外部の人のコメントだけが入る取り込みをする
- **THEN** 頼みごとは増えず、そのコメントは agent に見えない

#### Scenario: 渡さないにしたスレッドは新しいコメントが来ても頼まない
- **WHEN** 同じ設定で、利用者が「渡さない」にしたスレッドに関係者の新しいコメントが入る取り込みをする
- **THEN** スレッドは `hold` のまま、頼みごとは増えず、そのスレッドのコメントは agent に見えない

#### Scenario: 受け取られた頼みごとには足さない
- **WHEN** 返信案の頼みごとを agent が受け取って (`taken`) いる間に、新しいコメントが入る
- **THEN** 頼みごとは増えず、変わらない。agent が終えたあとの次の取り込みで、そのスレッドの頼みごとができる

#### Scenario: 取り消したスレッドは次のコメントまで積まない
- **WHEN** 利用者が自動の頼みごとを取り消したあと、コメントが増えないまま取り込む
- **THEN** 頼みごとは増えない

#### Scenario: 設定を入れた直後に古いスレッドをまとめて積まない
- **WHEN** 前の取り込みで入った関係者の未返信のコメントがある PR で、`auto_request = "reply"` にしてから、新しいコメントの無い取り込みをする
- **THEN** 頼みごとは増えない

#### Scenario: 頼みごとを積めなくても取り込みは入る
- **WHEN** 開いている頼みごとが上限の変更に、関係者の新しいコメントが入る取り込みをする
- **THEN** コメントは写され、頼みごとは増えず、取り込みはエラーにならない

#### Scenario: 設定が切ってあれば何もしない
- **WHEN** `auto_request` を書いていない設定で、関係者の新しいコメントが入る取り込みをする
- **THEN** 頼みごとは増えず、コメントは agent に見えない

### Requirement: 自動の頼みごとの書き手はほかの操作をできない
書き手 `user:auto` は人 (`IsUser`) ではなく、`Can` は返信案の頼みごとを作ることだけを許す (MUST)。頼みごとの発言は上限で消す対象にせず、出来事の書き手は `user` として書く。自動の頼みごとを取り消せるのは人だけ。
根拠: pr-followup の design-respond.md 2.3 (#257)

#### Scenario: 自動の頼みごとで待っている agent が起きる
- **WHEN** `list_events` と `list_messages` の `wait_sec` で待つ agent がいるときに、自動の頼みごとが積まれる
- **THEN** `agent_request` の出来事が出て、`list_messages` の待ちも返る

#### Scenario: user:auto は承認できない
- **WHEN** `user:auto` で返信の下書きを受け入れる・承認する・頼みごとを取り消す操作を呼ぶ
- **THEN** どれも書き手のエラーで断られ、何も書かれない

### Requirement: 自動で頼むコメントの新しさと積み方
自動の頼みごとの「新しい」は手元の時計の取り込んだ時刻で決め、設定を `"reply"` と初めて読んだ時刻より後に入り、かつそのスレッドを含む最後の頼みごと (出どころ・状態を問わない) より後に入ったコメントだけにする (MUST)。積めなかったコメントは、積めるようになった次の取り込みで積む。同じ種類の `user:auto` の頼みごとが `queued` ならそこへ条件付きで足し、人の頼みごとが開いているときと `taken` のときは積まない。頼みごとを積めない (上限・閉じた変更) ときや自動の部分が失敗したときも、取り込みは戻さない。どのプロセスが取り込みを動かしても、決めるのは設定。
根拠: pr-followup の design-respond.md 2.2 (#257)

#### Scenario: 人の頼みごとの中身は変えない
- **WHEN** 利用者が一言を添えた `@r` の頼みごとが `queued` の間に、関係者の新しいコメントが入る
- **THEN** 利用者の頼みごとのスレッドは変わらず、自動の頼みごとも増えない

#### Scenario: 上限で積めなかったコメントをあとで積む
- **WHEN** 開いている頼みごとが上限の間に関係者の新しいコメントが入り、そのあと頼みごとが 1 つ終わってから、コメントの増えない取り込みをする
- **THEN** そのコメントのスレッドの自動の頼みごとができる

### Requirement: PR の artifacts を写す
TUI でその変更を開いた画面からの取り込みと、MCP の `sync_reviews` は、PR と結んだ変更 (自分の PR・ほかの人の PR) の artifacts を、GitHub の REST で読んで store に写す (MUST)。横断の画面からの取り込みでは読まず、TUI の自動の取り込みでは 5 分に 1 回までにする。読むのは api.github.com だけで、リダイレクトを追わない。全部を読めた回だけ、一覧から無くなったものを消す。設定 `[github] artifacts = false` のときは問い合わせない。
根拠: Issue #387 (pr-artifacts の design.md 2・3 章)

#### Scenario: artifacts のある PR を取り込む
- **WHEN** 偽の GitHub の PR に Markdown と HTML の artifact が 1 つずつあり、その PR を取り込む
- **THEN** store に 2 件が、名前・種類・書き手・結んだコミット・本文とともに写る

#### Scenario: 横断の画面からの取り込み
- **WHEN** ダッシュボードから、artifacts のある PR の変更を取り込む
- **THEN** 偽の GitHub に artifacts の問い合わせは 1 回も届かず、PR の状態は取り込まれる

#### Scenario: 設定で切る
- **WHEN** `[github] artifacts = false` で PR を取り込む
- **THEN** 偽の GitHub に artifacts の問い合わせは 1 回も届かない

### Requirement: artifacts を読めなくても取り込みを止めない
取り込みは、artifacts の読みが断られた (404・403)・形が違った・失敗した (422 などの 4xx・5xx・通信・時間切れ・読み切れない) ときも、PR の状態・スレッド・CI の取り込みを成功のまま終え、artifacts の読みの結果 (時刻・種類・status) を別に残し、前の写しを消さない (MUST)。401 と、429・二次の上限は、今の取り込みと同じ扱い (認証の失敗・取り込み全体を休む) にする。
根拠: Issue #387 (pr-artifacts の design.md 2・6 章)

#### Scenario: preview を有効にしていない
- **WHEN** 偽の GitHub が artifacts の一覧に 404 を返す PR を取り込む
- **THEN** 取り込みは成功し、スレッドと CI は写り、artifacts の読みの結果は「断られた (404)」になる

#### Scenario: 前の写しがある PR で読めなくなる
- **WHEN** artifacts を 2 件写したあと、偽の GitHub が 503 を返す状態でもう一度取り込む
- **THEN** 2 件は残り、読みの結果は失敗で、前に読めた時刻が分かる

### Requirement: artifacts を写す前に確かめる
取り込みは、artifacts を 1 つの PR で 50 件・本文は 65,536 バイトまで (超えたら切って印を付ける)・問い合わせは 8 回までにし、応答が 8 MiB を超えたらページを半分にして初めのページから読み直す (MUST)。`id`・`number`・名前・書き手の id・コミット・日時の形が合わない件は写さずに数え、知らない欄は捨て、知らない種類はソースの文字でだけ見せる種類として写す。名前・本文・login は termsafe を通す。
根拠: Issue #387 (pr-artifacts の design.md 3.2・7 章)

#### Scenario: 形の違う件と知らない欄
- **WHEN** 名前に改行を含む件と、知らない欄 `preview_extra` を持つ正しい件を返す PR を取り込む
- **THEN** 正しい件だけが写り、写さなかった数が 1 になる

#### Scenario: 大きい本文
- **WHEN** 本文が 100,000 バイトの artifact を取り込む
- **THEN** 写しは 65,536 バイトまでで、切った印が付き、もとの大きさが分かる

### Requirement: PR の base が GitHub で変わっても取り込みを続ける
取り込みは、PR の base の名前が手元の記録と違っても止まらず、状態・スレッド・CI を取り込み、base が変わったことを示す (MUST)。GitHub に書く操作 (返信・レビュー・題と本文・merge・依頼・push) は、送る直前に GitHub の base を読み、手元の記録と違えば送らずに取り消す (MUST)。base が変わっている間は、PR が開いたままでも、変更を閉じることができる (MUST)。PR の番号・node id・head の名前・リポジトリの違いは、今までどおり断る。
根拠: stacked-prs の design-base.md 3 章 (#367)

#### Scenario: base が変わった PR を取り込む
- **WHEN** GitHub で PR の base が `feat/a` から `main` に変わったあとに取り込む
- **THEN** 取り込みは成功し、変更は base が `main` に変わったことを示し、返信の準備は「base を合わせてから」と断られる

#### Scenario: 開いたままの PR の変更を閉じる
- **WHEN** base が変わった PR が GitHub で開いたままのときに、変更を閉じる
- **THEN** 変更は閉じられ、GitHub の PR は開いたまま残る

#### Scenario: 承認済みの操作を送らない
- **WHEN** 返信を承認し、最後の取り込みのあと、送る前に GitHub の base が変わる
- **THEN** その返信は送られず、取り消されて、わけが残り、変更を閉じられる

### Requirement: base を合わせるのはユーザーの承認
手元の base を GitHub の base に合わせる操作は、ユーザーの承認 (TUI かブラウザ) で行い、agent はできない (MUST)。例外として、送っていない承認が 1 つも無いときは、TUI が取り込みのあとに、同じ確かめを通して聞かずに合わせる (「base が変わったら手元の記録を自動で合わせる」)。送っていない承認があるときは、必ずユーザーの承認を通す (MUST)。承認の直前に GitHub を読み直し、base と head が画面と同じでなければ断る (MUST)。署名し直す前に、前の base での結び付きの署名が正しいことを確かめ、正しくなければ断る (MUST)。ほかの人の PR も同じ承認で合わせる。合わせると、差分の起点とスレッドの位置を読み直し、その変更の送っていない承認を取り消し、結び付きに署名し直す。GitHub には何も送らない。
根拠: stacked-prs の design-base.md 4 章、Issue #419 (send-all の design-follow.md 2 章)

#### Scenario: 合わせたあと続けられる
- **WHEN** base が変わった変更で、ユーザーが base を合わせる
- **THEN** 変更の base は GitHub と同じになり、取り込みと返信の準備が通り、前の base で作った承認は残っていない

#### Scenario: 前の結び付きが確かめられない
- **WHEN** 変更の PR の番号が store で書き換えられていて、ユーザーが base を合わせようとする
- **THEN** 断られ、結び付きに署名は付かない

#### Scenario: 承認の直前に base がまた変わる
- **WHEN** 確認の画面を開いたあとに GitHub の base がさらに変わり、ユーザーが承認する
- **THEN** 承認は断られ、変更の base は変わらない

#### Scenario: 送っていない承認は知らないうちに捨てない
- **WHEN** 返信を承認してまだ送っていない変更で、GitHub の base が変わり、TUI が取り込む
- **THEN** base も承認も変わらず、ユーザーが `b` の画面で承認したときにだけ、base が合い、その承認が取り消される

### Requirement: GitHub の stack の merge は非同期の merge で行う
GitHub の stack に入った PR の merge は、下から選んだ段までを 1 つの承認にまとめ、GitHub の非同期の merge で送る (MUST)。入れる段は、自分の PR で、取り込んである変更に限る (MUST)。結果を待つ間、入っている変更の別の承認は作れない (MUST)。承認の指紋は、stack の番号・土台・入れる段の並び (PR の番号・head) ・方法・片付けを含み、送る直前に GitHub の stack を読み直して同じでなければ送らない (MUST)。結果があいまいなときは、GitHub を読んで自動で照合し、確かめられなければ結果待ちのまま残す (MUST)。
根拠: stacked-prs の design-github.md 3 章

#### Scenario: 2 枚をまとめて merge する
- **WHEN** 3 枚の stack の下から 2 枚を承認して送り、GitHub が merge した結果を返す
- **THEN** 2 枚の変更が閉じ、片付けが行われ、残りの 1 枚は開いたまま残る

#### Scenario: 承認のあとで下の段が変わる
- **WHEN** 承認のあと、送る前に下の段に新しいコミットが push される
- **THEN** merge は送られず、承認を作り直すよう案内される

#### Scenario: 頼んだ応答が切れる
- **WHEN** merge を頼んだ応答が届かず、もう一度送る
- **THEN** もう merge 済みなら成功になり、まだなら同じ依頼の結果を見にいき、merge を 2 回頼まない

#### Scenario: 決まりを飛ばす依頼を引き継がない
- **WHEN** 同じ PR に、決まりを飛ばす指定の付いた別の merge の依頼が進んでいる
- **THEN** その依頼は引き継がれず、失敗として示される

#### Scenario: ほかの人の段が入る
- **WHEN** 下の段がほかの人の PR である stack の、上の段を merge しようとする
- **THEN** 確認の画面は開かず、わけが示される

#### Scenario: merge が断られる
- **WHEN** GitHub が結果として失敗を返す
- **THEN** どの変更も閉じず、片付けも行わず、失敗のわけを出す

### Requirement: 下の段が残っている PR を 1 枚だけ merge しない
merge の準備は、PR の base のブランチが別の PR の head かどうかを GitHub で確かめる (MUST)。base でつないだだけの重なりでは、下の PR が開いているとき、また base のブランチが merge 済みの PR のものであるとき、merge を断ってわけを言う (MUST)。
根拠: stacked-prs の design-local.md 2 章

#### Scenario: merge 済みのブランチへ入れない
- **WHEN** 下の PR が merge 済みで、上の PR の base がそのブランチのままのときに、上の PR を merge しようとする
- **THEN** merge は断られ、base が merge 済みの PR のブランチであることが示される

### Requirement: base が変わったら手元の記録を自動で合わせる
TUI の取り込みが、PR の base が手元の記録と違うのを見つけ、その変更に終わっていない送り出しが無いとき、yugao は、base を合わせる承認と同じ確かめを通したうえで、聞かずに合わせて一言と記録を残す (MUST)。承認して送っていない操作があるときは合わせず、`b` の確認の画面を案内する。前の結び付きの署名が確かめられないときは署名しない。MCP・CLI・ブラウザからは自動で合わせない (MUST NOT)。merge の画面には、いつも GitHub の base を出し、TUI では、自動で合わせたあとの初めての画面で、変わったことを注意に出す。
根拠: Issue #419 (send-all の design-follow.md 1・2・6 章)、stacked-prs の「base を合わせるのはユーザーの承認」の例外

#### Scenario: 下の PR が merge された
- **WHEN** 承認の無い変更の PR の base が GitHub で `feat/a` から `main` に変わったあとに、変更を開く
- **THEN** 問いは出ずに base が `main` になり、合わせたことが一言と記録に出て、偽の GitHub に mutation は届かない

#### Scenario: 承認が残っている
- **WHEN** 送っていない承認が 1 つある変更で、同じように base が変わる
- **THEN** base も承認も変わらず、`b` の案内が出る

#### Scenario: agent の取り込み
- **WHEN** TUI を開かずに、agent が `sync_reviews` を呼ぶ
- **THEN** base は変わらず、`base_moved` だけが返る

### Requirement: Update branch に手元を追従させる
人が TUI で変更を開くか `ctrl+r` で読み直し、GitHub の head が進んでいるとき、yugao は、手元のブランチがその祖先で、増えたのが base を取り込んだ merge だけで、作業ツリーに変更も新しいファイルも途中の操作も無く、agent の番・作業・受け入れ待ちの結果も、終わっていない送り出しも無いときだけ、聞かずに早送りして一言と記録を残す (MUST)。それ以外は、手元のブランチもファイルも変えずにわけを出す (MUST NOT)。裏の取り込みでは動かさない。利用者の設定で切れる。
根拠: Issue #419 (send-all の design-follow.md 3・7 章)

#### Scenario: Update branch
- **WHEN** きれいな作業ツリーの変更で、GitHub で Update branch が押されたあとに開く
- **THEN** 手元のブランチと作業ツリーが GitHub の head に進み、差分に base の分は混ざらない

#### Scenario: 作業中のファイルがある
- **WHEN** コミットしていない変更か、git が知らない新しいファイルがある
- **THEN** ブランチもファイルも変わらず、わけが出て、片付けて `ctrl+r` を押すと進む

#### Scenario: 手元が先に進んでいる
- **WHEN** 手元に push していないコミットがある
- **THEN** 何も変わらず、積み直しを `@` で頼む案内が出る

#### Scenario: 確かめたあとに保存する
- **WHEN** 条件を確かめたあと、git が書き始める前に、取り込むファイルを利用者が保存する
- **THEN** 保存した中身は失われず、ブランチも進まない

### Requirement: base の取り込みだけかはコミットの形と中身で決める
yugao は、GitHub の head から最初の親をたどって手元のコミットに着き、途中がどれも親が 2 つの merge で、2 つ目の親が GitHub の base の履歴にあり、2 つの親を merge し直した中身と同じときだけ、base の取り込みだけとみなす (MUST)。書き手の名前やコミットの文では決めず、確かめられなければ自動で早送りしない。base が、GitHub から読んだ既定のブランチでも、つなぎの署名が合う自分の別の変更の head でもなければ、自動で早送りしない。
根拠: Issue #419 (send-all の design-follow.md 3.1・3.2)

#### Scenario: 手で直した merge
- **WHEN** base の取り込みの merge に、手で書いた行が混ざっている
- **THEN** 手元は変わらず、増えたコミットと `F` の案内が出る

#### Scenario: ほかの人のコミット
- **WHEN** GitHub の head に、@mona の普通のコミットが 1 つ増えている
- **THEN** 手元は変わらず、増えたコミットと `F` の案内が出る

#### Scenario: フックと設定
- **WHEN** `reference-transaction` のフックと、リポジトリの中の `core.sshCommand` を置いてから、Update branch された変更を開く
- **THEN** どちらも動かず、手元は変わらず、`F` の案内が出る

#### Scenario: 知らない base
- **WHEN** GitHub で base が知らないブランチに変えられ、そのまま Update branch が押される
- **THEN** 記録の base だけが合い、手元のブランチとファイルは変わらない

### Requirement: 条件がそろえば自分の PR に自動でつなぐ
yugao は、つなぎ先の無い自分の `open` の変更について、登録と同じリポジトリの、fork でない、viewer が作った、head のブランチ・base・head のコミットが手元と同じ開いた PR があり、同じ head の開いた PR がそれ 1 つだけで、ほかの閉じていない変更につながれておらず、人が外した PR でなく、終わっていない送り出しが無いときだけ、TUI が聞かずにつないで署名し、取り込む (MUST)。agent の取り込みの案も、同じ条件なら確認なしでつなぐ。つなぐ直前に GitHub を読み直して全部を確かめ、書き込みの中でも確かめ直す。読む先は登録だけで決める。つないだことを番号と題で知らせる。つなぐだけでは GitHub に何も書かない (MUST NOT)。
根拠: Issue #419 (send-all の design-link.md 1〜4 章)

#### Scenario: ブラウザで出した PR
- **WHEN** 手元の `feat/x` を push してブラウザで PR #20 を作り、`feat/x` の変更を開く
- **THEN** 問いは出ずに PR #20 につながり、「PR #20 とつなぎました」と出て、偽の GitHub に mutation は届かない

#### Scenario: コミットが違う
- **WHEN** PR #20 の head が手元より 1 コミット先のときに、変更を開く
- **THEN** つながらず、わけと `B` の案内が 1 行で出る

#### Scenario: ほかの人の PR
- **WHEN** 同じ head と base の PR をほかの人が作っている
- **THEN** 自動ではつながらない

#### Scenario: repo_meta の書き換え
- **WHEN** `repo_meta` を別のリポジトリに DB で直に書き換えて、変更を開く
- **THEN** そのリポジトリの問い合わせは届かず、つながらない

#### Scenario: ブラウザの承認の入口
- **WHEN** `yugao web` だけを開いて、条件のそろう変更を見る
- **THEN** つながらない

### Requirement: 自動でつないだ PR を外せる
人は TUI の `B` で、自動でつないだ PR を外せる (MUST)。外すと変更は `open` に戻り、GitHub の PR は変わらない。GitHub の写しは消すが、手元の会話か修正コミットの付いたスレッドは印を付けて残す。その PR に向けた下書きと案は、種類と数を出して聞いてから捨てる。外した PR には、人が選び直すまで、どの変更からも自動でつながない (MUST NOT)。終わっていない送り出しがあるか、この変更から GitHub に送ったものがあれば、外さずにわけを出す。
根拠: Issue #419 (send-all の design-link.md 5.2)

#### Scenario: 外したあと
- **WHEN** 自動でつないだ PR #20 を `B` と `u` で外し、`ctrl+r` で読み直し、agent が `start_review` に 20 を渡す
- **THEN** どちらでもつながらず、手元だけのスレッドは残っている

#### Scenario: 変更を作り直す
- **WHEN** PR #20 を外した変更を閉じ、agent が `start_review` に 20 を渡して新しい変更を作る
- **THEN** 案は残るが、自動ではつながらない

#### Scenario: 手元の会話がある
- **WHEN** GitHub のスレッドで agent と話していた変更で `u` を押す
- **THEN** そのスレッドと会話は、GitHub に無い印が付いて残る

#### Scenario: 下書きがある
- **WHEN** GitHub のスレッドへの返信の下書きが 2 件ある変更で `u` を押す
- **THEN** 2 件も消えることを出して聞き、`n` なら何も変わらない

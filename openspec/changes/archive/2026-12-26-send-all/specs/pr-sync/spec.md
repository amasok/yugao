## ADDED Requirements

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

## MODIFIED Requirements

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

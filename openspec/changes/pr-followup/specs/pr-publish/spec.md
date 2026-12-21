## ADDED Requirements

### Requirement: merge の承認に片付けを入れて署名する
merge の確認の画面で選んだ片付け (worktree・ローカルのブランチ・`@f` の worktree・base の早送り・GitHub のブランチ) は、`merge_pr` の操作の payload に入れて指紋と署名に含める (MUST)。片付けを行う前に、merge の操作の署名を確かめ、merge の承認を捨てたときに入れる取り消し (`cleanup`) が無いことと、merge が GitHub で済んだこと (送ったプロセスは merge の答え、やり直しと `X` は GitHub から読んだ PR が `MERGED` で head が同じ) を確かめる。何を消すかは署名した payload からだけ読む。GitHub を読めなければ何も消さない。store の `merge_cleanups` は結果だけを持ち、パスを持たない。
根拠: pr-followup の design-merge.md 3.1 (#258)

#### Scenario: store に書き足しても消す先は増えない
- **WHEN** merge を worktree の片付けなしで承認したあと、store に別の worktree の片付けの行を書き足してから送る
- **THEN** merge のあとに worktree は 1 つも消えない

#### Scenario: 選びを変えると指紋が変わる
- **WHEN** 同じ head と方法で、worktree の片付けを入れた承認と外した承認の指紋を比べる
- **THEN** 指紋が違う

### Requirement: 片付けは merge を確かめてから、消してよいものだけを消す
片付けは merge の操作が `done` になったあとに、TUI か Web のプロセスで行い、MCP と CLI のプロセスでは行わない (MUST)。段ごとに条件付きの更新で `running` を取った 1 つのプロセスだけが行い、止まったあとの自動のやり直しは merge から 10 分の間だけ、その変更のリポジトリを開いているプロセスが行う。消してよいかの確かめに外れたら消さずに段を `kept` にしてわけの種類を書き、merge は戻さない。merge が失敗・保留したら何も消さない。
根拠: pr-followup の design-merge.md 3.2〜3.7 (#258)

#### Scenario: 未コミットの変更がある worktree
- **WHEN** worktree に未コミットの変更がある状態で、片付けを入れた merge を送る
- **THEN** merge はでき、worktree とローカルのブランチは残り、`merge_cleanups` の worktree の行は `kept`・`dirty`

#### Scenario: 捨てた merge の承認を store で済んだことにしても消さない
- **WHEN** 捨てた merge の承認の操作を store で `done` に書き換え、`merge_cleanups` に `pending` の行を書き足してから TUI で開く
- **THEN** worktree とブランチは消えない

#### Scenario: 同時のやり直し
- **WHEN** `pending` の片付けを、TUI 2 つと Web が同時にやり直そうとする
- **THEN** `git worktree remove` は 1 回だけ動き、記録は 1 つの結果になる

#### Scenario: merge に失敗したら何も消さない
- **WHEN** GitHub が merge を断る
- **THEN** worktree・ブランチは残り、`merge_cleanups` に行は無い

#### Scenario: シンボリックリンクの worktree
- **WHEN** payload の worktree のパスが、消す直前にほかのフォルダを指すシンボリックリンクに替わっている
- **THEN** 何も消さず、`outside` で残す

#### Scenario: 止まったあとのやり直しは人のプロセスだけ
- **WHEN** `pending` の片付けが残った store を、MCP の道具と TUI で順に開く
- **THEN** MCP では何も消さず、TUI で開いたときに確かめ直して消す

### Requirement: merge のあとに GitHub のブランチを消す
片付けで GitHub のブランチを選んだとき、merge の承認の 2 つ目の操作 `delete_branch` を、merge の操作が `done` になってから送る (MUST)。PR の head が同じリポジトリで、ブランチが base とリポジトリの既定のブランチでなく、今の oid が merge した head と同じで、そのブランチを base にする開いた PR が無いときだけ消す。もう無ければ `done`、ほかは消さずにわけを書き、merge は戻さない。リポジトリの `deleteBranchOnMerge` が真なら操作を積まない。
根拠: pr-followup の design-merge.md 4 章 (#258)

#### Scenario: ほかの PR の base になっているブランチ
- **WHEN** merge したブランチを base にする開いた PR がある
- **THEN** ブランチは消えず、`gh_branch` の行は `kept`・`other_pr_base`

#### Scenario: merge のあとに push されたブランチ
- **WHEN** merge のあと、消す前にそのブランチへ別のコミットが push されている
- **THEN** ブランチは消えず、`moved` で残る

### Requirement: worktree とローカルのブランチを消してよい条件
worktree は、リンクした worktree で・シンボリックリンクでなく・登録の置き場所の下で・payload のパスと同じで・HEAD が payload のブランチで merge した head かその祖先で・変更と未追跡のファイルが無く・無視されたファイルが無いか承認のときと同じ数と名前で・lock されておらず・この変更の頼みごとが作業中でなく・この変更に絞った 2 分以内の見張りの記録が無く・ほかの yugao の TUI が開いておらず・リポジトリの中にコマンドを動かす設定が無いときだけ、フックなしの `git worktree remove` (force なし) で消す (MUST)。ローカルのブランチは確かめた oid で条件付きで消す。
根拠: pr-followup の design-merge.md 3.2〜3.4 (#258)

#### Scenario: 承認のあとに増えた無視されたファイル
- **WHEN** 無視されたファイル 1 個 (.env) を入れて承認したあと、送る前に .env.production が増える
- **THEN** worktree は消えず、`kept`・`ignored`

#### Scenario: レーン全体の見張りでは残さない
- **WHEN** レーン全体を見張る agent が 1 分前に待っていて、この変更に絞った見張りが無い
- **THEN** ほかの条件がそろえば worktree は消える

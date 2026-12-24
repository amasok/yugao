## MODIFIED Requirements

### Requirement: 確認の画面を開かないとき
TUI は、つながらない、`gh` がない・ログインしていない、push 先の URL が最初に `start_review` したときに記録した `owner/name` を指さない、base の remote 追跡の ref がない、番がエージェント、PR を出したあと、のどれかのときは、理由を出して確認の画面を開かない (MUST)。番がエージェントのときは、確かめて取り戻してから開ける (review-tui の「エージェントの番でも確かめて進める」)。終わっていない送り出しの操作があるときも開かない。ただし `held`・`failed` の操作から「承認し直す」で開くときは、`pending`・`sending` の操作がなければ開く。
根拠: 実装で書く (design.md 3.7・7.2、turn-return の design.md 4 章)

#### Scenario: gh にログインしていない
- **WHEN** `gh auth token` が失敗する状態で、概要で `P` を押す
- **THEN** 「GitHub にログインしていません。`gh auth login` を実行してください」と出し、確認の画面を開かない

#### Scenario: remote が始めたときと違う
- **WHEN** `start_review` のあとに `git remote set-url origin` で別の `owner/name` を指すようにして、概要で `P` を押す
- **THEN** 「remote が始めたときと違います」と出し、確認の画面を開かない

#### Scenario: 確認の画面を開いている間に渡される
- **WHEN** 確認の画面を開いている間に、別の TUI でその変更をエージェントに渡し、確認の画面で承認する
- **THEN** 「エージェントの番です」と断り、GitHub には何も届かない

### Requirement: 返信を送る確認の画面
TUI の返信を送る確認の画面は、開くときに取り込み・head の読み直し・viewer とレビュアーの名前の問い合わせ・`git ls-remote` をして、viewer・push するコミット (未レビューの印つき) と push のときに動くもの・送る返信の全文・解決するスレッド・レビューを頼む候補 (ユーザーとチーム)・注意を出す (MUST)。手元の head が GitHub の head より先なら push を必ず含める。PR の結び付きの署名が合わない・PR が開いていない・GitHub のブランチに手元にないコミットがある・選べるものも push するものもない・番がエージェント・`pending`・`sending` の送り出しの操作があるときは開かない (`held`・`failed` だけなら承認し直しとして開き、承認でそれらを捨てる。今のまま)。何も選ばない `y` と、21 以上の操作は積まない。
根拠: 実装で書く (第 2 段階の design 5.4、request-reviewers の design 5.3・9.2、turn-return の design.md 4 章)

#### Scenario: 選んだものだけを送る
- **WHEN** 返信の下書きが 3 つあり、そのうち 2 つを `a` で送るに入れてから `S` を押す
- **THEN** 確認の画面の返信に 2 つが選ばれた状態で出て、残りの 1 つは出ない

#### Scenario: 多すぎる
- **WHEN** 送るに入れた返信が 21 ある状態で、確認の画面で `y` を押す
- **THEN** 「一度に送れるのは 20 までです」と出て、何も積まない

#### Scenario: チームにだけ頼む
- **WHEN** 送るに入れた返信がなく、エージェントの案に `<owner>/core` がある `published` の変更で `S` を押して `y` を押す
- **THEN** 偽の GitHub に `requestReviews` (teamIds に core の id) だけが届く

#### Scenario: エージェントの番で送る
- **WHEN** 番がエージェントの `published` の変更で `S` を押し、取り戻す確認で `y` を押す
- **THEN** 番がユーザーになってから確認の画面が開き、`n` なら開かない

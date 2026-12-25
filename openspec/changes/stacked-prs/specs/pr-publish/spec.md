## ADDED Requirements

### Requirement: 下の段から順に 2 枚以上の PR を 1 回の承認で出す
PR を出す段の下に、まだ PR を出していない自分の段があるとき、下から順にその段までを 1 つの確認にまとめる (MUST)。承認は、全部の段の中身を開いて見たあとの 1 回で、段の並びを持つ 1 つの操作に掛かる (MUST)。どれかの段の中身が変われば、承認は外れる (MUST)。上の段は、GitHub の下のブランチが承認した commit であることを確かめてから出す (MUST)。
根拠: stacked-prs の design-github.md 4 章

#### Scenario: 見ていない段があると承認しない
- **WHEN** 2 枚を出す確認で、2 枚目の中身を見ないまま承認のキーを押す
- **THEN** 承認されず、2 枚目の中身が開く

#### Scenario: 2 枚を出す
- **WHEN** 2 枚とも見てから承認する
- **THEN** 下の段の PR が先にでき、上の段の PR はそのブランチを base にしてできる

### Requirement: 途中で失敗したら止め、出せた PR を残す
下から順に送る途中で失敗したら、そこで止め、出せた PR は残し、残りは続きから送れる (MUST)。やり直しても同じ PR を 2 つ作らない (MUST)。
根拠: stacked-prs の design-github.md 4.3

#### Scenario: 2 枚目の push が失敗する
- **WHEN** 1 枚目の PR ができたあと、2 枚目の push が失敗する
- **THEN** 1 枚目の PR は残り、2 枚目より上は送られず、続きからもう一度送れる

### Requirement: 2 枚以上を出すときは GitHub の stack にする
2 枚以上を出す確認は、初めから「GitHub の stack にする」を選んでおき、ユーザーが外せる (MUST)。stack にできなかったときは、PR を残して base でつないだだけの重なりとして見せ、stack にする操作だけをもう一度送れる (MUST)。
根拠: stacked-prs の design-github.md 4.2・4.3

#### Scenario: stack を作れない
- **WHEN** PR は 2 枚ともできたが、GitHub が stack を作るのを断る
- **THEN** 2 枚の PR は開いたまま残り、点線でつながって見え、stack にする操作が失敗として残る

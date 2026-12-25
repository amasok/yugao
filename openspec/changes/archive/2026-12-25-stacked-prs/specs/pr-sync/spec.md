## ADDED Requirements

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
手元の base を GitHub の base に合わせる操作は、ユーザーの承認 (TUI かブラウザ) で行い、agent はできない (MUST)。承認の直前に GitHub を読み直し、base と head が画面と同じでなければ断る (MUST)。署名し直す前に、前の base での結び付きの署名が正しいことを確かめ、正しくなければ断る (MUST)。ほかの人の PR も同じ承認で合わせる。合わせると、差分の起点とスレッドの位置を読み直し、その変更の送っていない承認を取り消し、結び付きに署名し直す。GitHub には何も送らない。
根拠: stacked-prs の design-base.md 4 章

#### Scenario: 合わせたあと続けられる
- **WHEN** base が変わった変更で、ユーザーが base を合わせる
- **THEN** 変更の base は GitHub と同じになり、取り込みと返信の準備が通り、前の base で作った承認は残っていない

#### Scenario: 前の結び付きが確かめられない
- **WHEN** 変更の PR の番号が store で書き換えられていて、ユーザーが base を合わせようとする
- **THEN** 断られ、結び付きに署名は付かない

#### Scenario: 承認の直前に base がまた変わる
- **WHEN** 確認の画面を開いたあとに GitHub の base がさらに変わり、ユーザーが承認する
- **THEN** 承認は断られ、変更の base は変わらない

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

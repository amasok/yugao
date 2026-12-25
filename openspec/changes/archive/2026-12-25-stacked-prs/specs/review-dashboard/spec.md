## ADDED Requirements

### Requirement: 重なりを線でつないで続けて並べる
ダッシュボードは、同じ重なりの段を続けて、上の段を上に並べ、題の前の線でつなぐ (MUST)。GitHub の stack のつなぎ目は実線、base でつないだだけのつなぎ目は点線にし、色が無くても形で見分けられる (MUST)。行には位置 (例: `2/3`) を出す。並べ替えは、重なりをまとめて動かす。
根拠: stacked-prs の design-tui.md 2 章

#### Scenario: 3 枚の stack
- **WHEN** 自分の PR に 3 枚の GitHub の stack がある
- **THEN** 3 行が上から 3/3・2/3・1/3 の順に続けて並び、実線でつながる

#### Scenario: つないだだけの重なり
- **WHEN** base を下の PR のブランチにしただけの 2 枚がある
- **THEN** 2 行は点線でつながる

### Requirement: ほかのセクションの段を薄い行で出す
重なりの段が別のセクションにあるとき、その段を薄い行で出し、件数と未読の数には数えない (MUST)。薄い行は選べて、開ける。
根拠: stacked-prs の design.md 2.4

#### Scenario: 手元の変更が自分の PR の上にある
- **WHEN** PR を出す前の変更が、自分の 3 枚の PR の上に積まれている
- **THEN** ローカルの変更のセクションに、その変更と 3 枚の薄い行が出て、件数は変更の数だけを数える

### Requirement: 枝分かれと fork は重なりにつながない
1 つの段の上に 2 つ以上の段があるとき、重なりにつなぐのは 1 つだけにし、残りは下の段を薄い行で 1 枚出すだけにする (MUST)。head が fork にある PR はつながない (MUST)。base と head をたどって同じ段に戻るときと、20 枚を超えるときは、そこで切る (MUST)。
根拠: stacked-prs の design.md 2.3

#### Scenario: fork の PR
- **WHEN** fork から来た PR の base が、別の PR の head と同じ名前である
- **THEN** 2 つは重なりにならない

## MODIFIED Requirements

### Requirement: ブラウザで重なりの承認をする
`yugao web` は、base を合わせる承認・GitHub の stack の merge・2 枚以上を出す承認・1 枚を GitHub の stack に足す承認を、TUI と同じ中身 (段の並び・head・残る段・注意) で出し、TUI と同じ指紋と照合で承認する (MUST)。1 枚を足すかどうかの初めの値も TUI と同じにし、足せないときはわけを出して PR だけを承認できるようにする (MUST)。1 枚を足す承認は、組の承認に入れられる。
根拠: stacked-prs の design.md 6 章、design-tui.md 8・9 章、stack-add-one の design.md 6 章

#### Scenario: stack の merge を承認する
- **WHEN** ブラウザで、2 枚を下から順に merge する承認の画面を開く
- **THEN** 入れる 2 枚と残る段が出て、承認すると TUI で承認したときと同じ操作が積まれる

#### Scenario: stack の上に 1 枚足す
- **WHEN** ブラウザで、GitHub の stack のいちばん上の PR に積んだ 1 枚の承認の画面を開く
- **THEN** 「GitHub の stack に足す」が選ばれていて、本人確認の前の確認にも出る。外して承認すると、ふつうの PR を出す操作が積まれる

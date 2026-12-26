## ADDED Requirements

### Requirement: 1 枚だけ足すときも GitHub の stack に入れられる
「送るもの」は、PR を出す段のすぐ下が自分の開いた PR のとき、`stack` の行を 1 つ出す (MUST)。下の PR が GitHub の stack のいちばん上なら、その stack に足す行を初めから選んでおき、どの stack にも入っていなければ、土台までの自分の PR と新しい stack にする行を、初めは外して出す (MUST)。もっと下の PR だけが stack に入っていれば、間の PR も一緒にその stack に足す行を、初めは外して出す (MUST)。足せないときは選べない行とわけを出し、PR を出すことを止めてはならない (MUST NOT)。行を外せば、base でつないだだけのふつうの PR になる。承認はほかの行と同じ `y` 1 回で、足す stack・下の PR・PR の中身に結ぶ (MUST)。エージェントの案だけで stack に足してはならない (MUST NOT)。
根拠: Issue #413 (stack-add-one の design.md 2〜4 章)

#### Scenario: stack の上に 1 枚足す
- **WHEN** 自分の PR #363・#364 の stack の上に積んだ変更で `S` を押し、push と本文を見て `y` を押す
- **THEN** `stack` の行は初めから選ばれていて、PR が 1 つでき、GitHub の stack は 3 枚になる

#### Scenario: 外して出す
- **WHEN** 同じ画面で `stack` の行を `space` で外して `y` を押す
- **THEN** PR は #364 のブランチを base にしてでき、GitHub の stack は 2 枚のまま変わらない

#### Scenario: 下の PR がまだ stack に入っていない
- **WHEN** どの stack にも入っていない自分の PR の上に積んだ変更で `S` を押す
- **THEN** `stack` の行は外れたまま出て、`space` で入れて承認すると 2 枚の stack ができる

#### Scenario: 下の PR が stack の途中
- **WHEN** すぐ下の PR の上に、もう別の PR が積まれた stack で `S` を押す
- **THEN** `stack` の行は選べずわけが出て、PR だけを出せる

#### Scenario: 承認のあとで下の PR が merge された
- **WHEN** `stack` の行を入れて承認してから送るまでの間に、下の PR が merge される
- **THEN** push も PR の作成もされず、保留になってわけが出る

#### Scenario: 前の版の承認
- **WHEN** 前の版で承認した、ふつうの PR を出す操作が残っている
- **THEN** ふつうの PR としてだけ送られ、stack には足されない

### Requirement: エージェントの stack の案は初めのチェックになるだけ
「送るもの」の `stack` の行は、今の状態に合うエージェントの案 (足す・新しく作る・しない) があれば、それを初めの値にし、エージェントの案であることを行に出す (MUST)。前の承認で人が選んだ値があれば、案より先に使う。案のあとに base か下の変更が変わった・足す先が案と違う形になった・もう足せないときは、案を使わず、わけを出し、案が無いときの初めの値にする (MUST)。ほかに `stack` の行が出ない場面でも、使えない案のわけは選べない行で出す (MUST)。開いている間に案が変わったと読み直して分かったら、`y` を止めて知らせる (MUST)。人はいつでも `space` で変えられる。
根拠: Issue #413 (stack-add-one の design-agent.md 3・4 章)

#### Scenario: 新しい stack を作る案
- **WHEN** どの stack にも入っていない自分の PR の上の変更に、エージェントが `new` の案を置き、`S` を押す
- **THEN** `stack` の行がエージェントの印付きで選ばれていて、`space` で外せる。`y` を押すまで GitHub には何も届かない

#### Scenario: stack にしない案
- **WHEN** stack のいちばん上の PR に積んだ変更に、エージェントが `none` の案を置き、`S` を押す
- **THEN** `stack` の行は外れて出て、エージェントの案であることが見える

#### Scenario: 案のあとに base が変わった
- **WHEN** `new` の案を置いたあとに base を別の PR のブランチに変え、`S` を押す
- **THEN** 案は使われず、わけが出て、行は案が無いときの初めの値になる

#### Scenario: もっと下の PR だけが stack に入っている
- **WHEN** すぐ下の #364 はどの stack にも無く、その下の #363 が stack のいちばん上の変更に、`new` の案を置いて `S` を押す
- **THEN** 案は使われずわけが出て、#363 の stack に 2 枚足す行が外れて出る

### Requirement: stack に足す所だけが残ったら、そこだけをやり直す
PR はできたが GitHub の stack に入れられなかったとき、「送るもの」は `stack` の行だけを、わけとともに残す (MUST)。失敗なら `y` は、前に承認した同じ操作をもう一度送り、PR を作り直してはならない (MUST NOT)。足す先は承認した stack だけで、ほかの stack には足さない (MUST NOT)。`x` でやめると、PR は base でつながったまま残る。この残りを、あとの返信・push・依頼の承認 (TUI・ブラウザ・下の段の変更からのものも) で捨ててはならない (MUST NOT)。
根拠: Issue #413 (stack-add-one の design.md 5 章)

#### Scenario: もう一度送る
- **WHEN** PR ができたあと GitHub が stack に足すのを断り、`stack` の行だけが残った画面で `y` を押す
- **THEN** stack に足す頼みだけがもう一度届き、PR は 1 つのまま

#### Scenario: 上に別の PR が足されていた
- **WHEN** PR ができてから stack に足すまでの間に、下の PR の上に別の PR が足される
- **THEN** stack は変えず、`stack` の行が失敗として残り、`x` でやめると PR はそのまま残る

#### Scenario: 残したまま返信する
- **WHEN** `stack` の行が残っている変更で、その行を外し、返信だけを `y` で送る
- **THEN** 返信が届き、`stack` の行は残っている

## MODIFIED Requirements

### Requirement: 送る順番と中断からの回復
yugao は、1 つの変更の承認済みの操作を、承認をまたいで決まった順 (「待つ相手が届いたものから送る」) に 1 つずつ送り、送るのは 1 つのプロセスだけにする (MUST)。送っている途中・待ち・照合中の操作がある変更には、新しい承認を作らない。承認し直すときは、古い承認の残りを捨てて (`discarded`) から新しい承認を作る。ただし、PR が全部できて GitHub の stack に入れる所だけが残った操作は、捨てずに残す (「stack に足す所だけが残ったら、そこだけをやり直す」)。送っている途中でプロセスが終わった操作は、次に送る前に照合の印を付けて未送信に戻す。TUI を起動したときと `r` で、承認済みで指紋の合う未送信の操作を送る。
根拠: Issue #419 (send-all の design-approve.md 4 章)、aggregates.md の送り出しの操作の 4・7、stack-add-one の design.md 5.3

#### Scenario: push の途中で落ちる
- **WHEN** push の操作が `sending` のままプロセスが終わり、TUI を起動し直す
- **THEN** push の操作はリモートの oid を確かめてから済み、そのあと PR が 1 つだけ作られる

#### Scenario: 2 つの TUI から承認する
- **WHEN** 2 つの TUI で同じ変更の確認の画面を開き、両方で `y` を押す
- **THEN** 承認は 1 つだけ積まれ、もう一方は「送り出しの操作が終わっていません」で断られ、PR は 1 つだけ作られる

#### Scenario: stack に足す所だけが残っている
- **WHEN** PR が全部できて stack に足す所だけが失敗した変更で、返信を承認する
- **THEN** 返信の承認が作られ、stack に足す操作は `failed` のまま残る

### Requirement: 2 枚以上を出すときは GitHub の stack にする
2 枚以上を出す確認は、初めから「GitHub の stack にする」を選んでおき、ユーザーが外せる (MUST)。ただし、いちばん上の変更に、stack にしないというエージェントの案があれば、案であることを出して初めは外しておく (MUST)。stack にできなかったときは、PR を残して base でつないだだけの重なりとして見せ、stack にする操作だけをもう一度送れる (MUST)。
根拠: stacked-prs の design-github.md 4.2・4.3、stack-add-one の design-agent.md 3 章

#### Scenario: stack を作れない
- **WHEN** PR は 2 枚ともできたが、GitHub が stack を作るのを断る
- **THEN** 2 枚の PR は開いたまま残り、点線でつながって見え、stack にする操作が失敗として残る

#### Scenario: stack にしない案がある
- **WHEN** エージェントが `none` の案を置いた変更を、下の PR の無い段と一緒に 2 枚で出す確認を開く
- **THEN** 「GitHub の stack にする」は外れて出て、エージェントの案であることが見え、ユーザーが入れられる

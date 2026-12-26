## ADDED Requirements

### Requirement: 1 枚だけ足すときも GitHub の stack に入れられる
「送るもの」は、PR を出す段のすぐ下が自分の開いた PR のとき、`stack` の行を 1 つ出す (MUST)。下の PR が GitHub の stack のいちばん上なら、その stack に足す行を初めから選んでおき、どの stack にも入っていなければ、土台までの自分の PR と新しい stack にする行を、初めは外して出す (MUST)。足せないときは選べない行とわけを出し、PR を出すことを止めてはならない (MUST NOT)。行を外せば、base でつないだだけのふつうの PR になる。承認はほかの行と同じ `y` 1 回で、足す stack・下の PR・PR の中身に結ぶ (MUST)。エージェントは、この行を入れることも勧めることもできない (MUST NOT)。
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

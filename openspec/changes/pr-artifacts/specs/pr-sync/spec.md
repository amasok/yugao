## ADDED Requirements

### Requirement: PR の artifacts を写す
取り込みは、PR と結んだ変更 (自分の PR・ほかの人の PR) の artifacts を、GitHub の REST で読んで store に写す (MUST)。読むのは api.github.com だけで、リダイレクトを追わない。1 つの PR で 50 件・本文は 65,536 バイトまで (超えたら切って印を付ける)・問い合わせは 8 回までにし、応答が 8 MiB を超えたらページを半分にして読み直す。`id`・`number`・名前・書き手の id・コミット・日時の形が合わない件は写さずに数え、知らない欄は捨て、知らない種類はソースの文字でだけ見せる種類として写す。全部を読めた回だけ、一覧から無くなったものを消す。設定 `[github] artifacts = false` のときは問い合わせない。
根拠: Issue #387 (pr-artifacts の design.md 2・3 章)

#### Scenario: artifacts のある PR を取り込む
- **WHEN** 偽の GitHub の PR に Markdown と HTML の artifact が 1 つずつあり、その PR を取り込む
- **THEN** store に 2 件が、名前・種類・書き手・結んだコミット・本文とともに写る

#### Scenario: 形の違う件と知らない欄
- **WHEN** 名前に改行を含む件と、知らない欄 `preview_extra` を持つ正しい件を返す PR を取り込む
- **THEN** 正しい件だけが写り、写さなかった数が 1 になる

#### Scenario: 設定で切る
- **WHEN** `[github] artifacts = false` で PR を取り込む
- **THEN** 偽の GitHub に artifacts の問い合わせは 1 回も届かない

### Requirement: artifacts を読めなくても取り込みを止めない
取り込みは、artifacts の読みが断られた (404・403)・形が違った・失敗した (422・429・5xx・通信・読み切れない) ときも、PR の状態・スレッド・CI の取り込みを成功のまま終え、artifacts の読みの結果 (時刻・種類・status) を別に残し、前の写しを消さない (MUST)。
根拠: Issue #387 (pr-artifacts の design.md 2・6 章)

#### Scenario: preview を有効にしていない
- **WHEN** 偽の GitHub が artifacts の一覧に 404 を返す PR を取り込む
- **THEN** 取り込みは成功し、スレッドと CI は写り、artifacts の読みの結果は「断られた (404)」になる

#### Scenario: 前の写しがある PR で読めなくなる
- **WHEN** artifacts を 2 件写したあと、偽の GitHub が 503 を返す状態でもう一度取り込む
- **THEN** 2 件は残り、読みの結果は失敗で、前に読めた時刻が分かる

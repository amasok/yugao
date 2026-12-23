## ADDED Requirements

### Requirement: ほかの人の PR の質問だけのスレッド
yugao は、ユーザーがほかの人の PR の差分の行に、agent への質問で始まるスレッドを作れるようにし、そのスレッドに作ったときから変わらない印を付けて、GitHub へ送るものに決して含めてはならない (MUST NOT)。返信案・対応案・行の下書き・ローカルのコメントは、どの書き手でもそのスレッドに書けない。会話の状態と agent への届き方は、ローカルのスレッドの会話と同じにする。変更全体・題・本文には作れない。
根拠: 実装で書く (chrome-ask の design.md 3.2)

#### Scenario: 質問は送るものに出ない
- **WHEN** ほかの人の PR に、行の下書き 1 つと質問だけのスレッド 1 つがあり、`review_pr` の確認の画面を開いて送る
- **THEN** 画面にも偽の GitHub に届いた中身にも行の下書きだけがあり、質問の文はどこにも無い

#### Scenario: 質問に下書きを書く
- **WHEN** agent か人が、質問だけのスレッドに `draft_reply` を呼ぶ
- **THEN** 断られ、返信の下書きはできない

#### Scenario: 前からある行の下書き
- **WHEN** 前の版で作った行の下書きのある store を新しい版で開く
- **THEN** 下書きは今までどおり送るものに入る

### Requirement: Chrome からの書き手
yugao は、Chrome の拡張からの書き込みを `user:chrome` として記録し、ユーザーの発言として扱うが、できる操作を会話のスレッドを始めることと発言することだけにしなければならない (MUST)。まだ agent に見せていないコメントや下書きを渡すことを伴う発言は断る。TUI は書き手を「あなた (Chrome)」と出す。
根拠: 実装で書く (chrome-ask の design.md 3.4)

#### Scenario: 見せていないスレッドに書く
- **WHEN** agent に渡していない GitHub のスレッドに、`user:chrome` が発言する
- **THEN** 断られ、コメントは agent に見えないままで、発言は残らない

#### Scenario: agent を起こす
- **WHEN** agent が `list_messages` を `wait_sec` で待つ間に、`user:chrome` が発言する
- **THEN** 待ちが `status: "said"` で返り、発言の `author_kind` は `user`

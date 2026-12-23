## ADDED Requirements

### Requirement: 質問だけのスレッドを道具に出す
`list_threads` と `yugao thread list` は、ほかの人の PR の質問だけのスレッドを、ユーザーの発言があるときに `question: true` を付けて返し、`post_message`・`list_messages` の `thread` で名指せるようにしなければならない (MUST)。ほかのスレッドには `question` を出さない。道具の数は変えない。
根拠: 実装で書く (chrome-ask の design.md 3.2)

#### Scenario: 質問に答える
- **WHEN** 拡張から質問が書かれ、agent が `list_threads` を読んで、その id を `thread` に `post_message` を呼ぶ
- **THEN** 行に `question: true` があり、答えがそのスレッドに残る

#### Scenario: 行の下書きのスレッド
- **WHEN** ほかの人の PR に行の下書きのスレッドだけがある
- **THEN** 返る行に `question` の欄は無い

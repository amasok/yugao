## MODIFIED Requirements

### Requirement: PR を出したあとの往復
yugao は、PR が開いている `published` の変更で、ローカルのコメントと返信・渡す・取り戻す・レビューを頼む・対応済みにする・返信の下書き・渡さないの選びを使えるようにする (MUST)。説明を直す (`UpdateDescription`) は、自分の変更では変更の題と本文を書き換えずに、GitHub に送らない書き換えの案を置き (spec agent-interface)、ほかの人の PR では断る。GitHub のスレッドの解決と開き直しはローカルではせず、送り出しで解決する。変更を閉じるのは、PR が閉じているときだけ。`closed` の変更では、第 1 段階のとおりどれも断る。
根拠: 実装で書く (第 2 段階の design 4.1、pr-edit の design.md 3.2)

#### Scenario: PR を出したあとに対応済みにする
- **WHEN** 番がエージェントの `published` の変更で、エージェントが GitHub のスレッドに修正コミットを付けて `mark_addressed` を呼ぶ
- **THEN** スレッドが `addressed` になり、修正コミットが結ばれる

#### Scenario: PR を出したあとに説明を直す
- **WHEN** `published` の自分の変更で、エージェントが `update_description` を呼ぶ
- **THEN** 変更の題と本文は変わらず、書き換えの案が置かれ、偽の GitHub には何も届かない

## MODIFIED Requirements

### Requirement: 書き手ごとにできる操作
yugao は、エージェントに渡す・取り戻す・解決・開き直す・変更を閉じる・承認・取り込み・PR を結ぶ・返信の下書きを送るものに選ぶ・送るときに解決を選ぶ を `user:tui` にだけ許し、レビューを頼む・対応済みにするをエージェントにだけ許す (MUST)。返信の下書きはどちらも書けるが、エージェントはユーザーが書いた返信の下書きを置き換えられない。許さない書き手から呼ばれたら、何も変えずに断る。
根拠: 実装で書く (ADR 0101 の表、ADR 0108 の表、第 1 段階の design 10 章と第 2 段階の design 10 章の書き手のテスト)

#### Scenario: エージェントが解決しようとする
- **WHEN** CLI のユースケースの口から、書き手 `agent:cli` で `Resolve` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、スレッドの状態は変わらない

#### Scenario: エージェントが送るものを選ぼうとする
- **WHEN** 書き手 `agent:mcp:claude-code` で `PickReply` を呼ぶ
- **THEN** 「この操作はユーザーだけができます」で断り、`picked` は変わらない

### Requirement: エージェントに渡す
yugao は、番がユーザーで、下書きか `needs_agent` のスレッドが 1 つ以上あるとき、ユーザーの「エージェントに渡す」で、下書きをすべて `sent_local` にし、見た head を今の head にし、ラウンドを 1 つ進め、番をエージェントにすることを 1 つのトランザクションで行う (MUST)。`needs_agent` は、ローカルのスレッドでは開いていて最後の `sent_local` のコメントがユーザーのもの、GitHub のスレッドと会話のスレッドでは、開いていて GitHub で消えておらず、ローカルの `sent_local` と GitHub のコメントを時刻の順に並べた最後の書き手がユーザーか、viewer 以外の `github:<login>` のもの。変更が `open` か、PR が開いている `published` のときに渡せる。
根拠: 実装で書く (aggregates.md の変更の 4、第 2 段階の design 4.2)

#### Scenario: 指摘をまとめて渡す
- **WHEN** 下書きが 3 つある状態で、ユーザーが TUI で `s` を押して y で確かめる
- **THEN** 3 つのコメントがラウンド 1 の `sent_local` になり、番がエージェントになり、エージェントの `wait_for_review` の結果にその 3 つのスレッドが `needs_agent: true` で含まれる

#### Scenario: 渡すものがない
- **WHEN** 下書きも `needs_agent` のスレッドもない状態 (未解決のスレッドの最後のコメントはどれもエージェントのもの) で、ユーザーが `s` を押す
- **THEN** 「渡す指摘がありません」と出し、番もラウンドも変わらない

#### Scenario: 取り込んだ指摘を渡す
- **WHEN** PR を出した変更に、octocat の未解決の GitHub のスレッドが 2 つ取り込まれた状態で、ユーザーが `s` を押して y で確かめる
- **THEN** 番がエージェントになり、`wait_for_review` の結果にその 2 つのスレッドが `needs_agent: true`・`origin: "github"` で含まれる

#### Scenario: 自分が GitHub で返したスレッド
- **WHEN** 最後のコメントが viewer の GitHub のコメントである GitHub のスレッドだけがある状態で、ユーザーが `s` を押す
- **THEN** 「渡す指摘がありません」と出る

## ADDED Requirements

### Requirement: PR を出したあとの往復
yugao は、PR が開いている `published` の変更で、ローカルのコメントと返信・渡す・取り戻す・レビューを頼む・対応済みにする・返信の下書きを使えるようにする (MUST)。説明を直す (`UpdateDescription`) は断り、GitHub のスレッドの解決と開き直しはローカルではせず、送り出しで解決する。`closed` の変更では、第 1 段階のとおりどれも断る。
根拠: 実装で書く (第 2 段階の design 4.1)

#### Scenario: PR を出したあとに対応済みにする
- **WHEN** 番がエージェントの `published` の変更で、エージェントが GitHub のスレッドに修正コミットを付けて `mark_addressed` を呼ぶ
- **THEN** スレッドが `addressed` になり、修正コミットが結ばれる

#### Scenario: PR を出したあとに説明を直す
- **WHEN** `published` の変更で、エージェントが `update_description` を呼ぶ
- **THEN** 「PR を出したあとは説明を直せません」で断る

### Requirement: GitHub への返信の下書き
yugao は、GitHub のスレッドと会話のスレッドに、送っていない返信の下書きを 1 つだけ持たせ、`DraftReply` でなければ作り、あれば本文を置き換える (MUST)。本文は 1〜65,000 バイトにする。エージェントが書くと、`open` のスレッドを `addressed` にする。本文が変わると「送る」の選び (`picked`) を外す。返信できない (GitHub で返信が許されていない・消えた) スレッドと、ローカルのスレッドには作れない。
根拠: 実装で書く (第 2 段階の design 4.3)

#### Scenario: エージェントが返信を下書きする
- **WHEN** エージェントが `open` の GitHub のスレッドに `draft_reply` で「直しました」を書く
- **THEN** 返信の下書きができ、スレッドは `addressed` になり、偽の GitHub には何も届かない

#### Scenario: ユーザーが書いた下書きは置き換えない
- **WHEN** ユーザーが TUI で書き直した返信の下書きに、エージェントが `draft_reply` を呼ぶ
- **THEN** 「ユーザーが書いた返信の下書きがあります」で断り、本文は変わらない

#### Scenario: 選んだあとに書き換えられた
- **WHEN** ユーザーが `a` で送るに入れた返信の下書きを、エージェントが `draft_reply` で書き換える
- **THEN** `picked` が外れ、対応の画面で送るの印が消える

#### Scenario: ローカルのスレッドには作れない
- **WHEN** エージェントが `origin = local` のスレッドに `draft_reply` を呼ぶ
- **THEN** 「GitHub のスレッドではありません」で断る

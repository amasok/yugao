## ADDED Requirements

### Requirement: ほかの人の PR の変更
yugao は、ほかの人の PR を `role = theirs` の変更として持ち、1 つの PR に開いた変更を 1 つにし、PR の作者が viewer の PR では作らない (MUST)。`theirs` の変更では、説明の更新・レビュアーの案・PR を出す・merge・早送り・結び付け直しを「ほかの人の PR では使えません」で断り、ローカルのコメント・返信・渡す・頼む・閉じるは第 1 段階のまま使える。差分は `merge-base(base, head)...head` で、第 1 段階の差分の作り方と位置の決まりのまま。PR の結び付きは `role` を含めて承認の鍵で署名する。`changes` の作り直しの移行は外部キーを止めて行い、commit の前に `foreign_key_check` が空なことを確かめる。
根拠: 実装で書く (design-theirs.md 1 章)

#### Scenario: 自分の PR を始めようとする
- **WHEN** 作者が viewer の PR の番号で始めようとする
- **THEN** 変更は作られず「自分の PR は、自分の変更として扱います」と出る

#### Scenario: 説明を直そうとする
- **WHEN** `theirs` の変更で `update_description` を呼ぶ
- **THEN** 「ほかの人の PR では使えません」で断られ、何も変わらない

#### Scenario: 移行で行が変わらない
- **WHEN** 第 2 段階の変更・スレッド・送り出しの行がある store を移行する
- **THEN** すべての行の値が前と同じで、`foreign_key_check` は空

### Requirement: GitHub に送る行の下書き
yugao は、`theirs` の変更で、位置 (差分の中の行) を指定した下書きから、コメントのないローカルのスレッドと GitHub に送る下書き (`gh_replies`) を作れ、会話のスレッドの下書きをレビューの本文として扱う (MUST)。ローカルのやりとりのコメントは GitHub に送らない。書き手の決まり (エージェントはユーザーの下書きを置き換えない、エージェントが本文を変えると送るの選びを外す) は返信の下書きと同じ。行の下書きは 1 つの変更に 100 まで。
根拠: 実装で書く (design-review.md 1 章)

#### Scenario: エージェントが行の下書きを書く
- **WHEN** エージェントが `draft_reply` に `path`・`line` と本文を渡す
- **THEN** その位置のローカルのスレッドと下書きができ、偽の GitHub には何も届かない

#### Scenario: 差分の外の位置
- **WHEN** 差分の hunk の外の行で `draft_reply` を呼ぶ
- **THEN** 「差分の中の行だけを指せます」で断られる

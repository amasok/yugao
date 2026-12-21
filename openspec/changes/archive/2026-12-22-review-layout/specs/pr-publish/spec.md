## MODIFIED Requirements

### Requirement: 確認の画面
TUI の確認の画面は、開くときに head を読み直して GitHub の viewer を問い合わせ、viewer・push 先の URL (新しく作るか、進めるか)・base (remote 追跡の ref) とその oid・head とその oid・push するコミットの一覧・draft にするか (`D` で切り替え、既定はしない)・題・本文の全文・ローカルのスレッドの数 (agent との会話を含めて PR に載らないこと) と、そのうち解決していない数・最後に頼まれたあとのコミット (未レビュー) の数を出す (MUST)。
根拠: 実装で書く (design.md 3.7)。ローカルのスレッドの行は review-layout の design-local.md 7 章

#### Scenario: draft にして出す
- **WHEN** 確認の画面で `D` を押してから `y` を押す
- **THEN** 偽の GitHub に届く `createPullRequest` の `draft` が真になる (`D` を押さなければ偽)

#### Scenario: レビューしていないコミットがある
- **WHEN** エージェントが最後にレビューを頼んだあとにコミットを 1 つ積んだ状態で、確認の画面を開く
- **THEN** そのコミットが「未レビュー」の印つきで出て、「レビューしていないコミットが 1 件あります」と出る

#### Scenario: 未解決のスレッドがある
- **WHEN** ローカルのスレッドが 3 件 (うち 1 件は解決していない、agent との会話あり) ある状態で、確認の画面を開く
- **THEN** 「ローカルのスレッド 3 件 (agent との会話を含む) は PR に載りません ・ 未解決 1」と出て、承認はでき、承認して送ってもそのスレッドの書き込みと会話は偽の GitHub に届かない

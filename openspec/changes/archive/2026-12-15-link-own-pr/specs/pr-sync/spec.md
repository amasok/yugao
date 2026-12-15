## MODIFIED Requirements

### Requirement: PR の結び付きに署名し、取り込みの前に確かめる
yugao は、ローカルの変更と PR の結び付き (`owner/name`・PR の番号と node id・head と base のブランチ・変更の id) に、ユーザーが結んだとき (PR の作成が済んだとき・`L`・`N`・取り込みの案の承認) だけ承認の鍵で署名し、取り込み・返信を送る承認・merge の承認の前に必ず確かめて、合わなければ何もしない (MUST)。署名のない (第 1 段階で PR を出した) 変更は、`L` で結び直すまで取り込まない。エージェントの取り込みの案は署名せず、案の間は取り込まない。
根拠: 実装で書く (design.md 2.5、8 章の sandbox、link-own-pr の design.md 5 章)

#### Scenario: DB の PR の番号が書き換えられた
- **WHEN** `published` の変更の `pr_number` と `repo_meta` を、別のリポジトリの PR を指すように DB で直に書き換えてから TUI を起動する
- **THEN** その変更は取り込まれず、偽の GitHub にその PR の問い合わせは届かず、「PR の結び付きが確かめられません。概要の L で結び直してください」と出る

#### Scenario: 第 1 段階で出した PR
- **WHEN** 第 1 段階で PR を出した変更のある store を移行して TUI を起動する
- **THEN** その変更は取り込まれず、概要に `L` で確かめ直すよう出て、`L` で確かめると取り込まれる

#### Scenario: 取り込みの案を承認する
- **WHEN** エージェントが作った取り込みの案のある変更で、TUI の `L` の確認の画面を開いて `y` を押す
- **THEN** 結び付きの署名が合い、変更が `published` になり、取り込まれる

## ADDED Requirements

### Requirement: 取り込みの案の確認の画面 `link_pr`
yugao は、取り込みの案の確認の画面 (TUI の `L`、`yugao web`) を開くときに GitHub から PR を読み直し、PR の番号・題・head・base・head の oid・作者が viewer であることを出し、リポジトリ・PR の番号と node id・head と base・head の oid・作者が viewer であること・viewer の id・変更の id から指紋を作る (MUST)。開いた PR が開いていない・fork・作者が viewer でない・番号か node id か head か base が案や変更と違う・1,000 コミットを超える・手元に head のブランチが無い・ほかの変更に結ばれているときは開かない。承認の直前に読み直して指紋が違えば承認せず、署名も記録も書かない。承認は `user:tui` と本人確認を通った `user:web` だけで、エージェントはできない。案を捨てるのは TUI だけ。GitHub には書かない。
根拠: 実装で書く (link-own-pr の design.md 4・5 章)

#### Scenario: 開いた後に push された
- **WHEN** `L` で画面を開いた後に、偽の GitHub の head の oid を変えてから `y` を押す
- **THEN** 承認されず「PR が画面を開いた後に変わりました」と出て、結び付きの署名も案の承認も書かれない

#### Scenario: 作者が自分でない
- **WHEN** 案の PR の作者を偽の GitHub で別の人にしてから `L` を押す
- **THEN** 画面は開かず「PR の作者があなたではありません」と出る

#### Scenario: DB で書き換えた案
- **WHEN** 案の `pr_number` を DB で別の PR に書き換えてから `L` を押す
- **THEN** 画面は開かず、結び付きは書かれない

#### Scenario: エージェントは承認できない
- **WHEN** 書き手 `agent:mcp:x` で `ApproveLink` を呼ぶ
- **THEN** 断られ、何も書かれない

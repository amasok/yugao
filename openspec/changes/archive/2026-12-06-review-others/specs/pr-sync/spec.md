## ADDED Requirements

### Requirement: 積んだ返信を取り込みで見分ける
yugao は、pending review に積んだ返信を `on_pending = 1` で記録し、GitHub のコメントとしてスレッドに足さず、`gh_awaiting` を変えない (MUST)。取り込みで、そのコメント (本文の分は記録したレビューの node id) が PENDING でない状態で見つかったら `on_pending = 0` にし、全部読めた取り込みで pending review も、そのコメントもなければ `on_pending = 2` にして表示だけ変え、送り直さない。積んだ返信のあるスレッドは `needs_agent` にしない。
根拠: 実装で書く (design-pending.md 5 章)

#### Scenario: GitHub で Submit された
- **WHEN** 積んだ返信のある PR で、偽の GitHub の pending review を提出して取り込む
- **THEN** その返信は `on_pending = 0` になり、スレッドに viewer のコメントとして写る。本文に積んだ会話の返事も `on_pending = 0` になる

#### Scenario: GitHub で消された
- **WHEN** 積んだ返信のある PR で、偽の GitHub の pending review を消して取り込む
- **THEN** その返信は `on_pending = 2` になり「GitHub の下書きのレビューから消えました」と出て、何も送られない

### Requirement: ほかの人の PR を取ってくるときにリポジトリのコマンドを動かさない
yugao は、ほかの人の PR の head と base を、リポジトリの外の一時の bare リポジトリで、登録の `owner/name` から作った URL に向けて fetch し、手元には `index-pack --strict` で object を入れて `refs/yugao/pr/<番号>/head` と `base` を名指しで書くだけにする (MUST)。チェックアウトせず、作業ツリー・index・ブランチ・HEAD に触らず、フックを動かさず、リポジトリの中の値が複数になる通信の設定・filter を使わない。受け取った oid が GitHub から読んだ値と違えば ref を書かない。コミットは 1,000、pack は 512 MiB、時間は 120 秒まで。
根拠: 実装で書く (design.md 2.3、design-theirs.md 2 章、ADR 0110)

#### Scenario: リポジトリの中のフックと設定
- **WHEN** 手元のリポジトリに post-checkout と reference-transaction のフック、`url.*.insteadOf`・`filter.x.smudge` を置いて PR を取ってくる
- **THEN** どのフックも filter も動かず (印のファイルができず)、作業ツリーと HEAD は変わらず、`refs/yugao/pr/<番号>/head` が GitHub の head を指す

#### Scenario: 読んでいる間に push された
- **WHEN** 受け取った head が、読んだ `headRefOid` と違い、読み直しでも違う
- **THEN** ref は書かれず「GitHub の PR が進みました」と出る

### Requirement: リポジトリの中の通信の設定は確かめたときだけ使う
yugao は、ほかの人の PR を取ってくるとき、リポジトリの中の値が 1 つの通信の設定を、TUI で利用者が始めたとき・`F` を押したときの 1 回ごとの確かめの画面で見せてから使い、確かめのない経路 (MCP・自動の取り込み) では一切使わず、そのときは取ってこない (MUST)。
根拠: 実装で書く (design-theirs.md 2 章の 3、ADR 0110)

#### Scenario: 自動の取り込みとリポジトリの中の sshCommand
- **WHEN** `.git/config` に `core.sshCommand` がある状態で、作者が push した `theirs` の変更を 5 分ごとの取り込みが見つける
- **THEN** そのコマンドは動かず、取ってこず、概要に「新しい push があります。F で取ってきます」と出る

### Requirement: ほかの人の PR の head が進んだら取ってきて当て直す
yugao は、`theirs` の変更の取り込みで GitHub の head が手元と違えば取ってきて、第 1 段階の位置の当て直しで `head_oid` を進め、ローカルのスレッドの `commit_oid` と `reviewed_oid` の oid を `refs/yugao/pr/<番号>/keep/<oid>` に 50 まで残す (MUST)。PR が閉じたら変更を閉じ、`refs/yugao/pr/<番号>/` の下を消す。
根拠: 実装で書く (design-theirs.md 2.1・2.2)

#### Scenario: force push のあと
- **WHEN** 作者が force push した PR を取り込む
- **THEN** ローカルのスレッドは新しい head に当て直され、前の head の差分は `keep` の ref で読める

### Requirement: 自分が立てたスレッドの返事を数える
yugao は、`theirs` の変更で、viewer が立てて開いている GitHub のスレッドのうち、最後のコメントが viewer でない人のものに、取り込みで `gh_awaiting = 1` を書く (MUST)。
根拠: 実装で書く (design-review.md 4.1)

#### Scenario: 作者が返信した
- **WHEN** viewer が立てたスレッドに作者が返信した PR を取り込む
- **THEN** そのスレッドは `gh_awaiting = 1` になり、概要に「返事あり 1」と出る

## ADDED Requirements

### Requirement: 開いたときの画面を指す
`yugao tui` は、引数 `<変更>` (リポジトリの中だけ)・`<owner/name>:<変更>`・`<owner/name>#<番号>` か、`--approvals` を 1 つだけ受ける (MUST)。ダッシュボードを開いて最初の読みが済んだら、指したものを、ダッシュボードの行の `enter` と同じ形で上に積み (`--approvals` はセクション 4 を選ぶ)、移動の履歴にダッシュボードの場所を残す。`#<番号>` は、その PR の変更が store に無ければ、ダッシュボードがすでに読んだ GitHub の一覧から探し、新しく問い合わせない。ほかの人の PR の head を取ってくるのは、今の確かめで人が `y` を押したときだけ。見つからないときは、ダッシュボードのまま、わけを下の帯に 1 行出す。形の誤りは端末を開く前に終了コード 2 で断る。`yugao` (コマンドなし) は引数を取らない。
根拠: Issue #197 (external-tools の design-tui.md 1 章)

#### Scenario: 変更を開いて戻る
- **WHEN** acme/api の中で `yugao tui add-limiter` を実行し、レビューの画面が開いたあとに `H` を押す
- **THEN** add-limiter の行にカーソルのあるダッシュボードに戻る

#### Scenario: ほかの人の PR
- **WHEN** リポジトリの外で `yugao tui acme/api#52` を実行し、#52 が alice の開いた PR で、yugao に変更が無い
- **THEN** 「head を取ってきます (チェックアウトしません)」の確かめが出て、`y` を押すまで何も取ってこず store に書かない

#### Scenario: 見つからない
- **WHEN** `yugao tui acme/api#9999` を実行し、その PR がダッシュボードの読みに無い
- **THEN** ダッシュボードが開き、下の帯に「acme/api#9999 が見つかりません」の 1 行が出て、GitHub への問い合わせは増えない

#### Scenario: 形の誤り
- **WHEN** `yugao tui 'acme/api#4x'`、`yugao tui --approvals add-limiter`、リポジトリの外の `yugao tui add-limiter` のどれかを実行する
- **THEN** TUI を開かず、わけを出して終了コード 2 で終わる

### Requirement: PR を指す文字列を写す
ダッシュボードの PR の行とレビューの画面で、`y` は `<owner/name>#<番号>` を、`Y` は `https://github.com/<owner>/<name>/pull/<番号>` を、端末のクリップボード (OSC 52) に写し、写した文字列を下の帯に出す (MUST)。文字列は登録の `owner/name` と PR の番号だけから yugao が組み、題・ブランチ名などの外から来た文字列を入れない。PR の無い行では「PR がありません」と出して何も写さない。入力欄と重なりが上にあるときは効かない。
根拠: Issue #197 (external-tools の design-tui.md 3 章)

#### Scenario: 写す
- **WHEN** ダッシュボードの acme/api #52 の行で `y` を押し、続けて `Y` を押す
- **THEN** 1 回目は `acme/api#52`、2 回目は `https://github.com/acme/api/pull/52` を写すエスケープだけを端末に書き、下の帯に写した文字列が出る

#### Scenario: PR の無い変更
- **WHEN** ローカルの変更のセクションの、PR を出す前の変更の行で `y` を押す
- **THEN** 「PR がありません」と出て、クリップボードのエスケープを書かない

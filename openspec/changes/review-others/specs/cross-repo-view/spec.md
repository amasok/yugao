## REMOVED Requirements

### Requirement: ほかの人の PR の行は表示だけ
**Reason**: 第 3 段階で、行の `enter` からほかの人の PR のレビューを始められるようにする。
**Migration**: 「ほかの人の PR の行からレビューを始める」に置き換える。

## ADDED Requirements

### Requirement: ほかの人の PR の行からレビューを始める
横断の画面は、ほかの人の PR の行の `enter` で、そのリポジトリの store にその PR の開いた `theirs` の変更があればリポジトリの画面に入って概要を開き、なければ「head を取ってきます (チェックアウトしません)」の確かめを出して `y` で変更を作って開く (MUST)。ブラウザで開くキーは置かず、PR の URL を開かない。手元に `theirs` の変更がある行には「レビュー中」と、自分が立てたスレッドの返事の数 (「返事あり n」) を、store を読むだけで出す。
根拠: 実装で書く (design-theirs.md 3.1、design-review.md 4.1)

#### Scenario: 初めての PR
- **WHEN** ほかの人の PR の行で `enter` を押し、`y` を押す
- **THEN** PR が取ってこられ、リポジトリの画面でその変更の概要が開く

#### Scenario: やめる
- **WHEN** ほかの人の PR の行で `enter` を押し、`esc` を押す
- **THEN** 何も取ってこられず、store も変わらず、ブラウザを開く口は呼ばれない

#### Scenario: レビュー中の PR
- **WHEN** 手元に `theirs` の変更があり、返事のあるスレッドが 2 つの PR の行を見る
- **THEN** 行に「レビュー中 返事あり 2」と出て、`enter` で確かめなしに概要が開く

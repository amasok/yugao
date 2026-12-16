## REMOVED Requirements

### Requirement: リポジトリを選ぶ画面 (画面 1)
**Reason**: ダッシュボード (`review-dashboard`) に置き換える。リポジトリを選ぶのは絞り込みの 1 つの欄にする (tui-redesign の design-dashboard.md 7 章)。
**Migration**: 行と数は絞り込みのリポジトリの欄へ、登録の操作は「リポジトリの管理」(`R`) へ移す。

### Requirement: PR と変更の画面 (画面 2)
**Reason**: ダッシュボードのセクション (レビュー待ち・自分の PR・ローカルの変更) に置き換える。
**Migration**: 段の行はセクションの行に、状態の行は行の印と `enter` の確かめに移す。

### Requirement: 概要から画面 2 に戻る
**Reason**: 概要はレビューの画面のタブになり、`esc` でダッシュボードに戻る。
**Migration**: 「レビューの画面のタブ」の `esc` と、移動の履歴 (`H`) で同じ所に戻る。

### Requirement: まとめの画面
**Reason**: ダッシュボードのセクションと絞り込み (`is:closed` を含む) で同じものを出せる (tui-redesign の決めること 3)。
**Migration**: 閉じた変更は `is:closed`、`O`・`N` はダッシュボードの行で扱う。

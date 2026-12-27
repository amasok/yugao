# タスク

- [ ] 1. `internal/tui`: 行を折る関数と、位置とキーを持つ部品を 1 つ作り、`Model` の一覧 (`render.go`・`tui.go`)、ダッシュボードとリポジトリの管理の一覧 (`dash.go`・`cross_render.go`・`cross_keys.go`) の 3 か所で使う
- [ ] 2. `help_screens_text.go` などの「一覧は折らずに切る」という説明を今の動きに直す
- [ ] 3. テスト: 折っても文が落ちない (全部の画面・日英・幅 40/80/120)、送るキー、端、`g` の続き、収まるとき、大きさが変わったとき
- [ ] 4. 文書 `docs/tui.md`・`docs/guide/start.md` と英語版

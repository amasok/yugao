# 動いている `yugao tui` に、別のプロセスから開く先を渡す (`tui-open`)

振る舞いを足す変更。Issue #217 に応える (案の 1〜6 は質問者と合意済み。2 は名前での名指しを足した形)。TUI の同じファイルを触るほかの作業 (#214〜#216・#218) のあとに取り込む。

## なぜ

- プロジェクトごとに、端末多重化ツールの tab で `yugao tui` を 1 つだけ開いたままにする使い方がある。別のランチャーで「この PR を見る」「この承認を確かめる」を押したとき、その tab の TUI の表示を切り替えたい。
- 今、開く先を選べるのは `yugao tui <owner/name>:<change>` で新しく起動するときだけ。`yugao web` には動いているものへ渡す口 (`yugao web open`、UNIX ソケット) があるが、TUI には無い。
- 端末にキーを打ち込んで動かす手は、入力欄が開いていると字がそこに入るので使えない。

## 何を変えるか

同じ求めの asagao (asagao#297、`asagao open`) と、呼ぶ側から見て同じになるようにそろえる (design.md 0 章)。

1. **ソケットの土台を切り出す**: `internal/webui` のフォルダの確かめ・リッスン・古いソケットの片付け・相手の uid・1 行の読み・`HomeMark` を、新しい小さなパッケージ `internal/localsock` に移し、web と TUI で共有する。web の振る舞いは変えない。
2. **TUI が待つ**: 横断の画面 (`tui.RunCross`) で動く `yugao tui` は、`$XDG_STATE_HOME/yugao/tui/` に `<pid>.sock` (名前があれば `n-<名前の鍵>.sock`) を作って待つ。`[ui] remote_open = false` で受けるのを切れる。
3. **`yugao tui --name <名前>`**: 名前は英数字・`-`・`_`・`.` の 64 字まで。同じ名前の TUI が動いていれば、起動を断る (終了コード 4)。
4. **`yugao tui open [--name <名前> | --to <pid>] [--approval] [--json] <target>`** と **`--list`**: `<target>` は `<owner/name>:<change>`・`<owner/name>#<番号>`。名指しが無ければ、名前の無い TUI のうち 1 つだけ → 開く先のリポジトリの中の TUI → 最後に操作したもの。ほかのリポジトリの中の TUI には渡さない。終了コードは 0 渡した・2 断られた・1 そのほか・3 受けられる TUI が無い。`--json` は asagao と同じ形に `scope` を足す。
5. **受けた TUI**: 書きかけ・操作の最中 (最後のキーから 2 秒)・エージェントから・遅れて届いた、などのときは移らずに届けるだけにし、下の行の右に印を出す。`ctrl+o` で移る (`ctrl+o` は「戻る」から外す。`H` は残る)。書きかけが閉じたら「移りますか (y/N)」と聞く。ほかのときはダッシュボードに戻って起動時の `yugao tui <target>` と同じに開く。移った直後 0.4 秒はキーを捨てる。`--approval` は承認の確認画面まで開くだけで、承認は人がする。確認画面が開いてから 1 秒は `y` を受けない。
6. **MCP の道具 `open_in_tui`** (質問者の追加): `target`・`approval`・`name`・`to_pid`。届けるだけで、人が `ctrl+o` で移る。答えは `--json` と同じ形で、届かないときも `delivered: false`。承認・書き込みをしない。
7. **文書**: `docs/tui.md`・`docs/cli.md`・`docs/mcp.md` と英語版。

## やらないこと

- ソケットから承認・outbox への書き込み・送り出しをすること (移った先を開くときの読み直しは、手で開くときと同じに走る)。ソケットができるのは「開く先を渡す」と「名前・範囲・最後のキーの時刻を答える」だけ。
- TUI を新しく起動すること。受けられる TUI が無ければ終了コード 3 で知らせ、起動するかは呼ぶ側が決める。
- tab や pane を前に出すこと (呼ぶ側がする)。tty を返すこと。
- リポジトリの中で起動した TUI のうち、横断の画面を作れずに 1 つのリポジトリの画面だけで動くもの (`tui.Run` の形) と、Windows で待つこと。
- `yugao web` の振る舞い・ソケットの形・終了コードを変えること。

## 影響

- 仕様: 新しい `tui-open`。`review-tui` の移動の履歴 (`ctrl+o` を戻るから外す)。`agent-interface` の道具の一覧 (change-refs の 27 に `open_in_tui` を足して 28) と、`open_in_tui` の要件。
- コード: 新しい `internal/localsock`・`internal/tuiopen`。`internal/webui` (土台を移すだけ)・`internal/tui` (受け口・保留・形の検査の移し)・`cmd/yugao` (`tui --name`・`tui open`)・`internal/wire` (待つフォルダと名前のロック)・`internal/mcpserver` (`open_in_tui`)・`internal/settings` (`[ui] remote_open`)・`internal/archtest/rules_test.go` (新しいパッケージの層)。
- store・マイグレーション・GitHub への問い合わせは変わらない。

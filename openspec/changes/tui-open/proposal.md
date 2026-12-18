# 動いている `yugao tui` に、別のプロセスから開く先を渡す (`tui-open`)

振る舞いを足す変更。Issue #217 に応える (案の 1〜6 は質問者と合意済み。2 は名前での名指しを足した形)。TUI の同じファイルを触るほかの作業 (#214〜#216・#218) のあとに取り込む。

## なぜ

- プロジェクトごとに、端末多重化ツールの tab で `yugao tui` を 1 つだけ開いたままにする使い方がある。別のランチャーで「この PR を見る」「この承認を確かめる」を押したとき、その tab の TUI の表示を切り替えたい。
- 今、開く先を選べるのは `yugao tui <owner/name>:<change>` で新しく起動するときだけ。`yugao web` には動いているものへ渡す口 (`yugao web open`、UNIX ソケット) があるが、TUI には無い。
- 端末にキーを打ち込んで動かす手は、入力欄が開いていると字がそこに入るので使えない。

## 何を変えるか

1. **ソケットの土台を切り出す**: `internal/webui` のフォルダの確かめ・リッスン・古いソケットの片付け・相手の uid・1 行の読み・`HomeMark` を、新しい小さなパッケージ `internal/localsock` に移し、web と TUI で共有する。web の振る舞いは変えない。
2. **TUI が待つ**: 横断の画面 (`tui.RunCross`) で動く `yugao tui` は (リポジトリの外でも中でも)、`yugao web` と同じフォルダに `tui-<pid>.sock` (0600) を作って待つ。
3. **`yugao tui --name <名前>`**: 起動のときに名前を付けられる。名前は英数字・`-`・`_`・`.` の 64 字まで (asagao と同じ)。同じ名前の TUI が動いていれば、起動を断る (終了コード 4、asagao と同じ)。
4. **`yugao tui open [--name <名前>] [--approval] [--json] <target>`**: `<target>` は `<owner/name>:<change>`・`<owner/name>#<番号>`。名指しがあればその名前の TUI へ、無ければ名前の無い TUI のうち「開く先のリポジトリの中の TUI → リポジトリの外の TUI → 同じなら最後にキーが押されたもの」へ渡して、すぐ終わる。終了コードは 0 渡した・2 断られた・1 そのほか・3 受けられる TUI が無い (`not_running`)。`--json` は `{"v":1,"pid":…,"name":…,"scope":…,"state":"opened"|"held"}`。
5. **受けた TUI**: 書きかけが無ければダッシュボードに戻って、起動時の `yugao tui <target>` と同じに開く (`H` でダッシュボードに戻れる)。書きかけがあれば移らず「開く先が届いた: <target>」を出し、最後の 1 つを持って、閉じたら「<target> へ移りますか (y/N)」と聞く。断っても、印が残り `ctrl+g` で移れる。ソケットで画面が替わったあと 1 秒はキーを受けない。`--approval` は承認の確認画面まで開くだけで、承認は人がする。確認画面が開いてから 1 秒は `y` を受けない。
6. **MCP の道具 `open_in_tui`** (質問者の追加): `name` (要る)・`target`・`approval`。名前の TUI に届けるだけで、TUI は書きかけが無くても表示を移さず、下の行に印を出して人が `ctrl+g` で移る。名前の TUI が無ければ `not_running` (答えの形は asagao の `open_in_tui` と同じ)。承認・書き込みをしない。
7. **文書**: `docs/tui.md`・`docs/cli.md`・`docs/mcp.md` と英語版。

## やらないこと

- ソケットから承認・書き込み・送り出しをすること。ソケットができるのは「開く先を渡す」と「名前・範囲・最後のキーの時刻を答える」だけ。
- TUI を新しく起動すること。受けられる TUI が無ければ終了コード 3 で知らせ、起動するかは呼ぶ側が決める。
- tab や pane を前に出すこと (呼ぶ側がする)。tty を返すこと。
- pid での名指し。
- リポジトリの中で起動した TUI のうち、横断の画面を作れずに 1 つのリポジトリの画面だけで動くもの (`tui.Run` の形) と、Windows で待つこと。
- `yugao web` の振る舞い・ソケットの形・終了コードを変えること。

## 影響

- 仕様: 新しい `tui-open`。`agent-interface` の道具の一覧 (change-refs の 27 に `open_in_tui` を足して 28) と、`open_in_tui` の要件。
- コード: 新しい `internal/localsock`・`internal/tuiopen`。`internal/webui` (土台を移すだけ)・`internal/tui` (受け口・保留・形の検査の移し)・`cmd/yugao` (`tui --name`・`tui open`)・`internal/wire` (待つフォルダと名前のロック)・`internal/mcpserver` (`open_in_tui`)・`internal/archtest/rules_test.go` (新しいパッケージの層)。
- store・マイグレーション・GitHub への問い合わせは変わらない。

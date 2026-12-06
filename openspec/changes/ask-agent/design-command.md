# 設計 (段 1・段 2): コマンドと共有フォルダでの受け渡し (Issue #35)

design.md の 4・5 章。asagao の設計の `design-command.md`・`design-folder.md` と同じ決まりにし、ここには yugao で写すときの形と違いを書く。実装は asagao の `internal/agentask` と `internal/privfile` の `Dir` を写し、import の道と名前だけを yugao に替える。

## 4. コマンドでの受け渡し (段 1)

新しいアダプター `internal/agentask` (unix だけ。ほかの OS では「この OS では使えません」)。

```go
type Asker interface {
    Ask(ctx context.Context, text string) (Answer, error)
}
type Answer struct {
    Text      string // UTF-8 を直し termsafe を通したもの
    Truncated bool   // 64 KiB で切った
    Took      time.Duration
}
func NewCommand(argv []string, timeout time.Duration) Asker
func NewFolder(open func() (*privfile.Dir, error), timeout time.Duration) Asker // 5 章
```

### 起動

- `exec.Command(argv[0], argv[1:]...)`。シェルを通さない。まとめた文章は標準入力にだけ渡し、引数・環境変数・ファイル名には入れない (ほかの人の PR の文章で引数を足したり、シェルの記号を効かせたりできない)。
- `argv[0]` は `exec.LookPath` で探す。見つからなければ「`claude` が見つかりません」。
- 作業フォルダは質問ごとの空の一時フォルダ (0700、終わったら消す)。リポジトリの中で動かさない: ホストの `claude -p` が、リポジトリの `.claude/settings.json`・`.mcp.json`・`CLAUDE.md` (ほかの人の PR では、その人が書けるファイル) を読まないため。リポジトリの中身は渡さない (材料はまとめた文章だけ)。
- `SysProcAttr{Setsid: true}`: 新しいセッションとプロセスグループ。子は TUI の端末を持たない (`/dev/tty` を開けない) ので、画面を壊したりキーを読んだりしない。標準入出力は管。

### 環境変数

yugao の環境を写し、次を外す:

- 名前が `YUGAO_`・`ASAGAO_`・`ASANA_`・`OP_` で始まるもの (yugao 自身の設定、兄弟のツールのトークン、1Password CLI のセッションとサービスアカウントのトークン)。asagao の並びに `YUGAO_` を足しただけ。
- `GH_TOKEN`・`GITHUB_TOKEN`・`GH_ENTERPRISE_TOKEN`・`GITHUB_ENTERPRISE_TOKEN`。

`PATH`・`HOME`・`LANG` などはそのまま。yugao は GitHub のトークンを `gh auth token` から借りてプロセスの中にだけ持ち、環境変数に置かないので、子には渡らない。

**限界** (docs/agents.md に書く): ホストで動くエージェントは利用者と同じ権限で、道具を持てば `gh auth token` を動かしたり `.git/yugao/yugao.db` を書いたりできる。yugao は渡さないだけで、取りにいくのを止められない。そこで設定の例は `--tools ""` (道具なし) と `--strict-mcp-config` (利用者の設定にある yugao の MCP サーバーを読ませない) を、ホストにも sbx にも付ける。sandbox の中ならトークンはないが、sandbox は `.git/yugao` を書け、作業フォルダの `.mcp.json` で yugao の MCP を持ちうるので、道具を持たせると外部の人の PR の指示で store を書き換えられる (GitHub には届かない)。`SSH_AUTH_SOCK`・`GIT_ASKPASS` などは子に渡る (sbx や claude のログインに要ることがあるので外さない)。道具を持たせる設定では、git で push できてしまう。これも docs に書く。それでも GitHub に届くのは、署名した承認 (`approvalkey`) を通ったものだけ。

### 時間と大きさ・止め方と後始末

asagao の design-command.md のまま:

- 時間の上限は `timeout`。超えたら「N 分で答えが返りませんでした」。
- 標準出力は上限付きの writer で受け、64 KiB を超えたらグループを止めて、読んだところまでを (文字の途中で切らずに) 答えにして `Truncated`。標準エラーは最後の 4 KiB を持ち、失敗のときに termsafe を通して最後の 20 行までを出す。
- 終わりの状態が 0 でなければ失敗。sbx の 125・127 は意味を添える。0 で空なら「答えが空でした」。
- 答えは不正な UTF-8 を置き換えてから `termsafe.String`。改行とタブは残す。
- 止めるのは、時間の上限・大きさの上限・利用者 (TUI の esc)・yugao の終わり (TUI を閉じる)。どれも `context` で伝える。プロセスグループ全体に SIGTERM、3 秒後に SIGKILL。`cmd.WaitDelay` は 3 秒。正しく終わったときもグループに SIGKILL を送って孫を片付ける。
- `Ask` はグループが止まって `Wait` が戻るまで (共有フォルダなら質問のファイルを消すまで) 戻らない。TUI は最大 5 秒待ってから終わる。yugao が落ちたときは子が残りうる (docs に書く)。
- 標準入力への書き込みは別の goroutine で、EPIPE は無視する。
- sbx の場合、止まるのはホストの `sbx exec`。sandbox の中の `claude` が続いても、答えは捨てるだけ。

### 層 (archtest)

- `internal/archtest/rules_test.go` の `layers` に `"internal/agentask": layerAdapter`、`"internal/privfile": layerAdapter` (段 2)。`entryAdapters` に `internal/agentask` だけを足す (TUI が `Asker` を持つため。CLI と MCP は使わない)。`os/exec` を使うのは agentask の中だけで、入り口の `entryForbidden` はそのまま。
- `adapterImports` に `"internal/agentask": {"internal/privfile"}` (段 2)。
- agentask は store・github・gitrepo を import しない。材料を読むのは app (`AskText`) で、agentask は文字列を受けて文字列を返すだけ。

## 5. 共有フォルダでの受け渡し (段 2)

外から sandbox の中のコマンドを動かせない環境のための予備。asagao の design-folder.md と同じ決まり:

- **フォルダの検査** (質問のたびに): `privfile.OpenDir(dir, xdg.OwnDirs())`。あるフォルダ、`/`・ホーム・その上でない、yugao の設定・データ・キャッシュのフォルダでない、持ち主が自分でほかの人が書けない、実パスに `.` で始まるフォルダがない・`~/Library` でない、中に `.git` がない (リポジトリの中を受け渡しに使わない)。読み書きは開いたフォルダの `os.Root` の中だけ。断る文の呼び名は `[agent] exchange_dir`。
- **ファイル**: 質問ごとの `id` (128 bit、32 桁の 16 進)。yugao が `ask-<id>.question.md` (まとめた文章そのもの、0600、一時ファイル `.yugao-tmp-*` から付け替え、名前があれば断る) を書き、受け手が `ask-<id>.answer.md` を付け替えで置く。名前の決まり `^ask-[0-9a-f]{32}\.(question|answer)\.md$` に合わない名前は読まず、消さない。asagao と同じ名前なので、受け手のスクリプトは asagao と同じものが使える (ただしフォルダは分ける。docs に書く)。
- **答えの見つけ方**: 500 ミリ秒ごとに `Root.Lstat`。ふつうのファイルで、大きさが 0 でなく、大きさと更新時刻が 2 秒続けて同じときだけ読む。`O_RDONLY|O_NONBLOCK` で開いて `fstat`・直前の `Lstat` と `os.SameFile`・同じ大きさを確かめる。シンボリックリンク・FIFO は「答えのファイルがふつうのファイルではありません」で断る。64 KiB + 1 バイトまで読み、超えていれば `Truncated`。
- **後始末**: 読んだら両方を消す。時間切れ・止めたときは質問を消す。質問を書く前に、名前の決まりに合う 1 時間より古いものと 10 分より古い `.yugao-tmp-*` を消す。名前の決まりに合うファイルが 100 個以上なら書かずに断る。
- **前提** (docs に書く): sandbox の中からの書き込みが、ホストで自分の持ち物になること。

### `internal/privfile` を写す範囲

yugao には `privfile` がない。asagao の `internal/privfile/dir.go` から、受け渡しに要る `Dir`・`OpenDir` (`OpenDirAs` の呼び名を渡す形だけ)・`Create`・`ReadFile`・`Lstat`・`Remove`・`Sweep`・`Path` と `owner_unix.go`・`owner_other.go` を写す。`--out-dir` 用の `Write`・`ValidName`・`countJSON` は写さない (yugao に使い手がない)。新しいパッケージなので `testguard` を入れる。

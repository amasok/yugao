# 設計: rex (`agent-nudge` の段 3)

`internal/rex` が `AgentPanes` (design.md 5 章) を満たす 2 つ目の実装になる。決め方・確かめ・画面は herdr と同じで、ここには違いだけを書く。プログラムの動かし方の決まりも design.md 5 章と同じ。

| herdr | rex |
|---|---|
| workspace・タブ・画面 | session・window・block |
| `HERDR_ENV`・`HERDR_PANE_ID` | `REX_BLOCK`。タブを動かしても変わらないので、使い回しの確かめは要らない。今の一覧に無ければ「外」とする |
| ソケットの場所 | `rex whoami --json` の `endpoint` と `instance_id`。`instance_id` が違えば別のサーバーとして選び直してもらう |
| 画面の番号と `terminal_id` | block の完全な ID (`block:` と UUID)。短い ID や名前は、別のものに当たりうるので渡さない |
| `foreground_cwd`・`cwd` | `process` の `foreground.cwd`・`child.cwd` (読めなければ無い。扱いは design-agents.md 1 章と同じ) |

動かすのは次だけ。どれにも `--autostart=false` を付ける (無いサーバーを起動しないため)。

| すること | コマンド |
|---|---|
| サーバー | `rex whoami --json` |
| session の一覧 | `rex ls --json` |
| 並び (window と block) | `rex session inspect <session> --json` |
| 前面のプログラム | `rex block call -b <block> process` |
| 状態 | `rex block call -b <block> program_status` |
| 貼る・貼って Enter | `rex block call -b <block> input '{"parts":[{"paste":"…"}]}'`。送るときは `{"key":"enter"}` を続ける |

- **`-b` を必ず付ける。** 省くと、`REX_BLOCK` か、人が開いている画面に送られる。
- `rex send` と `rex send-key` の 2 回に分けず、`input` 1 回にする。2 回だと、あいだにほかの入力が挟まりうるため。
- 話すのは手元の UNIX ソケットのサーバーだけ。`endpoint` がそうでなければ (`REX_SERVER` がほかの機械を指すなど) 貼らずにわけを出す。`host_id` がサーバーと違う block も出さない (フォルダの場所を比べられないため)。
- 前面のプログラムを読むのは 1 回に 100 個まで。同じ window、同じ session の順に読み、決まれば残りは読まない。

**エージェントの見分け**: rex にはエージェントの一覧が無い。`process` の `foreground` の `argv0`・`name`・`script` の終わりの名前が、知っている名前 (`claude`・`codex`) のときだけエージェントとする。ほかは「エージェントと分からない画面」。前面が `child` と同じか、あいだに `login` しか無ければ、シェルがいるものとして貼らない。「替わった」は `foreground` の `pid` と名前で見る。

**状態**: `program_status` は、プログラムが自分で申告した状態 (OSC 7501) を返す。

| 申告 | 扱い |
|---|---|
| `blocked` が 1 つでもある | `blocked` |
| `working` が 1 つでもある | `working` |
| `idle`・`done` だけ | 同じ名前 |
| 申告が無い・`error`・知らない値 | `unknown` |
| 申告した `owner` の `pid`・名前が、今の前面のプログラムと違う | その申告は数えない (前のプログラムの残り) |

**Claude Code と Codex がこの申告をするかは、まだ分からない。** しなければいつも `unknown` で、自動では貼られず、毎回 `gn` → `y` になり、Enter も押さない。画面の中身を読んで状態を推しはかることはしない。

**人がいる画面**: つないでいる client がいて、その session の `active_window_id` の `focused_block_id` であるもの。

## 確認済みのことと、まだのこと

確認済み (rex 1.0.1、macOS。読むだけ): 上のコマンドのうち、貼るもの以外の答えの形。`REX_BLOCK` を省いたときの送り先・`input` の形は、公開の文書と `--help` による。

段 3 の初めに、使い捨ての session で確かめ、違えばこの設計を直してから進む:

- Claude Code・Codex が OSC 7501 を申告するか。確認待ちのときに `blocked` になるか。
- `foreground` の名前で Claude Code・Codex を見分けられるか。
- `input` の `paste` と `enter` が、2 つの入力欄に 1 行で入り、送られるか。確認の画面で答えになるか (なれば design.md 4.3 の終わりと同じに直す)。
- `instance_id` が、サーバーを起動し直すと変わるか。
- `REX_BLOCK` が `yugao mcp` まで届くか (design-agents.md 1.3 の印)。

テスト: 偽の `rex` で、上の 3 つの表の全部、`-b` と `--autostart=false` が必ず付くこと、完全でない ID・ほかの機械のサーバーでは何も送らないこと、文がそのまま届くこと。`testguard` で `REX_` の環境変数を外す。

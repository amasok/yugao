# 設計: rex (`agent-nudge` の段 3)

`internal/rex` が `AgentPanes` (design.md 5 章) を満たす 2 つ目の実装になる。決め方・確かめ・画面は herdr と同じで、ここには違いだけを書く。プログラムの動かし方の決まりも design.md 5 章と同じ。

| herdr | rex |
|---|---|
| workspace・タブ・画面 | session・window・block |
| `HERDR_ENV`・`HERDR_PANE_ID` | `REX_BLOCK`。タブを動かしても変わらないので、使い回しの確かめは要らない。今の一覧に無ければ「外」とする |
| ソケットの場所 | `rex whoami --json` の `endpoint` と `instance_id`。`instance_id` が違えば別のサーバーとして選び直してもらう |
| 一覧の「サーバー」 | ソケットの場所と `instance_id` を `#` でつないだもの。覚える相手にもこれを残すので、起動し直したサーバーでは選び直しになる。見張りの記録 (design-agents.md 1.3) のソケットは、`REX_SERVER` の場所だけ |
| 画面の番号と `terminal_id` | block の完全な ID (`block:` と UUID)。短い ID や名前は、別のものに当たりうるので渡さない |
| `foreground_cwd`・`cwd` | `process` の `foreground.cwd`・`child.cwd` (読めなければ無い。扱いは design-agents.md 1 章と同じ) |

動かすのは次の 8 つだけ。どれにも `--autostart=false` (無いサーバーを起動しないため) と、決まったサーバーの `--server=unix://…` を付ける (付けないと、`REX_SERVER` のサーバーが答えないときに rex が既定のサーバーへ替えるため)。

| すること | コマンド |
|---|---|
| サーバー | `rex whoami --json` |
| session の一覧 | `rex ls --json` |
| 並び (window と block) | `rex session inspect <session> --json` |
| 前面のプログラム | `rex block call -b <block> process` |
| 状態 | `rex block call -b <block> program_status` |
| 題 (選ぶ窓のときだけ) | `rex block call -b <block> title` |
| 貼る | `rex api call -s <block> block.event '{"block_id":"<block>","event":{"type":"paste","payload":{"text":"…"}}}'` |
| 貼って Enter | `rex block call -b <block> input '{"parts":[{"paste":"…"},{"key":"enter"}]}'` |

- **貼るコマンドの直前に、`whoami`・`process`・`program_status` をもう一度読む。** rex には `agent prompt` のような断りが無いため。サーバーが替わった・シェルがいる・プログラムが終わった・確認待ちなら貼らない。Enter まで押すのは、エージェントと分かり、状態も分かるときだけ。
- 失敗は終了コードで見分ける (3 = 無い、4 = サーバーが無い)。貼るコマンドが 3 のほかの失敗で終わったら、貼れたか分からないものとする (`input` が無いときを除く)。
- 読めない session や画面が 1 つあっても、残りで続ける。全部ではない一覧とするので、自動では決めず、人が選んだ相手にだけ貼れる。
- **`-b` を必ず付ける。** 省くと、`REX_BLOCK` か、人が開いている画面に送られる。
- 貼って Enter は、2 回に分けず `input` 1 回にする。2 回だと、あいだにほかの入力が挟まりうるため。`input` は新しい rex だけにあり、1.0.1 には無い。無ければ何も貼らず、「rex を新しくするか、notify を "paste" に」と出す。
- 話すのは手元の UNIX ソケットのサーバーだけ。`endpoint` がそうでなければ (`REX_SERVER` がほかの機械を指すなど) 貼らずにわけを出す。`host_id` がサーバーと違う block も出さない (フォルダの場所を比べられないため)。
- 前面のプログラムを読むのは 1 回に 100 個まで。100 を超えたら、同じ window、同じ session の順に 100 個を読み、全部ではない一覧とする (自動では決めない)。

**エージェントの見分け**: rex にはエージェントの一覧が無い。`process` の `foreground` の `argv0`・`name`・`script` の終わりの名前が、知っている名前 (`claude`・`codex`) のときだけエージェントとする。ほかは「エージェントと分からない画面」。名前の終わりの `.exe` と頭の `-` は外して比べる。エージェントでないものは、前面が `child` と同じか、あいだに `login` しか無いか、知っているシェルの名前なら、シェルがいるものとして貼らない (`rex run -- claude` のように画面の初めのプログラムがエージェントのときは、エージェントとする)。「替わった」は `foreground` の `pid` で見る (名前は見ない)。貼るコマンドの直前の読み直しは、シェル・終わり・確認待ちだけを見て、選んだときと同じ `pid` かは見ない (herdr と同じ)。

**状態**: `program_status` は、プログラムが自分で申告した状態 (OSC 7501) を返す。

| 申告 | 扱い |
|---|---|
| `blocked` が 1 つでもある | `blocked` |
| `working` が 1 つでもある | `working` |
| `idle`・`done` だけ | 同じ名前 |
| 申告が無い・`error`・知らない値が 1 つでもある (上の 2 つが無いとき) | `unknown` |
| 申告した `owner` の `pid`・名前が、今の前面のプログラムと違う | その申告は数えない (前のプログラムの残り)。`blocked` だけは、`owner` が無いか `pid` が同じなら、名前が違っても数える |

Claude Code はこの申告をする (下の結果)。Codex は確かめられていない。申告しないエージェントはいつも `unknown` で、自動では貼られず、毎回 `gn` → `y` になり、Enter も押さない。画面の中身を読んで状態を推しはかることはしない。

**人がいる画面**: `rex` のコマンド (`kind` が `cli`) のほかに client がいて、その session の `active_window_id` の `focused_block_id` であるもの。

## 確かめた結果

名前を付けた使い捨ての session で確かめた (rex 1.0.1、Claude Code 2.1.358、Codex 0.169.0、macOS、2026-12-26)。

| 確かめたこと | 結果 |
|---|---|
| Claude Code の申告 | する。入力待ちは `idle`、作業中は `working`、フォルダを信用するかの確認は `blocked` (`permission`)、質問は `blocked` (`question`)。`owner` は前面のプログラムと同じ |
| Codex の申告 | **未確認。**起動しても何も描かず、申告も無かった (herdr のときと同じ) |
| 名前での見分け | Claude Code は `argv0` が `claude`、`name` が `claude.exe`。Codex は `argv0`・`name` とも `codex`。node のスクリプトは `script` に場所が出る |
| 前面の `pid` | 前面のプロセスの組の番号と同じ |
| `input` | 1.0.1 には無い (`has no method "input"`)。公開の文書にはある。**Enter まで押す動きは、本物では未確認** |
| `block.event` の `paste` | 中のプログラムが頼んでいれば、貼り付けの印 (bracketed paste) が付いて届く。頼んでいなければ文字のまま。Claude Code の入力欄に日本語の 1 行で入り、送られない |
| 質問の画面に貼る | `1`・`2`・`n`・`y` を含む文でも、選択肢の答えにならず、自由に書く欄に入った |
| 許可・信用の確認の画面に貼る | **未確認** (答えになるおそれがあるので貼っていない)。`blocked` と出るので、貼らない |
| `instance_id` がサーバーの起動し直しで変わるか | **未確認** (使っているサーバーは止めない)。変わらなくても、前面の `pid` の違いで選び直しになる |
| `REX_BLOCK`・`REX_SERVER` | Claude Code が起こす MCP サーバーまで届く |
| 時間 | 1 回 30〜45 ミリ秒 |

テスト: 偽の `rex` で、上の 3 つの表の全部、`-b` (`-s`) と `--autostart=false`・`--server` が必ず付くこと、完全でない ID・ほかの機械のサーバーでは何も送らないこと、文がそのまま届くこと。`testguard` で `REX_` の環境変数を外す。

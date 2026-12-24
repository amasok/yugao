# 設計: つなぎと安全 (`chrome-ask`)

design.md の続き。

## 1. 形

```
github.com のタブ                拡張 (kenmfoaljighnhompkombfdpdehhbcfl)        手元
 where.js・github.js ──文──▶ worker.js ──connectNative──▶ yugao chrome host ──▶ store・git
 枠 (iframe) / パネル ──文──▶    (1 本)   ◀── 答え・changed ──  (Chrome の子プロセス)
```

- Native Messaging は、Chrome が決まった実行ファイルを起こして標準入出力でつなぐしくみ。ポートもソケットも開けない。
- 拡張の id は `manifest.json` の `key` (公開鍵) で 1 つに決まる。鍵の組は設計のときに作り、秘密鍵は捨てた (フォルダから読み込む拡張には要らない)。id は Go の定数にし、`key` から計算したものと同じことをテストで固定する。ストアに出すときは id が変わる見込みで、そのときに決め直す。

```
key: MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAu9DGXTx5VOKwG7bNPW4p8fBlyGPzfLWzAip0pF6KWvAvNV5kPJqiIin4suexbB459GN//7J5HBo0XikLzaQEKeJ1mwgeSuXKjgJvqszij5RDW2rmrOlKmgPb2KSwUm7yAFp2wcUoaJbqh1q6ljSED4CmPco0vtDWYAvtMtbhcSG/WFakHExBKR8CQL4EJMduQUb203YNgobxOt7Z/S8xzAAXC6BF4fF+ulfBA0WOVuGn/paGNVNBI0e5T7DoLevNojome7xEXAxhCXvM+U2ybsr1EMmejeH0wogGRNY5ZsOjcJTpxCDQF5nD0kMI45iuOMydVabnTStoLBem1IXfLwIDAQAB
```

権限とそのわけ:

| 権限 | わけ |
|---|---|
| `nativeMessaging` | 受け口につなぐ |
| `storage` | 書きかけ・畳んだ状態 (`session`) と表示の設定 (`local`)。`local` は `setAccessLevel` で拡張の画面と働き手だけに絞る (`session` は初めからそう) |
| `sidePanel` | GitHub の HTML を読めないときの保険の画面。ページの中身を読む力は増えない |

`commands` (ショートカット) は権限ではない。`tabs`・`scripting`・`host_permissions` は取らず、今の PR は `where.js` の知らせから知る。スクリプトを読み込むページは `https://github.com/*` だけ。`incognito` は `not_allowed`。

## 2. 命令

1 通は「4 バイトの長さ + JSON」。命令は次の 8 つだけで、知らない命令・知らない欄・形の違う値は断る。

| 命令 | 入力 | 返すもの | 書くか・git |
|---|---|---|---|
| `hello` | 拡張の版 | yugao の版・合うか | — |
| `talks` | `repo`・`pr` | PR の様子 (design.md 2.2 の種類)・見張り・手元の差分の `base_oid`・`head_oid` (変わると `changed` が届き、合わなかった行を比べ直す)・会話の一覧 (id・`hash`・側・行・手元のパス・状態・返事待ち・最後の答えの id・初めの 1 行・`local`) | 読むだけの store |
| `check` | `repo`・`pr`・位置 (20 個まで) | 位置ごとに、手元のパス・`head_oid` か断りの種類 | git の差分を読む |
| `read` | `repo`・`pr`・スレッド (空は変更全体)・`after` | 発言とローカルのコメント・`more` | 読むだけの store |
| `ask` | `repo`・`pr`・位置・`head_oid`・本文・送信の印 | スレッドと発言の id | 書く (`StartThread`)・差分を読む |
| `say` | `repo`・`pr`・スレッド (空は変更全体)・本文・送信の印 | 発言の id | 書く (`Say`) |
| `sent` | `repo`・`pr`・送信の印 | スレッドと発言の id か「無い」 (design.md 2.5) | 読むだけの store |
| `watch` | PR の一覧 (8 つまで。前の一覧を置き換える) | 変わるたびに `changed` | 読むだけの store |

- `say`・`read` は、スレッドが `pr` の変更のものかを確かめる。
- `local` は、手元の会話のスレッド (自分の変更のものか、質問だけのもの) の印。花を押したとき、同じ行の `local` の会話があれば続きにし、GitHub のスレッドや行の下書きしか無ければ新しいスレッドを始める (design.md 3.1)。
- パスは、リポジトリの中のファイルのパスだけを返す。リポジトリの場所・worktree・ほかの登録の名前は返さず、失敗は決まった種類で返す (エラーの文をそのまま返さない)。
- 返す文字列は `readmodel` の型 (termsafe を通ったもの) から作る。

### 上限

| もの | 上限 | 超えたとき |
|---|---|---|
| 受ける 1 通 | 128 KiB | 読まずに終わる (長さを信じて場所を取らない) |
| 返す 1 通 | 900 KiB (Chrome の上限は 1 MB) | `more` で分ける |
| 本文 | 16 KiB の UTF-8、空は断る | 欄の下に出し、文は残す |
| 書き込み (`ask`・`say`) | 1 分に 10 回、1 時間に 120 回 (state のファイルで、受け口をまたいで数える) | 「少し待ってから送ってください」 |
| `check` | 同時に 1 つ、1 分に 60 回。差分の上限は今の 16 MiB・20 万行 | 断る |
| 開く store | 8 つ | いちばん前に使ったものを閉じる |

## 3. 受け口 `yugao chrome host`

- Chrome は 1 つ目の引数に呼んだ拡張の origin を渡す。`chrome-extension://<決めた id>/` でなければ何も読まずに終わる。標準入力が閉じたら終わる。標準出力には長さを付けた JSON だけを書き、ほかは標準エラーに出す。人が打つ命令ではないので、`--help` の一覧には出さない。
- リポジトリは登録 (`repos.toml`) を `owner/name` で引いたものだけ。ページから来た文字列をパスにしない。`[mcp] repos` (agent に許す範囲) とは関係なく、人の登録の全部が対象。
- store は、ある物だけを開く (作らない・マイグレーションしない)。古い版は「TUI で開いて移してください」、新しい版は「拡張を読み直してください」。開いている間に TUI が新しい版へ移すことがあるので、書く前と `data_version` が変わったときにも版を確かめ、違えば閉じて同じ文を返す。
- `talks`・`read`・`watch` は読むだけで開き、git を動かさない。`check`・`ask`・`say` は今の `[mcp] repos` と同じ確かめ (共通ディレクトリ・worktree・ADR 0118 の設定の写し) で開く。bare の形は、その確かめで worktree を選べたときだけ。
- 承認の鍵を読み込まない。GitHub のクライアントは作らない (`gh auth token` を呼ばない)。`[agent]` のコマンドも動かさない。`archtest` で `internal/chromehost` から `internal/github`・`internal/agentask` を使えないようにする。
- 働き手は、GitHub の PR のタブかパネルがある間だけつなぐ。切れたら 1 秒・5 秒・30 秒と間をあけてつなぎ直し、5 回で止めて「つながりません」にする (人が `もう一度確かめる` を押せばまた始める)。

## 4. `yugao chrome install` と `uninstall`

```
$ yugao chrome install
Chrome から、次の yugao と git を動かせるようにします:
  yugao     /opt/homebrew/bin/yugao
  git       /opt/homebrew/bin/git   (グループが書き込めるフォルダにあります)
  設定      XDG_CONFIG_HOME=…  (端末で決めてあるものだけ)
続けますか (y/N) y
置きました:
  拡張      <データのフォルダ>/yugao/chrome/extension
  つなぎ    <Chrome の設定>/NativeMessagingHosts/io.github.amasok.yugao.json
あと 1 回だけ、Chrome で:
  1. chrome://extensions を開き、「デベロッパー モード」を入れる
  2. 「パッケージ化されていない拡張機能を読み込む」で、上の拡張のフォルダを選ぶ
  3. 開いている GitHub のページを読み込み直す
```

| 置くもの | 中身 |
|---|---|
| `extension/` | 埋め込んだ拡張。やり直すと入れ替える (別の名前で書いてから名前を変える) |
| `host` (0700) | 小さな sh。決めた環境で `exec <yugao の絶対パス> chrome host "$@"` |
| つなぎの JSON (0600) | `path` は `host`、`allowed_origins` は決めた id 1 つだけ |

- **環境**: 画面から起こした Chrome は、端末の `XDG_*` と `PATH` を持たない。`install` は、そのとき決まっている `XDG_CONFIG_HOME`・`XDG_DATA_HOME`・`XDG_STATE_HOME`・`XDG_CACHE_HOME` (絶対パスのものだけ) と、見つけた `git` のフォルダ (`PATH`) を `host` に書く。書くのはこの 5 つだけ (トークンなどを写さない)。値は単引用符で囲み、改行と制御文字を含むものは断る。
- **yugao のパス**: `PATH` で見つかる `yugao` が今動いているものと同じファイルなら、そのパス (更新で変わらないリンク)。違えば今動いている実行ファイル。一時のフォルダにあるもの (`go run`) は断る。
- **場所の確かめ** (シンボリックリンクは、たどった先と途中の両方を見る)。sandbox の agent などが書き換えられる物を、ホストの Chrome に動かさせないため:

| 対象 | 断る | 見せるだけ |
|---|---|---|
| `yugao`・`git` の実行ファイルと、それぞれのあるフォルダ | 持ち主が自分でも root でもない・だれでも書ける (0o002)・登録したリポジトリの中 | グループが書ける (0o020。Homebrew の `/opt/homebrew/bin` はふつうこの形) |
| yugao が置く先 (データのフォルダの `yugao/chrome`・`NativeMessagingHosts`) と、置いた物 | 持ち主が自分でない・グループかだれでも書ける (0o022)・登録したリポジトリの中・置く先そのものがリンク | — |

- 同じ名前のつなぎの JSON が yugao の書いた形でなければ、上書きせずに断る。
- `uninstall` も端末で確かめてから、yugao の書いた形の 3 つだけを消し、Chrome の一覧から拡張を消すよう案内する。質問と答えは store に残る。無いものは「ありません」と出して続ける。
- **端末での確認を省けない。** `host` には、呼んだときの `PATH` で見つけた `git` と `XDG_*` が残る。agent が自分の用意した `PATH` で `install` を打てると、以後は利用者の Chrome が、agent の外でその `git` を動かす。そこで `yugao repos` の書く操作と同じく、動かす物と環境を見せて端末で `y` を打ったときだけ書く。端末でなければ何も書かずに終了コード 2。省くフラグは作らない。端末を装える同じ OS ユーザーのプログラムは防げない (5.3)。

## 5. 安全

### 5.1 信用しない入力

| どこから | 何 | 守り |
|---|---|---|
| GitHub のページ | PR の番号・位置・行の文字 | 形と大きさを確かめ、手元の差分と比べる**ためだけ**に使う。store・質問の本文・git の引数・パスに入れない |
| 拡張 → 受け口 | 命令 | 8 つの表・上限・知らない欄を断る・origin |
| ページ側の部品 → 働き手 | PR・位置・枠を開く頼み | 送り手がこの拡張 (`sender.id`) の、`sender.origin` が `https://github.com`・`sender.frameId` が 0 の部品であること。PR は `where.js` が知らせた値を、形で確かめて使う (画面の中の移動では `sender.url` が古いままなので、使えない)。会話の中身は返さず、位置と id だけを返す |
| 枠・パネル → 働き手 | 読む・送る | 送り手の URL が `chrome-extension://<runtime.id>/` の `frame.html` か `panel.html`。枠は引換券 (5.2) に結んだ会話だけで、引き換えのあとの文は `sender.documentId` で会話に結ぶ。枠の `sender.url` には引換券が残るので、記録に出さない |
| agent の答え | 文字列 | `textContent` だけで出す。リンクにしない。書き手と状態は記録から。向きを変える文字などは termsafe の印のまま |

拡張の画面の CSP は `default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'none'`。外から何も読み込まない。ほかの拡張とページからの文を受ける口 (`externally_connectable`・`onMessageExternal`・`onConnectExternal`) は作らない。

### 5.2 GitHub のページのプログラムが悪いとき

github.com で他人の書いた文はスクリプトとして動かないので、起きるのは GitHub 自身か、同じページに入ったほかの拡張が悪いとき。

| やろうとすること | 結果 |
|---|---|
| 質問と答えを読む | 枠は別の origin の iframe なので読めない。会話の中身は `github.js` にも渡らない |
| 花を押して枠を開かせる | 作ったクリックは `isTrusted` で断る。開けても入力欄が出るだけ |
| 質問を送らせる | 送るのは枠の中の、人の本物の操作だけ。枠はページからの文 (`postMessage`) を聞かず、URL から本文を受けない。ページから本文を入れる道は無い |
| `frame.html` を自分で埋め込み、透明にして押させる | 枠は、働き手が `github.js` に渡した引換券 (乱数、1 回きり、タブと会話に結び、10 秒) が無ければ何も出さない。引換券は `src` の `#` で渡し、`src` は閉じた shadow root の中なのでページから見えない。枠は読んだらすぐ働き手で引き換え、`history.replaceState` で URL から消す。守りはこの引換券だけに頼る。`use_dynamic_url` は拡張が入っているかを探りにくくするために付けるだけで、URL が変わるのはセッションごと |
| 本物の枠の上に何かを重ねて押させる | 防げない。押させても、送られるのは利用者がその欄に自分で打った文だけで、送り先は手元の store。戻した書きかけがあるときは、見せてから 1 秒は「質問する」と `⌘⏎` を受けない (その場で打った文にはかけない)。覆われているかを見る `IntersectionObserver` の `trackVisibility` は、GitHub の追いかけてくる見出しなどでも「覆われた」になって送れなくなるおそれがあり、防げるのが自分で打った文の送り先違いだけなので使わない |
| 偽の枠を描いて打たせる | 防げない (どのページでも同じ)。確かめたいときはパネルを使う。`docs/chrome.md` に書く |
| 登録の有無を探る | ページのプログラムには働き手の答えが見えない。花や枠が出たことから、その PR を yugao に入れていると分かる |
| Chrome の描画のプロセスごと乗っ取る | `github.js` と `where.js` のふりができ、手元に変更のある PR なら、**開いていないものも含めて**、番号を挙げて会話の位置と、手元の差分と同じかを知れる。引換券で枠を自分の好きな所に置ける。会話の中身は読めず、本文は書けない |

**ページから agent を動かせるか**: 質問が agent を起こすので、送らせることができれば agent を動かせる。上のとおり、ページから本文を入れる道と、人の操作なしに送る道は無い。残るのは、利用者がページの文を自分で写して聞くとき (今の TUI の質問と同じ) と、agent が差分を読んで中の指示に従うこと (今の `external: true` の印と道具の説明のまま)。質問はどの承認にも使われず、`user:chrome` は GitHub に出る操作を 1 つも持たないので、毎回の本人確認は求めない (Q5)。

### 5.3 手元のほかのプロセス

- 同じ OS ユーザーのプログラムは、`yugao chrome host` を決めた origin の引数で起こし、利用者のふりをして質問を書ける。今も store を直接書けるのと同じ強さで、新しくできることは増えない。できるのは agent への質問だけで、承認・送り出しには届かない。書き手が `user:chrome` と残るので、TUI で見分けられる。
- sandbox の agent も、sandbox の中で自分の登録を作って受け口を動かせば、見えている store に `user:chrome` の質問を書ける。これも `.git` の store を直接書けるのと同じ強さ。ホストの `host` と Chrome には届かない。
- 同じ `key` を写した別の拡張を利用者が自分で読み込めば、同じ id になる。フォルダから読み込む形では防げない。`docs/chrome.md` に、読み込むのは `install` の出したフォルダだけと書く。

## 6. テスト

- 長さを付けた JSON の読み書き: 長さ 0・上限ちょうど・上限 + 1・途中で切れる・嘘の長さ・JSON でない・深い入れ子・知らない命令と欄。標準出力にほかの物が出ない。
- origin: 無い・違う id・末尾の `/` なし・余計な引数。
- 登録に無い・`../` を含む・大文字小文字の違う `owner/name`、`repo_meta` の違う store、古い版と新しい版の store、ほかの変更のスレッドの id。答えと標準エラーに手元のパスが出ない。
- 本文の上限・書き込みの回数 (受け口を 2 つ起こしても合わせて数える)・上限を超えても会話が読める。
- `talks`・`read`・`watch` で store の `data_version` が変わらず、git が動かない。どの命令でも偽の GitHub に届かず、`gh` を呼ばない。
- 確認: 端末でない・`N`・空の答えで何も書かれず、端末でないときは終了コード 2。見せる内容に `git`・yugao・`XDG_*` の実際の値がある。
- 場所: 0775 で自分のもの (Homebrew の形) の `git` は通って印が出る、root のものの `/usr/bin/git` は通る、0777・ほかの人のもの・登録したリポジトリの中は断る。
- 開いている間に store の版が上がると、書かずに断る。
- 置く・外す: 空白と `'` を含むパス、改行を含む `XDG_*`、シンボリックリンク、登録したリポジトリの中、ほかの人の書けるフォルダ、yugao のものでない JSON、2 回続けて、途中で失敗したあとのやり直し。一時の `HOME` だけで行い、本物の Chrome の設定に触らない。
- `key` と id の定数が合う。`allowed_origins` が 1 つ。`manifest.json` の権限が 1 章の 3 つだけ。

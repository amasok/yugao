# どこからでも横断の画面を開き、GitHub の owner から探して登録する (gh・ghq を前提に)。bare の形のリポジトリも扱う

振る舞いを変える変更。Issue #114 と #110 に応える。横断の画面 (#15、ADR 0111、`openspec/changes/archive/2026-12-05-cross-repo-view/`)、PR 予定 (#65、`openspec/changes/archive/2026-12-09-cross-planned/`)、承認済みの `openspec/changes/archive/2026-12-10-cross-organize/` (段・絞り込み・チームの分け) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

- 横断の画面は、起動したフォルダの直下のリポジトリだけを並べ、登録もフォルダごと (`folders.toml`)。別のフォルダで開くと別の画面になり、ghq の下の org をいくつもまたいで見られない (#114)。
- 手元にないリポジトリは登録できない。GitHub の org の下から選び、取ってくるところから始めたい (#114)。
- `repo/.git` が bare で worktree を `repo/main` などに置く形など、bare の形のリポジトリでは、横断の画面から入ると断られ、worktree の中で開いても断られる。この形で作業する人は yugao をまったく使えない (#110)。

## 何を変えるか

1. **登録を全体で 1 つにする**: `$XDG_CONFIG_HOME/yugao/repos.toml` に、GitHub の `owner/name` と手元の実体のパスで登録する。パスは登録するときに ghq の root (`ghq root --all`) と `github.com/<owner>/<name>` の決まった並びから引き、読むときは `Lstat` で確かめるだけ (ghq と環境を読まないので、MCP と TUI の答えがそろう)。手元にないものは `owner/name` だけで登録し、取ってきたあとにパスを書く。
2. **どこからでも全体の横断の画面**: リポジトリの外ならどこで `yugao` を打っても、登録したすべてのリポジトリの横断の画面を開く。段・絞り込み・チームの分けは cross-organize のものを使う。
3. **owner から探して登録する**: 登録の画面 (`a`) で owner (org か利用者) を打つと、GitHub の API でその下のリポジトリを読んで並べ、手元にあるか・bare か・private・archived・fork の印を出す。選んで登録する。今の「フォルダの直下から選ぶ」は、同じ画面のもう 1 つのタブに残す。
4. **手元にないものは確かめてから `ghq get`、データのないものは確かめてから開く**: 取ってくる先・コマンド・大きさを見せて確かめ、端末を ghq に渡して動かす (`$EDITOR` と同じ)。URL は yugao が確かめた `owner/name` から組み、submodule は取らない。トークンは渡さない。取ってきたあと (と「データなし」の行) は、確かめてから store を作って開く。
5. **bare の 4 つの形** (#110): `repo/.git` が bare、`repo/.git` が `repo/.bare` を指す gitfile、ghq の `--bare` の `repo.git`、それらの worktree の中。store は bare のフォルダ (git の共通ディレクトリ) の下に 1 つ。横断の画面や bare の中から入るときは、worktree を選んでその worktree の画面に入る。worktree の中で開けば、TUI・CLI・MCP とも、ふつうの linked worktree と同じに動く。
6. **今の登録から移す**: `repos.toml` が無い間は `folders.toml` から作った登録を読むだけで使い、初めて書くときに読み直して `repos.toml` に書き出す。移せないものがあれば、数とわけを見せて確かめる。`folders.toml` は書き換えない (古い yugao はそのまま動く)。
7. **CLI と MCP にそろえる**: `yugao status` (リポジトリの外) は全体の登録を読む。CLI に `yugao repos` (`list`・`search` は読むだけ、`add`・`remove`・`get` は端末で確かめる) を足す。MCP の `get_status` は今までどおりサーバーのリポジトリだけを読み、bare の worktree でも動く。MCP には登録と取ってくる道具を足さない (エージェントにほかのリポジトリを見せない今の決まり、ADR 0111)。

詳しくは design.md (登録・起動・上限・段階・決めること)、design-tui.md (画面とキー)、design-github.md (owner の読み方・`ghq get`・守り)、design-cli.md (CLI と MCP)、design-bare.md (bare の形の見つけ方・worktree・作業ツリーの要る操作)。

## やらないこと

- GitHub 以外のホスト (GitLab など) の検索と取ってくること。登録は `path` でできる。
- 取ってきたリポジトリや、外したリポジトリのフォルダを消すこと。yugao は利用者のフォルダを消さない。
- ghq の設定 (`ghq.root` など) を書き換えること。
- `folders.toml` を書き換える・消すこと。
- bare のリポジトリで、作業ツリーなしにレビューすること (worktree を選んで入る)。
- マイグレーション。store の中身は変えない (置き場所の決まりも共通ディレクトリの下のまま)。

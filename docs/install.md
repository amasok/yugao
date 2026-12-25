# 入れ方

[English](en/install.md)

yugao は Go の 1 つのバイナリです。macOS と Linux (amd64・arm64) で動きます。入れたあとの最初の 1 回は [はじめる](getting-started.md) に、うまくいかないときは [困ったとき](troubleshooting.md) にあります。

## 一緒に使うもの (gh と ghq)

- **gh** ([GitHub CLI](https://cli.github.com/)): PR を出す・レビューを取り込む・`yugao repos search` のとき、`gh auth token` のトークンを借ります (`gh auth login` しておきます)。ローカルのレビューだけなら要りません。
- **ghq** (任意、[x-motemen/ghq](https://github.com/x-motemen/ghq)): 横断の画面と `yugao repos add`・`search` は、ghq の root (`ghq root --all`。無ければ `GHQ_ROOT` → `git config --global ghq.root` → `~/ghq`) の下の `github.com/<owner>/<name>` で手元の場所を引きます。`yugao repos get` は ghq で取ってきます (無いときは、自分で `git clone` するコマンドを出します)。`ghq get` の URL と bare は設定で選べます:

```toml
# $XDG_CONFIG_HOME/yugao/config.toml
[ghq]
protocol = "ssh"   # 既定は https
bare = true        # ghq get --bare (既定は無し)
```

概要の `O` で自分のコマンドに PR を渡す設定 (任意。[自分のコマンドに PR を渡す](tui.md#自分のコマンドに-pr-を渡す-o)) も、同じファイルに書きます。シェルは通さず、`{target}` が `owner/name#番号` になります。

```toml
# $XDG_CONFIG_HOME/yugao/config.toml
[open]
command = ["my-explain", "open", "{target}"]
```

## Homebrew

```sh
brew install --cask amasok/tap/yugao
yugao version
```

- [amasok/homebrew-tap](https://github.com/amasok/homebrew-tap) の cask で、リリースの `tar.gz` を入れます。版を上げるときは `brew upgrade --cask yugao` です (上げる前に [版を上げるとき](#版を上げるとき-store-の形) を見てください)。
- Homebrew が tap を信用していないと断るときは、`brew trust --cask amasok/tap/yugao` をしてから入れ直します。
- バイナリには署名も公証もしていないので、macOS で初回に止められないよう、入れるときにダウンロードの印 (quarantine) を外します。

## リリースから落とす

[GitHub のリリース](https://github.com/amasok/yugao/releases) に、OS と CPU ごとの `tar.gz` と、その SHA-256 の一覧 (`yugao_<版>_checksums.txt`) を載せています。

```sh
VERSION=0.1.0   # 入れたい版 (先頭の v は付けない)
OS=darwin       # darwin か linux
ARCH=arm64      # arm64 か amd64
curl -fsSLO "https://github.com/amasok/yugao/releases/download/v${VERSION}/yugao_${VERSION}_${OS}_${ARCH}.tar.gz"
curl -fsSLO "https://github.com/amasok/yugao/releases/download/v${VERSION}/yugao_${VERSION}_checksums.txt"

# 落としたものが一覧と合うか確かめる (Linux は sha256sum -c --ignore-missing)
shasum -a 256 -c --ignore-missing "yugao_${VERSION}_checksums.txt"

tar -xzf "yugao_${VERSION}_${OS}_${ARCH}.tar.gz" yugao
mkdir -p ~/.local/bin
install -m 0755 yugao ~/.local/bin/   # PATH の通った場所へ
yugao version
```

- バイナリには署名も公証 (notarization) もしていません。macOS でブラウザから落とすと、初回に「開発元を確認できない」と止められます。上のように `curl` で落とせば止められません。ブラウザで落としたときは、中身を確かめてから `xattr -d com.apple.quarantine yugao` で印を外します。
- `yugao version` は `yugao version 0.1.0 (commit <12 文字>, <コミットの日時>)` のように、版とコミットを出します。

## go install

Go (`go.mod` の版以上) があれば、ソースから入れられます。

```sh
go install github.com/amasok/yugao/cmd/yugao@latest
```

この入れ方では、`yugao version` はモジュールの版 (`@v0.1.0` なら `0.1.0`、タグのないコミットなら `0.0.0-<日時>-<コミット>` のような仮の版) を出します。コミットと日時は出ません。

## 版を上げるとき (store の形)

レビューのデータ (store) は、リポジトリごとの `.git/yugao/yugao.db` にあります。版を上げて store の形が変わるときは、初めて開いたときに移行し、その前に写しを `.git/yugao/backups/yugao-v<前の形の番号>-<時刻>-<乱数>.db` に作ります。

- **移行は元に戻せません。** 移行したあとの store は、古い版の yugao では開けません (「ローカルのストアが、この yugao より新しい版で作られています」と出て止まります)。受けたレビューへの対応 (第 2 段階) の版は、store の形を 5 まで進めるので、PR を出すところまで (第 1 段階) の版では、そのままでは開けません (戻すには、下のように写しを使います)。
- 戻したいときは、yugao (TUI と MCP サーバー) をすべて止めてから古い版に戻し、`yugao.db` と隣の `yugao.db-wal`・`yugao.db-shm` をよけて、`backups/` の写しを `yugao.db` の名前で置きます (移行のあとに書いたものは消えます)。
- **登録したリポジトリをまとめて移す**: 版を上げるたびにリポジトリごとに `enter` → `y` を押す代わりに、`config.toml` に `[store] migrate = "auto"` と書くと、`yugao tui` を開いたときに続けて移します ([開いたときに自動で移す](tui.md#開いたときに自動で移す-store-migrate))。入れる前に、移した store は古い版の yugao では開けないこと、sandbox の中の古い yugao を先に新しくすることを確かめてください (自動のときは、この注意の画面を出しません)。効くのはリリースのバイナリ (Homebrew・リリースのページのもの) だけで、`go install` や `go build` で作った yugao では効きません (今までどおり `enter` → `y` で移します)。
- sbx の sandbox の中に別の版の yugao を入れて、同じ store を開かないでください ([mcp.md](mcp.md#注意))。

## Chrome の拡張 (使うときだけ)

GitHub の PR のページから、差分の行について手元の agent に聞くには、端末で `yugao chrome install` を動かし、出てきたフォルダを Chrome に 1 回読み込ませます。版を上げたあとも、もう一度動かして拡張を読み直します。くわしくは [chrome.md](chrome.md)。

## 横断の画面の登録 (`folders.toml`)

リポジトリでないフォルダで `yugao` を開いたときの[横断の画面](tui.md#横断の画面)は、登録したリポジトリを `$XDG_CONFIG_HOME/yugao/folders.toml` (ふつうは `~/.config/yugao/folders.toml`、0600) に持ちます。フォルダの実体のパスと、直下のリポジトリの名前と GitHub の `owner/name` だけを書き、フォルダとリポジトリの中には何も置きません。

- 横断の画面の `a`・`x` で書き換えます。手で直してもかまいません (yugao が書き換えると、コメントは消えます)。
- 設定のフォルダ (`$XDG_CONFIG_HOME/yugao`) を、開くフォルダや登録したリポジトリの中に置くと、登録を使いません (sandbox から書けるため)。
- フォルダを動かす・名前を変えると、そのフォルダの登録は引けなくなります (古い登録は残りますが、害はありません)。

## リリースの作り方 (開発者向け)

`v*` のタグを push すると、`.github/workflows/release.yml` が goreleaser (`.goreleaser.yaml`) でバイナリを作り、GitHub のリリースに載せ、[amasok/homebrew-tap](https://github.com/amasok/homebrew-tap) の cask (`Casks/yugao.rb`) を書き換えます。使う秘密は、その実行の `GITHUB_TOKEN` と、tap にだけ書ける fine-grained のトークン `HOMEBREW_TAP_GITHUB_TOKEN` (Contents: write) です。後者がないと、リリースはできて cask の書き換えだけが失敗します。

手元で試すとき (何も公開しません。出力は git が無視する `./dist`):

```sh
go run github.com/goreleaser/goreleaser/v2@v2.20.2 check
go run github.com/goreleaser/goreleaser/v2@v2.20.2 release --snapshot --clean
./dist/yugao_$(go env GOOS)_$(go env GOARCH)*/yugao version
```

goreleaser の版は `release.yml` と `.goreleaser.yaml` の両方に書いてあるので、上げるときは両方を変えます。

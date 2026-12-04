# 入れ方

yugao は Go の 1 つのバイナリです。macOS と Linux (amd64・arm64) で動きます。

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

この入れ方では版が埋め込まれないので、`yugao version` は `dev` と出ます。

## リリースの作り方 (開発者向け)

`v*` のタグを push すると、`.github/workflows/release.yml` が goreleaser (`.goreleaser.yaml`) でバイナリを作り、GitHub のリリースに載せます。使う秘密は、その実行の `GITHUB_TOKEN` だけです。

手元で試すとき (何も公開しません。出力は git が無視する `./dist`):

```sh
go run github.com/goreleaser/goreleaser/v2@v2.20.2 check
go run github.com/goreleaser/goreleaser/v2@v2.20.2 release --snapshot --clean
./dist/yugao_$(go env GOOS)_$(go env GOARCH)*/yugao version
```

goreleaser の版は `release.yml` と `.goreleaser.yaml` の両方に書いてあるので、上げるときは両方を変えます。

# Install

[日本語](../install.md)

yugao is a single Go binary. It runs on macOS and Linux (amd64, arm64). The first run after installing is in [Getting started](getting-started.md), and what to do when something does not work is in [Troubleshooting](troubleshooting.md).

## What it works with (gh and ghq)

- **gh** ([GitHub CLI](https://cli.github.com/)): when opening a PR, pulling in reviews and running `yugao repos search`, yugao borrows the token from `gh auth token` (run `gh auth login` first). Local reviews alone do not need it.
- **ghq** (optional, [x-motemen/ghq](https://github.com/x-motemen/ghq)): the cross-repository screen and `yugao repos add` and `search` look a repository up at `github.com/<owner>/<name>` under ghq's roots (`ghq root --all`; without ghq, `GHQ_ROOT`, then `git config --global ghq.root`, then `~/ghq`). `yugao repos get` fetches with ghq (without it, it prints the command to `git clone` it yourself). The URL `ghq get` is given and whether it is bare are settings:

```toml
# $XDG_CONFIG_HOME/yugao/config.toml
[ghq]
protocol = "ssh"   # https by default
bare = true        # ghq get --bare (off by default)
```

The setting that hands a pull request to your own command with `O` on the overview (optional; [Handing the pull request to your own command](tui.md#handing-the-pull-request-to-your-own-command-o)) goes in the same file. No shell is used, and `{target}` becomes `owner/name#number`.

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

- The cask in [amasok/homebrew-tap](https://github.com/amasok/homebrew-tap) installs the release `tar.gz`. To move to a newer version, run `brew upgrade --cask yugao` (read [Upgrading](#upgrading-the-store-format) first).
- If Homebrew refuses because it does not trust the tap, run `brew trust --cask amasok/tap/yugao` and install again.
- The binary is neither signed nor notarized, so the install removes the download mark (quarantine) to keep macOS from stopping the first run.

## Downloading a release

[GitHub releases](https://github.com/amasok/yugao/releases) carry a `tar.gz` per OS and CPU, and a list of their SHA-256 sums (`yugao_<version>_checksums.txt`).

```sh
VERSION=0.1.0   # the version to install (without the leading v)
OS=darwin       # darwin or linux
ARCH=arm64      # arm64 or amd64
curl -fsSLO "https://github.com/amasok/yugao/releases/download/v${VERSION}/yugao_${VERSION}_${OS}_${ARCH}.tar.gz"
curl -fsSLO "https://github.com/amasok/yugao/releases/download/v${VERSION}/yugao_${VERSION}_checksums.txt"

# Check the download against the list (on Linux: sha256sum -c --ignore-missing)
shasum -a 256 -c --ignore-missing "yugao_${VERSION}_checksums.txt"

tar -xzf "yugao_${VERSION}_${OS}_${ARCH}.tar.gz" yugao
mkdir -p ~/.local/bin
install -m 0755 yugao ~/.local/bin/   # somewhere on your PATH
yugao version
```

- The binaries are neither signed nor notarized. If you download one with a browser on macOS, the first run is stopped with "the developer cannot be verified". Downloading with `curl` as above avoids that. If you downloaded it with a browser, check the contents and then remove the mark with `xattr -d com.apple.quarantine yugao`.
- `yugao version` prints the version and the commit, as in `yugao version 0.1.0 (commit <12 characters>, <commit date and time>)`.

## go install

With Go (the version in `go.mod` or later), you can install from source.

```sh
go install github.com/amasok/yugao/cmd/yugao@latest
```

Installed this way, `yugao version` prints the module version (`0.1.0` for `@v0.1.0`, or a pseudo-version such as `0.0.0-<date and time>-<commit>` for an untagged commit). The commit and date are not shown.

## Upgrading (the store format)

The review data (the store) is in each repository's `.git/yugao/yugao.db`. When an upgrade changes the store format, the store is migrated the first time it is opened, and a copy is made beforehand at `.git/yugao/backups/yugao-v<previous format number>-<time>-<random>.db`.

- **Migration cannot be undone.** Once migrated, the store cannot be opened by an older yugao (it stops with "the local store was made by a newer version of yugao"). The version that handles incoming reviews (stage 2) moves the store format up to 5, so the version that only goes as far as opening PRs (stage 1) cannot open it as it is (to go back, use the copy as below).
- To go back, stop every yugao (the TUI and MCP servers), go back to the older version, move `yugao.db` and the `yugao.db-wal` and `yugao.db-shm` next to it out of the way, and put the copy from `backups/` in place under the name `yugao.db` (anything written after the migration is lost).
- **Migrating the registered repositories together**: instead of pressing `enter` → `y` in every repository after each upgrade, write `[store] migrate = "auto"` in `config.toml`; `yugao tui` then migrates them one after another when it opens ([Migrating automatically on opening](tui.md#migrating-automatically-on-opening-store-migrate)). Before turning it on, make sure you know that a migrated store cannot be opened by an older yugao, and upgrade any old yugao inside a sandbox first (with "auto" the screen with these cautions is not shown). Only release binaries (Homebrew, the release page) use it; a yugao made with `go install` or `go build` does not (migrate with `enter` → `y` as before).
- Do not install a different version of yugao inside an sbx sandbox and open the same store with it ([mcp.md](mcp.md#caution)).

## The Chrome extension (only if you use it)

To ask the agent on this computer about the lines of a diff on GitHub's pull request pages, run `yugao chrome install` on your terminal and load the folder it prints into Chrome once. Run it again after upgrading, and reload the extension. See [chrome.md](chrome.md).

## Registering for the cross-repository screen (`folders.toml`)

The [cross-repository screen](tui.md#cross-repository-screen), which you get when you run `yugao` in a folder that is not a repository, keeps the registered repositories in `$XDG_CONFIG_HOME/yugao/folders.toml` (usually `~/.config/yugao/folders.toml`, mode 0600). It holds only the folder's real path, and the names and GitHub `owner/name` of the repositories directly under it; nothing is put inside the folder or the repositories.

- Change it with `a` and `x` on the cross-repository screen. You may also edit it by hand (comments are lost when yugao rewrites it).
- If the config folder (`$XDG_CONFIG_HOME/yugao`) is inside the folder you open or inside a registered repository, the registration is not used (because a sandbox could write to it).
- If you move or rename a folder, its registration can no longer be found (the old registration stays, but does no harm).

## Making a release (for developers)

Pushing a `v*` tag makes `.github/workflows/release.yml` build the binaries with goreleaser (`.goreleaser.yaml`), put them on a GitHub release, and rewrite the cask (`Casks/yugao.rb`) in [amasok/homebrew-tap](https://github.com/amasok/homebrew-tap). The secrets it uses are that run's `GITHUB_TOKEN` and `HOMEBREW_TAP_GITHUB_TOKEN`, a fine-grained token that can write only the tap (Contents: write). Without the latter, the release is made and only rewriting the cask fails.

To try it locally (nothing is published; the output goes to `./dist`, which git ignores):

```sh
go run github.com/goreleaser/goreleaser/v2@v2.20.2 check
go run github.com/goreleaser/goreleaser/v2@v2.20.2 release --snapshot --clean
./dist/yugao_$(go env GOOS)_$(go env GOARCH)*/yugao version
```

The goreleaser version is written in both `release.yml` and `.goreleaser.yaml`; change both when you upgrade it.

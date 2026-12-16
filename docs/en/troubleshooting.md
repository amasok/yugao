# Troubleshooting

[日本語](../troubleshooting.md)

For each symptom, the likely causes and where to read more. The second half covers where data is kept, and how to delete it or start over.

yugao's messages are in Japanese for now. The headings below describe each message in English and quote the Japanese text in the first line, so you can search for what you see.

## Installing and starting

### macOS stops it with "the developer cannot be verified"

Release binaries are neither signed nor notarized. If you downloaded it with a browser, check the contents and then remove the download mark (downloading with `curl` avoids this; [Install](install.md#downloading-a-release)).

```sh
xattr -d com.apple.quarantine "$(command -v yugao)"
```

### "Run this inside a git repository"

The message is 「git のリポジトリの中で実行してください」. The CLI (`yugao review …`, `thread`, `diff`) and the MCP server (`yugao mcp`) work on the repository of the folder they were started in. Run them inside a repository. `yugao` (the TUI) and `yugao status` use the registrations of the [cross-repository screen](tui.md#cross-repository-screen) in a folder that is not a repository.

### "This is a bare repository; open it inside a worktree"

The message is 「bare のリポジトリです。worktree の中で開いてください」. Inside a bare repository (one made with `git clone --bare` or `ghq get --bare`, a `.bare`, and so on) there is no work tree, so yugao does not open it. Run it inside a worktree attached to that repository with `git worktree add`. The store is made under the bare folder (`<bare>/yugao/yugao.db`), and every worktree of the repository uses the same store.

### "This bare repository has no remote-tracking refs; …"

The message is 「この bare には remote-tracking の ref がありません。…」. `git clone --bare` writes no `remote.origin.fetch`, so there are no `refs/remotes/origin/*`. yugao then reads the base from the local branch (the overview marks the base "local branch") and takes the default branch from the bare repository's `HEAD`. The base of a pull request you make is this local branch too. To move the base forward, run `git pull --ff-only` in the worktree that has the base branch checked out, or, when none has, fetch the local branch as in `git fetch origin main:main` (git refuses `git fetch origin main:main` into a branch a worktree has checked out). yugao does not change your repository's settings, so it does not add the refspec (to add it yourself: `git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'`).

### "The .git of this work tree cannot be confirmed to belong to the repository git found, …"

The message is 「この作業ツリーの .git が、git の見つけたリポジトリのものと確かめられないため、…」. Before opening the store, yugao checks that the work tree's `.git` is the repository's own ([github.md](github.md#protecting-against-an-agent-inside-a-sandbox)). It does not open it when `.git` is a symbolic link, a gitfile naming another repository, or a worktree the repository's record does not name back. Run yugao in the repository's work tree in a worktree made with `git worktree add`, or in a submodule. If you moved a worktree, `git worktree repair` fixes its record. A repository whose `.git` was put elsewhere with `git init --separate-git-dir` or `git clone --separate-git-dir` cannot be opened either, as it cannot be told apart from a replaced `.git`.

### "The local store was created by a newer version than this yugao"

The message is 「ローカルのストアが、この yugao より新しい版で作られています」. A newer yugao moved this repository's store format forward, and you are opening it with an older one. Bring everything up to the newer version. The two common causes are:

- An MCP server (`yugao mcp`) or TUI that was running since before the upgrade is still on the old version. Restart the agent (Claude Code and others) and the TUI.
- A different version of yugao was installed inside an sbx sandbox and opened the same `.git/yugao/yugao.db`. Do not run yugao inside the sandbox ([Using it in sbx](agents.md#using-it-in-docker-sandboxes-sbx)).

To go back to an older version, see [Going back to an earlier version](#going-back-to-an-earlier-version).

### `$EDITOR` does not open

`ctrl+e` in an input box runs `[ui] editor` from the settings, or `$VISUAL` if that is not set, or `$EDITOR` if neither is, or `vi` if none is. If it says 「エディター (…) が見つかりません」 ("editor (…) not found"), no command with that name is on your `PATH`. If it says 「設定ファイルをほかの人が書けるので [ui] editor を使いません」 ("[ui] editor is not used because others can write the settings file"), make `config.toml` yours and remove `g+w` and `o+w` (for example `chmod 600`).

## Connecting to GitHub

### "Not logged in to GitHub"

The message is 「GitHub にログインしていません。`gh auth login` を実行してください」 ("Not logged in to GitHub. Run `gh auth login`"). yugao borrows the token from `gh auth token`. Log in with `gh auth login` and check with `gh auth status`. The CLI does not use the token ([Token](github.md#token)).

### "Not a GitHub repository"

The message is 「GitHub のリポジトリではありません」. A PR cannot be opened unless the remote at the time the review was started is on github.com. Point the push remote (usually `origin`) at a github.com repository, then start the review again (close it with `X` on the overview, and have the agent run `start_review` again).

### "The PR link cannot be confirmed"

The message is 「PR の結び付きが確かめられません。概要の B で結び直してください」 ("The PR link cannot be confirmed. Link it again with B on the overview"). The signature on the link between the local change and its PR does not match. This happens for changes whose PR was opened by the stage-1 version, changes linked on another computer, and changes whose DB was rewritten. `B` on the overview looks for an open PR with the same head and base branches and links it again ([Linking an existing PR](tui.md#linking-an-existing-pr-b-and-starting-from-a-pr-n)).

### Pulling in pauses or is refused

- 「GitHub の上限のため n 分休みます」 ("pausing n minutes for GitHub's limits"): GitHub returned a rate limit (429, secondary limits). Automatic pull-ins, manual ones (`r`, `ctrl+r`) and `sync_reviews` pause, starting at 1 minute and doubling up to 15 minutes. It recovers if you wait.
- 「取り込みの上限です。n 分後に」 ("pull-in limit reached; try in n minutes"): the agent's `sync_reviews` is limited to 30 an hour across all repositories. The TUI's `r` and `ctrl+r` are not counted.
- 「大きいので一部だけ取り込みました」 ("it was large, so only part was pulled in"): a limit of one pull-in (2,000 threads and so on) was hit. What could be read has been copied.

More is in [Pulling in](github.md#pulling-in-reading-github) and [sync_reviews](mcp.md#sync_reviews).

## Review rounds

### The agent cannot see the comments I wrote

Comments written in the TUI are drafts, and the agent cannot see them until you hand them over with `s` on the overview. After that, it is the agent's turn (`◆ エージェント` in the list). After a PR is opened, the agent likewise sees only the GitHub threads you handed over with `s`.

### `P`, `S` or `M` says "it is the agent's turn"

The message is 「エージェントの番です」. The change is still handed to the agent. Take the turn back with `T` on the overview, then press the key again.

### `yugao thread addressed` refuses with "either commits or body is required"

The message is 「commits か body のどちらかが要ります」. To mark a thread addressed, you need either an explanation of the fix (`--body`) or the oid of the fix commit (`--commit <oid>`; 7 or more hex characters. Names such as `HEAD` cannot be used, so write something like `"$(git rev-parse HEAD)"`). The same applies when you wrote a commit trailer (`Yugao-Thread: …`); in that case, writing what you fixed in `--body` is enough (commits with the trailer are linked at `review request`).

### Fix commits are not linked

They are linked from the commit message trailer `Yugao-Thread: <thread id>`. Write the trailer in the last paragraph of the message, together with `Co-Authored-By` and the like (git's trailer rules). In a separate paragraph after a blank line it is still read, if the line is only `Yugao-Thread: <id>` from its start (one in the middle of a line or in a `>` quote is not read). Write the whole id (in a form like `th_01M95DQD00HJ9YMY2DCF5RYQKZ`), not the last six characters. Trailers in merge commits are not linked. Linking happens at `review request` (`request_review`) and on `ctrl+r` in the TUI. Trailers that could not be linked are shown with ⚠ on the bottom line of the screen. If you could not write a trailer, link it with `thread addressed --commit <oid>`.

### `yugao review wait` ends right away, or with exit code 3

- Exit code 3 is a timeout (300 seconds by default; 1 to 1800 with `--timeout`). Wait again.
- On a change with an opened PR, to keep waiting when nothing has been handed over yet, add `--after-publish`.
- When it returns `published` (the PR was opened) or `closed`, the rounds for that change are over.

### The agent works in a worktree but sees the change of another branch

When `change` is omitted, the CLI uses the change of the current branch in the folder it was run in, and the MCP server the change of the current branch in the folder it was started in. When working in a worktree, have the agent pass `head` to `start_review` and `change` (a branch name or a change id) to the other tools.

## Sending (to GitHub)

The state of approved operations is shown in the "open a PR" (`PR を出す`; or replies, merge) section of the overview. The list of states is in [Working with GitHub, "States"](github.md#states).

### Not sent yet (`…`)

An operation that was approved but not sent yet. Open the TUI or press `ctrl+r` to send it. Nothing is sent while the TUI is closed (only the TUI sends).

### It is unclear whether it was sent

When a response is cut off and it is unclear whether something was sent, yugao checks GitHub to reconcile. You do not need to choose anything.

- While the overview shows 「送れたか分からないので確かめています」 ("checking, because it is unclear whether it was sent"), wait or press `ctrl+r`.
- For PR creation, it looks for the PR on GitHub by the mark at the end of the body (`<!-- yugao:op=… -->`); if found, it says 「PR #n を見つけて結び付けました」 ("found PR #n and linked it") and links it. If not found, and a minute has passed since it was first sent, it sends again.
- Replies and comments on the PR are always reconciled against the last 100 on GitHub before sending, not only when it is unclear, so the same reply is never sent twice.

More is in [When it is unclear whether it was sent (reconciling)](github.md#when-it-is-unclear-whether-it-was-sent-reconciling).

### Held

`⏸ 保留` (held) is an operation that was stopped without sending, because something differs between when you approved it and now. The reason is shown with it.

| Example reason | What happens |
|---|---|
| You committed, or the title or body changed, after approving | Something different from what you approved is not sent |
| What runs on push (hooks, git settings) changed | Commands you did not approve are not run |
| The GitHub account changed | It is not sent as someone else |
| 「承認の署名が合いません」 (the approval signature does not match) | It was not approved in the TUI on this computer (for example, an approval added to the DB) |
| The PR's head or base changed before the merge | An unapproved head is not merged |
| 「GitHub の下書きのレビューがなくなりました」 (the pending review on GitHub is gone) | The pending review to add to was deleted or submitted in the browser |

To send with the current content, press `P` on the overview (`S` for replies, `M` for merge), look at the content on the confirmation screen, and approve again. To not send it, discard it with `x`.

### Failed

`✗ 失敗` (failed) is an operation that GitHub or git refused (non-fast-forward, protection rules, permissions, a PR without the mark already exists, and so on), or that could not be sent in 5 tries. Read the reason and fix it, then choose `r` (try again, starting from reconciling), `P` (approve again), or `x` (discard). When the PR was created and only the review request failed, approving again with `P` sends only the request again.

### A change with unfinished sending operations cannot be closed

A change with sending operations left (including held and failed ones) cannot be closed. Discard them with `x`, then close it with `X`. Changes whose PR was closed or merged, or whose link cannot be confirmed, can be closed with `X`, discarding the unsent operations.

## Cross-repository screen

### "The config folder is inside this folder, so the registration cannot be used"

The message is 「設定のフォルダ (…) がこのフォルダの中にあるので、登録を使えません」. `$XDG_CONFIG_HOME/yugao` is inside the folder you opened (or inside a registered repository). Registrations in a place a sandbox can write are not used. Move `XDG_CONFIG_HOME` outside the folder ([Install](install.md#registering-for-the-cross-repository-screen-folderstoml)).

### "Cannot write: the file system of … does not support file locks (flock)"

The Japanese message is 「… のファイルシステムではファイルのロック (flock) が使えないため、書き込めません」. yugao's folders (`$XDG_CONFIG_HOME/yugao`, `$XDG_STATE_HOME/yugao`) are on a file system without file locks (some network disks or FUSE). Writes such as registrations take a lock first so that two yugao processes do not write at once, so nothing is written without it. Set `XDG_CONFIG_HOME` and `XDG_STATE_HOME` to folders on a local disk that supports locks. Copy what is in the old `yugao/` folders to the new place to keep using it.

### Lines show "no data", "different version" or "cannot read"

These are 「データなし」, 「版が違います」 and 「読めません」. See the table of [state lines on the cross-repository screen](tui.md#cross-repository-screen). For 「版が違います (古い yugao のデータ)」 (data from an older yugao), you can migrate and enter with `enter` → `y` ([Migrating an old-version store and entering](tui.md#migrating-an-old-version-store-and-entering)).

## Asking an agent (`A`)

### "There is no [agent]"

The message is 「[agent] がありません」. Write `command` or `exchange_dir` under `[agent]` in the settings file (`$XDG_CONFIG_HOME/yugao/config.toml`) ([Settings](agents.md#settings)). The settings are read at startup, so restart the TUI after changing them. If the settings file can be written by others (its owner is not you, or `g+w`, `o+w`), `command` is not used.

## Where data is kept

| What | Where | Content |
|---|---|---|
| store | `<repository>/.git/yugao/yugao.db` (and `-wal`, `-shm`) | Changes, threads, comments, sending operations. One per repository |
| store copies | `<repository>/.git/yugao/backups/yugao-v<version>-<time>-<random>.db` | Copies made before migrating the store format |
| sending lock | `<repository>/.git/yugao/send.lock` | So that only one process sends at a time |
| other people's PRs | refs `refs/yugao/pr/<number>/` (see them with `git for-each-ref refs/yugao/`) | The fetched head and base, and previous heads (`keep/`) |
| settings | `$XDG_CONFIG_HOME/yugao/config.toml` (usually `~/.config/yugao/config.toml`) | `[ui] theme`, `[ui] editor`, `[review] reviewers`, `[review] send`, `[agent]` |
| cross-repository screen registrations | `$XDG_CONFIG_HOME/yugao/folders.toml` | Folders, and the names and `owner/name` of the repositories directly under them |
| approval key | `$XDG_CONFIG_HOME/yugao/approval.key` (0600) and `revoked-approvals` next to it | Signatures for approvals and PR links. Created at the first approval |
| agent pull-in count | `$XDG_STATE_HOME/yugao/agent-sync.json` (usually `~/.local/state/yugao/`) | Counts the 30 an hour for `sync_reviews` |

Strictly, `.git/yugao/` is under git's common directory. In a worktree or a subfolder, `.git` points elsewhere, so check the location with `git rev-parse --git-common-dir` (the commands below use it).

The GitHub token is not stored (`gh` holds it).

## Deleting and starting over

**Before deleting anything, stop every yugao (the TUI and MCP servers, including those used by agents inside a sandbox).**

### Dropping one change

Close it with `X` on the overview. Nothing is sent to GitHub. If sending operations are left, discard them with `x` first.

### Deleting all the data of one repository

```sh
d="$(git rev-parse --path-format=absolute --git-common-dir)/yugao" && ls "$d" && rm -rf "$d"   # store, copies, lock
git for-each-ref --format='delete %(refname)' refs/yugao/ | git update-ref --stdin            # refs for other people's PRs
```

- Approved operations that have not been sent are deleted too. PRs and replies already on GitHub stay as they are.
- If you start reviewing again after this, changes with opened PRs are no longer visible to yugao. To continue, link the PR again with `N` in the list (start from a PR) or `B` on the overview of a newly started change.

### Going back to an earlier version

Once the store format has been migrated, an older yugao cannot open it. Stop every yugao, go back to the older version, move `yugao.db` and the `yugao.db-wal` and `yugao.db-shm` next to it in `$(git rev-parse --git-common-dir)/yugao/` out of the way, and put the copy from `backups/` in place under the name `yugao.db`. Anything written after the migration is lost ([Upgrading](install.md#upgrading-the-store-format)).

### Recreating the approval key

If you delete `approval.key`, a new one is created at the next approval. Approvals signed with the previous key that have not been sent are held with 「承認の署名が合いません」 (the approval signature does not match), and PR links can no longer be confirmed either (link them again with `B` on the overview). Keep the key outside the repository (a key inside the repository is not used).

### Redoing the cross-repository screen registrations

Unregister with `x` on the cross-repository screen and choose again with `a`. Deleting `folders.toml` removes all registrations (the repositories' data is not deleted).

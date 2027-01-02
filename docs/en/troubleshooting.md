# Troubleshooting

[日本語](../troubleshooting.md)

For each symptom, the likely causes and where to read more. The second half covers where data is kept, and how to delete it or start over.

The headings below describe each message, and the first line quotes it, so you can search for what you see. yugao shows its messages in English or Japanese ([Display language](getting-started.md#display-language)); the Japanese messages are on the [Japanese page](../troubleshooting.md).

## Installing and starting

### macOS stops it with "the developer cannot be verified"

Release binaries are neither signed nor notarized. If you downloaded it with a browser, check the contents and then remove the download mark (downloading with `curl` avoids this; [Install](install.md#downloading-a-release)).

```sh
xattr -d com.apple.quarantine "$(command -v yugao)"
```

### "Run this inside a git repository"

The message is "run it inside a git repository". The CLI (`yugao review …`, `thread`, `diff`) and the MCP server (`yugao mcp`) work on the repository of the folder they were started in. Run them inside a repository. `yugao` (the TUI) and `yugao status` use the registrations of the [cross-repository screen](tui.md#cross-repository-screen) in a folder that is not a repository.

### "This is a bare repository; open it inside a worktree"

The message is "this is a bare repository; open it inside a worktree". Inside a bare repository (one made with `git clone --bare` or `ghq get --bare`, a `.bare`, and so on) there is no work tree, so yugao does not open it. Run it inside a worktree attached to that repository with `git worktree add`. The store is made under the bare folder (`<bare>/yugao/yugao.db`), and every worktree of the repository uses the same store.

### "This bare repository has no remote-tracking refs; …"

The message is "this bare repository has no remote-tracking refs; the base is read from the local branch …". `git clone --bare` writes no `remote.origin.fetch`, so there are no `refs/remotes/origin/*`. yugao then reads the base from the local branch (the overview marks the base "local branch") and takes the default branch from the bare repository's `HEAD`. The base of a pull request you make is this local branch too. To move the base forward, run `git pull --ff-only` in the worktree that has the base branch checked out, or, when none has, fetch the local branch as in `git fetch origin main:main` (git refuses `git fetch origin main:main` into a branch a worktree has checked out). yugao does not change your repository's settings, so it does not add the refspec (to add it yourself: `git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'`).

### "The .git of this work tree cannot be confirmed to belong to the repository git found, …"

The message is "the .git of this work tree cannot be confirmed to be the repository's git found, so the review records (store) are not opened. …". Before opening the store, yugao checks that the work tree's `.git` is the repository's own ([github.md](github.md#protecting-against-an-agent-inside-a-sandbox)). It does not open it when `.git` is a symbolic link, a gitfile naming another repository, or a worktree the repository's record does not name back. Run yugao in the repository's work tree in a worktree made with `git worktree add`, or in a submodule. If you moved a worktree, `git worktree repair` fixes its record. A repository whose `.git` was put elsewhere with `git init --separate-git-dir` or `git clone --separate-git-dir` cannot be opened either, as it cannot be told apart from a replaced `.git`.

### "The local store was created by a newer version than this yugao"

The message is "the local store was made by a newer version of yugao; update yugao to the latest version". A newer yugao moved this repository's store format forward, and you are opening it with an older one. Bring everything up to the newer version. The two common causes are:

- An MCP server (`yugao mcp`) or TUI that was running since before the upgrade is still on the old version. Restart the agent (Claude Code and others) and the TUI.
- A different version of yugao was installed inside an sbx sandbox and opened the same `.git/yugao/yugao.db`. Do not run yugao inside the sandbox ([Using it in sbx](agents.md#using-it-in-docker-sandboxes-sbx)).

To go back to an older version, see [Going back to an earlier version](#going-back-to-an-earlier-version).

### `$EDITOR` does not open

`ctrl+e` in an input box runs `[ui] editor` from the settings, or `$VISUAL` if that is not set, or `$EDITOR` if neither is, or `vi` if none is. If it says "the editor (…) is not found", no command with that name is on your `PATH`. If it says "others can write the settings file, so [ui] editor is not used ($VISUAL or $EDITOR is used)", make `config.toml` yours and remove `g+w` and `o+w` (for example `chmod 600`).

## Connecting to GitHub

### "Not logged in to GitHub"

The message is "not logged in to GitHub; run `gh auth login`". yugao borrows the token from `gh auth token`. Log in with `gh auth login` and check with `gh auth status`. The CLI does not use the token ([Token](github.md#token)).

### "Not a GitHub repository"

The message is "not a GitHub repository". A PR cannot be opened unless the remote at the time the review was started is on github.com. Point the push remote (usually `origin`) at a github.com repository, then start the review again (close it with `X` on the overview, and have the agent run `start_review` again).

### "Cannot tell which PR this change belongs to"

The message is "cannot tell which PR this change belongs to; connect it again with B on the overview". The signature on the connection between the local change and its PR does not match. This happens for changes whose PR was opened by the stage-1 version, changes connected on another computer, and changes whose DB was rewritten. `B` on the overview lists the open PRs of the head for you to choose and connect again (such a change is not connected automatically) ([Connecting a PR that is on GitHub](tui.md#connecting-a-pr-that-is-on-github-b-and-starting-from-a-pr-n)).

### Pulling in pauses or is refused

- "pausing n minutes for GitHub's rate limit": GitHub returned a rate limit (429, secondary limits). Automatic pull-ins, manual ones (`r`, `ctrl+r`) and `sync_reviews` pause, starting at 1 minute and doubling up to 15 minutes. It recovers if you wait.
- "the limit of syncs; try in n minutes": the agent's `sync_reviews` is limited to 30 an hour across all repositories. The TUI's `r` and `ctrl+r` are not counted.
- "large, so only part of it was synced": a limit of one pull-in (2,000 threads and so on) was hit. What could be read has been copied.

More is in [Pulling in](github.md#pulling-in-reading-github) and [sync_reviews](mcp.md#sync_reviews).

## Review rounds

### The agent cannot see the comments I wrote

Comments you write in the TUI on your own change are seen by the agent as soon as you save them (`list_threads`, `list_messages`), but an agent waiting with `wait_for_review` does not start until you hand over the turn with `s` on the overview. Comments you write with `C` on another person's PR are drafts, not seen until you hand them over with `s`. After that, it is the agent's turn (`◆ agent` in the list). After a PR is opened, the agent likewise sees only the GitHub threads you handed over with `s`.

### `P`, `S` or `M` says "it is the agent's turn"

The change is still handed to the agent. `P` and `S` (and `s`) ask "Take it back and …? (y/N)": `y` takes the turn back and goes on. `M` is refused: take the turn back with `T` on the overview, then press it again. A screen opened with `yugao tui open` or MCP's `open_in_tui` is refused without asking: press `T`, or `P` or `S` again, on the overview.

On your own change before its PR, the turn comes back by itself once the agent answered every thread. When it does not, a thread is not answered yet or a request is not finished.

### `yugao thread addressed` refuses with "either commits or body is required"

The message is "commits or body is needed". To mark a thread addressed, you need either an explanation of the fix (`--body`) or the oid of the fix commit (`--commit <oid>`; 7 or more hex characters. Names such as `HEAD` cannot be used, so write something like `"$(git rev-parse HEAD)"`). The same applies when you wrote a commit trailer (`Yugao-Thread: …`); in that case, writing what you fixed in `--body` is enough (commits with the trailer are linked at `review request`).

### Fix commits are not linked

They are linked from the commit message trailer `Yugao-Thread: <thread id>`. Write the trailer in the last paragraph of the message, together with `Co-Authored-By` and the like (git's trailer rules). In a separate paragraph after a blank line it is still read, if the line is only `Yugao-Thread: <id>` from its start (one in the middle of a line or in a `>` quote is not read). Write the whole id (in a form like `th_01M95DQD00HJ9YMY2DCF5RYQKZ`), not the last six characters. Trailers in merge commits are not linked. Linking happens at `review request` (`request_review`) and on `ctrl+r` in the TUI. Trailers that could not be linked are shown with ⚠ on the bottom line of the screen. If you could not write a trailer, link it with `thread addressed --commit <oid>`.

### `yugao review wait` ends right away, or with exit code 3

- Exit code 3 is a timeout (300 seconds by default; 1 to 1800 with `--timeout`). Wait again.
- On a change with an opened PR, to keep waiting when nothing has been handed over yet, add `--after-publish`.
- When it returns `published` (the PR was opened) or `closed`, the rounds for that change are over.

### The agent works in a worktree but sees the change of another branch

When `change` is omitted, the CLI uses the change of the current branch in the folder it was run in, and the MCP server the change of the current branch in the folder it was started in. When working in a worktree, have the agent pass `head` to `start_review` and `change` (a branch name or a change id) to the other tools.

## Sending (to GitHub)

The state of approved operations is shown in the `open a pull request` (or replies, merge) section of the overview. The list of states is in [Working with GitHub, "States"](github.md#states).

### Not sent yet (`…`)

An operation that was approved but not sent yet. Open the TUI or press `ctrl+r` to send it. Nothing is sent while the TUI is closed (only the TUI sends).

### It is unclear whether it was sent

When a response is cut off and it is unclear whether something was sent, yugao checks GitHub to reconcile. You do not need to choose anything.

- While the overview shows "not known whether it was sent; checking", wait or press `ctrl+r`.
- For PR creation, it looks for the PR on GitHub by the mark at the end of the body (`<!-- yugao:op=… -->`); if found, it says "found PR #n and connected it" and connects it. If not found, and a minute has passed since it was first sent, it sends again.
- Replies and comments on the PR are always reconciled against the last 100 on GitHub before sending, not only when it is unclear, so the same reply is never sent twice.

More is in [When it is unclear whether it was sent (reconciling)](github.md#when-it-is-unclear-whether-it-was-sent-reconciling).

### Held

`⏸ held` is an operation that was stopped without sending, because something differs between when you approved it and now. The reason is shown with it.

| Example reason | What happens |
|---|---|
| You committed, or the title or body changed, after approving | Something different from what you approved is not sent |
| What runs on push (hooks, git settings) changed | Commands you did not approve are not run |
| The GitHub account changed | It is not sent as someone else |
| "the approval's signature does not match …" | It was not approved in the TUI on this computer (for example, an approval added to the DB) |
| The PR's head or base changed before the merge | An unapproved head is not merged |
| "GitHub's pending review is gone; approve again" | The pending review to add to was deleted or submitted in the browser |

To send with the current content, press `S` on the overview (`M` for merge), look at the content, and approve again. To not send it, discard it with `x`.

### Failed

`✗ failed` is an operation that GitHub or git refused (non-fast-forward, protection rules, permissions, a PR without the mark already exists, and so on), or that could not be sent in 5 tries. Read the reason and fix it, then choose `r` (try again, starting from reconciling), `P` (approve again), or `x` (discard). When the PR was created and only the review request failed, approving again with `P` sends only the request again.

### The PR was made but is not in the GitHub stack

It says "the pull requests are published; only putting them in a GitHub stack is left". The PR is there, joined by its base only. Press `S` on the TUI's overview and settle the row `stack`, also when you approved in the browser.

- `y`: asks again. The PR is not made again. If the stack changed, such as another PR added on the one below, it is refused again.
- `x`: gives it up. The PR stays joined by its base.

While it is left, a merge (`M`) and bringing the base in line (`b`) cannot start: settle it first. For PRs opened together it is on the topmost change's `S` (the screen names its branch). Replies and pushes can still be sent.

### An artifact cannot be attached to the PR

Open the artifacts screen with `a` on the overview: the proposal's row says why. Sending a failed one again (`r`), discarding (`x`) and approving again are done on this screen, not on the overview.

- **"could not put the artifact on this PR (GitHub answered 404)"**: the feature preview Pull Request Artifacts is not on in your GitHub settings, or you cannot write to the PR. Turn it on from your icon at the top right of GitHub → Feature preview, then send again with `r`. The repository or its organization may also not have it.
- **`⏸ held`**: after you approved, the head moved, or GitHub's artifact or the proposal changed, for example. `enter` shows what is there now; approve again.
- **GitHub asks to wait**: nothing was sent. Send with `r` after the time it says.
- **The confirmation "cannot open"**: settle the reasons shown. When the artifact of that name changed on GitHub after the proposal, `e` takes in GitHub's version and then edits.

To not send it, discard it with `x`. One left on a closed change is not sent; discard it with `x` on that change's artifacts screen.

### A change with unfinished sending operations cannot be closed

A change with sending operations left (including held and failed ones) cannot be closed. Discard them with `x`, then close it with `X`. Attaching an artifact is the exception: held or failed, it does not stop the closing (it does only while it waits to be sent). Changes whose PR was closed or merged, or whose PR yugao cannot tell, can be closed with `X`, discarding the unsent operations.

## Cross-repository screen

### "The config folder is inside this folder, so the registration cannot be used"

The message is "the settings folder (yugao in XDG_CONFIG_HOME) is inside this folder, so the registration cannot be used". `$XDG_CONFIG_HOME/yugao` is inside the folder you opened (or inside a registered repository). Registrations in a place a sandbox can write are not used. Move `XDG_CONFIG_HOME` outside the folder ([Install](install.md#registering-for-the-cross-repository-screen-folderstoml)).

### "Cannot write: the file system of … does not support file locks (flock)"

The message is "Cannot write: the file system of … does not support file locks (flock) …". yugao's folders (`$XDG_CONFIG_HOME/yugao`, `$XDG_STATE_HOME/yugao`) are on a file system without file locks (some network disks or FUSE). Writes such as registrations take a lock first so that two yugao processes do not write at once, so nothing is written without it. Set `XDG_CONFIG_HOME` and `XDG_STATE_HOME` to folders on a local disk that supports locks. Copy what is in the old `yugao/` folders to the new place to keep using it.

### Lines show "no data", "different version" or "cannot read"

These are "no data", "another version" and "unreadable". See the table of [state lines on the cross-repository screen](tui.md#cross-repository-screen). For "another version (data of an older yugao)", you can migrate and enter with `enter` → `y` ([Migrating an old-version store and entering](tui.md#migrating-an-old-version-store-and-entering)).

## The Chrome extension

How to use it is in [chrome.md](chrome.md).

### The side panel says "yugao is not connected"

- `yugao chrome install` was not run, or `yugao` or `git` moved after it. Run it again on your terminal, then press "Check again".
- `yugao chrome install` copies the `XDG_*` of the terminal it runs on. Run it again when you change them.
- It is for Google Chrome. The setting is not put in place for Chromium, Brave, Edge and others.

### The flower does not show on a line

- If the icon says `off`, it is hidden. Turn on "Show on GitHub's pages" in the panel.
- If the icon has a `!`, the lines cannot be read ([When GitHub changes its screens](chrome.md#when-github-changes-its-screens)).
- The flower shows only on the screen of the pull request's whole diff, not on that of a single commit.
- Reload a page that was open before the extension was installed (or reloaded).

### "This line is not the same as in the diff here"

GitHub's screen and the diff here differ. Most often the pull request has moved on: bring it in again in the TUI, then press "Check again". If you hide whitespace changes on GitHub, show them. Your text is kept.

### "yugao and the extension are of different versions"

Run `yugao chrome install`, press yugao's reload button in `chrome://extensions`, and reload the GitHub pages.

### "Open a pull request, and its talks show here" with a pull request open

The page was open before the extension was installed (or reloaded). Reload the page.

### "This repository is not registered" or "This pull request is not on this computer yet"

Register with `yugao repos add <owner/name>`, and bring the pull request in with `yugao tui <owner/name>#<number>`. The extension does not bring it in.

### macOS asks whether "Google Chrome" may access files in your Documents folder

The yugao that Chrome runs reads the store and git of a registered repository (macOS asks in Chrome's name). It is asked when the repository is in Documents, Desktop, Downloads and the like. If you do not allow it, the talks of that repository become "The records here cannot be read". To allow it later, open Google Chrome under System Settings → Privacy & Security → Files and Folders.

### A question gets no answer

No answer comes when no agent watches the talks. When the panel says "No agent is found watching", ask yours to "watch the talks of this change". After upgrading, restart the agent's MCP server too.

## Where data is kept

| What | Where | Content |
|---|---|---|
| store | `<repository>/.git/yugao/yugao.db` (and `-wal`, `-shm`) | Changes, threads, comments, sending operations. One per repository |
| store copies | `<repository>/.git/yugao/backups/yugao-v<version>-<time>-<random>.db` | Copies made before migrating the store format |
| sending lock | `<repository>/.git/yugao/send.lock` | So that only one process sends at a time |
| other people's PRs | refs `refs/yugao/pr/<number>/` (see them with `git for-each-ref refs/yugao/`) | The fetched head and base, and previous heads (`keep/`) |
| settings | `$XDG_CONFIG_HOME/yugao/config.toml` (usually `~/.config/yugao/config.toml`) | `[ui] theme`, `[ui] editor`, `[review] reviewers`, `[review] send`, `[review] approve_proposal`, `[store] migrate`, `[open] command`, `[merge] cleanup`, `[agent] auto_request` |
| cross-repository screen registrations | `$XDG_CONFIG_HOME/yugao/folders.toml` | Folders, and the names and `owner/name` of the repositories directly under them |
| approval key | `$XDG_CONFIG_HOME/yugao/approval.key` (0600) and `revoked-approvals` next to it | Signatures for approvals and connections to PRs. Created at the first approval |
| agent pull-in count | `$XDG_STATE_HOME/yugao/agent-sync.json` (usually `~/.local/state/yugao/`) | Counts the 30 an hour for `sync_reviews` |
| the overview's split and the diff's columns | `$XDG_STATE_HOME/yugao/tui-layout.json` (0600) | Only how wide the left of the TUI's overview is (20–80, in percent) and whether the diff is side by side (`\|`). Deleting it brings back 40% and one column |
| the Chrome extension | `$XDG_DATA_HOME/yugao/chrome/` (usually `~/.local/share/yugao/chrome/`), and `NativeMessagingHosts/io.github.amasok.yugao.json` in Chrome's settings | What `yugao chrome install` puts in place. No talks are in it. Delete it with `yugao chrome uninstall` |
| writes from Chrome | `$XDG_STATE_HOME/yugao/chrome-writes.json` (0600) | Counts the 10 a minute and 120 an hour |

`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME`, `XDG_STATE_HOME` and `HOME` are used only when they are absolute paths. A relative XDG variable is ignored and the default under `HOME` is used; when `HOME` is empty or relative, yugao does not run and stops with exit code 2 (except `version`).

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
- If you start reviewing again after this, changes with opened PRs are no longer visible to yugao. To continue, connect the PR again with `N` in the list (start from a PR) or `B` on the overview of a newly started change.

### Going back to an earlier version

Once the store format has been migrated, an older yugao cannot open it. Stop every yugao, go back to the older version, move `yugao.db` and the `yugao.db-wal` and `yugao.db-shm` next to it in `$(git rev-parse --git-common-dir)/yugao/` out of the way, and put the copy from `backups/` in place under the name `yugao.db`. Anything written after the migration is lost ([Upgrading](install.md#upgrading-the-store-format)).

When there are several copies, use the newest one (the one with the latest time in its name). A store put back from a copy is not migrated by `[store] migrate = "auto"` (a copy of the same version is already there); migrate it with `enter` → `y`.

### "[store] migrate is not used" is shown, or nothing is migrated automatically

Why `[store] migrate = "auto"` ([Migrating automatically on opening](tui.md#migrating-automatically-on-opening-store-migrate)) was not used follows the message. In every case `enter` → `y` still migrates as before.

- "this build is not a release": it has no effect in a yugao made with `go install` or `go build`. Use a release binary (Homebrew, the release page).
- Someone else can write `config.toml`, it is inside a repository, or it has a mistake: make it `chmod 600`, put it outside the repositories, fix the mistake. When a repository's name is shown in parentheses, the places of that registration cannot be checked (look at its row with `R`).
- A row that is not migrated with nothing said has its reason on its row in the repositories screen (`R`): "a bare repository is not migrated by itself", "a copy made before (version n) is there, so it is not migrated by itself", "not migrated by itself: …". When started pointing at a place (`yugao tui acme/api#42` and the like), nothing is migrated in that run.

### `O` does nothing, or "[open] command is not used" is shown

`O` on the overview ([Handing the pull request to your own command](tui.md#handing-the-pull-request-to-your-own-command-o)) works only while the setting `[open] command` is used.

- Nothing happens: there is no setting (`[open]` has no `command`, or an empty array). It does not work on screens other than the overview (tab `1`) nor on the dashboard's rows. Reopen yugao after changing the settings.
- "[open] command is not used: …": why follows. Others can write `config.toml`, it is inside a repository (where a link leads counts too), or its links cannot be followed → `chmod 600`, keep it outside any repository. "there is no {target}", "there is an unknown mark …", "the first must be a name looked up in PATH or an absolute path" and the like are mistakes in how it is written ([how to write it](tui.md#handing-the-pull-request-to-your-own-command-o)). "config.toml has a mistake" is a mistake in another setting.
- "no pull request yet": the change has no pull request yet. "the pull request's repository (owner/name) is not known: nothing was run": the repository is not registered (opened as one repository's screen only), or its registration has no `owner/name`. Open it from the dashboard.
- "… was not found": the program is not in the `PATH` yugao was started with. An absolute path can be written instead.
- "… could not be run (…): …": it was found but could not be run. Why follows (no permission to execute it, found through a relative element of `PATH`, and the like: a program found through a relative element of `PATH` is not run).
- "… is still running; no longer waiting for it": it did not end in 60 seconds. The command is not stopped: stop it yourself if you do not want it.
- "… failed (exit n, …)": the command ended with something other than 0. What follows is the first line it wrote to its standard error. No terminal is handed over, so tools that use the screen do not work.

### Recreating the approval key

If you delete `approval.key`, a new one is created at the next approval. Approvals signed with the previous key that have not been sent are held with "the approval's signature does not match …", and yugao can no longer tell which PR each change belongs to either (connect them again with `B` on the overview). Keep the key outside the repository (a key inside the repository is not used).

### "the list of revocations (revoked-approvals) nears its limit"

The list of the approvals done or discarded is past nine tenths of its limit (4 MiB, some 100,000 approvals). At the limit, the revocation of an approval done can no longer be recorded, and an approval can no longer be discarded or approved again. Stop every yugao, then delete **both** `approval.key` and `revoked-approvals`. **Do not delete `revoked-approvals` alone** (a discarded approval could become one that can be sent again). The key and the list are shared by every repository you use yugao in, so this affects all of them. As in "Recreating the approval key" above, approve again what has not been sent and connect the PRs again. Register the Web approval keys (passkeys) again too, with `W` in the TUI.

### Redoing the cross-repository screen registrations

Unregister with `x` on the cross-repository screen and choose again with `a`. Deleting `folders.toml` removes all registrations (the repositories' data is not deleted).

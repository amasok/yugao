# Getting started

[日本語](../getting-started.md)

One straight path: install, go once through your first self-review in a repository in a temporary folder, then open a PR from your own repository. The side roads (release binaries, upgrading) are in [Install](install.md), and what happens after the PR is opened is in [Workflow](workflow.md).

## 1. Install

yugao runs on macOS and Linux (amd64, arm64).

```sh
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.5 or later
yugao version
```

Put the `go install` target (usually `~/go/bin`) on your `PATH`. To use a release binary, see [Install](install.md#downloading-a-release).

### Display language

The TUI, the CLI's output and help, the MCP tools' descriptions and results, and the web approval page are shown in Japanese or English. The first of these that decides wins:

1. The environment variable `YUGAO_LANG`: `ja` or `en` (a locale such as `ja_JP.UTF-8` is read too; other values are ignored)
2. `[ui] language` in the settings file (`$XDG_CONFIG_HOME/yugao/config.toml`): `"ja"`, `"en"` or `"auto"` (`"auto"` when not written)
3. With `"auto"`, the locale: the first non-empty one of `LC_ALL`, `LC_MESSAGES` and `LANG`. Japanese when its language part (before `_`, `.` or `@`) is `ja`; English otherwise and when none is set

To use yugao in Japanese in a terminal whose locale is not Japanese, or for an MCP server started by an app without `LANG`, write it in the settings file:

```toml
[ui]
language = "ja"
```

To change it once, pass the variable, as in `YUGAO_LANG=en yugao status`.

## 2. Log in with `gh`

yugao keeps no token of its own. When it opens a PR or pulls in reviews, it borrows the token from `gh auth token`.

```sh
gh auth login
gh auth status
```

- The local rounds in steps 3 and 4 below need no login. You need it from step 5 (opening a PR).
- If you keep your repositories with [ghq](https://github.com/x-motemen/ghq), `yugao repos search <owner>` finds GitHub repositories, `yugao repos add <owner/name>` registers them for the cross-repository screen, and `yugao repos get <owner/name>` fetches one that is not on this computer (they run after you confirm on the terminal; [cli.md](cli.md#repos-the-global-registration), [Install](install.md#what-it-works-with-gh-and-ghq)).
- The token is sent only to `https://api.github.com/graphql`. Pushing is left to git, which uses your git authentication (credential helper, SSH keys) as it is ([Token](github.md#token)).

## 3. Try it in a repository in a temporary folder

First do one full round in a repository you can throw away. yugao's data (the store) is created only in that repository's `.git/yugao/yugao.db`, so deleting the folder leaves nothing behind.

```sh
cd "$(mktemp -d)"
git init -b main hello && cd hello
printf 'package main\n\nfunc main() {}\n' > main.go
git add . && git commit -m init

# From here on you play the agent (usually Claude Code or another agent does this)
git switch -c feat/greet
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello") }\n' > main.go
git commit -am "Print hello"
yugao review start --title "Say hello" --body "Print hello from main"
```

`yugao review start` makes the current branch (`feat/greet`) a review against the default branch (`main`) and passes the turn to you.

```text
Started a review: chg_01M95E3RDDVH4E6D29WRN41GYM (feat/greet → main)
user's turn
Next: The user is reviewing. Wait with yugao review wait. …
```

## 4. Review in the TUI and hand it to the agent

Open the TUI in the same folder. Opened inside a repository, it starts on the dashboard of that repository alone. `not registered (register it with a to see it outside the repository too)` shows on top; you can use it as it is (register it with `a` to see it when you open yugao outside the repository too; see [tui.md](tui.md)).

```sh
yugao
```

| Key | What it does |
|---|---|
| `enter` | On a change's line, open its overview |
| `d` | In the overview, open the diff |
| `j`/`k` | Move between lines |
| `c` | Write a comment on a diff line (`ctrl+s` saves it; on your own change the agent sees it at once; `ctrl+e` opens `$EDITOR`) |
| `q` | Go back to the previous screen (quits on the dashboard) |
| `s` | In the overview, hand the turn to the agent (confirm with `y`) |
| `?` | The keys of the current screen |

1. Press `3` to show the section `3 local changes`, press `enter` on the line of the change on `feat/greet`, then `d` in the overview.
2. On the line `+ func main() …`, press `c`, write something like "add an exclamation mark too", and press `ctrl+s`. What you write is a talk with the agent, and the agent sees it as soon as you save it.
3. Press `1` to go back to the overview, then `s` → `y` to hand it to the agent. The turn moves to the agent.

In another terminal, play the agent.

```sh
yugao review wait            # wait until it is the agent's turn (exit code 3 on timeout)
yugao thread list --needs-agent
```

```text
th_01M95E414DCM96H7M52Q521MJ2  [open]  main.go:5 (RIGHT)  ← waiting for the agent
  ── user (user:tui)  cm_01M95E414D8C80XR4RTDHZ3KFB
     add an exclamation mark too
```

Fix it, write the thread's id in a commit trailer, mark the thread addressed, and then ask again. Write the full id in the trailer (starting with `th_`); the last six characters alone do not link it. Below, the id from the output above is put into a variable (without `jq`, copy the whole id from the output and set `TH=th_…`). `thread addressed` needs either an explanation of the fix (`--body`) or the oid of a fix commit you could not write the trailer in (`--commit`). Commits with the trailer are linked as fix commits at `review request`.

```sh
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello!") }\n' > main.go
TH=$(yugao thread list --needs-agent --json | jq -r '.threads[0].id')
git commit -am "Add an exclamation mark" -m "Yugao-Thread: $TH"
yugao thread addressed "$TH" --body "Added an exclamation mark"
yugao review request --message "Added an exclamation mark"
```

The TUI's overview shows the agent's summary and the fix commit (as `→ th_521MJ2`, the last six characters of the id). Press `R` on the diff screen to switch to the "since last time" range and read only what changed after you handed it over. Open the thread (`t` → `enter`) and press `X` to resolve it if it looks good.

## 5. Open a PR

The temporary repository from steps 3 and 4 has no GitHub remote, so `P` on the overview refuses with "not a GitHub repository". Open PRs from your own repository that has a GitHub remote, after the same steps.

1. Press `P` on the overview. yugao asks GitHub about you and the repository, and opens the list of [what to send](tui.md#what-to-send-s) on the row of the pull request.
2. Open the push (its target, the diff of its commits, and the hooks and git settings that run on it) and the title and body with `enter`, read them to the end, and put them in with `space`. `e` edits the title and body. `D` makes it a draft.
3. Press `y` to approve; the branch is pushed and the PR is created. The overview shows `push ✓ → create the pull request ✓ #13 https://github.com/…`. Press `esc` to cancel and nothing is sent.

The whole screen and its keys are in [The TUI's what to send](tui.md#what-to-send-s), and how it is sent is in [Working with GitHub](github.md#opening-a-pr).

## 6. Connect your agent

Usually Claude Code or another agent plays the agent's part in steps 3 and 4.

```sh
claude mcp add yugao -- yugao mcp    # let it use the MCP tools (the CLI alone is fine too)
```

Paste the workflow block into the repository's `CLAUDE.md` (or `AGENTS.md`) ([The block to paste into CLAUDE.md](agents.md#the-block-to-paste-into-claudemd)). To use yugao from an agent inside Docker Sandboxes (sbx), see [Using it in sbx](agents.md#using-it-in-docker-sandboxes-sbx).

## 7. What to read next

- After opening a PR (responding to incoming reviews, merging) and other people's PRs: [Workflow](workflow.md)
- Screens and keys: [TUI](tui.md)
- The agent's tools and commands: [MCP server](mcp.md), [CLI](cli.md), [Working with agents](agents.md)
- Something does not work: [Troubleshooting](troubleshooting.md)

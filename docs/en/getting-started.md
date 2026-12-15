# Getting started

[日本語](../getting-started.md)

One straight path: install, go once through your first self-review in a repository in a temporary folder, then open a PR from your own repository. The side roads (release binaries, upgrading) are in [Install](install.md), and what happens after the PR is opened is in [Workflow](workflow.md).

## 1. Install

yugao runs on macOS and Linux (amd64, arm64).

```sh
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.4 or later
yugao version
```

Put the `go install` target (usually `~/go/bin`) on your `PATH`. To use a release binary, see [Install](install.md#downloading-a-release).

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
レビューを始めました: chg_01M95E3RDDVH4E6D29WRN41GYM (feat/greet → main)
ユーザーの番
次に: ユーザーがレビューしています。yugao review wait で待ってください。…
```

(The output is in Japanese: "Review started: … / The user's turn / Next: the user is reviewing. Wait with yugao review wait.")

## 4. Review in the TUI and hand it to the agent

Open the TUI in the same folder. Opened inside a repository, it starts on that repository's screen of pull requests and changes. 「登録していません」 (not registered) shows on top; you can use it as it is (register it with `a` to see it when you open yugao outside the repository too; see [tui.md](tui.md)).

```sh
yugao
```

| Key | What it does |
|---|---|
| `enter` | On a change's line, open its overview |
| `d` | In the overview, open the diff |
| `j`/`k` | Move between lines |
| `c` | Write a comment on a diff line (`ctrl+s` saves it as a draft; `ctrl+e` opens `$EDITOR`) |
| `q` | Go back to the previous screen (quits on the screen of pull requests and changes) |
| `s` | In the overview, hand your drafts to the agent (confirm with `y`) |
| `?` | The keys of the current screen |

1. On the line `● あなたの番  feat/greet → main` (your turn) in the 「自分の変更」 (my changes) section, press `enter`, then `d` in the overview.
2. On the line `+ func main() …`, press `c`, write something like "add an exclamation mark too", and press `ctrl+s`. The agent cannot see a draft until you hand it over.
3. Press `q` to go back to the overview, then `s` → `y` to hand it to the agent. The turn moves to the agent.

In another terminal, play the agent.

```sh
yugao review wait            # wait until it is the agent's turn (exit code 3 on timeout)
yugao thread list --needs-agent
```

```text
th_01M95E414DCM96H7M52Q521MJ2  [未解決]  main.go:5 (RIGHT)  ← エージェントの対応待ち
  ── ユーザー (user:tui)  cm_01M95E414D8C80XR4RTDHZ3KFB
     感嘆符も付けて
```

(`未解決` = unresolved, `エージェントの対応待ち` = waiting for the agent, `ユーザー` = the user; the comment says "add an exclamation mark too".)

Fix it, write the thread's id in a commit trailer, mark the thread addressed, and then ask again. Write the full id in the trailer (starting with `th_`); the last six characters alone do not link it. Below, the id from the output above is put into a variable (without `jq`, copy the whole id from the output and set `TH=th_…`). `thread addressed` needs either an explanation of the fix (`--body`) or the oid of a fix commit you could not write the trailer in (`--commit`). Commits with the trailer are linked as fix commits at `review request`.

```sh
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello!") }\n' > main.go
TH=$(yugao thread list --needs-agent --json | jq -r '.threads[0].id')
git commit -am "Add an exclamation mark" -m "Yugao-Thread: $TH"
yugao thread addressed "$TH" --body "Added an exclamation mark"
yugao review request --message "Added an exclamation mark"
```

The TUI's overview shows the agent's summary and the fix commit (as `→ th_521MJ2`, the last six characters of the id). Press `R` on the diff screen to switch to the "since last time" range and read only what changed after you handed it over. Open the thread (`t` → `enter`) and press `x` to resolve it if it looks good.

## 5. Open a PR

The temporary repository from steps 3 and 4 has no GitHub remote, so `P` on the overview refuses with 「GitHub のリポジトリではありません」 (not a GitHub repository). Open PRs from your own repository that has a GitHub remote, after the same steps.

1. Press `P` on the overview. yugao asks GitHub about you and the repository, and shows the confirmation screen.
2. On the confirmation screen, check the push target, base and head, title and body, the commits to push, and "what runs on push" (`push のときに動くもの`: hooks and git settings). `e` edits the title and body. `D` makes it a draft.
3. Press `y` to approve; the branch is pushed and the PR is created. The overview shows `push ✓ → PR の作成 ✓ #13 https://github.com/…` (PR created). Press `esc` to cancel and nothing is sent.

The whole screen and its keys are in [The TUI's confirmation screen](tui.md#confirmation-screen-opening-a-pr), and how it is sent is in [Working with GitHub](github.md#opening-a-pr).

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

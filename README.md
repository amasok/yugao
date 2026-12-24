# yugao

[![Go](https://img.shields.io/github/go-mod/go-version/amasok/yugao)](go.mod)

> Review GitHub PRs locally first. Go back and forth with your agent over its changes on your own machine, and send to GitHub only what you approve. A TUI, a CLI and an MCP server.

[日本語](README.ja.md)

**User guide site** (search, guides, key cheat sheet): https://amasok.github.io/yugao/en/

![yugao's TUI: opening the overview of a change the agent handed back, writing a comment on a line of the diff, reading only what changed "since last time", and handing it to the agent](docs/images/en/demo.gif)

<sub>The repository, branches and comments in the recording are made up ([scripts/demodata](scripts/demodata/try.sh)).</sub>

> [!NOTE]
> The TUI, the CLI (its help too), the MCP server and the web approval page speak English or Japanese: Japanese when the locale is Japanese, English otherwise. To choose, write `[ui] language = "en"` or `"ja"` in the settings file, or set `YUGAO_LANG` ([Display language](docs/en/getting-started.md#display-language)). The [user guides](docs/en/README.md) are in English.

When you hand implementation to Claude Code or another agent, you often end up going back and forth on GitHub many times after the PR is opened. yugao moves that back-and-forth to your terminal, and sends to GitHub only what you looked at and approved on a confirmation screen.

## What it does

| You want to | With yugao | Way in |
|---|---|---|
| Read the agent's change before the PR | Comment on diff lines and hand them over with `s`. When the agent has fixed them, read only the diff "since last time". Threads stay only in `.git/yugao/yugao.db` and never appear on the PR | TUI (you), CLI / MCP (the agent) |
| Send to GitHub only what you approve | Pushes, creating PRs, replies, resolving, review requests and merges are sent only when you look at the content on a confirmation screen (the commits to push, the hooks and git settings that run on push, the full body) and press `y` | TUI only (the agent's tools cannot write to GitHub) |
| Never send twice, even when unsure it was sent | When a response is cut off, yugao checks GitHub to reconcile; if it cannot tell, it holds the operation and checks again next time ([reconciling](docs/en/github.md#when-it-is-unclear-whether-it-was-sent-reconciling)) | (automatic) |
| Respond to incoming reviews and merge | Pull in the PR's comments, choose the threads to hand over, read the replies the agent drafted before sending them, and merge when CI and approval are in place | TUI, CLI `thread draft-reply`, MCP `draft_reply` / `sync_reviews` |
| Read other people's PRs | Fetch the head without checking it out, draft line comments and a body, and send an approval or a change request in one go | TUI `O`, MCP `start_review` with `pr` |
| Work with an agent in a sandbox | An agent inside Docker Sandboxes (sbx) sees yugao on the host through the MCP gateway. Your token never enters the sandbox, and approvals carry a signature from a key only the host has | MCP |
| See many repositories at once | Open yugao in a folder that is not a repository: the changes in the repositories you registered and the PRs you were asked to review, in one list. The state can also be read with `status` | TUI, CLI `yugao status`, MCP `get_status` (its repository only; when the group watch is added with `--tools`) |

How each scene goes, step by step, is in [Use cases](docs/en/usecases.md).

## How it works

```mermaid
sequenceDiagram
    participant A as Agent (CLI, MCP)
    participant Y as yugao (.git/yugao/yugao.db)
    participant U as You (TUI)
    participant G as GitHub
    A->>Y: commit on a branch, start_review
    U->>Y: comment on the diff (the agent sees it at once), hand over with s
    A->>Y: receive with wait_for_review, fix, request_review
    U->>Y: read the diff since last time, resolve
    U->>G: P → y on the confirmation screen (push and create the PR)
    G-->>Y: pull in incoming reviews (read only)
    U->>G: replies and the merge, also with y on a confirmation screen
```

The author is decided by the way in (the TUI is `user:tui`, the CLI is `agent:cli`, MCP is `agent:mcp:<client name>`). The agent's ways in cannot write to GitHub and cannot see your drafts.

| The list | The overview | The diff since last time |
|---|---|---|
| ![The list of changes](docs/images/en/tui-list.png) | ![The overview of a change](docs/images/en/tui-overview.png) | ![The diff since last time](docs/images/en/tui-diff.png) |

## Install

A single Go binary that runs on macOS and Linux (amd64, arm64).

```sh
brew install --cask amasok/tap/yugao                  # Homebrew (macOS, Linux)
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.4 or later
```

If Homebrew refuses because it does not trust the tap, run `brew trust --cask amasok/tap/yugao` and install again. Release binaries and how to verify them are in [Install](docs/en/install.md). To open PRs and pull in reviews, log in with [`gh`](https://cli.github.com/) (yugao borrows the token from `gh auth token`).

## Getting started (the first time)

```sh
gh auth login                                  # needed to open PRs
claude mcp add yugao -- yugao mcp              # show the tools to Claude Code (not needed if you use only the CLI)

# The agent works on a branch, commits, then starts a review
yugao review start --title "Say hello" --body "Print hello from main"

# You open the TUI in the repository (press ? when unsure; q goes back or quits)
yugao
```

| You (TUI) | The agent (CLI / MCP) |
|---|---|
| In the list `enter` → `d` for the diff → `c` on a line, `ctrl+s` to save (the agent sees it at once) | |
| `s` → `y` on the overview to hand it over | Receives it with `yugao review wait` (`wait_for_review`), fixes, then `yugao review request` (`request_review`) |
| `R` in the diff to read "since last time"; when it looks good, `P` on the overview → `y` on the confirmation screen | |

Trying it in a repository in a temporary folder is described in [Getting started](docs/en/getting-started.md), and what happens after the PR is opened, up to the merge, in [Workflow](docs/en/workflow.md).

## Three ways in

| | Used by | Good for | Start with | Docs |
|---|---|---|---|---|
| TUI | You | Reading diffs, commenting, handing over to the agent, approving on confirmation screens and sending to GitHub | `yugao` | [docs/en/tui.md](docs/en/tui.md) |
| CLI | Agents (and scripts) | Starting a review, waiting, answering threads, `--json`, the read-only `status` and `approval show` | `yugao --help` | [docs/en/cli.md](docs/en/cli.md) |
| MCP | Claude Code and other agents | The same as the CLI, as tools (18), pulling in reviews (`sync_reviews`), starting a review of someone else's PR | `claude mcp add yugao -- yugao mcp` | [docs/en/mcp.md](docs/en/mcp.md) |
| Web | You | Seeing the confirmation screens in your own browser and approving them with Touch ID (off by default) | `yugao web` | [docs/en/web.md](docs/en/web.md) |

## Documentation

The contents are in [docs/en/README.md](docs/en/README.md) (getting started, use cases, workflow, each way in, how to work with agents, working with GitHub, troubleshooting). The design is in [openspec/](openspec/) and [docs/design/](docs/design/) (Japanese).

## License

[MIT](LICENSE)

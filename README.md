# yugao

[![Go](https://img.shields.io/github/go-mod/go-version/amasok/yugao)](go.mod)

> Review GitHub PRs locally first. Go back and forth with your agent over its changes on your own machine, and send to GitHub only what you approve. A TUI, a CLI and an MCP server.

[日本語](README.ja.md)

When you hand implementation to Claude Code or another agent, you often end up going back and forth on GitHub many times after the PR is opened. yugao moves that back-and-forth to your terminal. The rounds with the agent stay local, and GitHub receives only the pushes, PRs, replies and merges you looked at and approved on a confirmation screen.

```
 yugao ─ レビュー                                             あなたの番 1 ・ エージェントの番 1
 ──────────────────────────────────────────────────────────────────────────────────────────────
 ▶ ● あなたの番    feat/greet → main         ラウンド 1  未解決 0              たった今
   ◆ エージェント   fix/termsafe → main  PR #15  レビュー待ち  未対応 0  CI ✓   12 分前に渡した
   ○ PR #34 octocat  Fix parser                                新しい push      5 分前
 ──────────────────────────────────────────────────────────────────────────────────────────────
  enter 開く  N PR から始める  O ほかの人の PR  g 取り込む  / 絞り込み  ? ヘルプ  q 終わる
```

```
 feat/greet → main  範囲: [全体] 154be03…33e544c                                 main.go (1/1)
 ──────────────────────────────────────────────────────────────────────────────────────────────
   @@ -1,3 +1,5 @@
     1    1   package main
     2    2
     3      - func main() {}
          3 + import "fmt"
 ▌        4 +
      ┃ ✎ あなた (下書き)                                                  th_5RYQKZ (下書き)
      ┃   改行のあとに感嘆符も
          5 + func main() { fmt.Println("hello") }
 ──────────────────────────────────────────────────────────────────────────────────────────────
  下書きを保存しました (s でエージェントに渡すまで、エージェントには見えません)
```

<sub>The screens are copied as text. The repositories and people's names are made up for explanation. The screens are in Japanese: the first is the list (`あなたの番` = your turn, `エージェント` = the agent's turn, `ほかの人の PR` = other people's PRs); the second is the diff, with a draft comment by you (`あなた (下書き)`) and the message "draft saved (the agent cannot see it until you hand it over with s)".</sub>

> [!NOTE]
> CLI help (`--help`) and the [user guides](docs/en/README.md) are in English. The TUI and the other CLI output are in Japanese for now; the guides quote them in Japanese and give the meaning in English.

## Features

- **Review rounds stay local.** Write comments on diff lines and hand them to the agent with `s`. The agent fixes them and asks again, and you read only the diff "since last time". Threads and comments are kept only in the repository's `.git/yugao/yugao.db` and never appear on the PR.
- **Only what you approve is written to GitHub.** Pushes, creating PRs, replies, resolving threads, review requests and merges are sent only when you look at the content on a confirmation screen in the TUI (the commits to push, the hooks and git settings that run on push, the full text of the body) and press `y`. None of the agent's tools write to GitHub.
- **Never sent twice, even when it is unclear whether it was sent.** When a response is cut off, yugao checks GitHub to reconcile. If it cannot tell, it holds the operation and checks again next time ([Working with GitHub](docs/en/github.md#when-it-is-unclear-whether-it-was-sent-reconciling)).
- **Respond to incoming reviews locally too.** Pull in the comments that arrived on the PR, choose the threads to hand to the agent, and read the replies the agent drafted before sending them. When CI and approval are in place, merge from the confirmation screen.
- **Read other people's PRs locally.** Fetch a PR's head without checking it out, draft line comments and a body, and send an approval or a change request in one go.
- **Works with agents inside a sandbox.** An agent inside Docker Sandboxes (sbx) sees yugao on the host through the MCP gateway. Your GitHub token never enters the sandbox, and approvals carry a signature from a key only the host has.
- **Repositories under a folder, together.** Open yugao in a folder that is not a repository, and the changes in the repositories you registered and the PRs you were asked to review show up in one list.

## Install

A single Go binary that runs on macOS and Linux (amd64, arm64).

```sh
go install github.com/amasok/yugao/cmd/yugao@latest   # Go 1.27.4 or later
```

Release binaries and how to verify them are in [Install](docs/en/install.md). To open PRs and pull in reviews, log in with [`gh`](https://cli.github.com/) (yugao borrows the token from `gh auth token`).

## Getting started (the first time)

```sh
gh auth login                                  # needed to open PRs
claude mcp add yugao -- yugao mcp              # show the tools to Claude Code (not needed if you use only the CLI)

# The agent works on a branch, commits, then starts a review
yugao review start --title "Say hello" --body "Print hello from main"

# You open the TUI in the repository (press ? when unsure; q goes back or quits)
yugao
```

1. In the list, press `enter` to open the change and `d` to read the diff. Press `c` on a line to write a comment, and `ctrl+s` to save it as a draft.
2. Go back to the overview and press `s` to hand it to the agent. The agent receives it with `yugao review wait` (MCP: `wait_for_review`), fixes things and asks again.
3. When it looks good, press `P` on the overview. Check the content on the confirmation screen and press `y`; the branch is pushed and the PR is created.

Trying it in a repository in a temporary folder is described in [Getting started](docs/en/getting-started.md), and what happens after the PR is opened, up to the merge, in [Workflow](docs/en/workflow.md).

## Three ways in

| | Used by | Good for | Start with | Docs |
|---|---|---|---|---|
| TUI | You | Reading diffs, commenting, handing over to the agent, approving on confirmation screens and sending to GitHub | `yugao` | [docs/en/tui.md](docs/en/tui.md) |
| CLI | Agents (and scripts) | Starting a review, waiting, answering threads, `--json`, the read-only `status` | `yugao --help` | [docs/en/cli.md](docs/en/cli.md) |
| MCP | Claude Code and other agents | The same as the CLI, as tools (14), pulling in reviews (`sync_reviews`), starting a review of someone else's PR | `claude mcp add yugao -- yugao mcp` | [docs/en/mcp.md](docs/en/mcp.md) |

The author is decided by the way in (the TUI is `user:tui`, the CLI is `agent:cli`, MCP is `agent:mcp:<client name>`). The agent's ways in (CLI and MCP) cannot write to GitHub and cannot see your drafts.

## Documentation

The contents are in [docs/en/README.md](docs/en/README.md) (getting started, workflow, each way in, how to work with agents, working with GitHub, troubleshooting). The design is in [openspec/](openspec/) and [docs/design/](docs/design/) (Japanese).

## License

[MIT](LICENSE)

# yugao documentation (English)

These pages are in English. The Japanese pages are in [docs/README.md](../README.md) (Japanese).

The Japanese pages are the originals; these are translations kept in step with them. yugao itself speaks English or Japanese (see [Display language](getting-started.md#display-language)); these pages quote its English messages.

The pages are ordered: the first run, the use cases, the workflow, each way in, how it works, and what to do when something goes wrong. If you are new, start with [First run (5 minutes)](guide/start.md).

## Guides

- [Guides](guide/README.md): first run (5 minutes), one page per thing to do, the [key cheat sheet](guide/keys.md) and the [glossary](guide/glossary.md). They can be searched on the [user guide site](https://amasok.github.io/yugao/en/)

## Start here

- [Getting started](getting-started.md): install → log in with `gh` → the first self-review in a repository in a temporary folder → open a PR
- [Install](install.md): release binaries, `go install`, upgrading (the store format), the registration file of the cross-repository screen

## Use cases

- [Use cases](usecases.md): for each scene, who wants what → how it goes in yugao → the screens and commands (reading the agent's change before the PR, responding to incoming reviews, a teammate's PR, a sandbox, asking an agent, many repositories)

## Workflow

- [Workflow](workflow.md): self-review your agent's changes and open a PR (stage 1) → respond to incoming reviews and merge (stage 2) → review other people's PRs (stage 3)

## Ways in

- [TUI](tui.md): the cross-repository screen, other people's PRs, the keys, the conversation with the agent (`5`, `A`), diff ranges and fix commits, the confirmation screens (opening a PR, sending replies, merge, fast-forward)
- [CLI (for agents)](cli.md): `review`, `thread`, `diff`, `status --json`, `approval show`, `approval list`, exit codes. `yugao <command> --help` covers the same.
- [MCP server](mcp.md): the 18 tools (19 with other repositories allowed by `[mcp] repos`) and the `ask_review` prompt, `[mcp] repos`, other people's PRs, `sync_reviews`, limits, Docker Sandboxes (sbx)
- [Approving in the browser](web.md): turning `yugao web` on, registering a key (passkey) with the TUI's `W`, using it, its protections, browsers
- [Asking from Chrome](chrome.md): `yugao chrome install`, asking under a line, the side panel, showing and hiding it, when GitHub changes its screens, upgrading, its protections
- [Working with agents](agents.md): the block to paste into CLAUDE.md, after opening a PR, other people's PRs, permission settings, using it in sbx, asking an agent about a review (`[agent]`)

## How it works

- [Working with GitHub](github.md): the token, pulling in, opening a PR, sending replies, when it is unclear whether something was sent (reconciling), merge, the sending states, protecting against an agent inside a sandbox, fast-forward

## When something goes wrong

- [Troubleshooting](troubleshooting.md): common questions, where data is kept and how to delete it or start over, what to look at when something may not have been sent or was held

## In Japanese only

- [Design](../design/README.md), [Requirements](../requirements.md) and [openspec](../../openspec/) (Japanese)
- The development rules and check commands are in [CLAUDE.md](../../CLAUDE.md) (Japanese)

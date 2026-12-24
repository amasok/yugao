# Use it with a sandbox

[日本語](../../guide/sandbox.md)

**What you get**: an agent isolated in [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) (`sbx`) uses yugao. Your GitHub token does not go into the sandbox.

**What you need**: `sbx`, and yugao installed outside the sandbox (on the host).

yugao runs on the host, and the agent in the sandbox sees only its tools.

## 1. Add it on the host

Run this in a terminal on the host. `--dir` is the folder of the repository to review.

```sh
sbx mcp add yugao --command "$(command -v yugao)" --args mcp --dir ~/src/myrepo
```

## 2. Put it in the sandbox

For a new one:

```sh
sbx run claude --static-mcp yugao ~/src/myrepo
```

For one already running:

```sh
sbx mcp load yugao --sandbox <sandbox name>
```

Paste [the block with the way to work](claude-code.md#2-teach-it-the-way-to-work) into the repository's `CLAUDE.md`.

## 3. Read and approve on the host

```sh
cd ~/src/myrepo && yugao
```

The rest is the same as [Read a change before the PR](self-review.md). Only what you approve on the host's screen is sent to GitHub.

## Please do not

**Do not run yugao inside the sandbox.** If another version in there writes to the data, the host's yugao may not open it any more.

## If it does not work

- **It says the names of tools collide**: another MCP server has a tool of the same name. Add it again with `--args "mcp,--tool-prefix,yugao_"`.
- **A change of another branch shows**: yugao looks at the branch of the `--dir` folder. Ask the agent to give the branch's name (`head`) when it starts a review.
- **It says the store was created by a newer version**: another version runs in the sandbox. See "Please do not" above.

In detail: [Using it in Docker Sandboxes (sbx)](../agents.md#using-it-in-docker-sandboxes-sbx), [What is protected from the sandbox](../agents.md#what-is-protected-from-the-sandbox)

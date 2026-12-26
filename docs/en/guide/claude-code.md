# Connect Claude Code

[日本語](../../guide/claude-code.md)

**What you get**: Claude Code starts reviews by itself, reads your comments, fixes them and gives the turn back. The agent cannot send anything to GitHub.

**What you need**: [yugao](start.md#1-install) and Claude Code.

## 1. Add the MCP server

In the folder of the repository, run:

```sh
claude mcp add yugao -- yugao mcp
```

Restart Claude Code. If `/mcp` shows `yugao` connected, it is done.

## 2. Teach it the way to work

Paste [the block for CLAUDE.md](../agents.md#the-block-to-paste-into-claudemd) into the repository's `CLAUDE.md` as it is. For another agent, paste it into `AGENTS.md` or the like.

The agent now starts a review in yugao instead of opening a pull request.

## 3. Fewer questions

yugao's tools do not write to GitHub, so you can allow them all together. In return, have Claude Code ask before the ways that go around yugao. Write this in `.claude/settings.json`.

```json
{
  "permissions": {
    "allow": ["mcp__yugao"],
    "ask": ["Bash(git push:*)", "Bash(gh:*)", "Bash(sqlite3:*)"],
    "deny": ["Edit(.git/yugao/**)", "Write(.git/yugao/**)"]
  }
}
```

This is not a wall. To really isolate the agent, [use a sandbox](sandbox.md).

## 4. Try it

> Implement … When you are done, start a review with yugao and wait

If the change shows in yugao's "3 local changes", it is connected. Go on with [Read a change before the PR](self-review.md).

## Asking the agent from the screen

- **Ask a question**: `@` on a thread or a line of the diff. The question is already picked: write it and press `ctrl+s`.
- **Give it work**: in the same `@` window, choose a review, fixes, replies or a request in a line, and press `ctrl+s`. It opens on any screen.
- **See what waits for you**: `!`. `esc` goes back to where you were.

Both arrive when the agent is waiting. Before asking, tell it to "wait for my requests in yugao".

## If it does not work

- **`/mcp` says it failed**: `yugao mcp` runs inside a git repository. Start Claude Code in one. Check that `yugao` is on your `PATH`, too.
- **It tries to open a pull request itself**: check that you pasted the block into `CLAUDE.md`.
- **It stopped working after an upgrade**: the old MCP server is still running. Restart Claude Code.
- **You do not want MCP**: the block for `CLAUDE.md` teaches the commands (CLI), too. It works without the server.

In detail: [Working with agents](../agents.md), [MCP server](../mcp.md), [CLI](../cli.md)

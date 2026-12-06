# CLI (for agents)

[日本語](../cli.md)

These are the commands agents use. The author is always `agent:cli`. Every command prints the readmodel JSON with `--json` (strings have terminal control characters removed). The detailed flags, the main `--json` fields and usage examples are in `yugao <command> --help` (in English). How to hand work to agents is in [agents.md](agents.md), and the whole flow is in [Workflow](workflow.md).

The CLI's help is in English; its other messages are in Japanese for now.

`<change>` is a change id (the last six characters are enough), a branch name, or `pr:<number>` (the open change for someone else's PR). If omitted, it is the current branch's change (an open one, or one with an opened PR; changes for other people's PRs are not chosen).

## review

| Command | What it does |
|---|---|
| `yugao review start` | Start a review of a branch (head defaults to the current branch; `--title`, `--body`). `--pr` (someone else's PR) is refused with 「GitHub から取ってくるのは TUI か MCP で」 ("fetch from GitHub in the TUI or MCP") (the CLI runs in the sandbox and cannot reach GitHub) |
| `yugao review list` | List this repository's changes |
| `yugao review show [<change>]` | The change's overview, and what to do next |
| `yugao review describe [<change>]` | Edit the title and description (refused after a PR is opened) |
| `yugao review reviewers [<change>] (--reviewer <name>... \| --clear)` | Propose people (`octocat`) or teams (`<organization>/<team>`) to ask for review on GitHub. Up to 15; replaces the current proposal as a whole; `--clear` removes it. Nothing is sent (requests are made when the user chooses and approves them on a confirmation screen in the TUI). Names of the wrong form, 16 or more, teams of other organizations, and closed changes are all refused, and nothing is written |
| `yugao review request [<change>]` | Done fixing; ask the user to review (only on the agent's turn) |
| `yugao review wait [<change>] [--timeout <seconds>] [--after-publish]` | Wait until it is the agent's turn. With `--after-publish`, on a change with an opened PR it waits until the user hands over comments |
| `yugao review ask [<change>] [--thread <id> \| --path P --line N [--start-line M] [--side LEFT\|RIGHT]] [-q Q]` | Print the text to ask an agent (the question and the material). Does not run the command in the settings ("review ask" below) |

### review ask (printing the assembled text)

`yugao review ask` prints to standard output text of the same shape that the TUI's `A` passes to the agent (a preamble, the material enclosed in markers, and the question). **It does not run the `[agent]` command from the settings** (it works without `[agent]`). The CLI is a way in for agents; running another agent from here would make a loop of agents calling agents, and the time and cost would become invisible. It writes nothing.

- The material is either `--thread` (a thread) or `--path`/`--line` (a diff range at the current head). With neither, it is the whole change. Passing `--thread` and `--path` together is refused.
- The question comes from `--question` (`-q`) or standard input (when it is not a terminal). Up to 2,000 characters.
- The reader is `agent:cli`. **Only what the agent can see (comments the user handed over) is printed.** Even when a person uses it, drafts that were not handed over are not included. To use everything as material, use `A` in the TUI.
- When a person asks from a terminal, run the agent outside the repository and without tools:

```sh
yugao review ask --thread K7W2QX -q "How should I answer this?" | (cd "$(mktemp -d)" && claude -p --tools "" --strict-mcp-config)
```

Running `claude -p` with tools inside the repository removes, by your own hand, the protections the TUI applies (an empty temporary folder, no tools, an environment without tokens). The material includes text from other people's PRs.

## thread

| Command | What it does |
|---|---|
| `yugao thread list [<change>] [--state open\|addressed\|resolved\|all] [--needs-agent] [--origin all\|local\|github]` | Threads (the default `--state open` is unresolved and addressed). `needs_agent: true` marks those waiting for you; `--needs-agent` shows only those. `github` is the copy of GitHub reviews (only those the user handed over) |
| `yugao thread comment [<change>] [--path P --line N [--start-line M] [--side LEFT\|RIGHT]] (--body B \| --body-file F)` | Create a thread on a line (with `--path`) or on the whole change (not sent to GitHub) |
| `yugao thread reply <thread> (--body B \| --body-file F)` | Reply to a thread inside yugao (not sent to GitHub; replies to GitHub threads are `draft-reply`) |
| `yugao thread addressed <thread> [--commit <oid>]... [--body B \| --body-file F]` | Mark addressed (needs either a fix commit or an explanation. Commits with the `Yugao-Thread:` trailer are linked at `review request`, so `--commit` is not needed for them) |
| `yugao thread draft-reply <thread> (--body B \| --body-file F)` | Draft a reply to a GitHub thread (or the conversation thread). Only threads handed over. It is sent when the user approves it. A reply draft the user wrote cannot be replaced. An open thread becomes addressed |
| `yugao thread draft-reply pr:<number> --path P --line N [--start-line M] [--side LEFT\|RIGHT] (--body B \| --body-file F)` | Draft a review line comment on a diff line of someone else's PR. Pass `pr:<number>` (or the change id) (if omitted, it becomes your own change on the current branch). Lines only within the diff's hunks. It is sent when the user approves it |

## diff

`yugao diff [<change>] [--range all|since_review|thread] [--thread <id>] [--path P]`

- `all`: from merge-base to head (the default)
- `since_review`: from the head the user last looked at
- `thread`: the combined diff of the fix commits of the `--thread` thread (from the first parent of the oldest to the newest). For a GitHub thread on someone else's PR, the diff of that file since the thread was started

## status (read-only)

`yugao status [--json]` prints the state of changes and of sending. It writes nothing (it does not create or migrate stores, does not ask GitHub, and has no author). It is meant to be read from outside screens such as dashboards. Approvals are done by opening the TUI (`yugao`).

- Inside a repository, that repository (`mode: "repo"`). In a folder that is not a repository, the repositories registered on the cross-repository screen (`mode: "folder"`). It decides this the same way as the TUI.
- The exit code is 0 when it could print (a repository it cannot read is reported in its `status`). It is 1 only when git fails.
- The CLI only reads files the calling process can already read (`$XDG_CONFIG_HOME/yugao/folders.toml` and each repository's `.git/yugao/yugao.db`). Hiding other repositories from agents is the sandbox's job. MCP's `get_status` returns only the server's repository.

### The `--json` shape (a promise)

While `schema_version` (currently 1) stays the same, the keys below are not removed or renamed, and their meanings and sets of values do not change. Keys may be added (ignore keys you do not know). Removing or changing a key raises `schema_version`.

| Key | Value |
|---|---|
| `schema_version` | 1 |
| `mode` | `repo`, `folder` |
| `read_at` | When it was read (RFC 3339, UTC) |
| `note` | Why there is no registration or it cannot be used (`""` otherwise) |
| `totals` | `changes` (number of rows, not counting `more`), `needs_you` (`user` + `held` + `failed`: what you open in the TUI to approve and so on), `user`, `agent`, `sending`, `held`, `failed`, `pr_closed`, `awaiting` (sum of the GitHub threads awaiting your reply), `more` (changes beyond 50 not made into rows), `repos_unread` (repositories whose `status` is not `ok`) |
| `repos[]` | `name`, `status` (`ok`, `missing`, `nodata`, `unreadable`, `older`, `newer`), `reason` (why, when not `ok`), `version` (the store version for `older` and `newer`), `rows`, `more`, `read_at` |
| `repos[].rows[]` | `repo`, `change_id`, `head`, `base`, `title`, `turn` (`user`, `agent`, `?`), `state` (`open`, `published`, `?`), `round`, `pr_number`, `updated_at`, `unresolved`, `awaiting`, `approval` (`publish_pr`, `respond_pr`, `merge_pr`, `?`), `ops_pending`, `ops_held`, `ops_failed`, `pr_state` (`OPEN`, `CLOSED`, `MERGED`, `?`), `review_decision` (`APPROVED`, `CHANGES_REQUESTED`, `REVIEW_REQUIRED`, `?`), `checks` (`SUCCESS`, `FAILURE`, `ERROR`, `PENDING`, `EXPECTED`, `?`), `synced_at`, `handed_off_at`, `mark` (`failed`, `held`, `sending`, `user`, `agent`, `pr_closed`) |

- Some keys are omitted when they have no value (`reason`, `version`, `more`, `pr_number`, `approval`, `pr_state`, `review_decision`, `checks`, `synced_at`, `handed_off_at`).
- Strings have terminal control characters removed and are cut to 256 characters. Numbers are 0 to 9,999, and 10,000 beyond that. Values not in a fixed set are `?`. Every store is read on the assumption that a sandbox may have rewritten it. Escaping for HTML is up to the outside screen.
- PR URLs, descriptions, comment bodies and diffs are not printed.

## Pulling in from GitHub

The CLI has no command to pull in from GitHub, because in sbx the CLI runs inside the sandbox, which has no token. Pulling in is done by the TUI and MCP's `sync_reviews` ([mcp.md](mcp.md#sync_reviews)).

The fields added to the `--json` output after a PR is opened (`external` and `github` on comments, `origin`, `github` and `reply_draft` on threads, `pr` on `review show`) are the same as in MCP ([mcp.md](mcp.md#fields-added-after-opening-a-pr)).

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Done |
| 1 | Could not be done (the message says why and what to do) |
| 3 | `review wait` timed out |

## Opening PRs

Agents cannot open PRs and cannot write to GitHub. Pushes, creating PRs, replies, resolving and merges happen only when the user approves them on a confirmation screen in the TUI ([github.md](github.md)). For a change with an opened PR, `review show` shows `state: published` and the PR's number and URL.

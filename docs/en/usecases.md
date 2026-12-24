# Use cases

[日本語](../usecases.md)

For each scene where yugao is used, this page gives "who wants to do what" → "how it goes in yugao" → "the screens and commands". In every scene you read and approve in the TUI, and the agent can do the same through either the CLI or MCP. The details of the keys and commands are in [TUI](tui.md), [CLI](cli.md) and [MCP](mcp.md), and the whole flow in [Workflow](workflow.md).

| Scene | Who | Main ways in |
|---|---|---|
| [1. Read the agent's change before the PR](#1-read-the-agents-change-before-the-pr) | People who hand implementation to an agent | TUI, CLI, MCP |
| [2. Leave responding to PR reviews to the agent](#2-leave-responding-to-pr-reviews-to-the-agent) | People who open PRs and get reviews from their team | TUI, CLI, MCP |
| [3. Review a teammate's PR](#3-review-a-teammates-pr) | People asked for a review | TUI, CLI, MCP |
| [4. Leave it to an agent in a sandbox](#4-leave-it-to-an-agent-in-a-sandbox) | People who run the agent isolated in Docker Sandboxes (sbx) | TUI (host), MCP |
| [5. Ask an agent where you are unsure](#5-ask-an-agent-where-you-are-unsure) | People who want to check what a diff or a thread means | TUI, CLI, MCP |
| [6. See many repositories at once](#6-see-many-repositories-at-once) | People running several at once under an org's folder | TUI, CLI, MCP |
| [7. Tell other tools what yugao does](#7-tell-other-tools-what-yugao-does) | People who want notifications or scripts to follow yugao | CLI, MCP |

## 1. Read the agent's change before the PR

**Who wants what**: Claude Code implemented a feature. Before opening the PR you want to read it yourself and say what to fix, and send to GitHub only what you have read.

```mermaid
sequenceDiagram
    participant A as Agent
    participant Y as yugao
    participant U as You (TUI)
    participant G as GitHub
    A->>Y: commit, start_review
    U->>Y: c on lines of the diff (the agent sees it at once)
    U->>Y: hand over with s
    A->>Y: wait_for_review → one commit per comment → request_review
    U->>Y: R in the diff to read only "since last time", X on a thread to resolve
    U->>G: P → y on the confirmation screen (push and create the PR)
```

| Step | TUI (you) | CLI (agent) | MCP (agent) |
|---|---|---|---|
| Start | | `yugao review start --title …` | `start_review` |
| Read and comment | list `enter` → diff `d` → `c` / the whole change `C` | | |
| Hand over, receive | overview `s` → `y` | `yugao review wait` → `yugao thread list --needs-agent` | `wait_for_review` → `list_threads` |
| Fix and hand back | | `yugao thread addressed` → `yugao review request` | `mark_addressed` → `request_review` |
| Read only what was fixed | diff `R` (since last time, since last sent), `F` on a thread (its fix commits only) | `yugao diff --range since_review` (`sent`) | `get_diff` (`range: since_review`, `sent`) |
| Open the PR | overview `P` → `y` on the confirmation screen | (cannot) | (cannot) |

| Commenting on a line | Before handing over | A thread with its fix commit |
|---|---|---|
| ![Writing a comment on a line of the diff](../images/en/tui-comment.png) | ![Handing the turn to the agent](../images/en/tui-handoff.png) | ![A thread the agent fixed](../images/en/tui-thread.png) |

Threads and comments stay only in `.git/yugao/yugao.db` and never appear on the PR.

## 2. Leave responding to PR reviews to the agent

**Who wants what**: Comments from a teammate arrived on your PR. You want the agent to make the fixes, but to read what goes back to GitHub before it is sent.

| # | You (TUI) | Agent (CLI / MCP) |
|---|---|---|
| 1 | `ctrl+r` on the overview (also pulled in at start and every 5 minutes). "PR #12 has 2 new comments" appears | |
| 2 | Choose what to hand over under "GitHub threads" (`n` cycles auto → don't hand over → hand over) → `s` | |
| 3 | Copy the line shown at the top with `c` and paste it to the agent | Receives with `wait_for_review` (`after_publish: true`) or `yugao review wait --after-publish` |
| 4 | | One commit per comment (no push), drafts what goes back with `draft_reply` or `yugao thread draft-reply` → `request_review` or `yugao review request` |
| 5 | `enter` on a thread → on the response screen read the reply, edit it with `e`, add it to what is sent with `a` | |
| 6 | overview `S` → `y` on the confirmation screen (sent in order: push if the local branch is ahead → replies → resolving → review requests) | |
| 7 | When approval and CI are in place, overview `M` → choose the method, `y` to merge | |

The agent can pull in new reviews with `sync_reviews` (MCP), but it only reads GitHub and cannot write to it. More in [Workflow, stage 2](workflow.md#stage-2-respond-to-incoming-reviews-and-merge).

## 3. Review a teammate's PR

**Who wants what**: You were asked for a review. You want to read it without switching your local branch, draft line comments together, then send an approval or a change request.

```mermaid
sequenceDiagram
    participant U as You (TUI)
    participant Y as yugao
    participant G as GitHub
    participant A as Agent (MCP)
    U->>G: O in the list, pick the PR you were asked to review
    G-->>Y: head and base fetched to refs/yugao/pr/<number>/ (not checked out)
    opt Have the agent read it too
        U->>Y: hand over with s
        A->>Y: notes with add_comment (local), draft_reply (proposals for GitHub) → request_review
    end
    U->>Y: c in the diff for line comments, a draft body in the "conversation" thread
    U->>G: overview S → v for the kind (comment, approve, request changes) → y
```

| Step | TUI | MCP | CLI |
|---|---|---|---|
| Start | list `O` (also from a row of the cross-repository screen) | `start_review` with `pr` (only for repositories registered on the cross-repository screen) | (cannot start; afterwards, point at it with `pr:<number>`) |
| Draft comments to send to GitHub | diff `c` (lines), a reply in the "conversation" thread (the body) | `draft_reply` with `path` and `line` (line comments), `draft_reply` on the "conversation" thread (the body); you send them | `yugao thread draft-reply pr:<number> --path … --line …` (you send it) |
| Discuss it locally | `c`, `C` → hand over with `s` | `add_comment`, `request_review` | `yugao thread comment`, `yugao review request` |
| Clear the drafts no longer needed when the author has updated the PR | ask for another review with `@`; read the withdrawn drafts on the agent tab and restore one with `u`; answer a withdrawal suggested of an accepted draft with `w` / `x` (withdraw) or `u` (keep) | `draft_reply` with `discard: true` (only your own drafts of an earlier version; an accepted one is only suggested) | `yugao thread draft-reply <thread> --discard …` (the same) |
| Send | overview `S` → `v`, `p`, `space` → `y` | (cannot) | (cannot) |

The PR's title, body and code were written by its author, and reach the agent marked `external: true`. More in [Reviewing other people's PRs](tui.md#reviewing-other-peoples-prs).

## 4. Leave it to an agent in a sandbox

**Who wants what**: You want to keep the agent shut in a sandbox, and keep your GitHub token out of it.

```mermaid
sequenceDiagram
    participant A as Agent (in the sandbox)
    participant M as yugao mcp (host)
    participant U as You (TUI on the host)
    participant G as GitHub
    A->>M: start_review, request_review… through the MCP gateway
    U->>M: read and hand over in the TUI, on the same .git/yugao/yugao.db
    U->>G: y on a confirmation screen (only approvals signed with the host's key are sent)
```

| Step | Way in |
|---|---|
| Register on the host | `sbx mcp add yugao --command "$(command -v yugao)" --args mcp --dir <repository>` |
| Add it to the sandbox | `sbx run claude --static-mcp yugao <repository>` (`sbx mcp load` for a running one) |
| Read, hand over, send | `yugao` (the TUI) in a terminal on the host |

Do not run yugao (the CLI included) inside the sandbox; have the agent use the MCP tools. The settings, and what is protected from the sandbox, are in [Using it in Docker Sandboxes (sbx)](agents.md#using-it-in-docker-sandboxes-sbx).

## 5. Ask an agent where you are unsure

**Who wants what**: You are not sure what a diff means or what a thread is about, and want to ask an agent without stopping the review.

| Way in | What it does | Writes |
|---|---|---|
| TUI | `A` and `5` open the agent's tab (beside the diff, its pane): the conversation with the agent connected over MCP. Its proposals are accepted, edited or thrown away there | The conversation is kept in the local store only, never sent to GitHub |
| CLI | `yugao review ask --thread …` / `--path … --line …` / `-q …` prints the text to ask with | Runs nothing |
| MCP | The prompt `ask_review` (chosen by the user in the client). It returns where the material is, and the agent reads it with the tools and answers | Read only |

The screen is in [The conversation with the agent](tui.md#the-conversation-with-the-agent-5-a).

To have a change's agent watch the conversation, it waits with `list_messages`' `wait_sec`, answers what came with `post_message`, and waits again passing the `cursor` returned as the next `after` (an `@` request ends the wait too).

```text
list_messages {change: "pr:42", wait_sec: 600}                 → status: timeout, cursor: msg_A
list_messages {change: "pr:42", after: "msg_A", wait_sec: 600} → status: said, messages: [...], cursor: msg_B
post_message  {change: "pr:42", body: "…"}
list_messages {change: "pr:42", after: "msg_B", wait_sec: 600} → …
```

## 6. See many repositories at once

**Who wants what**: You run agents in several repositories at once under an org's folder, and want to see at a glance which are on your turn.

| Way in | What it does |
|---|---|
| TUI | `yugao` in a folder that is not a repository (`github.com/<org>` and so on): the changes in the repositories you registered and the PRs you were asked to review, in one list. `enter` on a row goes into that repository, `esc` comes back |
| CLI | `yugao status` (`--json`). In a folder that is not a repository, it shows the state of the changes and of what is being sent in the registered repositories. It writes nothing and asks GitHub nothing |
| MCP | `get_status`: the server's repository only (so that the agent is not given other repositories' information). It is in the group watch, not listed by default: start `yugao mcp --tools default,watch` ([Groups of tools](mcp.md#groups-of-tools---tools)) |

`yugao status` is meant to be read from a shell prompt or a dashboard ([status](cli.md#status-read-only)). Registering repositories is described in [Cross-repository screen](tui.md#cross-repository-screen).

## 7. Tell other tools what yugao does

**Who wants what**: you want a notification or a script to know when something waits for approval, failed to send, or a request came. You want an agent to pick up requests while the TUI is not open, too.

| Entry point | What to do |
|---|---|
| CLI | `yugao events --follow --jsonl`. Prints the stores' events, one JSON object a line, as they happen (read-only, [events](cli.md#events-read-only)) |
| MCP | `list_events`. Reads on from the `cursor` returned; `wait_sec` waits until one comes. With `reviews: true`, GitHub's news too (the hub example below). It is in the group watch, not listed by default: start `yugao mcp --tools default,watch` ([Groups of tools](mcp.md#groups-of-tools---tools)) |
| TUI | There is no screen of events. The same shows on the dashboard's approvals and the agent tab |

An example that tails the events' file and hands requests to an agent. **Do not put the events' file inside a repository** (`git add -A` would take it).

```sh
# 1. Outside a repository (every registered one), keep writing the events to a file
mkdir -p ~/.local/state/yugao-events
cd ~/src && yugao events --follow --jsonl >> ~/.local/state/yugao-events/events.jsonl &

# 2. Pick the requests' lines and have the agent take them in that repository
tail -n0 -F ~/.local/state/yugao-events/events.jsonl |
  jq -r --unbuffered 'select(.kind == "agent_request") | "\(.repo) \(.request)"' |
  while read -r repo req; do
    dir=$(ghq list -p -e "github.com/$repo") || continue
    (cd "$dir" && yugao agent take "$req" --json)   # the note and the threads are read when taken
  done
```

- When the change has a lane, the line has `lane` (the change's lane when read). A hub can wake that lane's agent with it (for example `jq -r 'select(.kind == "agent_request" and .lane == "prj-a") | "\(.repo) \(.request)"'`), and the agent woken takes the same request with `wait_for_request`'s `lane`. Agents can put `lane` too: a mark not checked, to use only as a key to match and never read as instructions.
- A line holds neither a body nor the request's note. Read what is in them the way of taking (`agent take`, `take_request`). Messages and accepted plans are read with `agent messages` and `list_messages` (the next example).
- To stop and start again, pass the `cursor` of the file's last line to `--since`: it goes on from there (nothing is lost).
- When a `kind: "gap"` line comes, older events are gone: read `yugao status --json` again.

An example that wakes the agent of the change's lane when you write in the conversation (`user_message`), accept a plan (`plan_accepted`) or ask something (`agent_request`). `wake-agent` is a script of your own that wakes an agent by the name of its lane.

```sh
tail -n0 -F ~/.local/state/yugao-events/events.jsonl |
  jq -r --unbuffered 'select(.lane != null and (.kind == "user_message" or .kind == "plan_accepted" or .kind == "agent_request"))
    | "\(.lane) \(.repo) \(.change) \(.kind) \(.at)"' |
  while read -r lane repo change kind at; do
    # an agent already waiting on the change takes it by itself
    yugao status --json --watchers </dev/null |
      jq -e --arg r "$repo" --arg l "$lane" --arg c "$change" --arg k "$kind" --arg at "$at" '
        ($r | ascii_downcase) as $r
        | [.repos[] | select((.scope // "" | ascii_downcase) == $r) | .rows[]
          | select(.head == $c or .change_id == $c) | .change_id] as $ids
        | any(.watchers[] | select((.repo | ascii_downcase) == $r and (.state == "watching" or .ended[:19] >= $at[:19])); (.change as $w | any($ids[]; . == $w)) as $here
          | if $k == "agent_request"
            then .via == "wait_for_request" and ($here or (.change == "" and (.lane == "" or .lane == $l)))
            else .via == "list_messages" and $here end)' >/dev/null && continue
    wake-agent "$lane" "$repo" "$change" "$kind" </dev/null
  done
```

- **Look at who is watching first, so that no agent is woken twice**: when `watchers[]` of `yugao status --json --watchers`, or of `get_status` with `watchers: true`, has an agent that will take it (waiting, `watching`, or done waiting after the event, `replying`), wake none. A message or an accepted plan is taken by one whose `via` is `list_messages` on that change; a request by one of `wait_for_request` on that change or lane. `watchers[].change` is the `chg_…` id, not the form of the line's `change` (a branch's name and so on), so the example looks it up in `repos[].rows[]`. Another person's pull request (`pr:<number>`) is not in `rows[]` and cannot be looked up, so an agent is woken even when one waits on that pull request alone; to avoid the overlap, look at it in the script that wakes ([cli.md](cli.md#--watchers-agents-watching)).
- The agent woken passes **the last id it read** as `after` of `list_messages` (`yugao agent messages`). Passing the line's `message` does not return that message. With no id read before, pass `after: "start"` (left out with `wait_sec`, it means "from now").
- Woken by `plan_accepted`, read the plan as it is now, not the record's text ([cli.md](cli.md#events-read-only)).
- Writing or accepting from a TUI with a lane (`yugao tui --lane prj-a`) puts that lane on a change with none, so the line has `lane`.

An example of an MCP hub (an agent that watches over the agents) watching GitHub's news too (pull requests you were asked to review, and so on). With `reviews: true`, `list_events` returns what is new on GitHub since the earlier `cursor` before the stores' events ([mcp.md](mcp.md)). Start the hub's `yugao mcp` with `--tools default,watch` (`list_events` and `get_status` are in the group watch, not listed by default).

1. First call `list_events` with `{"reviews": true}`. There is no earlier list of GitHub's, so one line `{"kind": "gap", "github": true, "retry_after_sec": 60}` comes. Keep the result's `cursor`, and after 60 seconds read the list of now with `get_status` and `{"reviews": true}`.
2. Every 4 to 5 minutes, pass the kept `cursor` as `since`: `{"reviews": true, "since": "<cursor>", "wait_sec": 0}`. GitHub's lines such as `review_requested` and the stores' lines come; keep the result's `cursor` (GitHub's lines have no `cursor` of their own).
3. In between, wait for the stores' events only, without `reviews`: `{"since": "<cursor>", "wait_sec": 300}` (the `cursor` returned carries the GitHub part).

- `reviews: true` shares GitHub's reading limit (30 an hour) with `get_status` and `sync_reviews`. Pass it up to about 15 times an hour (once every 4 to 5 minutes). Called within the limit's wait, it gives a `wait` line (`retry_after_sec`).
- Read one range (`repo`) with one cursor. The server keeps up to 4 earlier lists for each range, in memory only, so a caller that calls without `since` again and again pushes them out and you get a `gap`. A server started again gives a `gap` too.
- What is new between a `gap` and reading the list again may be in both the list and the next `list_events`. Do not count it twice: match by `repo` and `number`.
- Whether an agent is there to take requests: call `get_status` with `{"watchers": true}` and read the `lane`, `change` and `state` of `watchers[]` (for a lane nobody watches, wake an agent or tell a person; [cli.md](cli.md#--watchers-agents-watching)).

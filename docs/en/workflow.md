# Workflow

[日本語](../workflow.md)

This page follows the life of one change in yugao from start to finish. The details of each key are in [TUI](tui.md), the agent's tools in [MCP server](mcp.md) and [CLI](cli.md), and the rules for sending to GitHub in [Working with GitHub](github.md).

| Stage | What you do | Main screens and keys |
|---|---|---|
| [Stage 1](#stage-1-self-review-and-open-a-pr) | Review your own agent's change locally, approve it and open a PR | diff `c`, overview `s` and `P` |
| [Stage 2](#stage-2-respond-to-incoming-reviews-and-merge) | Pull in the reviews that arrived on the PR, have the agent fix things, send replies, merge | overview `ctrl+r` and `s`, the response screen, `S`, `M` |
| [Stage 3](#stage-3-review-other-peoples-prs) | Fetch someone else's PR, read it locally and send a review | list `O`, diff `c`, overview `S` |

## Turns, and what is written to GitHub

A change (a review) always has a "turn". During your turn you read and write; when you hand it over with `s`, it becomes the agent's turn. The agent fixes things and gives the turn back with `request_review` (`yugao review request`).

On your own change before its PR, the turn also comes back to you without a `request_review` once no thread awaits the agent any more (an answer in the talk alone, or a plan put on the thread, counts as an answer; what you wrote after handing it over counts too). The TUI then says "nothing awaits the agent any more; it is your turn". A `request_review` coming after that is taken once, as the summary. On a change with an opened PR and on other people's PRs, the turn does not come back by itself.

```mermaid
sequenceDiagram
    participant A as Agent (CLI, MCP)
    participant Y as yugao (.git/yugao/yugao.db)
    participant U as You (TUI)
    participant G as GitHub
    A->>Y: start_review (turn goes to you)
    U->>Y: comment on the diff (the agent sees it at once)
    U->>Y: hand over with s (turn goes to the agent)
    A->>Y: receive with wait_for_review
    A->>Y: fix and commit, mark_addressed, request_review
    U->>Y: read the diff since last time, resolve
    U->>G: P → y on what to send (push and create the PR)
```

- **The agent's ways in cannot write to GitHub.** Pushes, creating PRs, replies, resolving, review requests and merges are sent only when you press `y` on what to send (`S`) or the merge's screen in the TUI. The most the agent can do is draft replies (`draft_reply`), propose reviewers (`propose_reviewers`), and propose the type and way to send of another person's PR's review (`propose_review`).
- **What you write on your own change is seen by the agent as soon as you save it.** It is a talk with the agent. `s` hands over the turn, and an agent waiting with `wait_for_review` starts on `s`. What the agent cannot see until you hand it over is the drafts you write with `C` on another person's PR, and the GitHub threads not handed over yet. `T` takes the turn back. When you press `P`, `s` or `S` while it is still the agent's turn, it asks whether to take the turn back and go on (`y` goes on). What you write after the turn came back, and a plan you accept, reach an agent waiting with `list_messages` at once, but an agent waiting with `wait_for_review` starts only when you hand over with `s`.
- If the content (commits, body, what runs on push, the GitHub account) changes after you approved, yugao does not send it and marks it `⏸ held`. Approve again with the current content, or discard it ([Troubleshooting](troubleshooting.md#held)).

## Stage 1: self-review and open a PR

This is the same round you went through with a repository in a temporary folder in [Getting started](getting-started.md).

1. **The agent starts.** It works on a branch, commits, and starts a review with `start_review` (`yugao review start --title … --body …`). If it worked in a worktree, it passes the branch in `head` (`--head`).
2. **You read.** Open the list with `yugao` and press `enter` on the change's line. The overview shows the title, description, commits, files and threads. Press `d` to open the diff, `c` on a line (for a range, select it with `V` first, then `c`), and `C` for a comment on the whole change. For Markdown files, `p` switches to a rendered preview where you can comment on blocks.
3. **Hand it over.** On the overview, `s` → `y`. It becomes the agent's turn.
4. **The agent fixes things.** It receives the review with `wait_for_review` (`yugao review wait`) and fixes each thread with `needs_agent: true`, one commit per comment. Writing a `Yugao-Thread: <thread id>` trailer in the commit message links the commit as a fix commit. It marks fixed threads addressed with `mark_addressed` (`yugao thread addressed`), writes the reason with `reply` for the ones it will not fix, and asks again with `request_review` (`yugao review request --message …`).
5. **Read what changed since last time.** The overview shows the agent's summary and the fix commits (`→ th_…`). Press `R` on the diff screen to switch to "since last time" (from the head when you last handed it over to the current head) and read only the fixes. Press `F` on a thread to see the diff of that thread's fix commits only. If it is good, resolve the thread with `X` on the thread screen; if not, reply (`r`) and hand it over again with `s`.
6. **Open a PR.** On the overview, `P`. [What to send](tui.md#what-to-send-s) opens on the row of the pull request. Read the push (its target, the commits, what runs on push) and the title and body (in full) to the end and put them in with `space`, check the people asked to review, then press `y`. To work on the title or body with the agent, press `c` and write on a line ([Talking on the lines of the title and body](tui.md#talking-on-the-lines-of-the-title-and-body-c)). The branch is pushed, the PR is created, and the people you chose are asked to review.

After the PR is opened, the local threads and comments stay only on your machine and do not appear on the PR.

- The people to ask for review appear as candidates on what to send if the agent proposed them with `propose_reviewers` or you listed them under `[review] reviewers` in the settings ([Reviewer settings](tui.md#reviewer-settings)).
- If the top of the worktree you worked in has asagao's `.asana.json`, the body is shown with the Asana task URL at the end (`l` removes it).
- When unsure, `A` (the agent's tab) is the conversation with the agent connected over MCP. Its proposals are accepted, edited or thrown away there ([The conversation with the agent](tui.md#the-conversation-with-the-agent-5-a)).

## Stage 2: respond to incoming reviews and merge

A change with an opened PR stays in the list with the PR number, the verdict (`changes requested`, `approved`, `review required`), the number of open items, and the CI result. PRs created outside yugao (in the browser or with `gh pr create`) can be handled the same way with `B` on the overview (connect to the open change) or `N` in the list (start from a PR).

To ask an agent to handle the reviews of a PR you opened outside yugao, give the agent the PR's number for `start_review`. The agent cannot connect it, so a proposal to connect it is made. The TUI finds it and connects it automatically when the conditions hold (the same branch and commit, and so on). When they do not, and you check the PR, read again from GitHub, and approve it with `B` on the overview (or in `yugao web`), the change is connected and pulled in, and you go on from step 2 below ([tui.md](tui.md#an-agents-proposal-to-connect-a-pr-b)).

1. **Pull in.** The TUI reads the PR's state, reviews, threads and CI results from GitHub at startup, when you open the overview, every 5 minutes while it is open, and on `ctrl+r` (reading only). When new comments from others come in, the top of the screen shows something like "PR #12 has 2 new comments".
2. **Choose the threads to hand over.** In the overview's "GitHub threads", choose the ones you want the agent to fix. `n` cycles auto → don't hand over → hand over. Threads from bots, outside people, and approvals with no body start as "don't hand over".
3. **Hand it over.** On the overview, `s`. The top of the screen shows one line to paste to the agent (`c` copies it). Paste it to an agent in a new session.

   ```text
   take the comments on the yugao change feat/x (chg_…) with `wait_for_review` (`change: "feat/x"`) and address them
   ```

4. **The agent fixes things and drafts replies.** It receives them with `wait_for_review` (`after_publish: true`), reads the comments with `list_threads` (`origin: "github"`), and fixes them one commit per comment (it does not push). It drafts the text to send back to GitHub with `draft_reply` (`yugao thread draft-reply`) and gives the turn back with `request_review` ([After opening a PR](agents.md#after-opening-a-pr-responding-to-reviews)).
5. **Read the replies and choose.** Press `enter` on a GitHub thread; the response screen shows the comment, the local discussion, the drafted reply and the diff of the fix, from top to bottom. `e` edits the reply and `a` puts it in "send". For threads you started, `t` chooses "resolve too" (threads others started are resolved by whoever started them).
6. **Send the replies.** On the overview, `S`. On opening, it pulls in from GitHub again and shows the commits to push, the full replies, resolutions, and who to ask for review again. `p` chooses whether to send right away or add to your pending review on GitHub. `y` sends in this order: push (if your branch is ahead) → replies → resolutions → review requests ([Sending replies](tui.md#sending-replies)).
7. **Repeat.** When a new review arrives, go back to step 1. If a commit was made only on the GitHub branch (for example with "Commit suggestion" on GitHub), pull it in with `F` (fast-forward) on the overview before continuing ([Fast-forward](tui.md#fast-forward-pulling-in-commits-that-exist-only-on-github)). When "Update branch" only took the base in, opening the change moves the branch here too.
8. **Merge.** When approval and CI are in place, `M` on the overview. On opening, it pulls in from GitHub again; if anything is missing (changes still requested, CI failing, behind base, conflicts, and so on), it lists them. On the confirmation screen, choose the method (merge commit, squash, rebase) with `1`, `2` and `3`, and merge with `y`. Once merged, the change is closed, and what was chosen on the same screen is cleaned up: the worktree and branch on this computer, GitHub's branch, and the base's fast-forward ([merge](tui.md#merge)).

When the PR is closed on GitHub, the list shows `✗ PR closed`. Close the change with `X` on the overview.

## Stage 3: review other people's PRs

Fetch a PR someone else opened to your machine without checking it out, read it, and send a review.

1. **Start.** Press `O` in a repository's list; the open PRs by other people in this repository are listed, split into `asks you`, `asks your team` and those with no request (view only). Choose one and press `enter` → `y`; the PR's head and base are fetched to `refs/yugao/pr/<number>/` and a change is created. Branches, the working tree and the index are not touched. You can also start from a line on the [cross-repository screen](tui.md#cross-repository-screen) opened in a folder that is not a repository. To have an agent do it, it passes `pr` (the number) to `start_review` (this cannot be started from the CLI).
2. **Read.** The overview shows the PR's author (a member of the repository, an outside person, or a bot) and the `⚠ external` mark. The title, body, code and commit messages were written by the PR's author. Read it on the diff screen; `A` there shows the conversation with the agent beside it.
3. **Draft.** On the diff screen, `c` opens an input under the cursor's line (or the `V` range) to draft a line comment to send to GitHub. Your overall opinion goes into a reply draft to the "conversation" (`conversation`) thread in the comments' tab (the review body). What you write with `C` becomes a local thread and is not sent to GitHub. To have the agent read them, hand them over with `s`. The agent can also draft line comments and the body with `draft_reply`, but it cannot send them.
4. **Send the review.** On the overview, `S`. It pulls in from GitHub again, then opens what to send. `v` chooses the type (comment → approve → request changes), `p` the way to send (right away, or add to your pending review), `space` includes or excludes line comments and the body, and `y` sends. If the agent proposed with `propose_review`, its proposal is the first choice, with "the kind is the agent's proposal too" and its reason (an approve proposal only with the setting [`approve_proposal`](tui.md#taking-an-agents-approve-proposal-approve_proposal)). Only you check and send.
5. **When the author pushes.** If pulling in (`ctrl+r`, every 5 minutes) finds that the head on GitHub has changed, the new head is fetched and the threads' positions are moved onto it (if the repository's own network settings are needed, fetch it with `F`). When the author replies to a thread you started, it gets a "replied" (`answered`) mark. Check whether it was fixed in the "diff of the fix" on the response screen, and send replies and resolutions with `S`.
6. **Close.** When the PR is merged or closed, pulling in closes the change and deletes `refs/yugao/pr/<number>/`. `X` closes it at any time.

More is in [Reviewing other people's PRs](tui.md#reviewing-other-peoples-prs) and, on the agent's side, [Reading other people's PRs](agents.md#reading-other-peoples-prs).

## Watching the state from outside

`yugao status` (and `--json`) only prints the state of changes and of sending (it writes nothing and does not ask GitHub). Inside a repository it shows that repository; in a folder that is not a repository it shows the repositories registered on the cross-repository screen. It is meant to be read from dashboards and shell prompts ([status](cli.md#status-read-only)).

```text
● your turn  feat/greet  Say hello

Your turn, held or failed: 1 (agent 0, sending 0). Approvals open in yugao (the TUI)
```

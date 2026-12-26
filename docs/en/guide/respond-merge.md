# Answer reviews and merge

[日本語](../../guide/respond-merge.md)

**What you get**: the agent fixes the comments on your pull request, you read the replies before they are sent, and you merge.

**What you need**: a login with `gh auth login`, and [a pull request opened with yugao](open-pr.md) (for others, see "A pull request opened elsewhere" below).

## 1. Pull in the comments

1. In `yugao`, press `2` for "2 my PRs", then `enter` on its row.
2. The comments are listed on the overview. `ctrl+r` reads GitHub again at once (it is read every 5 minutes anyway).

## 2. Hand them to the agent

1. If there is a thread you do not want to hand over, press `n` on its row until it says so.
2. Press `s`, then `y`.
3. A line to paste to the agent shows at the top. Copy it with `c` and paste it to your agent.

The agent fixes the comments, commits, and drafts the replies. It neither pushes nor replies.

## 3. Read the replies

When the turn comes back, choose a thread on the overview and press `enter`. The response screen shows the comment, the proposed reply and the diff of the fix.

- `a`: this reply is good (it will be sent)
- `e`: edit it and accept
- `x`: drop it

## 4. Send the replies

1. Press `S` on the overview. [What to send](../tui.md#what-to-send-s) lists the push, the replies, the threads to resolve and the requests.
2. What you have not read is not in. Go to it with `n`, read it to the end and put it in with `space`. `space` also takes out what you do not want to send.
3. Press `y`. It sends in this order: push, replies, resolving, review requests.

When new comments come, go back to step 1.

## 5. Merge

1. Press `M` on the overview. If something is missing (an approval, CI, a conflict), it is listed.
2. Choose the method with `1`, `2` or `3` (merge commit, squash, rebase).
3. Look at the cleanup after the merge. To keep a branch or a worktree, take it out with `space`.
4. Press `y`. It merges, and the change is closed.

A pull request stacked with others is merged from the bottom layer. A GitHub stack can be merged together. See [Work with stacked PRs](stacked-prs.md#5-merge).

## A pull request opened elsewhere

You can use one opened in the browser or with `gh pr create`, too.

- With a change open here: opening it connects it automatically to the pull request of the same branch and commit, and its comments and CI show here (nothing is sent to GitHub). If it is not connected, the reason is shown; choose the pull request with `B` on the overview. If it was connected to the wrong one, take it off with `B`, then `u`.
- With no change: `R` on the dashboard, `enter` on the repository's row, then `N` starts from the pull request.

## If it does not work

- **`M` does not open**: mend what it lists. If it says "GitHub is still computing", wait a little.
- **It says it is the agent's turn**: take it back with `T` on the overview.
- **There is a commit only on GitHub**: this happens after "Commit suggestion" in the browser. Bring it here with `F` on the overview.
- **`⚠ base changed`**: yugao could not align it by itself. Align it with `b`, then `y`, on the overview. Until then you can neither reply nor merge ([more](trouble.md#it-says--base-changed)).
- **`⏸ held`**: something changed, so it was stopped. Look at it again with `S` or `M` and approve again.

In detail: [Stage 2 of the workflow](../workflow.md#stage-2-respond-to-incoming-reviews-and-merge), [Sending replies](../tui.md#sending-replies), [merge](../tui.md#merge)

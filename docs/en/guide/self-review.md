# Read a change before the PR

[日本語](../../guide/self-review.md)

**What you get**: you read what the agent wrote on your computer, comment on it and have it fixed. None of the talk appears on the pull request.

**What you need**: [Claude Code or another agent, connected](claude-code.md). No GitHub login.

## 1. Have the agent start a review

Ask your agent:

> Implement it and commit, then start a review with yugao and wait for my turn to end

## 2. Read and comment

1. Run `yugao` in the repository's folder.
2. Press `3` for "3 local changes", then `enter` on the change's row.

   ![The dashboard with the changes](../../images/en/tui-list.png)
3. Press `d` on the overview. The diff opens.
4. Press `c` on a line, write, and save with `ctrl+s`.

   ![Commenting on a line of the diff](../../images/en/tui-comment.png)

   - For several lines, select them with `V` first.
   - `C` comments on the whole change.
   - `n` goes to the next file, `N` to the one before.

The agent sees a comment as soon as you save it.

## 3. Hand it to the agent

1. Go back to the overview with `1`.
2. Press `s`, then `y`. The [turn](glossary.md#turn) goes to the agent, and a waiting agent starts fixing.

   ![The question before handing over](../../images/en/tui-handoff.png)

If you change your mind, `T` on the overview takes the turn back.

## 4. Read only what was fixed

When the turn comes back, the overview says "your turn" and shows the agent's summary.

1. Open the diff with `d` and press `R` until "range" at the top says `[since last time]`. Only what changed after you handed it over is left.

   ![The diff narrowed to "since last time"](../../images/en/tui-diff.png)
2. Press `2` for the comments tab, and `enter` on a thread's row. You can read the agent's reply and the commit with the fix. `F` shows the diff of that commit alone.

   ![A thread the agent fixed](../../images/en/tui-thread.png)
3. If it is good, resolve it with `X`. If not, reply with `r` and go back to step 3.

When all is good, [open the pull request](open-pr.md).

## If it does not work

- **The change is not in the list**: the agent has not started a review yet. `yugao status` tells, too.
- **You handed it over and the agent does nothing**: it is not waiting. Ask it to "check whether it is your turn in yugao, and go on".
- **It says it is the agent's turn**: you handed it over. Take it back with `T`.
- **The commit is not linked to the thread**: it has no `Yugao-Thread:` line. Check that you pasted [the block for CLAUDE.md](claude-code.md#2-teach-it-the-way-to-work).

In detail: [Stage 1 of the workflow](../workflow.md#stage-1-self-review-and-open-a-pr), [diff ranges](../tui.md#reloading-diff-ranges-and-fix-commits)

# Read someone else's PR

[日本語](../../guide/review-others.md)

**What you get**: you read a pull request without switching your branch, write your line comments together, and send them as one review.

**What you need**: a login with `gh auth login`, and the repository on your computer.

## 1. Open the pull request

1. Run `yugao` in the repository's folder. `1`, "1 to review", lists the open pull requests of other people. To see only those you were asked to review, press `/` and type `to:@me`.
2. Press `enter` on a row, then `y`. yugao fetches it and opens its overview. Your branch and your files do not change.

If you know its number and [the repository is registered](many-repos.md), open it straight from the terminal.

```sh
yugao tui <owner/name>#<number>
```

## 2. Read, and draft comments

1. Press `d` on the overview. The diff opens.
2. Press `c` on a line, write, and save with `ctrl+s`. This is a draft of a comment for GitHub. It is not sent yet.
3. For your opinion on the whole, open the "conversation" thread on the comments tab (`2`) with `enter`, and write with `e`.

What you write with `C` is a note on your computer only. It is not sent to GitHub.

## 3. Send the review

1. Press `S` on the overview. [What to send](../tui.md#what-to-send-s) lists the review (its kind and body) and the line comments. Read what an agent wrote and put it in with `space`.
2. Choose the kind with `v` (comment / approve / request changes).
3. Take out what you do not want to send with `space`.
4. Press `y`.

To look at it once more on GitHub, press `p` to put it in a pending review. The author does not see it until you submit it on GitHub.

## 4. When the author has fixed it

1. The overview fetches a new push when you open it. `ctrl+r` looks at once, and if it says to fetch with `F`, press `F`.
2. Open a thread with `enter` and read the diff of the fix.
3. Choose to reply or resolve, and send it from `S` again.

## Have your agent read it, too

Press `@` on the overview, choose `v` (review the whole PR) and press `ctrl+s`. [Your connected agent](claude-code.md) writes proposals for comments. None is sent unless you choose it.

Ask again after the author has fixed it, and the agent may suggest withdrawing comments you accepted that are no longer needed. Read why under "withdrawal suggested" on the agent tab (`5`), then press `x` to withdraw one or `u` to keep it. `w` withdraws them all.

## Read the documents attached to a PR (artifacts)

When a pull request has artifacts (a CI report, design notes and other documents GitHub keeps beside a PR), the overview says `artifacts 3 · a opens them`. `a` opens the list and `enter` a body. HTML is never run: yugao shows the characters of its source (`o` opens GitHub to see it drawn).

Your agent sees only the artifacts you handed over with `n`. Read one first, and hand over only what you are fine with it reading. More in [the TUI's page](../tui.md#pr-artifacts-a).

## If it does not work

- **It is not in "1 to review"**: drop the filter with `F`, and read GitHub again with `g` (once in 60 seconds).
- **A pull request your team was asked to review is not in the `to:` filter**: gh lacks a permission. Run `gh auth refresh -s read:org`.
- **Not logged in to GitHub**: run `gh auth login`.
- **The PR is too large**: it is over a limit, such as 1,000 commits. Read it on GitHub.

In detail: [Reviewing other people's PRs](../tui.md#reviewing-other-peoples-prs)

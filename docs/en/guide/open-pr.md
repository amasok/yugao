# Open a pull request

[日本語](../../guide/open-pr.md)

**What you get**: you see everything that will be sent, then yugao pushes and opens the pull request. The agent never sends it for you.

**What you need**: a login with `gh auth login`, and a repository with a remote on GitHub.

## 1. Open the confirmation screen

1. Open the change in `yugao` (`3`, then `enter` on its row).
2. Press `P` on the overview. yugao asks GitHub, then shows the confirmation screen. Nothing has been sent yet.

## 2. Check what will be sent

From the top:

- **Push target, base and head**: is it going to the right place?
- **Title and body**: edit them with `e` (save with `ctrl+s`).
- **Reviewers**: add one by name with `a`. `r` goes into the list, and `space` puts one in or out.
- **Commits to push**: a commit with `⚠` is one you have not read. `d` shows its diff.
- **What runs on push**: git hooks and the like. Check there is nothing you do not know.

Press `D` to make it a [draft](glossary.md#draft).

## 3. Send it

Press `y`. The overview shows how it goes, and the number of the pull request.

```text
push ✓ → create the pull request ✓ #13 https://github.com/…
```

To stop, press `esc`. Nothing is sent.

`o` opens the pull request in the browser. Your local comments do not appear on it.

When the change is on top of another one with no pull request yet, `P` opens them together from the bottom. See [Work with stacked PRs](stacked-prs.md#3-open-the-pull-requests-together).

## 4. Attach a document (only when you need one)

A test report or design notes can be attached as a document beside the pull request (an artifact). Turn on Pull Request Artifacts in GitHub's Feature preview first.

1. On the overview of the change, press `a`, then `c` to write its name and body (your agent can write the proposal too).
2. Press `enter` on the proposal. You see what will be sent; when one of that name exists, the difference from it.
3. Press `y` to send it. yugao says "artifact test-report is on the pull request (#4)".

Whoever can read the pull request can read the document. More in [PR artifacts](../tui.md#pr-artifacts-a).

Next: [answer the reviews and merge](respond-merge.md).

## If it does not work

- **Not logged in to GitHub**: run `gh auth login`.
- **Not a GitHub repository**: the repository's remote is not on github.com. Mend it, then start the review again.
- **`⏸ held`**: something changed after you approved, so it was not sent. Look at it again with `P` and press `y`.
- **`✗ failed`**: the reason is shown. Mend it, then send again with `r` or approve again with `P`.
- **You cannot tell whether it was sent**: yugao looks at GitHub and finds out. Wait, or press `ctrl+r`. It never opens the same pull request twice.

In detail: [The confirmation screen](../tui.md#confirmation-screen-opening-a-pr), [Opening a PR](../github.md#opening-a-pr)

# When something goes wrong

[日本語](../../guide/trouble.md)

Only the common ones, in short. If yours is not here, search for the message as it is shown. All of them are in the detailed [Troubleshooting](../troubleshooting.md).

## "Not logged in to GitHub"

Log in from your terminal. You need this even if you are logged in in the browser.

```sh
gh auth login
gh auth status
```

If you have no `gh`, install the [GitHub CLI](https://cli.github.com/).

## "run it inside a git repository"

Commands such as `yugao review`, and `yugao mcp`, run inside a repository. `cd` to it and try again.

## It says it is the agent's turn

You handed it to the agent. Take the turn back with `T` on the overview.

## The agent does not notice my comment

- Did you hand it over? `s`, then `y` on the overview. A waiting agent starts when you do.
- Is the agent waiting? Ask it to "check whether it is your turn in yugao".
- On other people's PRs, it cannot see your comments until you hand them over.

## It says `⏸ held`

After you approved, a commit, the body or something else changed. yugao stopped, so as not to send something else.

Read the reason on the overview. To send it, press `P` (the PR), `S` (replies) or `M` (merge) and approve again. If not, drop it with `x`.

## Pressing Update branch on GitHub left the branch here behind

Open the change, or press `ctrl+r` on the overview. When only the base was taken in, the branch on your computer moves too.

When it does not, a line at the bottom says why. It stops to keep what you are working on.

- **There are changes not committed**: commit them or put them away, then `ctrl+r` again.
- **The agent is at work**: `ctrl+r` once it is done.
- **It diverged from GitHub**: `@` asks the agent to stack it again. The note is already written: read it and send it.
- **There are another person's commits**: look at them with `F`, and take them in with `y`.

## It says `⚠ base changed`

The base of the pull request (where it is merged) changed on GitHub. It happens when the one below was merged, or when someone edited the base. Usually yugao aligns it by itself and says so in one line. The mark stays when something you approved is not sent yet, or when yugao could not check it. Until you align it, the screens to reply and merge do not open.

1. Press `b` on the overview. It shows the base before and after.
2. If "The local branch" shows commands, copy them with `c`.
3. Press `y` to align it. Only yugao's record changes; nothing is sent to GitHub.
4. If you copied commands, run them in the worktree of that branch.

What you approved before the base changed is dropped. Approve it again.

## It says `⚠ lower layer changed`

The layer below in a stack changed. [Stack it again](stacked-prs.md#4-stack-again-when-a-layer-below-changed).

## I cannot tell whether it was sent

You need not do anything. yugao looks at GitHub to find out, and does not send the same thing twice. To hurry it, press `ctrl+r`.

## "the local store was made by a newer version of yugao"

An old version is still running. Restart the TUI and the agent. Check with `yugao version`, and upgrade if it is old.

```sh
brew upgrade --cask yugao
```

## It is in the wrong language

Write it in `~/.config/yugao/config.toml`.

```toml
[ui]
language = "en"   # "ja" for Japanese
```

## Chrome says "yugao is not connected"

Run `yugao chrome install` in your terminal again, then press "Check again". For a missing flower and the like, see [Ask from Chrome](chrome.md#if-it-does-not-work).

## I handed over or wrote something by mistake

- Handed over: take it back with `T` on the overview.
- Want to delete a comment: open its thread with `enter`. `D` deletes a [draft](glossary.md#draft-reply) not sent yet. What you said to the agent cannot be deleted, so add to it with `r`.
- Opened what to send or the merge's screen: leave with `esc`. Nothing is sent.
- Want to drop the change itself (before its PR): close it with `X` on the overview. The branch stays.

## Still not working

See the detailed [Troubleshooting](../troubleshooting.md), or tell us in [a GitHub issue](https://github.com/amasok/yugao/issues). Add what `yugao version` prints and the message you got.

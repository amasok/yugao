# Work with stacked PRs

[日本語](../../guide/stacked-prs.md)

**What you get**: you split a big change into small pull requests on top of each other, read them from the bottom, open them together, and merge them.

**What you need**: a login with `gh auth login`, and a branch made from the branch below it. For a GitHub stack, a repository where GitHub's stacked PRs can be used.

To stack is to make the next pull request on top of the last one's branch, as in `main` ← `feat/a` ← `feat/b`. yugao shows the joined pull requests and changes as one [stack](glossary.md#stack), and calls each of them a [layer](glossary.md#layer). The one nearer to `main` is below.

## 1. Start reviewing a stacked branch

Ask your agent, and tell it the base too.

> Start a yugao review of feat/b with feat/a as its base

To start it yourself, use a worktree of [a registered repository](many-repos.md). The first time, tell yugao the folder of your worktrees: `R`, then `P` on the dashboard, check the folder (such as `.worktrees`), `enter`, and `esc` to go back.

1. Press `3` on the dashboard, then `enter` on a row marked `planned`.
2. yugao asks what to stack on. Pick the base with `j`/`k`. The nearest branch is picked at first.
3. Layers below that yugao does not have yet are listed under "start together". Leave out what you do not need with `space`.
4. Look at "it will be stacked so", and press `y`.

If the base is wrong, `b` on the overview picks another, as long as the pull request is not open yet.

## 2. Read, going from layer to layer

The dashboard keeps the layers of a stack together. A solid line on the left is a GitHub stack; a dotted one (`┆`) is joined by the base only. `2/3` means the second from the bottom of three.

1. Open the bottom layer with `enter`. Its place is at the top.

   ```text
   stack 1/3 · ↓ main · ↑ above #366 in review
   ```
2. Press `d` for the diff. It has the changes of that layer only.
3. `K` goes to the layer above, `J` to the one below. On the diff, they go to the same line of the same file.

- `↑ #368` at the right of a line means that #368 above changes this line again.
- To read it with the layers below, press `R` until the range is `[all from main]`.
- `next` on the overview tells the one thing to do next.

## 3. Open the pull requests together

1. Press `P` on the overview of the top layer. Layers below with no pull request yet are listed with it.
2. Pick a layer with `j`/`k`, and check what it sends on the right. `e` (title and body), `r` (reviewers) and `D` (draft) work on that layer only.
3. `s` chooses whether they become a GitHub stack. Without it, they are only joined by their bases.
4. Look at every layer, then press `y`. If there is one you have not seen, `y` goes to it and sends nothing.

yugao pushes and opens them from the bottom up, 10 at most at a time.

If one fails, the pull requests already opened stay. Mend the reason, then press `r` on the overview to go on from there.

### One at a time

When the pull request below is open already, `P` is the usual [list of what to send](open-pr.md), with one more row, `stack`.

- `add to the stack of #364`: in from the first. Once your pull request is made, it goes into the stack of the one below.
- `make a stack with #364`: the one below is in no stack yet. Put it in with `space` to make a new one.

You can also have your agent propose which.

> Stack feat/b on feat/a, and propose a new GitHub stack

The proposal is only how the row starts: change it with `space`, and nothing is sent until your `y`.

Without it, they are only joined by their bases. Approving in the [browser](../web.md) has the same check.

## 4. Stack again when a layer below changed

When commits are added to a layer, the one above says `⚠ #364 below changed`. Putting the upper layer on the new lower one is [stacking again](glossary.md#stacking-again). yugao runs no rebase and no push: ask your agent, or run the commands yourself.

1. Press `b` on the overview of the upper layer. It shows why, the layers to put again, and the commands to run.
2. Copy the commands with `c` and keep them. You need the push line at the end later.
3. Rebase, in one of two ways.
   - **Ask your agent**: `@`, then `y`. The agent does the rebases only.
   - **Do it yourself**: run the copied commands from the top, each in the worktree it names.
4. When the rebases are done (your agent tells you), press `ctrl+r`, and check the diff with `d`.
5. Take the `#` off the push line you kept, and run it in your terminal. Layers with no pull request yet have no push line.

For a GitHub stack, you can also press `o` on the screen of `b` to open the pull request, and use "Rebase stack" in the browser. The branches here are old after that, so bring them to GitHub's. Run this for each layer, in the worktree of its branch.

```sh
git pull --rebase origin feat/b   # feat/b is the layer's branch
```

Then press `ctrl+r` in yugao.

## 5. Merge

### A GitHub stack

1. Press `M` on the overview of the layer you want in. Every layer from the bottom up to it is listed.
2. `K` puts one more layer in, `J` one fewer. You cannot skip one in between.
3. Choose the method with `1`, `2` or `3`, and what to clean up with `space`.
4. Press `y` to merge. All of the chosen layers go in, or none does.
5. yugao aligns the base of the layer left above by itself. If it still says `⚠ base changed`, press `b` on its overview. This screen takes GitHub's new base into yugao's record. If "The local branch" shows commands, copy them with `c`.
6. Press `y` to align it. Run the copied commands in the worktree of that layer, and the local branch is as GitHub's.
7. If there is one more layer above and it says `⚠ lower layer changed`, GitHub has rebased it. Run `git pull --rebase origin <branch>` in the worktree of that layer, and press `ctrl+r`.

### Joined by their bases only

Merge them one at a time, from the bottom.

1. Press `M`, then `y`, on the overview of the bottom layer.
2. Press `o` on the overview of the next one. In the browser, change the base of the pull request to `main`.
3. Back in yugao, press `ctrl+r`. The base is aligned by itself. If it still says `⚠ base changed`, align it with `b`, then `y`.
4. Press `b` once more. If it is to be stacked again, do so as in [step 4](#4-stack-again-when-a-layer-below-changed).
5. This layer is now the bottom one. Go back to 1.

## If it does not work

- **There is no `planned` row**: the folder of your worktrees is not set, or is another one. Set it with `R`, then `P` on the dashboard. When one is set already, `P`, then `e` changes it.
- **`J` or `K` says "is not opened here yet"**: yugao does not have that layer yet. Open it with `enter` on its row on the dashboard.
- **You cannot choose "make them a GitHub stack"**: the pull request below is another person's, or is in the middle of a stack. The screen says why. You can still open them joined by their bases.
- **The row `stack` says "cannot be added"**: read the reason under it. If it says to stack the commits again, do so with `b` and open the list again. The pull request can be made as it is, too.
- **The pull request is made but the row `stack` stays**: GitHub refused the stack. Open the list with `S`, then `y` asks again and `x` gives it up. The pull request is not made again.
- **`b` says "No commands are given"**: GitHub has commits that are not here. If someone else pushed them, bring them here first. If GitHub rebased the stack, run `git pull --rebase origin <branch>` in the worktree of that layer. If you have stacked again already, only the push you kept is left.
- **`M` says "#364 below is merged first"**: they are joined by their bases only. Merge from the bottom layer.
- **`M` says "open #364 below in yugao first"**: open the layer below with `enter` on the dashboard, then press `M` again.
- **It stays at "GitHub is merging…"**: yugao keeps looking for the result even if you leave with `esc`. A merge once asked for cannot be cancelled.

In detail: [Opening stacked PRs together from the bottom](../tui.md#opening-stacked-prs-together-from-the-bottom), [Stacking again](../tui.md#stacking-again-b), [Merging a GitHub stack](../tui.md#merging-a-github-stack)

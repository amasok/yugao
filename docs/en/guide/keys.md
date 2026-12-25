# Key cheat sheet

[日本語](../../guide/keys.md)

The TUI's key list (`?`), screen by screen. In the TUI itself, `?` shows the keys of the screen you are on.

- A capital and a small letter are different keys. `P` is `p` with `shift`.
- `gg` is `g` twice, and `]u` is `]` and then `u`.
- `ctrl+s` is `s` with `ctrl`. It is `ctrl` on macOS, too.

These seven are enough to start with.

| To | Key |
|---|---|
| Open / go back | `enter`, `esc` |
| Move | `j` / `k` |
| Open the diff | `d` on the overview |
| Comment on a line, and save it | `c` on the diff, then `ctrl+s` |
| Hand it to the agent | `s`, then `y` on the overview |
| Open the pull request | `P`, then `y` on the overview |
| See the keys of this screen | `?` |

<!-- helpkeys:start (go run -C scripts/helpkeys .) -->

## Anywhere

These work on every screen.

| Key | What it does |
|---|---|
| `?` | the key list |
| `esc` | close / go up |
| `q` | back (quits on the list) |
| `ctrl+r` | read again |
| `ctrl+c` | quit |
| `H` | back |
| `L` | forward |
| `gh` | history |
| `ctrl+o` | go to the place `yugao tui open` sent |

## Moving (vim keys)

These work on the review screens.

| Key | What it does |
|---|---|
| `j` / `k` | one down / up |
| `gg` / `G` | to the top / the end |
| `ctrl+d` / `ctrl+u` | half a page down / up |
| `ctrl+f` / `ctrl+b` | a page down / up |
| `1-5` `gt` / `gT` | pick a tab by number; next / previous tab |
| `]u` / `[u` | next/prev new reply |
| `]r` / `[r` | next/prev awaiting you |
| `}` / `{` | next/prev comment |
| `n` / `N` | next/prev file (diff) or search match |
| `:42` | line 42 on the right (or nearest) |

## Text input

While you type a comment and the like. `[keys]` in the settings changes the keys.

| Key | What it does |
|---|---|
| `ctrl+s` | save |
| `ctrl+e` | write it in your editor (`$EDITOR`) |
| `ctrl+p` | see it formatted / back to typing |
| `esc` | cancel (H, L, j are letters) |

## Dashboard

The first screen `yugao` shows.

| Key | What it does |
|---|---|
| `?` | the key list |
| `ctrl+r` | read again |
| `g` | read GitHub again (once in 60 seconds) |
| `q` | quit |
| `ctrl+c` | quit |
| `j` / `k` | one down / up |
| `home` / `G` | to the first / the last |
| `ctrl+d` / `ctrl+u`, `ctrl+f` / `ctrl+b` | half a screen down / up |
| `1-4` | pick a section |
| `h` / `l` | previous / next section |
| `]u` / `[u` | next / previous PR with a new reply |
| `]r` / `[r` | next / previous PR awaiting your reply |
| `}` / `{` | next / previous request (4, approvals) |
| `@` | ask the agent |
| `1` | the section to review (others' PRs) |
| `2` | the section of my PRs |
| `3` | the section of local changes (no PR yet) |
| `4` | the section of approvals |
| `s` | change the order (3: newest update / your turn first) |
| `p` | show/hide the preview |
| `enter` | open the review |
| `b` | align the base (a row with ⚠ base changed) |
| `y` | copy the row's PR (acme/api#52) |
| `Y` | copy its URL |
| `ctrl+r` | read and sort again |
| `f` | pick a filter |
| `/` | type one (repo:, to:, author:, is:new/unreplied/waiting/fixed/draft/closed) |
| `F` | off (each section's own) |
| `gt` / `gT` | change the preview's tab (enter opens on it) |
| `a` / `e` / `x` / `]p` / `[p` | accept, edit, drop, next, previous proposal on the preview's agent tab |
| `R` | the repositories (register, unregister, planned places, W the browser approvals' keys) |
| `g` | read GitHub again |

- proposal:approve/comment/changes/none (sections 1 and 4 only; by the kind an agent proposed)
- is:reviewed (sections 1 and 4 only; an agent left a proposal or a draft, not sent yet)
- lane:&lt;lane>, lane:- (section 4 only; a lane is a mark not checked; the requests' rows are not narrowed)
- in 2, a grey row is merged (for 24 hours), a ⚠ row is what a cleanup left
- Rows are sorted only on opening, on changing the section, on s and on ctrl+r. The counts are the stores' only.
- Marks of the lo column: ? no data
- ↓ not here
- !v another version (enter asks to make, fetch or migrate it)

**a ⚠ row**

| Key | What it does |
|---|---|
| `X` | check again and remove it (y/N) |
| `enter` | open the closed change |

**Section 4, approvals**

| Key | What it does |
|---|---|
| `a` | accept |
| `e` | edit |
| `x` | throw away |
| `enter` | its place in the PR |
| `}` / `{` | next/previous request |
| `S` | confirm to send |
| `c` | cancel the request |

- 4 approvals: the requests to the agents and their results below them (a accept, e edit, x throw away, enter its place in the PR); below, the approvals waiting (other people's PRs: those with a proposal or a draft)
- the groups' bands and items (◆ group: what an agent asked to approve together; enter the group's screen, S on an item its confirmation; a, e and x do nothing there)

## Tabs of the review screen

The five tabs an open change has.

| Key | What it does |
|---|---|
| `1` | overview |
| `2` | comments |
| `3` | diff |
| `4` | openspec |
| `5` | agent |
| `gt` / `gT` | next/previous tab (a grey tab cannot be opened yet) |
| `esc` | to the list |
| `y` | copy the change's PR (acme/api#52) |
| `Y` | copy its URL |
| `J` / `K` | layer below/above in the stack (same tab; H goes back) |
| `A` | the agent's tab (5); on the diff, a chat beside it, i writes on the line |
| `S` | what to send (on any tab or screen, esc comes back) |
| `M` | merge |

## Overview

Shown when `enter` opens a change (tab `1`).

| Key | What it does |
|---|---|
| `d` | open the diff |
| `t` | open the comments' tab |
| `C` | comment on the whole change |
| `s` | hand to agent |
| `T` | take the turn back from the agent |
| `X` | close change |
| `m` | formatted / raw |
| `P` | open the PR (held/failed: approve again) |
| `r` | send / again |
| `x` | drop held/failed |
| `o` | PR in browser |
| `B` | choose a PR to link; see or undo an automatic link |
| `R` | refs (outside keys) |
| `@` | ask the agent |
| `c` | the title and body by line, to talk with the agent (no PR yet) |
| `<` `>` | split by 5 points |
| `=` | reset |
| `z` | both / description / right |
| `P`, `s`, `S` | on the agent's turn: ask, take it back, go on (with a PR, others' PRs too) |

**With a PR**

| Key | What it does |
|---|---|
| `enter` | open thread |
| `n` | switch between handing it and not |
| `ctrl+r` | read the PR and its reviews from GitHub |
| `s` | hand the turn to the agent |
| `T` | take the turn back from the agent |
| `c` | copy the paste line |
| `S` | to send (push, title/body, replies, requests, artifacts on one screen; P too) |
| `M` | merge (when it may) |
| `o` | open the PR |
| `X` | close the change (PR closed) |
| `E` | edit the title and body (a proposal: its row) |
| `F` | fast-forward (pull commits only on GitHub) |
| `b` | align the base (GitHub changed it; others' PRs too), stack again (a lower one moved), change it (before PR) |
| `a` | the PR's artifacts (documents on GitHub): read, hand to the agent |

**Others' PRs**

| Key | What it does |
|---|---|
| `ctrl+r` | read the PR and its reviews from GitHub |
| `F` | fetch the new push (no checkout) |
| `s` | hand the turn to the agent |
| `T` | take the turn back from the agent |
| `X` | close |
| `enter` | open the selected thread |
| `n` | do not hand (both once its row shows) |
| `O` | hand the pull request to your own command (only with `[open] command` in the settings) |

## Comments

Tab `2`.

| Key | What it does |
|---|---|
| `enter` | open |
| `n` / `p` | next/previous comment (a long one half a screen at a time) |
| `d` | to its line in the diff |
| `r` | reply |
| `X` | resolve |
| `C` | comment on the whole change |
| `f` | filter by a mark |
| `F` | clear |
| `s` | by state / by time |
| `m` | drawn / raw |

- Marks: ●new reply
- !awaiting you
- …awaiting them
- ✓resolved
- +fixed

## Diff

Tab `3`, or `d` on the overview.

| Key | What it does |
|---|---|
| `V` | select a range of lines |
| `C` | comment on the whole change |
| `enter` | thread / open folded file |
| `esc` | drop range |
| `c` | comment on the line (on another's PR: a line draft to send to GitHub) |
| `v` | mark this file seen or not (in the tree too) |
| `]v` / `[v` | next/prev file not seen |
| `w` | hide or show space-only changes (in the tree too; hidden, the push is not seen) |
| `/` | search every file's lines (a capital minds case; not threads or names) |
| `esc` | end search |
| `h`, `ctrl+w h`, `f` | to the file tree (in it: enter the file  l, ctrl+w l, esc back) |
| `p` | Markdown preview (on .md) |
| `f` | file list (with no tree shown) |
| `t` | file tree (narrower than 100) |
| `z` | fold/open the thread at the cursor (on a diff line: its thread) |
| `Z` | fold/open all (folds if any is open) |
| `R` | range (all / since last / since last sent / in a stack: all from trunk) |
| `F` | a thread's fix diff (esc back) |
| `r` | write on a thread (local: talk with the agent; GitHub: reply draft) |
| `i` | ask the agent on it (not sent; local: as r) |
| `a`, `e`, `x` | accept, edit, drop its proposal (none: e edits the draft) |
| `tab` | switch proposal |
| `X` | resolve / reopen |
| `i` | on a line of another's PR: ask the agent in a question only thread (never sent) |
| `i` | on your own change: write on this line (pane A shown) |
| `a`, `e`, `x` | accept, edit, drop the pane's proposal |
| `m` | drawn / raw |
| `H`, `esc` | back to sending (from there) |
| `b` | stack again, align or change the base (as overview) |

- ✓ seen
- ↻ changed since (your bookmark: not what S asks you to see, never on GitHub)
- ~ only spaces changed (old and new line numbers)
- ⋯ such changes folded (enter opens)
- Threads: framed under their line (writer's color; heavy: proposal waiting)
- ▾ open
- ▸ folded
- ▍ range
- resolved/outdated (at file end) start folded
- ⋯ thread outside the diff

## File list

`f` on the diff, when the tree is not shown.

| Key | What it does |
|---|---|
| `enter` | to the file's diff |
| `v` | mark seen or not |
| `]v` / `[v` | next/prev file not seen |
| `w` | hide or show space-only changes ("spaces": a file with only those) |

- ✓ seen
- ↻ changed since (your bookmark: not what S asks you to see, never on GitHub)

## Markdown preview

`p` on the diff of a `.md` file.

| Key | What it does |
|---|---|
| `enter` | open the thread |
| `c` | block comment (on diff lines) |
| `C` | comment on the whole change |
| `m` | formatted / raw |
| `p` | back to diff |

- ┃+ added lines
- ┃~ changed lines
- ┃ only lines near the diff (unmarked blocks take no line comment)

## openspec

Tab `4`.

| Key | What it does |
|---|---|
| `j` / `k` | pick a file (scroll in the file) |
| `enter` | open |
| `tab` | tree and file |
| `m` | raw/drawn |
| `d` | that file on the diff tab (files in the diff only) |
| `space` | page the file |

## agent (the talk with the agent)

Tab `5`, or `A`.

| Key | What it does |
|---|---|
| `j` / `k`, `]p` / `[p` | next/previous thread (the sections' headings passed over) |
| `enter` / `d` | this thread in the diff |
| `i` | ask (write, on a local thread and the change's talk) |
| `r` | write, reply |
| `a` | accept the proposal |
| `e` | edit and accept |
| `x` | throw the proposal away (its text stays in the conversation) |
| `tab` | switch proposals |
| `X` | resolve / reopen a local thread |
| `w` | withdraw all the drafts suggested for withdrawal |
| `u` | restore a draft the agent withdrew, to wait for you |
| `z` | fold / open the withdrawn drafts |
| `ctrl+d` / `ctrl+u`, `ctrl+f` / `ctrl+b` | scroll the flow on the right (gg to the start, G to the end) |

- on the row of one of them, x withdraws it, u keeps it (the suggestion goes), e edits it (it becomes your text)

## Ask the agent

`@` on the overview or on a row of the dashboard.

| Key | What it does |
|---|---|
| `tab` | to the next field |
| `r` / `f` / `a` | pick what to ask: `r` drafts of the replies (before the PR: a review), `f` fix the comments, `a` ask in one line |
| `space` | put in/out |
| `ctrl+s` | ask |
| `esc` | cancel |
| `v` / `a` | on another person's PR, pick what to ask: `v` review the whole PR, `a` ask in one line |

## Artifacts (documents on a pull request)

`a` on the overview of a change with a pull request.

| Key | What it does |
|---|---|
| `j` / `k` | choose |
| `enter` | open its body (on a proposal: read GitHub and open the confirmation that approves and sends it) |
| `o` | open the pull request on GitHub (browser) |
| `n` | hand another person's artifact to the agent / take it back (the agent sees only those handed) |
| `c` | write a new proposal (your own pull request only; on your own artifact its name is filled in, and kept, the proposal starts from that one's body. Nothing is sent to GitHub before you approve) |
| `e` | edit a proposal |
| `x` | discard a proposal (asks first) |
| `r` | send a failed approval again, or one waiting |

- to read them again: ctrl+r (the pull request, and its artifacts with it)

## An artifact's body

`enter` on the list of artifacts.

| Key | What it does |
|---|---|
| `j` / `k` | scroll |
| `m` | Markdown drawn / raw (HTML is always its source) |
| `o` | open the pull request on GitHub (browser) |
| `n` | hand another person's artifact to the agent / take it back (the agent sees only those handed) |
| `e` | edit a proposal |
| `x` | discard a proposal (asks first) |

## Thread

`enter` on a local thread.

| Key | What it does |
|---|---|
| `r` | write (your change, question only: talk with the agent; else a reply) |
| `i` | same (others' PRs: ask the agent) |
| `e` | edit draft |
| `D` | delete draft |
| `X` | resolve/reopen |
| `F` | fix diff |
| `m` | drawn / raw |
| `n` / `p` | next/prev comment |
| `enter` | open/fold a past version |

## Responses

`enter` on a GitHub thread of the pull request.

| Key | What it does |
|---|---|
| `a` | put in / take out of the send |
| `t` | resolve as well on sending (threads you started) |
| `e` | edit the reply draft (or write one) |
| `r` | reply |
| `i` | ask the agent (not sent) |
| `D` | delete your draft |
| `V` | diff of versions (each press one version back) |
| `enter` | in the plan's section opens and folds the earlier versions |
| `s` | hand the turn to the agent |
| `n` | do not hand (auto → do not hand → hand) |
| `tab` | sections (side by side from width 120) |
| `v` | the commits that changed the line / since the comment |
| `X` | resolve (as t) |
| `d`, `enter` | to the line in the diff |
| `F` | all the fix diffs |
| `m` | formatted / raw |
| `o` | open on GitHub |

**on a proposal waiting**

| Key | What it does |
|---|---|
| `a` | accept (a reply is put in to send) |
| `e` | edit and accept |
| `x` | discard (asked; a plan's: in the plan's section) |

## Title and body

`c` on the overview or before opening the pull request.

| Key | What it does |
|---|---|
| `c` | start a thread with the agent on the line (or the title) |
| `V` | range (body only) |
| `esc` | drop range / back |
| `}` / `{` | next / previous thread |
| `Z` | fold/open all (folds if any is open) |

- The raw text only (no m). What is written is never sent to GitHub

**On a thread**

| Key | What it does |
|---|---|
| `r`, `i` | write (to the agent) |
| `X` | resolve / reopen |
| `z` | fold / open |
| `enter` | its screen |

**On a rewrite**

| Key | What it does |
|---|---|
| `a` | accept (opened first if not all shown) |
| `e` | edit and accept |
| `x` | throw away |

## Before opening the pull request

`P` on the overview, with layers under it that have no pull request yet. `enter` on an item of a group opens it too.

| Key | What it does |
|---|---|
| `y` | approve and send (asks once while a thread on the title or body is not resolved) |
| `e` | edit the title and body |
| `c` | the title and body's screen (write on a line to the agent; back, it is read again) |
| `D` | draft or not |
| `t` | put the Asana task's link in / take it out |
| `r` | enter / leave the reviewers |
| `space` | put a reviewer in / out |
| `a` | add a reviewer |
| `enter` | add the typed name |
| `d` | the diff not reviewed |
| `m` | body formatted / raw |
| `esc` | cancel |
| `s` | a GitHub stack or not (when several are published: up and down choose the layer, and D, t, r, e and d are of it) |

## To send

`S` on any tab or screen of a change: before its pull request, with it, and on another's. One `y` sends the push, the pull request, the title and body, the review, replies, resolved threads, review requests and artifacts of one list. `P` and `E` on the overview open it on their row.

| Key | What it does |
|---|---|
| `y` | approve and send what is chosen (all at once; nothing more is asked) |
| `space` | put in / take out (one not read: once it is shown to the end) |
| `n` | to the next one not read |
| `enter` | open the contents (again: to its line on the diff; S or H comes back) |
| `e` | edit (it becomes yours, and counts as read) |
| `x` | give up sending (a row held, failed or waiting; the text stays) |
| `+` | put in all that was read |
| `-` | take everything out |
| `t` | resolve with the reply, or not |
| `p` | how the replies go (at once / to your pending review) |
| `v` | the review's kind (comment → approve → request changes) |
| `w` | withdraw all the drafts suggested for it |
| `D` | open the pull request as a draft, or not |
| `l` | the Asana link in or out |
| `a` | add a reviewer |
| `d` | difference / whole (of a push: only what is not reviewed / all) |
| `c` | open the threads of the body (on the title and body) |
| `M` | the screen to merge |
| `m` | raw / drawn |
| `ctrl+r` | read again |
| `o` | open the pull request in the browser |
| `j` / `k` | choose |
| `ctrl+d` / `ctrl+u` | scroll the right side |
| `esc` | back |

## The contents of one to send

`enter` on a row of the list to send.

| Key | What it does |
|---|---|
| `space` | show more / (at the end) put it in and go on |
| `e` | edit (it becomes yours, and counts as read) |
| `x` | discard the proposal or the draft (asks first) |
| `c` | on a push: comment on its lines, on the diff's tab; on the title and body: its threads |
| `n` | on a push: the next file; else the next one not read |
| `enter` | to its line on the diff (S or H comes back) |
| `d` | difference / whole (of a push: only what is not reviewed / all) |
| `m` | raw / drawn |
| `j` / `k` | scroll |
| `ctrl+r` | read again |
| `esc` | to the list |

## Before sending a review

`enter` on an item of a group.

| Key | What it does |
|---|---|
| `y` | approve and send (queued) |
| `p` | switch how to send (now / to a pending review on GitHub) |
| `v` | switch the kind of review (comment / approve / request changes) |
| `space` | put in / take out |
| `+` | all (not the proposals) |
| `-` | take all out |
| `t` | resolve as well (others' PRs) |
| `w` | withdraw all the drafts the agent suggests withdrawing (u on the agent tab restores them) |
| `enter` | to the line in the diff (H goes back) |
| `e` | edit the text |
| `a` | add reviewers |
| `d` | the diff not reviewed |
| `m` | raw / formatted |
| `tab` | list and whole text (narrower than 100) |
| `esc` | cancel |

## Merge

`M` on the overview.

| Key | What it does |
|---|---|
| `y` | approve and merge |
| `1` / `2` / `3` or `1-3` | how (merge commit, squash, rebase) |
| `esc` | cancel |
| `↑` / `↓` | pick a row of the cleanup |
| `space` | put it in / take it out (chosen at first by [merge] cleanup of the settings) |
| `K` | one more layer goes in (a GitHub stack, from the bottom) |
| `J` | one layer fewer (a GitHub stack) |
| `o` | open the pull request on GitHub |

- [-] is not removed (why is under it). A worktree with ignored files (.env, …) is removed only when put in
- while it cannot be merged yet, it says what is missing: ctrl+r read again

## Rewriting a pull request's title and body

`enter` on the title and body of a group. (For one alone, `E` on the overview opens its row of the list to send.)

| Key | What it does |
|---|---|
| `y` | approve and send (asks once while a thread on the title or body is not resolved) |
| `e` | edit the title and body (it becomes your proposal) |
| `c` | the title and body's screen (write on a line to the agent; back, it is read again) |
| `d` | diff / whole text |
| `x` | drop the proposal |
| `esc` | back |

**When it cannot open (GitHub changed after the proposal)**

| Key | What it does |
|---|---|
| `e` | write it again from GitHub's title and body |

## Fast-forward

`F` on the overview.

| Key | What it does |
|---|---|
| `y` | take in |
| `esc` | cancel |

## Linking a pull request

`B` on the overview, when an agent proposed the link.

| Key | What it does |
|---|---|
| `y` | approve and link (nothing is sent to GitHub) |
| `d` | drop the proposal |
| `B` | choose a PR (when it cannot open) |
| `esc` | back |

## Choosing the pull request to link

`B` on the overview of a change of your own before its pull request (with no proposal of a link).

| Key | What it does |
|---|---|
| `y` | link the one chosen (nothing is sent to GitHub) |
| `o` | open on GitHub |
| `b` | change the base (before the PR) |
| `esc` | cancel |

## The pull request linked automatically

`B` on the overview, when the pull request was linked automatically.

| Key | What it does |
|---|---|
| `u` | take it off (the PR on GitHub does not change) |
| `esc` | back |

## Aligning the base

`b` on the overview or the dashboard, when GitHub changed the pull request's base.

| Key | What it does |
|---|---|
| `y` | approve and align (nothing is sent to GitHub) |
| `c` | copy the commands that put the local branch on GitHub's head |
| `@` | ask an agent |
| `d` | open the diff |
| `esc` | cancel |

## Stacking again

`b` on the overview, the diff or the dashboard of a layer of your own, when a lower layer of the stack changed. It only reads.

| Key | What it does |
|---|---|
| `@` | ask an agent (the rebases only, no push) |
| `c` | copy the commands |
| `o` | open GitHub (a GitHub stack) |
| `d` | open the diff |
| `j` / `k` | up/down |
| `esc` | back |

- (yugao runs no rebase and no push)

## Changing the base

`b` on the overview, the diff or the dashboard, on a change of your own before its pull request.

| Key | What it does |
|---|---|
| `j` / `k` | pick the base |
| `y` | change to it (nothing is sent to GitHub) |
| `esc` | cancel |

## Group of approvals

`enter` on a `◆ group` band in the dashboard's section 4.

| Key | What it does |
|---|---|
| `j` / `k` | pick |
| `enter` | the item's confirmation (back with esc, y approves with the choices made there) |
| `x` | exclude (with its label's items) |
| `u` | restore |
| `y` | approve them all (the first lists each item, y again approves) |
| `d` | discard the group (the agent's proposals are thrown away, the rest wait alone) |
| `t` | the reason whole / cut |
| `esc` | back |

- ┌ why it asks for approval ┐ is the agent's text: yugao has not checked it

**Group item**

| Key | What it does |
|---|---|
| `O` | the group's screen (the band ◆ group on top: an item an agent asked to approve with others; one waiting in the group is approved on the group's screen, not with y) |

## List (one repository)

`enter` on a row of the repositories.

| Key | What it does |
|---|---|
| `enter` | open |
| `/` | filter (↑/↓ move while typing) |
| `r` | take in a PR |
| `N` | start from an existing PR |
| `O` | others' PRs |
| `W` | web approval keys (passkeys for yugao web) |

## Repositories

`R` on the dashboard.

| Key | What it does |
|---|---|
| `j` / `k` | one down / up |
| `home` / `G` | to the first / the last |
| `ctrl+d` / `ctrl+u` | half a screen down / up |
| `ctrl+f` / `ctrl+b` | a screen down / up |
| `enter` | open the repository's screen (with no data, not here or another version, asked first; on the folded line, show the folded ones) |
| `esc` / `d` / `R` | back to the dashboard (to review, my PRs and local changes in one table) |
| `/` | filter by name and owner/name (esc clears) |
| `a` | register |
| `x` | unregister the row (its data stays) |
| `p` | the row's planned place |
| `P` | the default planned place |
| `g` | read GitHub again (once in 60 seconds) |
| `ctrl+r` | read again |
| `W` | the browser approvals' keys |
| `q` | quit |

- Rows are in the order of what there is to do; they are sorted again only on opening, coming back, ctrl+r and after g.

## References

`R` on the overview.

| Key | What it does |
|---|---|
| `↑↓`, `Tab` | move |
| `Enter` | save |
| `ctrl+d` | delete / undo |
| `ctrl+u` | empty the field |
| `Esc` | cancel |

## History

`gh`.

| Key | What it does |
|---|---|
| `j` / `k` | move |
| `enter` | go there |

- ● the place on show
- grey: a change that cannot be opened any more

<!-- helpkeys:end -->

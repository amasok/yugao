# TUI

[日本語](../tui.md)

`yugao` (or `yugao tui`) opens the reviews of the repository in the directory you start it in. The author is always `user:tui`. What you write on your own change (`c`, `C`, `r`, `i`) is a talk with the agent, and the agent sees it as soon as you save it (`s` hands over the turn). What you write on another person's PR is a draft: the agent cannot see a `C` comment until you hand it over with `s` (a `c` line comment is a draft to GitHub, not sent until you approve it on `S`). Press `?` on any screen to see its keys. The first run is in [Getting started](getting-started.md), and the flow of each stage in [Workflow](workflow.md).

The screens are in the display language ([Display language](getting-started.md#display-language)). This page quotes them in English.

Opened inside a repository, it starts on the [dashboard](#cross-repository-screen) of that repository alone (the heading says "(`<name>` only)" and the repository column is not shown; it stays on this repository till the filters can be changed. The design is in `openspec/changes/archive/2026-12-15-cross-repo-first/design-inrepo.md` and `openspec/changes/archive/2026-12-17-tui-redesign/design-dashboard.md`). The closed changes and the list as it was (`N`, `O`, `r`) are opened by `enter` on this repository's line of `R`, the repositories.

- `enter` on a line goes into the repository's screen opened in the folder you started in. Started in `.worktrees/feat-x`, it goes in on `feat-x`, so the fast-forward, the merge, planned PRs and how the base is decided are as they were when yugao was opened in a repository before.
- The sending of this repository's approved operations not sent yet and the pulling in of its PRs run behind the dashboard too. That something was sent, or that there are new comments, is said on the dashboard's bottom line. The cross-repository pulling in of your own PRs leaves this repository alone (its screen pulls it in; not twice).
- Other people's PRs are read from GitHub only when it opens and on `g`, never every 5 minutes, and only this repository's (also on screen 1, which then says "other people's pull requests are read of the repository opened in only" at the top). When this or another terminal read the same repository less than 60 seconds ago, they are not read, and "the others' pull requests can be read with g in n seconds" is shown.
- `R` opens [the repositories](#cross-repository-screen) (`esc` comes back to the dashboard). When the repository is not registered, "not registered (register it with a to see it outside the repository too)" is shown on top, and `a` on the dashboard checks this repository and registers it (the same checks as the folder tab of the registration screen). A repository not registered is not written to the registration, and its planned PRs are looked for in the default place (`[planned] worktrees` in `repos.toml`).
- When the repository's folder cannot be used in the registration (a symbolic link, someone else's, a `.git` others can write, and so on), it starts on the repository's list as before.

Opened in a folder that is not a repository (an org folder such as ghq's `github.com/acme`), it shows the [cross-repository screen](#cross-repository-screen).

## Opening what you point at (`yugao tui <where>`)

```sh
yugao tui add-limiter            # inside a repository, open that change (its id or its branch)
yugao tui acme/api:add-limiter   # from anywhere, open that change of a registered repository
yugao tui acme/api#42            # open a PR by its number (other people's PRs too)
yugao tui --approvals            # open the dashboard's section "4 approvals"
yugao tui --lane prj-security    # start it with a lane (see "Lanes" below)
```

- The dashboard opens as always and, once its first reading is done, what you pointed at is opened as `enter` on its row would. It is opened once, at start only. `H` or `esc` goes back to the dashboard with the cursor on that row (on the section's first row when a filter hides it).
- `#<number>` first opens yugao's change of that PR (the open one when there are several, then the newest). Without one, it opens the PR's row of the GitHub list the dashboard read. Another person's PR asks "start reviewing …. The head is fetched (not checked out)" first and fetches nothing until you press `y`. Nothing new is asked of GitHub to open it.
- Inside a repository you can point at another registered repository with `<owner/name>:` and `<owner/name>#`. The dashboard's filter is not changed.
- When it is not found, the dashboard stays and its bottom line says why (no such change, not among the changes the dashboard read (up to 50 open and 20 closed ones), not registered, the repository's state (`?`, `!v`, `↓`), the PR is not in the list, GitHub could not be read yet (the limit or another error)). What you typed is shown with the terminal's control characters taken out, cut to 80 characters.
- A wrong form (`acme/api#4x` and so on), `--approvals` together with a place, or a `<change>` without `<owner/name>:` outside a repository ends with exit code 2 without opening the TUI. `yugao` (no command) takes no argument.
- A change named `open` or `quit` is pointed at as `yugao tui <owner/name>:open` or `yugao tui <owner/name>:quit` (`yugao tui open` and `yugao tui quit` are the commands below).

## Giving a running TUI a place to open (`yugao tui open`)

From another pane or a launcher (tmux, hub and so on), have a running TUI open a change or a PR.

```sh
yugao tui --lane prj-security                         # start it with a lane
yugao tui open acme/api:add-limiter                   # have the running TUI open it
yugao tui open --lane prj-security acme/api#42        # choose the TUI by its lane
yugao tui open --tab agent acme/api:add-limiter       # have it open on the agent tab
yugao tui open --approvals-lane prj-security          # have it open section 4 narrowed to lane:prj-security
yugao tui open --list                                 # only list the running TUIs
yugao tui open --list --json                          # with their version and what they are doing (activity)
```

- When the TUI starts, it makes a way in only you can use, in `$XDG_STATE_HOME/yugao/tui/` (usually `~/.local/state/yugao/tui/`, 0700): a UNIX socket (0600). It checks that the peer is your own user, and takes requests of one line, 1 KiB at most. A request of a yugao running with other settings' folders (`XDG_CONFIG_HOME` and so on) is refused.
- It goes to the place given only when you are doing nothing. It opens it as `yugao tui <where>` does on starting; when it is not found, the bottom line says why after "opened from outside: ". On a repository's screen, it first goes back to the dashboard as `esc` does; `H` or `esc` goes back to the dashboard's row. Keys in the 0.4 seconds after going are dropped (so that what you were typing does not act there).
- It does not go, and only keeps the place, when: something is being written (an input, a y/N question, a filter and so on), the key list (`?`) is open on a repository screen, something is being sent or synced, a key was pressed in the last 2 seconds, `$EDITOR` is open, it went to a place less than a second ago, the place came from an agent (MCP), a confirmation screen is open, or the place of an earlier `--approval` has not opened yet.
- While you only look at the dashboard's "4 approvals", it goes, with `--approval` too. It only keeps the place while you do something there: a filter or the preview's input, a y/N question or the key list (`?`) is open, the preview is writing (just after a proposal was accepted or discarded), or a change's screen is being opened.
- The place of `--approval` opens once the dashboard has finished reading. When you press a key meanwhile, it does not open and is marked as below (`ctrl+o` goes there).
- A place kept is marked on the right of the bottom line, `↪ a place to open arrived (ctrl+o)` (one place only: a new one replaces it; it is dropped silently after 10 minutes). `ctrl+o` goes there. In an input (the repository screen's input, the dashboard preview's input, `@`'s request screen) `ctrl+o` goes to the input (it may be bound in `[keys]`), and the mark says "close the input, then ctrl+o". While something else is being written outside an input (a y/N question, a filter and so on), `ctrl+o` does not go and says "close what you are writing, then press ctrl+o". With no place kept, `ctrl+o` does nothing.
- A place given by `yugao tui open` while something is being written (or `$EDITOR` is open) is asked about on the bottom line once it closes: "a place to open arrived: go to acme/web#42? (y/N)". Keys in the first 0.4 seconds of the question are dropped (so that a key typed right after saving with `ctrl+s` is not an answer). `y` goes there (when the registration changed meanwhile, it does not go and says why); `n`, `esc` and any other key do not go (the mark stays). A place from an agent (MCP), or given with nothing being written within 2 seconds of a key or 1 second of going, is not asked about: only the mark and `ctrl+o`. When a place from an agent cannot be opened, why is said after the writer's name, like "from claude: ".
- `yugao tui open --approval` opens the change's approval confirmation screen (as `S` on the dashboard's "4 approvals" does). Gone to from "4 approvals", `esc` comes back to the row of the same change there. A confirmation screen opened from outside names the place on top, like "opened from outside: acme/api:add-limiter" (after "from claude: " for a place from an agent), and for a second after it opens takes neither `y` nor the keys that change what is approved (`D`, `t`, `r`, `a` and `space` of a PR's confirmation; `space`, `t`, `-`, `+`, `a`, `v` and `p` of what to send): "wait a second, then press y to approve". Pressing `S` yourself while the screen is on its way does not take the line on top or the second away. A y/N question the going brought up (to start reviewing another person's PR, to migrate a store and the like) takes no `y` for a second after it shows either. Screens and questions you open by hand take keys at once, unless you pressed another key before they opened. From outside, only what is shown moves: approving and sending are done by your own keys.
- `yugao tui open --tab agent` (`tab: "agent"` of MCP's `open_in_tui`) has it open the change on its agent tab instead of the overview (`#<number>` finds the imported change as before). The value is `agent` only, and it goes with neither `--approval` nor `--approvals` (exit code 2). Going or keeping follows the rules above; the mark of one kept is `↪ a place to open arrived (agent) (ctrl+o)`, and `ctrl+o` goes to the agent tab. A TUI of a former version, which does not know `--tab`, refuses it with `detail` `old_tui` (it is not opened on the overview instead; start the TUI again).
- Only registered repositories open. A TUI started inside a repository takes places of that repository only.
- `yugao tui open --approvals` has it open the dashboard's "4 approvals" (its filter as it is). `--approvals-lane <lane>` (alone too) has it open section 4 with the filter set to `lane:<lane>` alone. It names no repository, so a TUI started inside any repository takes it. Going or keeping follows the rules above; the mark of one kept is `↪ the approvals (prj-security)` (`↪ the approvals` with no lane). `--lane` (which TUI to give it to) and `--approvals-lane` (how section 4 is narrowed) are not the same.
- A lane of `--lane` (the root's flag; `yugao --lane` is the same) is a letter or digit first, then letters, digits and `-`, `_`, `.`, up to 64 (case counts; another form ends with exit code 2). `YUGAO_LANE` is not read. When a TUI of that lane runs already, it ends with exit code 4 without taking the terminal. With a lane and no socket made (where the TUI opens on one repository's screen, Windows and so on) it ends with 1. A TUI with no lane runs on without its socket, saying why once on top.
- When its lane's socket is removed or replaced, it is made again and the bottom line says so once. When it cannot be made 3 times, the lane is let go and the bottom line keeps saying that the lane was let go and to start yugao tui again.
- The `--name` of before is gone (with no alias: cobra's `unknown flag`, exit code 1). An outside tool that uses `yugao tui --name`, `tui open --name`, `open_in_tui`'s `name`, the answer's `name`, `chosen_by: "name"` or `name_mismatch` changes them to `lane` (`v` stays 1).
- To refuse places from outside, turn it off in the settings (`yugao tui open` then ends with exit code 2). The TUI makes its socket but takes no place, and `yugao tui quit` does not close it:

```toml
[ui]
remote_open = false   # true by default
```

- How to call it, which TUI is chosen, the exit codes and `--json`: [cli.md](cli.md#tui-open-giving-a-running-tui-a-place-to-open).
- On Windows no socket is made (`yugao tui open` finds no TUI: exit code 3).

## Closing a running TUI from outside (`yugao tui quit`)

A running TUI stays the old version after yugao is updated. `yugao tui quit` closes a TUI with nothing being written in it, as `q` does, and waits for its process to end. Its form and answers are in [cli.md](cli.md#tui-quit-closing-a-running-tui-when-nothing-is-being-written).

```sh
yugao tui open --list --json                          # look at the version and what each is doing (activity)
yugao tui quit --lane prj-security && yugao tui --lane prj-security   # once closed, start it again with the new version
```

- It closes only when there is no input, question, choice, confirmation screen or `$EDITOR`, nothing is being sent, synced or written, and 2 seconds passed since the last use. The choices of what to send that you left to look at the diff count as being written, after going back from the repository's screen too (open that screen with `S` and close it, and they no longer count).
- When it stays, the screen, the bottom line and the marks do not change, and it does not close later. There is no way to force it.
- The cursor, the filters, the range chosen in a diff and the mark of a place kept go, as with `q`.
- What you begin to type just as it closes does not go into the TUI, and may go into the shell that comes back.
- Operations approved but not yet sent to GitHub stay, and are sent when a TUI is started next. They are not sent until then.
- A TUI with `[ui] remote_open = false` is not closed (`off`). A TUI of a former version without this cannot be closed from outside: press `q` in it (`old_tui`).
- It does not work on Windows (no TUI is found: exit code 3). MCP has no tool to close it.

## Copying a PR (`y`, `Y`)

On a dashboard row with a PR (1 to review, 2 my PRs; in 3 local changes the changes with a PR; in 4 approvals the PR of a request's or an approval's row) and on the review screen (on any tab, the change's PR), `y` copies `acme/api#52` and `Y` copies `https://github.com/acme/api/pull/52`.

```
 copied: acme/api#52  (to the clipboard, if the terminal takes it)
```

- It is copied as the overview's `c` copies, to the terminal's clipboard (OSC 52). What was copied is shown on the bottom line too, for a terminal that does not take it. No command such as pbcopy is run.
- The string is made of the registered `owner/name` and the PR's number only: never of a title or a branch's name.
- On a row with no PR (a change before its PR, a planned branch) it says "there is no pull request" and copies nothing.
- In an input it is typed as a letter. On screens such as what to send, `y` still approves, and on a y/N question on the bottom line (including "fetch the head" right after `yugao tui acme/api#52` starts) `y` and `Y` mean yes: nothing is copied.
- A y/N question that comes once a reading in the background ends, not at the key you pressed (connecting a PR, starting a review, `ghq get`, migrating a store and so on), is not shown while you type in an input, after `/` or `:` on the diff, or in a filter, while you choose a PR in the window of `N` or `O`, or while you answer a question your own key brought up or one of the cross-repository screen: it is shown once you finish or give up. When the change or the screen changed meanwhile, it is not shown. For a second after it is shown it takes no `y` ("wait a second, then press y to approve"). A question your own key brings up at once works at once.
- A paste goes as text into what you are typing in, and never works as a key (pasting `y` approves nothing and answers no question). An entry of one line (a filter, the place of planned PRs, the owner, `/` and `f` on the dashboard, `/` on the diff) takes only the first line that is not empty, cut at its limit. While a question, the key list (`?`), a window to choose in or the screen of `W` is on top, nothing goes into the entry under it.
- The confirmation screens (`P`, `S`, `M`, `E`, `B` and `F`) also open once their reading ends. If you went to another screen, tab or change meanwhile, they do not open ("not opened: you went to another screen"); while an input, `?` or a question is up, they open after it is done. When you pressed another key between asking and opening, or when a screen read again while open shows something else, it takes neither `y` nor the keys that change what is approved for a second after you see it. A screen read again under another one is replaced there, under it. The other keys work.
- When you go to another screen after asking for something, how it ended is said on the bottom line of the screen you are on: a failed write such as a registration, a fast-forward done or failed, a review started (its change is not opened if you went elsewhere), and what to send when it could not be read again after you left it for the diff (`H` goes back and reads it again; it takes no `y` until that is done). When yugao was opened in a repository and you are back on the dashboard, it is said on the line above the dashboard.

## Cross-repository screen

Run `yugao` in a folder outside a repository, and the changes of all repositories registered on this computer are shown in one list (the global cross-repository screen; the design is in `openspec/changes/archive/2026-12-05-cross-repo-view/` and `openspec/changes/archive/2026-12-14-ghq-anywhere/`, ADR 0111 and ADR 0113).

- **The repositories** (`R` on the dashboard; the screen to choose a repository as it was. The design is chapter 2 of `openspec/changes/archive/2026-12-15-cross-repo-first/` and 8-2 of `openspec/changes/archive/2026-12-17-tui-redesign/design.md`): two lines per registered repository (one line on a terminal too low, where `owner/name` is not shown at width 80 or less): on the first its name and the counts of your changes by mark (`✗ failed n`, `⏸ held n`, `⇡ sending n`, `● n` your turn (including others' pull requests under review), `awaiting n` awaiting your reply, `◆ n` the agent's, `✗ PR closed n`) or its state (`no changes` no changes, `no data` no data, `not found locally` not here, `another version …`, `unreadable: …`, `reading…` reading; `bare · n worktrees` first for a bare repository), on the second, dim, its GitHub `owner/name`, `asked n (you m)` (asked of you or your team), `answered n`, `new push n`, `my PRs n` and `planned n`. Zero counts are not shown. Before GitHub is read, and when it cannot be, the asks are empty and the reason is on the top right; a repository that alone could not be read, or has more than was read, shows `asked ?`. The top right is the sum of all (`your turn n · asked n · answered n`). The lines are in the order of what there is to do (failed, held, sending → your turn and the like → the agent's turn, asked of a team, my PRs, planned → a state only → nothing; by name within each), sorted again only on opening, on coming back, on `ctrl+r` and after `g`'s reading (the readings every 2 seconds change the counts only). More than 5 repositories with nothing to do are folded after the first 3 into one line `… (n more with nothing to do)` (`enter` shows them; `/` searches the folded ones too). The cursor starts on the first line (on the first of the owner when the folder you started in is under `github.com/<owner>`). Keys: `enter` go into the repository (with no data, not here or another version, asked first as on the state line below; a bare one has its worktree chosen), `/` filter by name and `owner/name`, `a`, `x`, `p`, `P`, `g`, `ctrl+r`, `W`, `esc` (with no filter), `d` and `R` back to the dashboard, `?`, `q`.

```
 yugao ─ repositories (12 registered)           your turn 3 · asked 5 · answered 1
 ──────────────────────────────────────────────────────────────────────────────────
▌ api    ✗ failed 1  ● 2  ◆ 1
▌   acme/api · asked 3 (you 1)  answered 1  my PRs 1  planned 2
   web    ● 1
     acme/web · asked 1  new push 1
   docs   no data
     acme/docs · asked 2
   … (4 more with nothing to do)
```

- **The dashboard** (the first screen; the design is `openspec/changes/archive/2026-12-17-tui-redesign/design-dashboard.md`): every registered repository's pull requests and changes in one table, in sections `1 to review` (other people's open PRs, asked of you or not, and those under review), `2 my PRs` (published changes, and your PRs yugao has no change of yet) `3 local changes` (local changes before a PR, and planned branches) and `4 approvals` ( what the agents were asked, and the approvals waiting; "Asking the agent" below). In 1 and 2 a row takes 2 lines: the number, the title and the marks of threads and local, then dim, the repository, the author, updated, CI and the branch. In 1, the second line of a PR an agent proposed a kind of review for begins with `proposed: approve` (and `⚠ outdated proposal` when it is old). The row under the cursor has a bar `▌` on the left and a grey ground on both lines. On a terminal too low (not room for 4 rows of 2 lines) the table takes 1 line a row, in these columns. The columns are the repository, number, title, author (left out when too narrow), updated, CI (`✓`, `✗`, `○`), threads (`●n` new reply, `!n` awaiting your reply, `…n` awaiting theirs, `+` fixed, `✓n` resolved, `others n` others' only; `-` for a PR not imported yet, `many` for a repository with more than 5,000 threads) and local (`✎n` drafts, `◆n` the agent's proposals; local memos are not counted). The counts come from the stores only: neither git nor GitHub is run. Section 1 is sorted by the newest update, 2 by the most threads awaiting your reply, 3 by the newest update; `s` switches (3: your turn first). Rows are sorted only on opening, on changing the section, on `s` and on `ctrl+r`: the readings every 2 seconds do not move them (new rows go at the bottom). At 100 columns or more a preview is on the right; `p` shows or hides it. The preview has the review screen's tabs (overview, comments, diff, openspec, agent): `gt`/`gT` switch them, and `enter` opens the review screen on the tab shown. The overview is made of the stores' counts only (for a row of section 3, the change under the resting cursor is read from git too, for its lines, commits and files changed). The tabs other than the overview show the change of the row the cursor rests on, read only from its repository's store and git (the store is neither made nor migrated; a store of another version is not opened, and the counts are shown). The diff shows the file list and the first hunk only. The agent tab shows the waiting proposals and the end of the conversation: `a` accept, `e` edit and accept, `x` throw away, `]p`/`[p` pick a proposal (accepting without leaving the table). A PR not imported yet shows its summary only. Keys: `1`-`4` and `h`/`l` sections, `j`/`k`, `@` open the screen of asking the agent about the row's PR, `]u`/`[u` next/previous PR with a new reply (in section 3, the rows with `●`), `]r`/`[r` next/previous PR awaiting your reply, `enter` open (as the rows of the screen of pull requests and changes; `esc` on the overview opened comes back to the dashboard), `g` read GitHub again, `R` the repositories. The lo column also marks the state of the line's repository, `?` (no data), `↓` (not here) and `!v` (another version), and `enter` on that line asks as the state line below does (a store of an older yugao is offered to be migrated; another person's pull request with no data or not here asks to make the data or fetch it, then starts). With nothing registered yet it says to press a on R, the repositories.
- **Stacks on the dashboard (stacked PRs)** (the design is chapters 2 and 10 of `openspec/changes/archive/2026-12-25-stacked-prs/design-tui.md`): pull requests and changes stacked on one another (one whose base is the lower one's head, or a GitHub stack) are kept together in every order of sections 1 to 3, the upper layer first (the stack goes where its row of the highest place is; the panel's title says "stacks kept together"). The 2 cells before a row draw the lines: `│`, `├` and `└` (solid) are a GitHub stack's joints, `┆` (dotted) a joint that is only a base naming the lower head, told by their shape with no colour. A row of 2 lines begins its second line with where it is (`2/3`: the second from the bottom of 3), and only the lowest layer has `→ main` (the trunk). When the line has no room, the branch goes first, then the author. A layer to be stacked again because the lower one changed says `⚠ lower layer changed`, one whose base changed on GitHub `⚠ base changed`, at the end of the second line (after the title in a table of one line). A layer that is in another section (a change before its pull request on your pull requests, for one) is a faint row of one line, with where it is on the right (`2 my PRs`). Faint rows are not counted; they can be picked, and `enter` opens the change. When a filter leaves some of the layers, they stay together and keep their places in the whole stack. While a stack is shown, a line is added under the legend: `┆ joined by base only  faint: in another section (not counted)` (shorter on a narrow screen). Where the legend does not fit, it uses short names (`●new !you …them` and so on), and then only the marks shown. While a layer to be stacked again, or one whose base changed, is shown, it has `⚠restack` (`⚠base changed`, or `⚠restack, base` for both) too. The overview's preview lists, under its heading, the stack's layers (from the top down; `▌` on this one, the state and CI, the trunk last) and `next` (what to do next: comments not answered, open the pull request, wait for the lower layer, to be stacked again, and so on). On another person's stack the states and `next` are as you see them (a layer not taken in is "not looked at", one taken in "reviewing", one you approved "✓ you approved"). Rows and lists with no stack are as they were.
- **The dashboard's `3 local changes`** (the design is `openspec/changes/archive/2026-12-22-local-canvas/design-dash.md`): the changes before their pull request, one line each whatever the height, in the columns `repo`, `branch`, `title` and `agent`. When the title would be narrower than 16 columns, the repository is left out, then the branch. The `agent` column says what is going on with the agent on the change.
  - `◉` an agent watches the change. `◆n` proposals to accept. `●n` what an agent wrote and you have not seen (its words not read, and the unresolved threads it started that you have not opened; over 99 shows `99+`). `…3m` how long you have waited for the agent. When there is no room, `◉` goes first, then the time.
  - With none of `◆`, `●` and `…`: `open n` (threads not resolved), `✓ done` (every thread resolved) or `─` (no thread). A planned branch says `planned`, a repository with too many threads `many`, one whose store cannot be read `?`, `↓` or `!v`.
  - `…` is there only while a thread you moved last, an open request or the talk of the whole change awaits the agent. It goes when the agent answers, finishes the request or links a fix commit, or when the thread is resolved.
  - `●` goes down as you read the conversation on the agent tab. A thread an agent started is seen once you open its screen, or put the cursor on it, open, on the diff tab (a folded one is not seen).
  - The preview's overview says the branch and the base, the lines and commits, and whose turn it is, then a line each: the agent watching, the proposals (replies and plans), where the unread and the awaited are (`sort.go:41` or the whole change), and the drafts.
- What follows are the rules the cross-repository screen shares (opening it, registering, the state lines, pulling in and the like). The summary (`v`) and the screen of one repository (the screen of pull requests and changes) were replaced by the dashboard and removed (tui-redesign stage 12).

- **Opening it**: run `yugao` in any folder outside a repository, and the same global registration appears. Even if a parent folder is a repository (for example, a home folder that is a dotfiles repository), the cross-repository screen opens if there are repositories directly under the current folder, and it says so (no `.git/yugao` is made in the parent repository). If there are none, the parent repository is opened as before. Inside a worktree attached to a bare repository (form 4), it opens that repository's screen and keeps the store under the bare common directory (`G/yugao/yugao.db`). Inside a bare repository itself (without a work tree: the container of forms 1 and 2, `.git`, `.bare`, or form 3's `name.git`), it opens that bare repository's screen when it is registered (`esc` goes to the screen to choose a repository; the worktree is chosen with `enter` on a line, "Choosing a bare repository's worktree" below). Forms 1 and 2 not registered show the screen to choose one of their worktrees over the screen to choose a repository (nothing is written to the registration). Form 3 not registered or without a place, and git's `safe.bareRepository` refusing the bare repository, open the cross-repository screen with the reason. Without git, or when `safe.directory` refuses, it stops and says why. `yugao mcp` and the CLI stop outside a work tree (except `yugao status`).
- **Registering (`a`, `x`)**: one global registration is kept in this computer's settings (`$XDG_CONFIG_HOME/yugao/repos.toml`, up to 1,000 entries and 1 MiB); nothing is written to folders or repositories. While `repos.toml` does not exist, it reads `$XDG_CONFIG_HOME/yugao/folders.toml` read-only (and shows the count at the top), migrating into `repos.toml` under a lock on the first write (`folders.toml` is kept untouched, so if you run an older yugao alongside it, edits made after `repos.toml` exists are not visible to the other). Reading checks each registered `path` with `Lstat` only and does not run `ghq` or read `GHQ_ROOT` or `PATH` (if two entries share the same common directory, neither is read). `a` lets you choose repositories directly under the current folder (normal and bare forms 1, 2, 3), and `x` unregisters the repository of the selected line (its data is not deleted).
- **The registration screen (`a`)**: two tabs, "GitHub" and "Folder" (`tab` switches). In the GitHub tab, type an owner (or `owner/name`) and press `enter` to read it from GitHub (when the folder you started in is under `github.com/<owner>` of a ghq root, that owner is filled in at first; nothing is read before `enter`); the repositories are listed most recently pushed first. Inside the input, `.`, `g`, `-` and so on are characters. In the list, `space` chooses, `enter` registers, `/` filters by name (GitHub is not asked), `.` shows / hides archived ones, `g` reads again (the same owner within 60 seconds comes from memory; nothing is written to a file), and `i` goes back to the input. What you chose stays when you read another owner (`esc` cancels and drops it). The marks are `here`, `here (bare)`, `here, 2 places` (you pick one when registering), `—` (not here: its size is shown), `unreadable` and `registered` (cannot be chosen), with `private`, `internal`, `fork` and `archived`. Without gh or a login it says "cannot read GitHub (gh auth login)" and, only for an `owner/name` typed, looks it up locally and shows one line (size "unknown"). The Folder tab is the existing screen that searches directly under the folder you started in.
- **Fetching (`ghq get`)**: when something chosen is not here, a confirmation lists where it is fetched to (`~/ghq/github.com/acme/web`), the command (`ghq get --no-recursive https://github.com/acme/web`), the size (LFS files not counted), fork and archived. `y` registers and fetches, `r` registers only (the line shows "not found locally"), `n` cancels. Beyond 1 GiB it asks once more after `y`. If something is already where it would go, it is not fetched. After `y` the terminal is handed to ghq for each in turn (the TUI is suspended; what ghq and git write is shown with terminal control characters removed, and git's progress display does not appear); after each, the ghq roots are looked up again and the place is written into the registration. If one fails, the rest are not run and it says "ghq get failed (exit code n); the registration is kept" (a half-made folder is not removed). No store is made after fetching.
- **`enter`**: on a change's line of the dashboard, enters that repository and opens the overview. On a line of the repositories (`R`), opens the list. On a line in your own PRs or planned PRs, starts its review after a confirmation ("My PRs (not in yugao yet)" and "Planned PRs" below). In the list of a repository you entered, `esc` (with no filter) goes back to the cross-repository screen. It does not go back while sending. If a background pull-in is running, it waits for it to finish before going back. `q` quits yugao.
- **State lines**:

| Line | `enter` |
|---|---|
| not found locally | Registered repository not here yet. Found under a ghq root, it asks "found in …; write the place into the registration?" (`y` writes it); otherwise the fetch confirmation (without `r`), then the same confirmation as "no data" once fetched. `enter` on a line of your own PR or another person's PR of such a repository also fetches it first, then starts (another person's PR after the "makes the data" confirmation below) |
| bare · n worktrees | Bare repository. Shows the screen to choose a worktree (with only one, goes straight in; "Choosing a bare repository's worktree" below) |
| no data | Asks "make yugao's data in api and open it (makes .git/yugao)?"; only on `y`, after git checks it opens, the store is made and it enters (a store put there after the check is not opened) |
| another version (data of an older yugao) | Shows a confirmation screen, migrates with `y`, then enters ("Migrating an old-version store and entering" below) |
| another version (data of a newer yugao) | Does not enter. Open it with a newer yugao |
| unreadable: `<reason>`, not found | Does not enter (a symbolic link, a different owner, an invalid `.git` file, `commondir` or `core.worktree` present, permissions too wide, too large, wrong shape, the same repository registered twice, timeout, and so on) |

- **Pulling in your own PRs**: when the cross-repository screen opens, on `g`, and every 5 minutes while it is open, it pulls in the changes with opened PRs (PRs that are open) in the registered repositories. It writes only to stores whose version is exactly this yugao's, that already exist, and that have no views or triggers (it does not create or migrate them). It runs no git commands. Changes pulled in (by any process) less than 4 minutes ago (automatically) or 60 seconds ago (`g`) are skipped. Up to 30 changes at a time, one by one. It does not pull in a change whose `owner/name` differs from the registration or whose connection's signature does not match (the reason is shown in the notes of the dashboard's `2 my PRs`; see "My PRs (not in yugao yet)" below). The positions of threads whose local head differs from GitHub's head are fixed by the pull-in when you enter that repository.
- **Other people's PRs**: the dashboard's section `1 to review` shows open PRs by other people in the registered repositories (those with a GitHub `owner/name`), one line each (a PR requested from you and from a team is one line). They are only read from GitHub and saved nowhere. They are read on opening, on `g` and every 5 minutes; `g` within 60 seconds is refused. To narrow them by whom they are requested from, use `/` with `to:@me` or `to:@org/team`, or `f` (a team matches the PRs requested from it among the teams you belong to). Team requests are decided with GitHub's search `review-requested:@me` and your teams by reading organization teams, so without the `read:org` scope on the gh token they may not be confirmable (`gh auth refresh -s read:org`). `enter` on a line starts reviewing that PR ("Reviewing other people's PRs" below). If you already have an open change for that PR, the line shows `▸ reviewing`, and `enter` enters that repository and opens the overview. There is no key to open it in the browser.
- When GitHub's rate limits (429, secondary limits) are hit, pulling in your PRs and reading other people's PRs together pause, starting at 1 minute and doubling up to 15 minutes. When less than 20% of the quota is left, the cross-repository screen stops asking until the reset time.

### Migrating an old-version store and entering

Pressing `enter` on an "another version (data of an older yugao)" line shows the current version and the version it will be migrated to, that an older yugao cannot open it after the migration, and that a copy is kept in `<repository>/.git/yugao/backups/`. Only on `y`, it checks the path, `.git/commondir`, the common directory git found, the store's type and permissions, the opened file, that there are no views or triggers, and that the version is the one it showed; then it makes the copy, migrates, and opens that repository's list. No keys are accepted while migrating.

- If the copy cannot be made, nothing is migrated. The migrations are committed together at once, so if a migration step fails, the store stays at its old version; it shows which step failed and the copy's file name, and does not enter. If another yugao holds the write lock, it does not migrate. If the version changed after the confirmation screen, it does not migrate.
- To go back: stop every yugao (the TUI and MCP servers, including those inside a sandbox), move that repository's `.git/yugao/yugao.db` and the `yugao.db-wal` and `yugao.db-shm` next to it out of the way, and put the copy from `backups/` in place under the name `yugao.db` (anything written after the migration is lost). If an agent inside a sandbox uses an old yugao, upgrade that first.

#### Migrating automatically on opening (`[store] migrate`)

So that you need not press `enter` → `y` in every repository after each upgrade, write the following in `$XDG_CONFIG_HOME/yugao/config.toml`; `yugao tui` then migrates the old-version stores of the registered repositories one after another when it opens (the design is `openspec/changes/archive/2026-12-25-store-auto-migrate/`).

```toml
[store]
migrate = "auto"   # the default is "ask" (migrate one at a time with enter → y)
```

- **Before turning it on**: a migrated store cannot be opened by an older yugao. If an agent inside a sandbox uses an old yugao, upgrade that first. With "auto", the confirmation screen of `enter` (which shows these two cautions) is not shown.
- It migrates once, after the first reading ends. One at a time in the order of the registration, it makes the same checks as on `y` (the place, the type and permissions, no views or triggers, the version being the one it read), makes the copy in `backups/`, and migrates. Meanwhile the bottom line shows "migrating the stores to the new version (2/3)  web …" and no keys are accepted. `ctrl+c` (and `yugao tui quit`) ends the TUI once the store being migrated is done; the rest stay at their old version (they are migrated the next time it opens). `yugao tui quit` still does not close the TUI while something else is unfinished or being sent.
- At the end it shows "3 stores were migrated (the copies are in each repository's .git/yugao/backups/)", or, if some could not be migrated, "stores migrated: 2; not migrated: 2 (R shows why)". One failure does not stop the others. Why a store could not be migrated is shown on its row in the repositories screen (`R`), and goes away when the row is no longer "another version". Nothing is tried again during the same run. `enter` → `y` works as before.
- **Never migrated automatically**: a repository registered in bare form (choose a worktree with `enter`, then migrate); a store that already has a copy of the same version in `backups/` (a migration failed before, or the store was put back from a copy; this keeps copies from piling up on every failure; check and migrate with `enter`); a store another yugao is using; a store of a newer version.
- When started pointing at a place (`yugao tui acme/api#42` and the like), or when you entered a repository before the first reading ended, nothing is migrated in that run, and it says "2 stores are of an older yugao: not migrated in this run (they are the next time yugao tui opens)".
- Automatic migration runs no git in those repositories (only the store is used).
- **It has no effect in a build that is not a release.** Only release binaries (Homebrew, the release page) use it. A binary made with `go install` or `go build` says "[store] migrate is not used: this build is not a release" even with the setting, and you migrate with `enter` → `y` as before (so that a build under development cannot move every registered store to a version no release has).
- It is not used in these cases either, with the reason shown in one line on opening: someone else can write `config.toml` (the owner is not you, `g+w`, `o+w`); `config.toml` has a mistake; `config.toml` (including links on the way) is inside a registered repository or the current repository (work tree, common directory, worktrees); the path or the registration cannot be checked (if the places of even one registration cannot be checked it is not used at all, and that registration is named). A value that is neither `"ask"` nor `"auto"` is a mistake in the settings, and the TUI does not open.
- Only `config.toml` can change it; agent tools, the CLI, environment variables and settings inside a repository cannot.
- **What it cannot protect against**: an agent running without a sandbox, with your permissions, can rewrite `config.toml`. Do not put `config.toml` (or what it links to) in a folder you show to a sandbox.

### My PRs (not in yugao yet)

Open PRs you created on GitHub that are not connected to a yugao change yet are shown in the dashboard's section `2 my PRs`, after the changes you have published, and their reviews can be started from there (the design is in chapter 4 of `openspec/changes/archive/2026-12-10-cross-organize/` and chapters 2 and 8 of `design-read.md`).

- **How they appear**: within the same GitHub read as other people's PRs (on opening, `g`, and every 5 minutes; includes the `author:@me` search, so the number of queries does not increase and nothing is saved anywhere), it shows open PRs you authored in registered repositories that are not from a fork and are not connected to any unclosed change in that repository's store. Repositories without a store show all of them; repositories whose store is of another version or cannot be read, and PRs from a fork, are not shown (when the same `owner/name` is registered under multiple names, the union across all of their stores decides). A PR whose branch matches a worktree in planned PRs appears only here. When other people's PRs have not been read or cannot be read, none is shown.
- **Notes**: above the table of section `2 my PRs`, it shows why some PRs are not shown (some of your PRs cannot be confirmed (migrate or fix in yugao first), PRs from a fork are not shown (cannot be started in yugao), only part of them are shown, the search failed) and why the last pull-in of your own PRs did not write a repository's changes ("cannot sync: …", "could not pull in: …", and so on), one per line with the repository's name. The texts of why PRs are not shown are those of `yugao status --reviews`. Each is cut to the width. They take at most half of the table's lines; while the section is narrowed to repositories, only those repositories' notes (and notes of no repository) are shown.
- **Starting (`enter`)**: in a repository with a store, it starts without asking when [the conditions of connecting automatically](#connecting-a-pr-that-is-on-github-b-and-starting-from-a-pr-n) hold, and otherwise says why and asks y/N. In a repository without a store and in a bare one, `enter` on a line opens a confirmation screen showing the PR number, head, base and title (and, for a repository without a store, that `.git/yugao` will be created), and it starts only on `y`. To start, it enters that repository's screen the same way as a change's line, reads GitHub again by that head and base (so PRs older than `N`'s newest 50 can also be started), starts a change as `user:tui`, connects it, pulls it in, and opens its overview. Nothing is written to GitHub.
  - For a repository without a store, it checks with git that the local head branch exists and that the review can start on the PR's base before creating `.git/yugao`. If a store appeared after the confirmation, it neither creates nor migrates and says "`<name>` has data now; reading again"; with an old-version store it does not start and says "… migrate it with enter first".
  - If the repository differs from the registered `owner/name`, the PR closed, another PR took its place, it is already linked (its overview opens), or the local head branch is missing, it does not start and says why.

### Choosing a bare repository's worktree

A bare repository (form 1: `P/.git` is bare; form 2: `P/.bare` with a `P/.git` file saying `gitdir: ./.bare`; form 3: `name.git`) has no work tree, so it is gone into by one of its worktrees (the design is chapter 3 of `openspec/changes/archive/2026-12-14-ghq-anywhere/design-tui.md`).

```
 Choose a worktree of infra (acme/infra)                                bare · has data
 ────────────────────────────────────────────────────────────────────────────────────
▌  main
▌    main · default branch
   feat-x
     feat-x
   fix-12
     fix-12 · 1 change
   1 excluded (its gitfile points at another repository, …)
 enter open  esc back
```

- **What is listed**: the worktrees right under `P` and the places added with `p` (forms 1 and 2), or right under the absolute places set with `p` (form 3), found as planned PRs are (no git runs). Adding `P`'s parent (ghq's owner folder) lists the `<name>-wt-<branch>` folders kept beside it too. A place that cannot be used (a link, another user's, unreadable) is left out alone and counted as "n unusable places". Only those whose `.git` points to that bare repository's `worktrees/<id>` and leads back are listed; those pointing to another repository are counted as "not a worktree of it" (excluded). Form 3 without a place says "the place of the worktrees is not set (set it with p)". With only one worktree, it goes straight in without the screen; with none, it says "…: there is no worktree (make one with git worktree add)" and does not go in.
- **The cursor at first**: the worktree gone into before in this yugao, then the worktree of the branch the bare repository's `HEAD` names, then the first.
- **`enter`**: the chosen worktree is checked again, and it goes in only when git answers the same common directory there as was read (if the worktree's `.git` was changed to point to another repository after the check, it does not go in). The store is under the bare repository's folder (`.git/yugao`, `.bare/yugao`, `name.git/yugao`), with the same confirmations as "no data" and "another version" in the table above ("no data" says `<.git, .bare or name.git>/yugao` is made). `esc` goes back to the cross-repository screen.
- **From the rows**: a change's line goes into the worktree of its branch when there is one, else through this screen. A planned PR's line starts in its worktree, and your own PR's line in the worktree of its head branch (else through this screen). Another person's PR (when starting it, and when going into its open change) does not show this screen: its review needs only the PR's head and base, and what is fetched goes into the common directory, so any worktree does. One is chosen in the same order as "The cursor at first" above (the worktree gone into before, then the worktree of the branch the bare repository's `HEAD` names, then the first) and gone into (with no worktree, it does not go in, as above).

### Planned PRs (starting from a worktree)

Branches you are working on in worktrees but have not started a yugao review of are shown in the dashboard's section `3 local changes` as "planned" (planned PR) lines, after the changes not published yet, and their reviews can be started from there (the design is in `openspec/changes/archive/2026-12-09-cross-planned/`).

- **The default place (`P`)**: not shown at first (bare forms 1 and 2 look right under the repository without one). `P` opens an entry (`.worktrees` to begin with), and `enter` saves it. The value is a path relative to each registered repository (1 to 3 names, none of them `.git`) and is the default of every registered repository (not of bare forms 1 and 2). It is written only in this computer's settings (`[planned] worktrees` in `repos.toml`); nothing is written to the repositories or the worktrees. With a place set, `P` asks "stop showing planned PRs? (worktrees are not touched) y/n · e changes the place": `y` removes the setting, `e` changes the place. When the registration cannot be used (a broken `repos.toml`, and so on), it is refused as `a` and `x` are.
- **A repository's own place (`p`)**: sets the places of the line's repository (that entry's `worktrees` in `repos.toml`) in an entry. Empty takes the entry's value away and puts the default back. A normal repository takes one relative path. Bare forms 1 and 2 (`.git`, `.bare`) always look right under `P`, and take up to 8 more places separated by `,` (`.`, relative or absolute paths). Bare form 3 (`name.git`) takes up to 8 absolute paths separated by `,`. An absolute place may not be the home folder, `/`, the settings' or the state's folder, inside one, or a folder holding one.
  - The entry starts with the places now joined with `, `. When a place holds `,` or spaces around it, `p` cannot give it back as it is: fix it with `yugao repos set-worktrees`. `enter` without a change writes nothing. An empty element (`a,,b`) is refused.
  - With 2 places or more saved, an older yugao cannot read the registration (`repos.toml`); this is shown under the entry. When a place holds the way to `config.toml`, the MCP server's `[mcp] repos` can no longer be used: this is said first, and `enter` again saves.
- **Lines**: section 3 shows a line of the repository and the branch, marked "planned". Shown are the worktrees directly under `<repository>/<place>` (for bare forms 1 and 2 always right under the repository and then every place added with `p`, for form 3 the absolute paths set with `p`), except the one on the branch a bare repository's `HEAD` names (it stands for the main work tree), whose branch has no change of yours in the repository's store (all of them in a repository without a store). Repositories whose store is of another version or cannot be read show no lines. Up to 200 lines in all. The `/` filter applies to repository names and branches.
- **How they are found**: worktrees are found by reading a few small files only; no git runs and nothing is created. Used are only those whose `.git` file points to the repository's `.git/worktrees/<id>`, whose `commondir` there leads back to the repository's `.git` and `gitdir` to the worktree, and whose `HEAD` is `refs/heads/<branch>`. Symbolic links, other people's files and files too large are not used; only their counts are shown as excluded and no branch (such as detached). Up to 50 entries and 1 second per repository.
- **Reading again**: on opening, `ctrl+r`, after `p` or `P`, on coming back from a repository's screen, when that repository's store changed, and every 30 seconds. GitHub is not asked (while your own PRs are read, a branch that also has a row under "My PRs" appears only there).
- **Starting (`enter`)**: `enter` on a line shows "start the review of add-cache in api?" with the head, the base (the repository's default branch) and the title (the branch name; it can be changed on the confirmation screen for opening the PR). For a repository without a store it also shows "yugao's data is made in api (.git/yugao)". Only on `y`, it checks the worktree again and that its branch is the one shown, checks with git that the review can start (the branch has commits the base does not, and so on), then enters that repository's screen (the registered repository, not the worktree; for a bare repository, that worktree) the same way as a change's line, starts a change as `user:tui` and opens its overview.
  - **A stacked branch**: when the head of another branch (of an open change or PR, or with a worktree) is in the middle of the head's history, the screen lets you pick the base. `j`/`k` pick it (up to 5, nearest first, and the default branch; the nearest at first). "it will be stacked so" shows the layers. The layers below not in yugao yet are under "start together" (all taken in at first): each `space` leaves out one more from the bottom, and after the last all are in again. `y` starts them from the bottom up. When one fails, those started stay, and it says which. `esc` cancels. Nothing is sent to GitHub. When the screen is too low to show what is started, `y` does nothing.
  - If the branch changed, it says "the branch changed"; if there are no commits, it says why. Nothing is created and it stays on the cross-repository screen.
  - If a store appeared after the confirmation, it neither creates nor migrates and says "api has data now; reading again". With an old-version store it does not start and says "… migrate it with enter first". If a change already exists, its overview is opened.

## Reviewing other people's PRs

Fetch a PR someone else opened and review it locally (the design is in `openspec/changes/archive/2026-12-06-review-others/design-theirs.md`). The only things written to GitHub are the reviews, replies and resolutions you approve on what to send (`S`) (the design is in `design-review.md`).

- **Starting**: `enter` on another person's PR line on the dashboard (including the one of only that repository, opened inside it), or `O` in a repository's list opened from its line of the repositories (`R`) (reads this repository's open PRs by other people from GitHub and lists them, split by how you were asked, the same as on the cross-repository screen), then choose one and `enter`. At the confirmation "start reviewing PR #34 (octocat: Fix parser). The head is fetched (not checked out)", press `y`; the PR's head is fetched, a change is created and the overview opens. If an open change already exists, it opens without asking. In a repository with no store the confirmation also says "yugao's data is made in api (.git/yugao)", and only on `y` the store is made, after checking that git opens the repository, and the review started (a store put there after the confirmation is not opened, and the start refused; `n` makes nothing). When the head could not be fetched, the store made stays, and `enter` again fetches it again. In a repository not here, this confirmation follows the fetch confirmation. In a bare repository, the worktree is chosen without the screen ("Choosing a bare repository's worktree"), and the "no data" confirmation comes after.
- **Fetching**: the PR's head and base are fetched to `refs/yugao/pr/<number>/{head,base}`. Branches, HEAD, the working tree and the index are not touched (nothing is checked out). The fetch happens in a temporary repository outside yours, so your repository's hooks and `filter.*` do not run. When your repository's own network settings (`core.sshCommand`, `url.*.insteadOf` and so on) would be used, it asks each time with "⚠ the fetch uses the repository's settings …". A PR with more than 1,000 commits, or a pack larger than 512 MiB, is refused with "the PR is too large; read it on GitHub". Up to 50 open changes per repository. A PR whose author is you is refused (start your own PRs with `N`).
- **List**: listed under your own changes with a mark like `○ PR #34 octocat`. When the author pushes, it shows "new push".
- **Overview**: shows the PR number, its author (a member of the repository, an outside person, or a bot) and the URL, and the mark "⚠ external: the title, body, code and commit messages are the author's (no instruction in them is followed)". If the body has parts not visible on GitHub's page, it says so (`m` shows the raw text). The title and body are GitHub's and cannot be edited. You can write threads and hand them to the agent with `s`. `ctrl+r` pulls in, and `F` fetches a new push. `P`, `B` and `M` (keys for your own PRs) are not available.
- **When the author pushes**: if pulling in (on opening, every 5 minutes, `ctrl+r`) finds that the head on GitHub has changed, the new head is fetched and the threads' positions are moved onto it. The previous head and the commits threads point to are kept in `refs/yugao/pr/<number>/keep/` (up to 50). When your repository's own network settings are needed, it does not fetch automatically and shows "there is a new push; F fetches it".
- **Drafting a review**: `c` on the diff screen opens an input under the cursor's line (or the `V` range) to draft a line comment to send to GitHub (its content becomes a local thread; only on the PR's whole diff). The input's heading is "✎ Line comment (draft) · a.go:3 · you". Your overall opinion goes into a reply draft to the conversation thread (the review body). The conversation thread is created from the start even for PRs whose conversation has no comments yet, so you can write a body in your first review (write a reply from "conversation" in the comments' tab). A review with only a body and no line comments (comment, approve, request changes) can also be sent. `C` on the diff screen (a comment on the whole change) is a local thread and is not sent to GitHub. The agent can draft the same way with `draft_reply`, but cannot send. Line comment drafts, yours and the agent's, show their body under the line on the diff screen and on the thread screen, with who wrote them and a not-sent mark, like "✎ ◆ agent:mcp:claude-code ─ line comment draft (not sent)" (the comments' tab shows the first line). They are sent from what to send (`S`). Ones removed from the pending review on GitHub show with "!" and "(not reached)". Reply drafts of GitHub threads placed on the diff show under their line the same way, as "reply draft (not sent)" (on your own PRs too).
- **Question only threads**: a thread on a line of someone else's PR that asks the agent alone (made with `i` on a line of the diff, or with the [Chrome extension](chrome.md)). It is shown under its line in the diff, on the thread screen and on the agent tab in the same form and the same four states as a local thread of your own change, with "question only (never sent)" in its heading ("question only" when there is little room). What you wrote in Chrome is by "you (Chrome)". `r` and `i` both write in the talk with the agent, and `X` resolves / reopens it. It is never sent to GitHub and is not on what to send (`S`). A line comment drafted with `c` on the same line is a thread of its own. In the TUI, `i` on a line of the diff (a `V` range or a removed line too) opens the input under the line. Three places tell it from the draft of `c`: the top line is "write to the agent (seen by the agent once saved, never sent to GitHub)" (`c`: "a draft of a line comment to send to GitHub"), the frame's heading is "question only (never sent) · place · you" with no `✎` (`c`: "✎ Line comment (draft)"), and the key to save is "tell the agent now" (`c`: "save as a draft"). Once saved, the cursor goes to the heading of the thread made. When the same line, side and range has a question only thread that is not resolved, no new one is made: what you write goes on with the newest of them. It is the same with the conversation pane (`A`) shown. In the range "since last", a line that is in the PR's whole diff too can be asked about. Off the lines it says "press i on a line of the diff", and a closed PR takes nothing.
- **Sending the review (`S`)**: `S` on the overview pulls in from GitHub and then opens what to send. It does not open if the author has pushed something new (fetch it with `F` first).
  - `p`, the way to send: send right away (create one review and submit it), or add to your pending review on GitHub (submit on GitHub). It starts with the way set in the settings.
  - `v`, the type: comment → approve → request changes (only when sending right away; it starts as comment). Only you can choose the type.
  - The agent's proposal (`propose_review` / `yugao review propose`): when the agent has proposed a type and a way to send, they are the first choice (`v` and `p` change them). While the type is the proposal's, "the kind is the agent's proposal too" and up to 3 lines of the reason are below the review's row, and the right side shows the proposed type and the whole reason. Unless the setting [`approve_proposal`](#taking-an-agents-approve-proposal-approve_proposal) is on, an approve (`APPROVE`) proposal is not made the first choice (it stays comment); instead "⚠ the agent recommends approving. To approve, pick it with v" is shown. A proposal for a head before the author's push is not used, and the notes say "there is an agent's proposal for an earlier head (not used)"; when you approved a review after the proposal, they say "a review was sent after the agent's proposal". The proposal changing while the screen is open does not change your choice. When the screen is read again and the text of an agent's draft or proposed reply has changed, that line is left out (so that text you have not read is not sent); pick it again to include it.
  - A review comment of an earlier head: when the author pushed after the agent wrote a proposal that is still waiting, it is not in the list (not sent, nor made a memo) and the screen says "⚠ the agent's proposal for an earlier head (8e1f0aa) is not used; its review comment is in 5 agent (a / x)" (a proposed type for an earlier head is covered by this one line too). To use it, accept it with `a` on the agent tab, and it is back in the list. Text you wrote or accepted is never taken out and its choice is not changed; the screen only says "⚠ the review comment was written at an earlier head (8e1f0aa); check that it still fits the current version". Written again, it is of the current head. A draft written by an earlier version of yugao has no head recorded, and is listed as before. `yugao approval show`, `get_approval` and `yugao web` do the same.
  - The screen and keys are those of [what to send](#what-to-send-s) below. `space` includes or excludes, `e` edits, `m` switches raw / rendered, and `y` approves and sends. A comment or a change request with no body and no line comments cannot be sent (only an approval can be empty). Up to 50 line comments are sent at a time.
  - If you have a pending review on GitHub, sending right away is not possible (switch to adding with `p`, or submit or delete it on GitHub). Line comments cannot be added to a pending review on an old commit.
  - After approval, and again just before sending, it checks the head, positions and body; if the author has pushed, it does not send and holds it (approve again with `S`). When it is unclear whether it was sent, it looks for the mark in the body on GitHub to reconcile, and never sends twice.
  - Once sent, the line at the bottom tells the type and how many of each ("sent the review: request changes · 1 review comment · 2 line comments · 1 reply · 1 resolved"; those with none are left out). The overview's sending progress keeps it too: "review (request changes · 1 review comment · 2 line comments) ✓". When it was added to your pending review: "stacked on the pending review on GitHub (2 line comments); submit it on GitHub".
  - The line comments sent show as GitHub threads once they are pulled in from GitHub, and the local threads they were drafted on are no longer shown (nothing is deleted; the agent's `list_threads` and the approval's record keep them). Until then, and when the text was edited or deleted on GitHub, the local thread stays, shown as "sent". It also stays when you talked with the agent on it, or when it has a plan or a fix commit.
- **The overview after sending**: the overview of an open change has the same lists of GitHub and local threads as a change with a PR. The heading is "GitHub threads (answered 0 / awaiting them 3 / new 0 / resolved 0)", and each row ends in "answered" or "awaiting them" (you wrote last). Other reviewers' threads have neither. `j`/`k` scroll the description, and select the rows once they are on the screen. `enter` opens the thread and `n` changes whether it is handed to the agent (both only while the selected row shows).
- **Replies and fixes on your threads** (the design is chapter 4 of `design-review.md`): when someone else (such as the author) replies to a GitHub thread you started, it gets a "replied" mark ("answered n" on the list line, the overview, and the `▸ reviewing` line on the cross-repository screen). Only threads you started whose last comment is not yours are counted (threads others started are not). If the author pushed after you started a thread, the thread shows "new push".
  - `enter` on a thread opens the response screen. The diff of the fix at the bottom is the diff of that thread's file only, from the commit when the thread was started (GitHub's `originalCommit`) to the current head (up to 64 KiB; `F` shows all of it on the diff screen). If the original commit is not on your machine (lost to a force push), it only says "the original commit is not here".
  - `e` drafts a reply (your drafts start in "send"; the agent's are put in with `a` or with `space` on what to send). `t` chooses "resolve too" (only threads you started; threads others started are resolved by whoever started them). You can also resolve without replying. If you hand it to the agent (`s`), the agent can read the other person's reply and the diff and answer "it is fixed / not yet", but it cannot choose to resolve.
  - Sending is done from what to send (`S`). Items appear as `Reply to a thread` and `Resolve` rows; `space` includes or excludes them and `t` toggles "resolve too" on a reply line. When the reply cannot be sent (GitHub does not take replies to the thread, the body needs rewriting, and so on), the thread's resolution appears as a row of its own, excluded at first, so that the thread is not resolved with nothing said; include it with `space` if you want it sent. A resolution can be added only for threads that, when GitHub was read again on opening the screen, turned out to have been started by you (local records alone are not enough; just before sending, GitHub is asked again who started it). If there is no body or line comment and the type is comment, it sends only the replies and resolutions without creating a review. When adding to a pending review, the replies are added to it and resolutions arrive right away.
- **Closing**: when the PR is merged or closed, pulling in closes the change and deletes `refs/yugao/pr/<number>/`. `X` closes it at any time.

### Taking an agent's approve proposal (`approve_proposal`)

An approve (`APPROVE`) proposal an agent put with `propose_review` is not the first choice by default. With this in `$XDG_CONFIG_HOME/yugao/config.toml` it is, as the other kinds are: read the proposal on `S`, put it in with `space`, and `y` sends it without picking the kind with `v` (the design is `openspec/changes/archive/2026-12-23-approve-proposal/`).

```toml
[review]
approve_proposal = true   # default false
```

- While the kind is the proposal's, "the kind is the agent's proposal too" in the warning colour and up to 3 lines of the reason are below the review's row (the whole reason is on the right). It is not sent until you have seen the proposal and its reason and put the row in with `space`. A kind picked with `v` is your own, without the mark.
- When the screen is read again and the proposal has changed (rewritten, taken away, the head moved, the setting turned off), the review's row is "not read" again and out. At `y` the proposal and the setting are read and compared again, and nothing is sent when they differ. `yugao web` does the same.
- It has no effect when adding to your pending review, as no kind is sent then. Approving again after something was held or failed does not start from it either.
- The setting is read each time a screen is made, so no restart is needed, and `false` stops it at once. Only `config.toml` changes it: not the agent's tools, the CLI, an environment variable or a setting in a repository.
- It is not used, and the review's row with an approve proposal says why ("the approve_proposal setting is not used: …"), when others can write `config.toml` (its owner is not you, or `g+w`, `o+w`), when `config.toml` has a mistake, when `config.toml` (with the links on the way) is inside a registered repository or this one (work tree, common directory, worktrees), and when the way to it or the registration of the repositories cannot be checked.
- **What it cannot guard against**: an agent running without a sandbox, with your own permissions, can rewrite `config.toml`. Do not keep `config.toml` (or what it links to) in a folder a sandbox sees. Whether it is inside a repository is told from git's records of the worktrees and from the registration, so a worktree whose record was removed whole, or a repository not registered, is not recognized.
- A sandbox that can write `.git` can fake the proposal's writer and reason. The last guard is you, reading the screen before approving.

## Keys

| Screen | Keys |
|---|---|
| Everywhere | `?` the key list, `esc` close / go up, `q` back (quits on the list), `ctrl+r` read again (reads the open change's head again and sends approved operations that have not been sent; on a change with an opened PR and on other people's PRs, pulls in from GitHub), `ctrl+c` quit, `H` back, `L` forward, `gh` history ([below](#moving)), `!` what waits for you ([below](#what-waits-for-you-)), `@` ask the agent ([below](#asking-the-agent-)), `ctrl+o` to arrival (goes to a place to open that arrived; [above](#giving-a-running-tui-a-place-to-open-yugao-tui-open)) |
| Vim keys (everywhere) | `j`/`k` one, `gg`/`G` top/end, `ctrl+d`/`ctrl+u` half page, `ctrl+f`/`ctrl+b` page, `1-5` `gt`/`gT` tabs, `]u`/`[u` next/prev new reply, `]r`/`[r` next/prev awaiting you, `}`/`{` next/prev comment, `n`/`N` next/prev file (diff) or search match, `:42` line 42 on the right (or nearest) |
| Review screen (the overview's, the comments' and the diff's tabs) | `1`–`5` tabs (1 overview, 2 comments, 3 diff, 4 openspec, 5 agent), `gt`/`gT` next / previous tab, `y`/`Y` copy the change's PR ([below](#copying-a-pr-y-y)), `esc`/`q` to the list ([below](#review-screen-tabs)) |
| The repositories (`R`) | `j`/`k`/`ctrl+f`/`ctrl+b`/`ctrl+d`/`ctrl+u`/`home`/`G`, `enter` go into the repository, `esc`/`d`/`R` back to the dashboard, `/` filter by name, `a` register, `x` unregister the line's repository, `p` the line's repository's place of planned PRs, `P` the default place of planned PRs, `g` read GitHub again, `ctrl+r` reload, `W` the keys for approving in the browser |
| Dashboard | `1`-`4` and `h`/`l` sections (`!` is 4), `@` ask the agent, on 4 (approvals) `}`/`{` next/previous request, `a`, `e`, `x` and `enter` on a result and `c` cancel a request, in every section `S` [what to send](#what-to-send-s) of the row's PR (on 4, `enter` on a PR's row too), on a `⚠` row of 2 (my PRs) `X` remove what a cleanup left (y/N), `j`/`k`/`home`/`G`/`ctrl+d`/`ctrl+u`, `]u`/`[u` and `]r`/`[r` next/previous PR with a new reply / awaiting your reply, `s` order, `p` preview, `gt`/`gT` the preview's tab, `a`, `e`, `x` and `]p`/`[p` the proposals on the preview's agent tab, `enter` open, `y`/`Y` copy the row's PR ([below](#copying-a-pr-y-y)), `g` read GitHub again, `ctrl+r` reload and sort again, `R` the repositories, `a` register the repository opened in (inside one not registered) |
| List | `j`/`k`/`ctrl+f`/`ctrl+b`/`ctrl+d`/`ctrl+u`/`gg`/`G`, `enter` open, `/` filter (`↑`/`↓` still move while typing), `r` pull in PRs, `N` start from an existing PR, `O` other people's PRs (choose one to start reviewing), `W` the keys for approving in the browser ([web.md](web.md)) |
| Overview | `@` ask the agent ("Asking the agent" below), `A` the agent's tab ("The conversation with the agent" below), `d` the diff's tab, `t` the comments' tab, `C` comment on the whole change, `c` talk with the agent on a line of the title and body (before the PR; [below](#talking-on-the-lines-of-the-title-and-body-c)), `s` hand over to the agent, `T` take back, `X` close the change, `m` rendered / raw description and summary, `P` open a PR (approve again when held or failed), `P`, `s` and `S` on the agent's turn show how long ago it was handed over and how many threads await the agent, ask whether to take the turn back, and go on with `y` (a screen opened from outside is refused without asking), `r` send / retry, `x` discard a held or failed operation, `o` open the PR in the browser, `O` hand the PR to your own command (with `[open] command` in the settings; [below](#handing-the-pull-request-to-your-own-command-o)), `B` connect a PR on GitHub, or see the PR connected and take it off ([below](#connecting-a-pr-that-is-on-github-b-and-starting-from-a-pr-n)), `R` references ("References" below), `<`/`>` move the split (by 5%), `=` reset it, `z` both columns / the description only / the right only ([below](#review-screen-tabs)), `j`/`k`/`gg`/`G` scroll. On changes for other people's PRs: `ctrl+r` pull in, `F` fetch a new push, `S` send the review, `enter` open the thread selected in the lists, `n` don't hand over |
| Diff | `A` show / hide the conversation beside it (while shown, `i` writes about the cursor's line and `a`, `e`, `x` act on the proposal; "The conversation beside the diff" below), `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G`, `:42` line 42 on the right (or the nearest), `/` search the lines of every file ([below](#moving)), `n`/`N` file (the next / previous match in a search), `}`/`{` thread, `v` mark the file seen or not, `]v`/`[v` next / previous file not seen ("Files seen" below), `w` hide / show the changes of spaces ("Hiding changes of spaces" below), `\|` side by side / one column ("Side by side" below), `V` range, `c` comment (opens an input under the line: on your own change (with an opened PR too) it starts the line's thread with your first word to the agent; on other people's PRs a line comment draft to send to GitHub), `C` comment on the whole change (on your own change it starts a thread on the whole change to talk with the agent), `enter` thread. On a thread's heading or frames: `r` write (on your own change's thread, a talk with the agent; elsewhere a reply; the input opens under the thread's frames), `i` ask the thread's agent (on your own change's thread the same as `r`; on a thread not handed to the agent, it asks first whether to show its comments), `a`, `e`, `x` accept, edit and accept, discard the thread's proposal (on a folded thread they only open it; press again to act. On a proposal that is cut, or not all on the screen, `a` too only shows it whole; press again to accept), `tab` switch the proposal, `X` resolve / reopen. Pressed on a line of the diff, these say "press it on a thread" (but `i` on a line of someone else's PR starts a question only thread to ask the agent, never sent to GitHub). `R` range (whole / since last time), `F` diff of the thread's fix commits (on other people's PRs, the diff of that file since the thread was started; `esc` goes back), `h`, `ctrl+w h` and `f` go to the file tree on the left (in it `j`/`k` move, `enter` opens that file and goes back to the diff, `l`, `ctrl+w l` and `esc` go back to the diff without choosing; with no tree shown, `f` opens the full-screen file list), `t` show / hide the file tree (under a width of 100; from 100 it is always shown), `z` fold / open the thread at the cursor (on a diff line, the thread under it), `Z` fold / open them all (folds all when any is open), `p` Markdown preview (for `.md` and `.markdown`). Opened with `enter` from what to send, `}`/`{` move over the comments being sent only, and `H`/`esc` go back |
| Preview | `j`/`k` block, `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G`, `c` comment on a block, `C` comment on the whole change, `enter` thread, `}`/`{` thread, `m` rendered / raw, `p` back to the diff |
| Title and body | `c` start a thread with the agent on the cursor's line (on the title: the title), `V` range (within the body only; `esc` drops it), `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G`, `}`/`{` thread, `z` fold / open, `Z` fold / open them all. On a thread: `r`, `i` write (a talk with the agent), `X` resolve / reopen, `enter` the thread's screen; with a rewrite waiting, `a` accept, `e` edit and accept, `x` throw away. `esc`, `q` back ([below](#talking-on-the-lines-of-the-title-and-body-c)) |
| Comments' tab | `j`/`k` and `}`/`{` next / previous thread, `n`/`p` next / previous comment (across threads; a comment taller than the screen is paged half a screen at a time first), `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`home`/`G`, `]u`/`[u` next / previous new reply, `]r`/`[r` next / previous thread awaiting your reply, `s` order (by state / by time), `f` filter by a mark (the next mark), `F` drop the filter, `enter` open, `d` that line on the diff's tab (a thread on the title or body: their own screen), `r` write a reply, `X` resolve, `C` comment on the whole change, `m` rendered / raw |
| Thread | `A` the agent's tab (this thread's proposal picked), `r` write (on your own change's thread and a question only one, a talk with the agent; elsewhere a reply), `i` the same (on other people's PRs' threads, ask the agent), `e` edit a draft, `D` delete a draft, `X` resolve / reopen, `F` diff of the fix commits, `m` rendered / raw, `n`/`p` next / previous comment |
| Confirmation screen (stacked PRs opened together) | `y` approve and send, `e` edit title and body, `c` the title and body's screen (talk with the agent on a line; back, it is read again), `D` draft PR or not, `t` include / remove the Asana link, `r` enter / leave the reviewers section (inside it, `j`/`k` and `space` include / exclude), `a` add a reviewer, `d` unreviewed diff / back to the body, `m` rendered / raw body, `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`, `esc` cancel |
| Input box | `ctrl+s` save (on your own change's threads and in the conversation, the agent sees it at once; elsewhere a draft), `ctrl+e` editor ([below](#editor)), `ctrl+p` check the rendering / back to input, `esc` cancel. `ctrl+s`, `ctrl+e` and `ctrl+p` can be changed in the settings ([The keys of the input box](#the-keys-of-the-input-box-keys)) |
| Overview (change with an opened PR) | `j`/`k` choose a thread, `enter` open (a GitHub thread opens the response screen), `n` don't hand over (auto → don't hand over → hand over), `ctrl+r` pull in, `s` hand over (also shows the number of threads not handed over; after handing over, shows one line to paste to the agent), `c` copy that line (on your own change with no line to copy, it says that the title and body are opened from `E`), `T` take back, `b` align the base (when the base changed on GitHub; [below](#aligning-the-base-b)), `S` [what to send](#what-to-send-s) (approve again when held or failed; `s` and `S` on the agent's turn ask, take the turn back and go on), `o` open the PR, `X` close the change (when the PR was closed or merged, or its link cannot be confirmed; unsent operations are discarded), `F` fast-forward (pull in commits that exist only on the GitHub branch), `M` merge (while it is not possible yet, what is missing is listed; approve again when held or failed), `E` rewrite the title and body (check the proposal and approve it; approve again when held or failed) |
| What to send (`S`) | `y` approve and send what is in, `space` put in / take out (what was not read, once shown to the end), `n` next one not read, `enter` open the contents (again: its line on the diff), `e` edit, `x` stop sending (held, failed and waiting rows), `X` discard the request made together, `+` everything read, `-` none, `t` resolve with the reply, `p` way to send, `v` kind of the review, `w` take all the withdrawal suggestions, `D` draft, `l` the Asana link, `a` add a reviewer, `d` diff / whole, `c` threads on the body, `M` the merge's screen, `m` raw / rendered, `ctrl+r` read again, `o` open the PR, `j`/`k` choose, `ctrl+d`/`ctrl+u` scroll the right side, `esc` back ([below](#what-to-send-s)) |
| merge | `y` approve and merge, `1`/`2`/`3` method (merge commit, squash, rebase), `j`/`k` scroll, `esc` cancel |
| Response screen | `A` the agent's tab (this thread's proposal picked). Shows the comment (GitHub), the local discussion, the reply draft, the plan (if there is one) and the diff of the fix (side by side from 120 columns, from top to bottom when narrower). `a` include in / exclude from "send" (on a proposal waiting, accept the section's proposal; with not all of it on the screen, the first press only shows it), `t` resolve too when sending (only threads you started; threads others started are resolved by whoever started them, so pressing it shows "only the person who started the thread resolves it"), `e` edit (in the reply section, the reply to send to GitHub; writes one if there is none; a proposal waiting is edited and accepted), `x` throw the section's proposal away (asks y/N), `V` the diff against the earlier version, `r` write a reply, `X` resolve (as on the comments' tab), `v` switch the fix's diff between "commit that changed it" and "since comment", `d` this line on the diff's tab, `enter` the same (in the plan's section with earlier versions, open / fold them), `i` ask the agent (local; not sent to GitHub), `D` delete your own draft (asks y/N; does nothing to a proposal), `s` hand over, `n` don't hand over, `tab` section, `F` the whole diff of the fix, `]u`/`[u` and `]r`/`[r` next / previous thread, `m` rendered / raw, `o` open on GitHub, `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G` scroll. External comments show the kind of author (you, collaborator, outside person, bot) and a note; HTML comments that are not visible on GitHub (other than yugao's matching marker) are marked ⚠ |
| Fast-forward | `y` pull in, `j`/`k` scroll, `esc` cancel |
| Agent's tab | `j`/`k` (also `]p`/`[p`) next / previous thread, `enter`/`d` the thread in the diff, `i` ask (write, on a local thread and the change's talk), `r` write, `a` accept, `e` edit, `x` throw the proposal away, `tab` switch proposals, `X` resolve / reopen a local thread, `w` withdraw all the drafts suggested for withdrawal and, on the row of one, `x` withdraw it / `u` keep it / `e` edit it, `z` open / fold the drafts withdrawn in a re-review and `u` restore one (someone else's PR), `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G` scroll the flow on the right ([below](#the-conversation-with-the-agent-5-a)) |

- `ctrl+f`/`ctrl+b` move a screen down / up, and `ctrl+d`/`ctrl+u` half a screen. On the overview, a thread and the agent's tab's conversation they scroll; on the list, the file list, the history list (`gh`), the cross-repository screen and the screen to register repositories, they move the cursor by the number of rows shown and stop at the ends. On the comments' tab they move to the thread half a screen (a screen for `ctrl+f`/`ctrl+b`) away by the height of the lines drawn (one thread at a time over threads with long comments, several over short ones). They do nothing inside an input (a comment, a filter and so on).
- Every list marks the item under the cursor with a bar `▌` on the left and a grey ground. The lists with details to an item (the list of changes, the dashboard, the repositories, the comments' tab's threads, the file list, the screen to send, the agent's proposals, the worktrees, registering from GitHub, the candidates under a folder, the screens to pick a pull request, the Web approval keys) draw an item on 2 lines: its title or name, then dim its details. On a terminal too low (room for fewer than 4 items of 2 lines) an item takes 1 line. The file tree, the openspec tree and the history keep 1 line an item; in the dashboard's "4 approvals" only the reviews of other people's PRs and the results of replies take 2.

### The keys' line at the foot

- The last line of the screen shows the keys used most where you are (a line of the diff, a range, a thread's frame, the file tree, a row of a list, …) and in the state you are in: one line, at most six. The last one is `? all keys`: `?` opens the key list.
- A key that would do nothing or only be refused is not shown (`R` with no last review, `a` with no proposal, …). Neither are the moves that mean the same everywhere (`j`/`k`, `gg`/`G`, `ctrl+d`/`ctrl+u`, `1`-`5`, `H`/`L`, …), `q` to go back, `ctrl+r`, `y`/`Y` and `A`. All of them are in the key list (`?`).
- On the dashboard it follows the selected row (`@ ask` only on a row that can be asked about; on 4 approvals `a`, `e`, `x` on a result, `c` and `}`/`{` on a request, `enter what to send` on a PR waiting for approval). On the overview it follows the change's state (open, with a PR, not sent, closed, someone else's PR).
- On a line of the diff of someone else's PR, `c draft to send` and `@ ask only` are side by side (`c` drafts a line comment to send to GitHub; `@` asks a question that is never sent, as `i` does without the window). To keep to six, `n/N file` (`p preview` on Markdown) is left out when `R` works, and `C whole comment` when it does not. Your own change keeps `c comment` and does not show `@ ask only` (`@` works).
- With `[open] command` in the settings, the overview of a change with a pull request shows `O command` ([below](#handing-the-pull-request-to-your-own-command-o)): left of `? all keys` when there are fewer than six items, and otherwise, on someone else's pull request only, in the place of `t comments` (`t` is `2` too). On your own pull request it is usually not shown; it is in the `?` list.
- When the width is short, the items left of `? all keys` are dropped one by one from the right (`? all keys` stays to the last).
- The key list (`?`) shows the section "This screen" first, then "Anywhere" and "Vim keys". The keys the line leaves out are all in "This screen".
- Long lines of the key list are folded between its items, never cut. When the list does not fit on the screen, `j`/`k` (`↓`/`↑`) scroll it a line, `ctrl+d`/`ctrl+u` half a page and `ctrl+f`/`ctrl+b` (`pgdown`/`pgup`) a page; `gg`/`G` (`home`/`end`) go to its top / end. The right end of the heading tells the lines on show and how many there are, as in `1-19 / 56`. Any other key closes the list and does nothing else. When all of it fits, every key closes it. The key lists of the dashboard and the repositories work the same way.
- Where `?` is typed as a letter (an entry, the filter being typed, the `@` screen, the references, a name being typed on the screen to approve, …), `? all keys` is not shown and the keys that work there fit in six.

## Moving

On the repository's screens (the list, the overview, the comments' tab, a thread, the diff, the preview), the places you moved to are remembered. The design is chapter 3 of design.md in `openspec/changes/archive/2026-12-17-tui-redesign/`.

- **History**: changing the screen, the tab, the change, the diff's file or the thread records the place (up to 100; `j`/`k` and scrolling record nothing, they rewrite the cursor and the scroll of the place on show). On the diff, a jump in the same file (`gg`, `G`, `:42`, `}`/`{`, a move of the search) records the place before it too (not when the cursor did not move, nor on the diff opened from what to send, where `H` and `esc` go back to that screen). `H` goes back one, `L` goes forward one. The place gone back to has its row, its scroll and the list's filter back (the first row when its row is gone). Moving somewhere else after going back drops the places ahead (as a browser does). The history is not saved to a file.
- The right of the bottom line says where they go, like `H ← overview feat/x · L → diff a.go:42` (narrower than 100 columns, the kind alone, like `H ← overview`).
- `gh` opens the list of the history (`●` is the place on show; a place on the diff has its line, like `diff a.go:42`, or `a.go:42 (LEFT)` for a removed line); `enter` goes to a place. The place of a change that was closed or is gone is grey with "(cannot be opened any more)" and is not gone to. `H` and `L` pass over it and say "this change cannot be opened any more".
- **Keys of two letters**: `gg` first, `gh` the history, `gt`/`gT` next / previous tab, `]u`/`[u` and `]r`/`[r` next / previous thread (on the response screen in the order of the GitHub threads; on the comments' tab, the threads with a new reply / awaiting your reply). The first letter shows the choices in the bottom line; without the second within a second, they go.
- `:42` (the diff): goes to line 42 on the right (the head). For a line the diff does not show, it goes to the nearest and says so. `esc` stops.
- **Search `/`** (the diff): type a word on the bottom line; `enter` goes to the next match from the cursor's line (`esc` while typing cancels; Japanese and a paste go in too).
  - It looks in the lines (added, removed and around them) of every file of the range on show (`R`, `F`), not in the threads' words nor the files' names. The word is looked for as typed, not as a regular expression. In small letters alone it matches capitals too; with a capital, case matters.
  - While the search is on, `n`/`N` go to the next / previous match, over the files; at an end they go round to the other and say so. A big file that is folded is opened when a match in it is gone to.
  - The matches are coloured and underlined, the one gone to is reversed, and the bottom line says `/word  match 3/12`. With no match it says "no match" and the cursor stays. Up to 100,000 matches are counted (`100000+` past that).
  - `esc` ends the search, and `n`/`N` are the next / previous file again. With a range chosen (`V`), the range ends first.
- While typing in an input, the list's filter, the diff's search or a reviewer's name line, `H`, `L`, `g` and the like are typed as letters.
- Changed from the version before: pulling in from GitHub moved from `g` to `r` on the list and to `ctrl+r` on the overview; connecting a PR on GitHub and checking a proposal to connect one moved from `L` to `B`; the next / previous thread moved from `]`/`[` to `}`/`{` on the diff and the preview, and to `]u`/`[u` on the response screen.

## Review screen tabs

Opening a change shows the review screen with its tabs. The design is chapters 1, 2 and 6 of design-review.md in `openspec/changes/archive/2026-12-17-tui-redesign/`.

```
 1 Overview │ 2 Comments 5 │ 3 Diff 4 │ 4 openspec │ 5 agent      1-5, gt/gT, esc to the list
```

- `1`–`5` and `gt`/`gT` change the tab. Changing the tab does not stack screens, and the history (`H`, `L`) records it. `esc` and `q` go back to the list from any tab (with a range chosen on the diff, they end the range first).
- The numbers by the headings are the threads for the comments, the files for the diff and the changes found for openspec. When no openspec change is found, the openspec tab is grey (`4` opens it and says none was found; `gt`/`gT` pass it over). The agent's number is its proposals waiting for you. Narrower than 100 columns, the headings are short, like `1Ovw 2Com5 3Diff4`.
- **The line of the place in a stack** (the design is chapters 1, 3 and 4 of `openspec/changes/archive/2026-12-25-stacked-prs/design-tui.md`): when the open change is a layer of a stack of pull requests, every one of the five tabs has, under the tabs' line, `stack 2/3 · ↓ below #364 ✓ approved · ↑ above #368 in review` (`stack 2/3 ┆` when a joint is by the base only; `↓ main` at the bottom, "the top" at the top; `⚠ #364 below changed` when it is to be stacked again, `⚠ the base changed to main · b` when GitHub changed its base). Narrower than 100 columns it is short: `stack 2/3 · ↓ #364 · ↑ #368`. `J` goes to the layer below and `K` to the one above, on the same tab (the right names only the keys that have a layer to go to). The move is in the history: `H` goes back. A layer yugao does not have yet (a pull request not taken in, for one) is not gone to: it says "#364 is not opened here yet · enter on the list". The overview's tab lists, at the top of the right column (narrower than 100 columns, under the title and the branches' line, before the description), the layers and `next` as the dashboard's preview does (`▌` and "you are here" on this layer; narrow, without CI and "you are here"), says "this layer only" on the branches' line and "of this layer" on the heading of GitHub's threads. The screens of a change in no stack are as they were.
- **The overview's tab**: at the top of the left, the title (bold, in the accent color), who started the change, and the branches with the lines added and deleted, each in its own color (a line folded keeps it), then a blank line (#313). Under them, the PR's description, drawn (the title and description of the PR as last pulled in; "not read yet (ctrl+r syncs it)" before the first pull; before the PR, the change's description). On the right, GitHub, CI, the reviewers, the approval and what was sent, and the files (long lines on the right wrap). Below both, the whole width: the GitHub and local thread lists (`j`/`k`, `enter`) of a published change and of another person's PR (open change), and the commits. Narrower than 100 columns, the right comes under the left.
  - **The split**: `<` moves the line between the two columns to the left, `>` to the right, by 5% each, and `=` puts it back (the left at 40%). Moving it says so on the bottom line (`description 55%, right 45% (= resets)`). The left takes 20–80%, and neither column gets narrower than 30 columns (at a width of 120: 30–70%). One split is kept, in `$XDG_STATE_HOME/yugao/tui-layout.json`: every change, every repository and the next start show it (another TUI already running takes it at its next start). When the terminal's width does not allow the one kept, the nearest it allows is shown.
  - **One column alone**: `z` goes through both → the description only → the right only. While one is alone, the top line says so (`the description only (z: the right only)`). The description alone still shows, above the title, an operation held or failed, an error reading git, and a new push of another person's PR. On a published change and another person's PR, the thread lists and the commits below are shown either way. It is not kept: opening another change shows both.
  - In a terminal narrower than 103 columns, the two stay one above the other and these keys change nothing.
  - **Your own change before its PR**: the right of the heading has the head, how many drafts and whose turn it is (`your turn (round 2)`); when narrow the head goes first, then the drafts, never the turn. On the left the title, `before the PR · branch → base · lines` and the description (the PR's body when it is opened; `c` writes on its lines, and the unresolved threads on the title and body are counted there); on the right the commits, how the review goes, the `@` field, the files and the threads. Narrower than 100 columns they go down in this order: the title, how the review goes, the description, the commits, the `@` field, the files, the threads.
  - **How the review goes** (before the PR): the `local` line counts the drafts, the proposals waiting (`◆`), the threads awaiting the agent (`…`), those unresolved and those resolved (none of a kind is not said; with none at all, it says to press `c` on a line of the diff to begin). The `agent` line says who watches, how many words are not read and where the newest is (`1 unread (sort.go:41)`, or the whole change), and how long you have waited. They are counted as in the dashboard's `3 local changes`.
  - **The commits**: the newest first, up to 8, the rest as a number. Right of the subject is how long ago it was committed (the committer's time; not shown when it does not read or is ahead of now), and a fix commit linked to a thread has `→ the thread`.
- **The comments' tab** (`t` on the overview opens it too): the open change's threads in one list. The top line has the number of each mark and the filter (`f` the next mark, `F` drop it), and the order (`s`) on the right.
  - The order is "by state" (the default: sections for awaiting your reply, new reply, awaiting their reply, fixed, the rest and resolved; comments on no line last) or "by time" (by the first comment; line threads have the lines around them in the diff).
  - Each thread's heading row shows the three columns of marks (`●` new reply; `!` awaiting your reply / `…` awaiting their reply / `✓` resolved; `+` fixed), the place, who started it → who wrote last (from 100 columns), how long ago, and the number of comments. The marks come only from the thread's state (chapter 3 of design-review.md): a comment whose text says "● you:" does not make a mark.
  - Under the heading, every comment of the thread is shown whole as Markdown, each in a rounded frame (`m` for the raw text). The frame's top edge shows the writer (`@login` for GitHub's), their part (you, author, bot), the round, how long ago and the time (`2026-12-17 15:04`), and whether it was edited. The writer comes from the record's column, never from the text. The frame's colour follows the writer (you green, other people purple, agent cyan, bot grey; a draft has its writer's colour too, and only one gone from GitHub and a suggested withdrawal are yellow); the selected comment has a heavy frame. When too narrow for a frame (under 24 columns), the heading goes on a line of its own with the text indented below.
  - A thread shows its comments from the first up to 256 KiB in all; the rest is one line, "… n more comments (enter opens them all)".
  - From 120 columns, the right side shows the people of the PR and the selected thread's place, count and marks.
  - Selecting a row does not change the seen mark. `enter` opens the thread (a GitHub thread on the response screen, a local thread on the thread screen) and `●` goes away.
  - A comment's text is shown up to 64 KiB; past that, "… (cut at 64 KiB; o shows the rest in the browser)" is shown.
- Opening the review screen remembers the change's head as "the head seen last". When you open it again after the head moved, the tab bar shows "seen last: a1b2c3d" on the right (from 100 columns).
- **Files seen**: `v` on the diff, the file tree or the file list puts `✓` (seen) on the file; again takes it off. It moves nothing: `]v` goes to the next file not seen (`[v` to the previous), round the ends. The title has how many are left.
  - When the file's diff changes after that (a fix commit, a rebase and so on), the mark becomes `↻` (changed since) and the file counts as left. The `✓` of the files that did not change stays.
  - A mark is on the diff of the whole change (`range: whole`), when pressed in "since last" or "since last sent" too. There is none on the diff of a thread's fix commits; on a stack shown from the trunk, show the layer only (`R`) to put one.
  - They are your own bookmarks. Nothing is sent to GitHub (they are not GitHub's Viewed), and they are not the "seen" of what is to be sent: no approval reads them. Agents can read them (`seen` of `get_diff`) but neither put nor take them off.
- **Words changed inside a line**: the diff's tab pairs the deleted and added lines that are alike and makes the words that changed in them stand out: with a stronger ground on a terminal with 24-bit colour, with an underline on the others and with `NO_COLOR`. Files of every language have it.
  - Two lines are alike when at least half of their characters are in the same words (spaces are not counted). Nothing stands out in a line that changed as a whole, in lines only added or only deleted, or in a line marked `~` by `w`; nor does a change of the indent. Japanese is cut into words where kanji, hiragana and katakana meet.
  - The diff is shown first and the words stand out a moment later (no letter moves). A run of more than 40 deleted or 40 added lines and a line of more than 200 words have none, and in a file with very many changes the later part may have none.
  - The matches of a search, the range picked with `V` and the line an agent points at come first. With `NO_COLOR`, only the matches are underlined during a search.
- **Side by side**: `|` on the diff's tab (in the file tree too) puts the base on the left and the head on the right; again goes back to one column. The cursor stays on its line. The diff starts in one column; which one you chose is kept with the overview's split, one for all, in `$XDG_STATE_HOME/yugao/tui-layout.json`: every change, every repository and the next start show it (another TUI already running takes it at its next start).
  - No empty lines are put in to make the two even. The lines between them show which change goes where (green: added only, red: deleted only, blue: changed). Lines only added or only deleted are joined to the place on the other side where they go in.
  - The cursor moves over the lines of its own side, and the other side follows so that the matching line is at the same height. `h` goes from after to before to the file tree, and `l` from the tree to before to after (`ctrl+w h` and `ctrl+w l` too). From the tree you come back to the side you were on.
  - A line wider than its side is folded where a word ends. Its next rows have `»` in the place of the number and start a little further in. `j`/`k` move by lines, not by the rows a line is folded to; `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b` count the rows of the screen. A line that would take more than two thirds of the diff's height is cut there with `…`. In one column, long lines are cut with `…` as before, not folded.
  - A comment or a question on one line goes where it always did: on the old line for a deleted one, on the new line for the others (a line that did not change too, from either side). When you write on a line before that did not change, the input's title adds `the same as line 48 before`. A thread's frame is under the line on the side it is on. While you write, the diff is in one column; it is side by side again when the input closes.
  - A range (`V`) picks the lines of the side you are on only; the line at the bottom tells which (`lines 37-42 (after) picked`). A range after goes on the new lines. A range before goes on the old lines when it has a deleted line in it or added lines between its own, and on the new lines when none of its lines changed. While you pick, `|`, `h` and `l` do nothing (`esc` ends the range first). When the width or the conversation's pane changes between one column and two, the range is dropped and you are told.
  - The diff needs 96 cells for the two sides (the conversation's pane beside it not counted). The file tree is there too from 127; from 96 to 126 it is not shown (`f` lists the files). With less room the diff is in one column and its title says how much is missing (`side by side: 16 more cells`); widen the terminal and the two sides come.
  - A file with added lines only, or deleted lines only, is shown in one column, and its title says `added only` or `deleted only`.
  - A change of spaces hidden with `w` (a `~` line) is on both sides, with the old line's text before and the new one's after. The matches of a search are marked in each text; `n`/`N` count them and stop as in one column.
- **Hiding changes of spaces**: `w` on the diff, the file tree or the file list hides the lines changed in spaces only; again shows them all. Everything is shown at first, and `w` is remembered until the change's screen is closed (another change starts with everything shown).
  - A line changed in spaces only is one row, the new line marked `~` with the numbers of both the old and the new line, in place of a removed and an added one. A part with nothing else changed is folded to one row, `⋯ lines 45-50: only spaces changed (3) · enter opens`. A part with a thread or a draft, a line an agent pointed at or a match of the search is not folded, nor is where you go with `:42` and the like.
  - Meanwhile the diff's title keeps saying `12 lines of spaces hidden`, and a file with nothing else changed is marked `spaces`.
  - Only spaces, tabs and the CR at the end of a line (another line break) count as spaces. A space put in or taken out where there was none or is none left, anything after a quote (`"` `'` `` ` ``) and the break at the end of the file are never hidden.
  - Changes of spaces and tabs are hidden only in languages whose spaces mean nothing (Go, JavaScript, TypeScript, Java, Kotlin, C, C++, C#, Rust, Swift, PHP, CSS, SCSS, JSON, SQL, Terraform, Protocol Buffers). In Python, YAML, Markdown, Makefiles and all others only another line break is hidden, and the top of the diff says how many lines changed in spaces only are left as they are.
  - Spaces inside a string of several lines or a regular expression are not told apart and may be hidden. The diff opened from what to send always shows every line, and while a line is hidden anywhere in the diff, opening it does not mark the push of what is to be sent as seen.
  - A comment on a `~` row goes on the new line. The threads of the old line are under the row too, with `old line 23` in their heading.
- **The diff's tab**: the file tree on the left (by folder, with the numbers of `✎` drafts, `●` GitHub threads and local threads not resolved, and `◆` the agent's proposals waiting; a local thread whose plan waits is counted in `◆` only). Narrower than 100 columns, `t` shows and hides it. With `h` (or `ctrl+w h`, `f`) the keys go to the tree: its heading becomes `▸ Files`, the tree's frame turns to the accent colour (the diff's frame is subdued) and the cursor moves into it (the diff's cursor is hidden; the file shown is on a grey ground). A thread shows under the line it points at, each comment in a frame. The frames line up with the start of the lines' text (right of the line numbers), coloured by who wrote them (you green, other people purple, the agent cyan, a bot grey; a draft has its writer's colour too, and only one gone from GitHub and a suggested withdrawal are yellow); an agent's proposal waiting for you has a heavy frame. The heading row above the frames (`▾` open, `▸` folded) shows the thread's id, its line, who started it (author, you, reviewer, bot, agent; not on a local thread of your own change), its marks (`●` new reply, `!` awaiting you, `…` awaiting the other, `+` fixed, `✓` resolved) with its state, and how many comments it has. A range thread has a bar `▍` right of the numbers of its lines. A local thread of your own change is a talk with the agent: in it, the comments, the words said (you green, the agent cyan) and the records of proposals accepted or discarded (one line each), in the order written. A plan is where its version of now was written (words said after it are under it; accepting it does not move it, rewriting it does); a reply proposal is last. Its heading has one of four states (resolved, awaiting the agent, a plan to accept, unresolved), never the turn or the round. When a fix commit is linked to a thread not resolved, `+ fixed` follows the state. At the end of a thread awaiting the agent, while there is an agent whose wait ended within 2 minutes, `◆ claude-code is replying · took it 4 s ago` is shown (the record of a watch names no thread, so every thread of the change awaiting the agent has it, but not one you wrote on after the wait ended). Local threads are not put on the PR (the "not sent" row of what to send shows how many).
  - A long thread shows its first comment, the last two, the last comment by someone other than you, and the proposal; the rest is one line, "⋯ n more (enter shows them all)" (one before the proposal and one after it when it is in the middle). A comment shows 12 lines at most (a proposal 20); read the rest on the thread screen (`enter`).
  - At first, open threads are open, and resolved, outdated and those gone on GitHub are folded to one line (unless a proposal waits on them). `z` folds or opens the thread at the cursor (on a diff line, the thread under it), `Z` all of them. A folded row says how many of the agent's words on it you have not read (`● 1 unread`). How they are folded is kept when you change files (until the TUI closes).
  - A thread on a line outside the diff's hunks shows in the order of the lines, between the hunks before and after it, under a band "⋯ line 41 (outside the diff)". Outdated threads gather at the file's end under an "outdated threads" band. The comments on the whole PR are one line at the file's top, "n comments on the whole PR · 2 shows them" ("on the whole change" before the PR; read them on the comments tab). GitHub's comments on a file show at its top as "comments on this file".
  - With room to spare, the right of the first line says which agent watches (`claude-code is watching, 12s ago`).
- **The openspec tab** (the design is chapter 7 of design-review.md): openspec changes, up to 8, are found, in this order, from the `openspec/changes/<name>` and `openspec/changes/archive/<name>` paths written in the PR's description and GitHub comments (the newest 200), from the paths of the files in the PR's diff, and from change names in backquotes (only those in the repository). The `/` at the end of a path may be left out: the name then ends at the line's end, a space, a backquote, a bracket or punctuation (the `.` that ends a sentence is not part of it). As the diff is looked at, a change is found even when the description does not name it. Of a change the diff moves to `archive/`, only the archived one is found from the diff. When the diff cannot be read (too large, for example), the tab says so and only what is written is looked at. A name is up to 100 characters of `a-z`, `0-9`, `.`, `_`, `-`; one with `..` is not picked up.
  - The left shows the tree of the change's folder and files (`.md` only, depth 4, up to 64 files), and under it where the change was found (which line of the PR's description, which line of whose comment, the PR's diff; up to 3 in the texts). By a file are the counts of the boxes of `tasks.md` (`5/8`) and `in the diff M`, `not in the diff`, `deleted here` (deleted in this PR), `link` or `submodule`.
  - Files are read from git's objects, not from the work tree: a file in the PR's diff from the PR's head, one deleted in the diff from the merge-base, others from the remote-tracking default branch (or the local default branch when there is none). When the default branch is not here, only the files in the diff are listed. Symbolic links and submodules are not read ("a kind of file that is not read (a symbolic link or a submodule)"). A file is read up to 256 KiB and shown up to 64 KiB.
  - `j`/`k` choose a file and `enter` opens it on the right (narrower than 100 columns, the content is shown alone and `tab` goes back to the tree). `tab` moves between the tree and the content, where `j`/`k` and `ctrl+d`/`ctrl+u` scroll. `m` is the raw text, and `d` goes to the file in the diff's tab (only for a file in the diff).
  - Opening `tasks.md` shows its progress (`■■■■■□□□ 5/8`) and the boxes ticked in this PR (`+ 1.3 …`, when the file is in both the merge-base and the head) at the top.

### Talking on the lines of the title and body (`c`)

On the overview of your own change before its PR, `c` opens the title and body as raw text with line numbers. As on the lines of the diff, you can start a thread under a line and talk with the agent. What you write stays local and is never sent to GitHub.

`c` opens the same screen from the rows of the pull request and of the title and body of [what to send](#what-to-send-s). `esc` goes back: it is read again and shows the title and body as they are then.

```
title and body ─ feat/due-date → main · before the PR · threads: 1 unresolved
────────────────────────────────────────────────────────────────────────────────
 Title  Put the tasks with no due date last
 ── Body (raw) ─────────────────────────────────────────────────────────────────
   1   ## Background
   2
 ▌ 3   The list is sorted by due date, but tasks with none come first.
      ▾ th_K7W2QX · body line 3 · ● unresolved · 1 comment
     ╭─ ● You · 6 min ago ────────────────────────────────────────────────────────╮
     │ Too long. Make it one line.                                                │
     ╰────────────────────────────────────────────────────────────────────────────╯
```

- The cursor starts on the first unresolved thread (on the title when there is none).
- `c` writes on the cursor's line, on the range chosen with `V`, or on the title. A range stays within the body. When the title or body changes while you choose a range, the range is dropped and you are told. With no range, the cursor stays on its line, and you are told when that line was rewritten. When it changes while you write, the save is refused and your text stays in the input.
- The continuation of a wrapped line has no number. `m` (rendered) does nothing on this screen.
- Threads follow their lines when the body is rewritten. One whose line is gone says "rewritten line", and shows the line it was made on when open.
- These threads are on the comments' tab and the agent's tab too, where `d` opens them on this screen. They are not in the diff, and `@f` (asking for a fix) does not take them.

The agent can put what you agreed on as a **rewrite** on the same thread. It shows a note and the lines it changes, which yugao makes from the title and body as they are now.

```
     ┏━ ◆ rewrite v2 · ◆ agent:mcp:claude · waiting to be accepted ━━━━━━━━━━━━━━┓
     ┃ The background is one line now. The rest is as it was.                    ┃
     ┃ ── title unchanged · body +1 −3 lines ──                                  ┃
     ┃   ## Background                                                           ┃
     ┃                                                                           ┃
     ┃ − The list is in the order of due dates, but tasks without one come first.┃
     ┃ …                                                                         ┃
     ┃ + Tasks without a due date no longer come first.                          ┃
     ┃                                                                           ┃
     ┃   ## How to check                                                         ┃
     ┃   … 2 unchanged lines                                                     ┃
     ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
```

- `a` accepts it: the title and body are rewritten at once and the thread is resolved (writing on with `r` reopens it). On a published change it only goes into the proposal of rewriting the PR (`E`); GitHub is written to when you approve it there.
- When not all the lines are on the screen, the first `a` only opens them. No changed line is left out; of the unchanged ones, two are shown on each side and the rest are counted.
- `e` edits the title and body it puts, and accepts them (the first line is the title; the body comes after a blank line). `x` throws it away (its note stays in the conversation). An accepted rewrite is in the title and body already, so `x` does not take it back.
- When the title or body changes after it was made, it says "the text it was made on changed" and cannot be accepted. Wait for the agent to put it again, or ask with `r`.
- When its body has parts GitHub's page does not show, or outside images, the head of the frame counts them with ⚠.
- The thread's screen (`enter`) has the whole text of it and of earlier versions. The same keys work on the agent's tab. On the dashboard, `a` on a rewrite accepts nothing and opens the agent's tab.
- While the title or body has an unresolved thread, the agent cannot change them directly (`update_description` is refused): it puts a rewrite, and you accept it.

### References

A change takes up to 8 references outside (any keys with values, such as `prj=prj-security` or `asana=https://app.asana.com/0/1/2`) (#216; the design is `openspec/changes/archive/2026-12-18-change-refs/design.md`). The 8 count the rows you cleared too (to make room, delete a row with `ctrl+d` on the `R` screen). A key is up to 32 of lowercase letters, digits, `_` and `-`, beginning with a lowercase letter; a value is up to 200 printable ASCII characters without spaces. A change without a PR, a change for another person's PR and a closed change take them too. Agents cannot change a key you set or cleared.

- The overview shows them on a line under the branches, in the order of the keys, like `refs asana=https://app.asana.com/0/1/2 · jira none (you cleared it) · prj=prj-security (you)`. The values an agent put are not marked. Without references the line is not shown, and a long one is cut to the screen's width.
- `R` on the overview opens the references' screen in the band at the bottom: a value's field for each row, and last the new row's key and value (not shown when there are 8 rows). `Tab` and `↓` move to the next field, `shift+Tab` and `↑` to the previous one. A row's key cannot be changed (delete the row and add it again).
  - A key's field takes `a-z`, `0-9`, `_` and `-`; a value's field takes printable ASCII characters without spaces only. Other characters (uppercase in a key, spaces, full-width characters) are not put in. `backspace` deletes a character, `ctrl+u` empties the field. `q`, `y`, `?` and `R` are typed as characters too (the help does not open on this screen).
  - A paste drops only the spaces and line breaks around it. When what is left has a character the field cannot take, the paste is refused with "what was pasted has a character that cannot be used", and the field stays as it was.
  - A row whose value you changed is "put", a row whose value you emptied is "take away" (it becomes a row you cleared, which agents can no longer put), and a row you pressed `ctrl+d` on is "delete" (the row is deleted, and agents can put it again; `ctrl+d` again undoes it).
  - The new row with a key and a value puts it; with a key alone, it makes a row you cleared (stopping agents before they put it). A value alone says "put in a key", and a key a row has already says "the key is there already".
  - `Enter` saves only the rows you changed; nothing changed writes nothing. An error of the form or more than 8 rows is shown under the band, which stays open. `Esc` cancels without asking.

## The conversation with the agent (`5`, `A`)

On the review screen, `5` (the agent's tab) lists the threads talked over with the agent connected over MCP. What is said is kept in the local store only and never sent to GitHub. The agent reads it with `list_messages` and answers with `post_message` ([mcp.md](mcp.md)). `A` on the overview, a thread and the response screen opens the agent's tab (from a thread, with that thread picked).

```
 threads (4)                           │ limiter.go:30 · th_9F2A · reviewer · ! awaiting you
 ── proposals waiting 2 ──              │    28   28   if n > max {
▌◆ limiter.go:30       reply proposal  │ ▍     29 +     return ErrLimit
   @alice "Lean to the side that…"     │ ╭─ @alice · reviewer · 2h ago ────────────╮
 ◆ the review's body   reply proposal  │ │ Shouldn't it stop instead?               │
 ── open 1 ──                           │ ╰─────────────────────────────────────────╯
 ● api.go:52            answered 3m ago │ ╭─ ◆ agent:mcp:claude · 3m ago · answer ──╮
   you "this nil…" · local              │ │ The callers check err in 2 places. …     │
 ── resolved 1 ──                       │ ╰─────────────────────────────────────────╯
 ✓ util.go:3   reply proposal accepted  │ ┏━ ◆ reply proposal · waiting ━━━━━━━━━━━━┓
 ── the whole change ──                 │ ┃ It stops now.                            ┃
   the change's talk   (4), last 10m ago│ ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
```

- On the left the threads with a proposal of the agent's (a draft to GitHub the agent wrote, not sent) or a talk. A thread with neither is seen on the comments' tab. The threads are in four sections by their state, in this order: **proposals waiting** (`◆`, a reply proposal or a plan waits), **awaiting the agent** (`…`, your word, question, proposal accepted or request is after the agent's last move), **open** (`●`, the agent answered and you have not decided yet) and **resolved** (`✓`). The right of a row has the proposal's version, how long you have waited or when the last answer was, and how many words are not read (`1 unread`). A resolved local thread's row says how it ended when that is known: the plan was accepted and fixed (a fix commit was linked after the plan was accepted), or it was decided not to fix (the plan was thrown away and there is no fix commit); else `resolved`. Last, "the change's talk" is the talk on no thread. In a section the threads are by their last move, newest first, and an empty section is not shown. No turn nor round is shown. Reading does not move a thread to another section; writing, accepting or resolving on it does.
- On the right the thread picked: the lines it points at (two lines before and its range; an outdated thread's lines where it was made), then its comments, words and proposals in the order written, in frames. A proposal waiting has a heavy frame (a plan where it was written, a reply proposal at the bottom). Narrower than 100 columns, the list is above and the flow below.
- `j`/`k` (`↓`/`↑`, also `]p`/`[p`) next / previous thread (the sections' headings are passed over). Another thread's flow shows from its end.
- `ctrl+d`/`ctrl+u` scroll the flow on the right by half a page (`ctrl+f`/`ctrl+b` a page, `gg` to its start, `G` to its end).
- `enter`, `d` the thread on the diff's tab (the cursor on its heading, opened when it was folded; an outdated thread and one outside the hunks too, where the diff shows them). Nothing on the change's talk.
- `i` on a GitHub thread, a question to the agent about it (not sent). On a local thread of your own change and a question only thread, the same as `r`. On the change's talk, write in the change's talk.
- `r` write on the thread (a local thread of your own change, a question only thread: the talk with the agent; a GitHub thread: the draft of the reply to send).
- `a` accept: the picked thread's proposal goes into what is sent. The agent can no longer rewrite an accepted proposal. The writer recorded stays the agent. When the proposal is cut, or not all of it is on the screen, the first `a` accepts nothing: it only shows the whole proposal from its first line (`the whole proposal: read it, then press a again to accept it`). Press it again to accept. A proposal the agent rewrote is to be read again.
- `e` edit: opens the input box with the proposal's text. Saving accepts it (the line of keys under the box says `ctrl+s save and accept`), written as yours (the agent's text stays in the conversation as "a proposal edited and accepted (the agent's text)").
- `x` throw the proposal away: deletes the proposal's draft. Its text stays in the conversation as "✗ a proposal thrown away". An accepted plan can be thrown away too (after asking `throw the accepted plan away? (y/N)`; a proposal still waiting is thrown away without asking. Its text is kept as an earlier version, and the agent can place a new plan afterwards).
- `tab` switch proposals (when a thread has both a reply proposal and a plan: it changes the one `a`/`e`/`x` act on; at first the one waiting, the reply proposal when both wait). `X` resolve / reopen a local thread.
- Only you accept, edit or throw away a proposal (the agent cannot, from MCP or the CLI).
- **Drafts withdrawn in a re-review** (someone else's PR only): when you ask for another review of a PR its author updated, the agent withdraws, with a reason, those of its own line comments' drafts of an earlier version that are no longer needed. It can withdraw only a draft still waiting, written before you asked, that you never restored. A withdrawn draft is not sent to GitHub, but it is not deleted either.
  - The list's section "withdrawn in a re-review" shows them folded, `▸ 2 withdrawn drafts (can be restored)`. `enter` or `z` opens it: the newest first, up to 100 (the rest as "N more"), with the draft's whole text, why it was withdrawn (the agent's own word) and the versions it was written and withdrawn at on the right.
  - `u` restores a draft: it waits for you again (nothing is asked). Restoring does not send it; accept it with `a` to send it. Its heading says "restored", and the agent cannot withdraw it again. When its thread has a new draft, send or throw that one away first. `enter` goes to the thread in the diff and `z` folds the section.
  - The overview and what to send say `⚠ the agent withdrew 2 drafts (read and restore them on the agent tab)`. The agent may have followed words planted in the PR, so look at them before sending. The count stays, even when the author pushes, until you next approve sending a review. When a draft is withdrawn while the confirmation is open, `y` sends nothing and has you open it again.
  - A thread left without its draft says "withdrawn draft (u on the agent tab restores it)" in grey on the diff's and the comments' tabs.
- **Suggested withdrawals** (someone else's PR only): a line comment's draft you accepted and have not sent yet cannot be withdrawn by the agent. When it finds in a re-review that the draft is no longer needed, it only suggests withdrawing it, with a reason; you decide. A draft you wrote or edited is never suggested, and a draft is suggested only once.
  - The list's section "withdrawal suggested" has a `⚠` row for each, with the draft's whole text, why it is suggested (the agent's own word) and the versions it was written and suggested at on the right. When the PR was updated again after the suggestion, it says so.
  - `w` withdraws all those listed, `x` withdraws this one, `u` keeps it (it stays in what is sent and only the suggestion goes), and `e` edits it (saved, it is your text and the suggestion goes). Nothing is asked first. A draft withdrawn is in the section "withdrawn in a re-review", as withdrawn by you, and `u` there has it wait for you again.
  - What to send marks the row with `⚠ withdrawal suggested` and shows up to 3 lines of the reason on the right. `w` there withdraws all those on the screen and reads it again (they stay withdrawn even if you cancel with `esc`). Such a row starts out: read the reason and put it in with `space` to send it (nothing more is asked after `y`).
  - When a draft is suggested while the confirmation is open, `y` sends nothing and has you open it again (the same in `yugao web`). When `r` on the overview would send again what GitHub refused, and one of its drafts is suggested for withdrawal, you are asked to choose `u` or `x` on the agent tab first.
  - Until you answer or send them, the overview says `⚠ the agent suggests withdrawing 2 accepted drafts (why: the agent tab)`. The agent may have followed words planted in the PR, so read the reason before you decide.
- **Plans**: besides a reply proposal, the agent can place a plan, how to fix the thread (`◆ plan v2`). A plan is never sent to GitHub. When you accept it (`a`, `e`) the agent's wait returns, and the agent fixes it that way and links the commit to the thread with the trailer `Yugao-Thread:` (or `mark_addressed`'s `commits`). The fix commits linked after you accepted it are listed under the plan's frame as `+ fix linked after this plan: 9c55f6f …` (told apart by when they were linked: a commit made before you accepted the plan and linked later is listed here too; those linked before stay on the `fix commit: …` lines). When no agent is watching, `no agent is watching` is shown under the accepted plan (the agent does not learn of it at once, only when it next reads; not shown once a fix is linked after the plan, nor on a resolved thread). The record that the plan of now was accepted as it was is not put in the flow, as the frame says the same (those thrown away, of earlier versions, or edited and accepted are). The agent can no longer rewrite an accepted plan. A thread with both a reply proposal and a plan shows both on the right of the list (`reply proposal v1 · plan v2`).
- **Versions**: each rewrite raises a proposal's version (`v2` and so on), shown in its heading. A thread's screen (a local thread) shows the earlier versions folded to a line each (`▸ earlier version, plan v1 · writer · time 'first words'`) before the proposal of now; pick one with `n`/`p` and `enter` opens / folds it. The response screen (a GitHub thread) shows the plan's earlier versions folded in the plan's section, and `V` shows the diff against the earlier version ([Response screen](#response-screen)). The texts of earlier versions stay on your machine, in yugao's data of this repository. So does the text of a reply draft of your own deleted with `D`: neither GitHub nor the agent gets it, but deleting it does not remove it from your machine (the latest 20 for each thread's reply and plan).
- The dashboard's preview draws the same list on its agent tab, narrow. There `j`/`k` move the dashboard's rows, so a thread is picked with `]p`/`[p`. The preview's `a`/`e`/`x` act on the picked thread's reply proposal waiting, else its plan. When a thread has both, the heading of the one they act on has `▶` and `(picked)` (for the other, open the change with `enter` and use `tab`). When not all of the proposal is in the preview, `a` accepts nothing: it opens the change on the agent's tab with the whole proposal (press `a` again there to accept it).
- The conversation's pane beside the diff (`A`) shows the threads of the file on show whose proposal waits, a line each, and the change's talk (the threads' flows are under the diff's lines).

### Unread and waiting for an answer (`✉`, `⏳`)

Whether you have not read what the agent said yet, or are waiting for its answer, is shown on the dashboard's rows and on the agent tab (#246). The rows of `3 local changes` say it with the `●` and `…` of their `agent` column instead ("The dashboard's `3 local changes`" above).

```
 2 mine
   ● #42  add the limiter           ✉2 ⏳3m   …
```

- **Unread** `✉N`: how many of the agent's words (written with `post_message` and the like) came after you last read (over 99 shows `✉99+`). The records of your accepting, editing or throwing away a proposal are not counted.
- **Waiting** `⏳<time>`: when your last word or request (`@`) is later than the agent's last word, the time since it. It goes once the agent says something (writing a proposal alone does not end it). Other people's pull requests' rows have it too.
- The agent tab shows "2 unread · waiting 3m for the answer" under its title (nothing when there is neither; after who watches, on the same line, when it fits). The wait on your own change before its PR is counted as the `…` of the dashboard's `3 local changes`. The unread of each thread are on the list's rows and on the diff's folded threads. The tab's count (`5 agent N`) is the number of proposals waiting for you.
- **When it is read**: when the agent tab is on show with the conversation read (opening the tab, coming back to it, reading the agent's new words again), the words up to then are marked read. The same holds while you look at the drafts and proposals pane. When `yugao tui open` took the TUI there at once, nothing is marked read until you press a key. Nor is it while a question or the key list (`?`) is on top: it is marked once that closes. The dashboard's preview, the web, the CLI and MCP never mark it read.
- The mark is yours, so the agents' tools (`list_messages`, `list_threads`, `get_review`, `get_status`, `status --json`) leave it out.
- On a terminal with the ASCII set, `✉` is drawn as `m` and `⏳` as `w`.

### Agents watching (`watching`)

Shows whether an agent waits for the conversation or the requests (`wait_for_request`, `wait_for_review`, `list_messages`' `wait_sec`, and the commands `agent wait`, `review wait`, `agent messages --wait`) (#244; the design is `openspec/changes/archive/2026-12-22-agent-watch/design-status.md` section 10).

```
 5 agent · acme/api #42 Add the limiter
 watching: agent:mcp:claude-code (lane: prj-a, for 12 s) and 1 more · 2 unread · waiting 3 min for the answer
```

- Under the agent tab's title, one line says the agents watching the change: those waiting on the change, on its lane, or on the whole repository (no change nor lane narrowing). For 2 minutes after a wait ended it says "replying, N s ago", or "its wait ended" when the wait ended (timed out, for example) with nothing given to it; with none, "no agent is watching" ("last: N min ago" when one was there in the last hour).
- The right of the dashboard's first line says the lanes watched, as `watching: prj-a ◉ prj-b ◉ all ◉`, up to 4 (`+N` for the rest; a long lane is cut). An agent waiting on a change only counts for the change's current lane; one waiting on the whole repository is "all" ("all (prj-a)" for a server started with `yugao mcp --lane`).
- To its right, `agent: connected (MCP, 12 s ago)` when an agent waits (the time is when the newest wait began), and `agent: connected (MCP, writing its answer)` for 2 minutes after a wait ended (`agent: its wait ended (MCP, 5 s ago)` when nothing was given to it); `CLI` for one waiting with the commands. An agent that uses other tools without waiting is not known, so nothing is said when none waits. With no room, `agent:` is left out first, then `watching:`.
- In `3 local changes`, the row of a change watched has `◉`, and the preview's `agent` line says who watches it.
- In `1 to review` and `2 my PRs` too, the row of a change watched has `◉` at its right end. The overview of the preview in `2 my PRs` has a `GitHub` line (`changes requested (octocat) · CI ✓ · same head`: who asks for changes, the checks, and whether your head and the PR's are the same, as last pulled in; without room `same head` is left out), a `new` line (`● 2 octocat · 4m ago`: how many threads have a new reply, and who wrote the newest comment and when), an `agent` line (who watches it, and `ask by itself: on` or `off`) and a `plans` line (how many reply drafts and plans wait to be accepted). When it is off, one sentence says you can ask with `@` or turn it on with the setting `[agent] auto_request` ([agents.md](agents.md#asking-about-new-github-comments-by-itself-auto_request)).
- The `f` screen marks the lanes watched with `◉` in section 4's column of lanes.
- The record is `agent-watch.json` (0600) in yugao's state folder, not in the store. It is read again each second (on the dashboard, each look), only when the file changed.
- **The record is only shown, and holds back the line pasted in a terminal.** The writer's name is what the agent calls itself, not checked (control characters are taken out and it is folded on one line). It never chooses where that line goes or what it says, and nothing is taken, approved or sent by it.

### Telling the agent (`gn`)

With `[agent] notify` set, yugao pastes a line in the input box of an agent in the terminal herdr or rex when none waits for what you handed over (`s`) or asked (`@`). With `"submit"` it pastes nothing by itself: it tells you when the turn comes, and `gn` → `y` sends the line (Enter pressed too). How the agent is chosen and what to be careful of are in [agents.md](agents.md#pasting-a-line-to-an-agent-in-a-terminal-notify). Without the setting nothing of this section is shown.

```
 handed to the agent · pasted into claude (w3:p1); press Enter on that screen
```

With `"submit"`:

```
 handed to the agent · it can be sent to claude (w3:p1) · gn sends it
```

- What became of it is on the line at the bottom after handing over. When nothing was pasted, it says why and which key to press next. It goes on when you move to another change or to the list, where the change is named.
- `gn` opens a window with the screen it goes to, why that one, and the line. It works on every tab of an open change. `gn` itself pastes nothing. What you ask with `@` on the screen of stacking again (`b`) is not pasted by itself: use `gn`.

```
╭─ tell the agent ─────────────────────────────────────────────────────────────╮
│ retry-upload → main · PR #42                                                 │
│ into   claude · working · ~/src/api/.worktrees/retry (w3:p1)                 │
│        chosen: it is in this tab                                             │
│ line   Take the review from yugao with wait_for_review and address it: …     │
│ pasted by itself when it is free (28 min left)                               │
╰──────────────────────────────────────────────────────────────────────────────╯
 y paste now  n stop waiting  t choose another  esc close  ? all keys
```

With `"submit"` it says "you are told when it is free; nothing is sent by itself (28 min left)", and the key is `y paste and press Enter` (`y paste and send` on a narrow screen).

- `y` pastes when all is still as shown; when something changed, nothing is pasted and what it is now is shown. When an agent has it already, the window says so and pastes nothing. While the screen is too low to show all of the window, `y` does nothing. `n` stops waiting for the agent to be free (only while it waits). `ctrl+r` reads again.
- `t` opens the window to choose. `j`/`k` move and `enter` chooses (nothing is pasted yet). `a` shows other workspaces and screens not known to be an agent's too. None is chosen at first (but the agent that says it took the change before, if there is one). `x` forgets the one chosen.
- The agent tab shows under the line of watching where the line goes and what became of the last (`pasted 3 min ago; not taken yet`, or why nothing was pasted).
- With no terminal, `c` instead of `gn` copies the line to paste to the agent (once copied, `c` is what it was).

### What waits for you (`!`)

`!` opens what waits for you, the dashboard's `4 approvals`. It works on every tab of a change, on the screens of a thread, of the title and body and of the artifacts, in the list of changes and in the repositories. On 4, `esc` or `H` goes back to where you pressed it. That screen is read again, so a range picked (`V`) and a search are not kept.

- In the dashboard `!` is the same as `4` (with no place to go back to).
- It does nothing in an input, a search, a y/N question, [what to send](#what-to-send-s) and the confirmation screens.
- While something is being sent it is refused, as `esc` is. While something is being written, it goes once that ends.

### Asking the agent (`@`)

On any open change (your change before its PR, your published change, another person's PR under review), `@` opens the same window, "ask the agent", on every screen of the change and on the dashboard's row: ask the agent connected over MCP a question, or queue a request to it (the design is `openspec/changes/archive/2026-12-17-tui-redesign/design-agent.md` sections 3 and 4). The field "ask the agent" (what can be asked, and how the last request went) shows at the top right of the overview and in the dashboard's preview.

- At the top, `i` asks a question: nothing is queued, and what you write goes in the conversation. It is not sent to GitHub. The line "on" at the top of the window says what you ask about (`the thread on retry.go:18` and so on).
  - Pressed on a thread or a line of the diff, `@` has the question picked and you can write at once (`ctrl+s` asks, `tab` changes what to ask, `esc` cancels). Elsewhere it starts at picking what to ask. What you wrote stays when you pick another, and `esc` asks before dropping it.
  - Where the answer shows: on a thread, that thread; on a line of the diff of someone else's PR, a question only thread made on the line; on a line of your own change, and where there is neither a line nor a thread, the change's talk (the agent's tab).
  - `i` on a thread and on a line of the diff still works, as the shortcut without the window, with the same confirmations and refusals.
  - When the thread is gone or the diff has changed while you write, nothing is sent and what you wrote is kept.
- On your own PR, `r` drafts the replies: pick the threads (GitHub's, not resolved, not held back from the agent). Those awaiting your reply are put in at first (`tab` moves between the fields, `j`/`k` and `space` put a thread in or take it out).
- On your own PR, `f` fixes what was pointed out (`@f`) too: yugao makes a worktree, and the agent commits there.
- On another person's PR, `v` reviews the whole PR: no threads are picked.
- On your change before its PR, `r` reviews it (`v` does the same): no threads are picked. The agent looks at the whole change and starts local threads on what it finds.
- On your change before its PR, `f` fixes: pick the threads (the local ones not resolved). All are put in at first, but for those whose plan waits for you to accept it. Past 50, the rest are not listed. With drafts not handed over yet, it asks "show n drafts to the agent too and ask? (y/N)", and only `y` hands them over and asks. No worktree is made: the agent commits directly on the change's branch, and its commits are tied to the threads by their `Yugao-Thread` lines (there is no result row to accept). The threads are not resolved: you look and resolve them.
- On any change, `a` asks in one line: no threads are picked, and the note (1 byte to 2 KiB) is needed. On your change before its PR the heading says "before the PR" in place of `#number`. The agent answers with the tools there are (rewriting the description, commits, messages in the conversation, and reply drafts and so on after the PR). yugao does not check what the agent did, and shows its word on finishing as its own. On the dashboard, `@` opens on the rows of a change before its PR too (3 local changes, and a PR waiting to be published in 4 approvals; not a planned row, which has no change).
- Write a note (up to 2 KiB; may be empty but for `a`) and press `ctrl+s` to ask (`esc` cancels). The request stays in the conversation as yours, and the threads asked about are handed to the agent.
- A change has at most 3 open requests, one of each kind (two things to ask go in one note).
- Only you ask. The agent takes a request (`take_request`), puts its proposals, and says it finished (`finish_request`). The agent cannot send to GitHub.
- Asked from a TUI opened with `yugao tui --lane <lane>`, the request puts the TUI's lane on its change when the change has none (a lane an agent put is not changed). Writing in the conversation and accepting a plan (`a`, `e`) do the same. An agent waiting on that lane (`wait_for_request` with `lane`) takes it.
- An agent may put a request it took back in the queue, when it is not its own to do, say (`finish_request` with `release`). A released request shows `queued: released (the agent says: …)` (the reason is the agent's own word, not checked). With no agent to take it, cancel it with `c` on `4 approvals`.
- With the setting `[agent] auto_request = "reply"`, yugao itself asks for reply drafts on new GitHub comments. Such a request shows as `◆ replies (automatic)` in `4 approvals`, and its writer in the conversation as "automatic (setting)". `c` cancels it as any other ([agents.md](agents.md#asking-about-new-github-comments-by-itself-auto_request)).

The dashboard's `4 approvals` has a band for each request (`── ◆ replies api #61 · time · note · state · threads n · n waiting ──`; a change before its PR shows its title in place of the number; the state is queued, the agent is on it, done, failed, withdrawn or canceled) with its results on rows below it (a reply draft with its thread's place and the comment it answers and the draft's first words, a plan as "plan" with its place and first words (a row apart from the same thread's reply), a line proposal with its place and first words, the ones thrown away from the conversation; on the right `waiting` waiting, `accepted` accepted, `edited and accepted` edited and accepted or `thrown away` thrown away). Below them are the approvals waiting (`── sending …`; `● your turn`, `⏸ held`, `✗ failed`): your own changes as in `approval list`, and other people's PRs as in "[Reviews waiting for approval](#reviews-waiting-for-approval-proposal-isreviewed)" below. Nothing is sent to GitHub yet. `j`/`k` pick the bands and the results, `}`/`{` go to the next/previous request. On a result `a` accepts, `e` edits (saving accepts it) and `x` throws it away (its text stays in the conversation), also with the preview hidden (when not all of the proposal is on the row or in the preview, `a` accepts nothing: it opens the change on the agent's tab with the whole proposal); `enter` opens its change with its thread shown. `enter` on a band opens its change on the agent tab. `S` opens what to send of the change (by the same rules as `S` on the review screen: on the agent's turn the change opens and it asks whether to take the turn back and go on; a request does not change the turn). The preview of a band or a result is its change's agent tab showing that request's proposals and messages only (with the note and the agent's own word, not checked, above it). A request the agent took and did not move for 30 minutes shows `⚠` on its band and "maybe stuck (c cancels it)" in the preview. A request of a change before its PR shows `finished (the agent says: …)` once done (the agent's own word, not checked). `c` cancels a queued or taken request (the agent cannot finish it then; pressing it again only says it is canceled already). The replies accepted go to GitHub only when you approve them on what to send (`S`), as before.

### The agent's groups of approvals

The agent can put the items it wants approved together (opening a PR, sending replies, rewriting the title and body, a review, a merge, a link) into one group with a reason (`group_approvals`; the screens say "asked for together"; the design is `openspec/changes/archive/2026-12-19-approval-groups/`). Making a group sends nothing. Only you approve.

- On the dashboard's `4 approvals`, the PRs of a group are a row each too, with "2 PRs together" on the second line. `enter` or `S` opens [what to send](#what-to-send-s), where the group's other PRs are listed as well, each under its heading. `S` on any screen of the change opens the same.
- The whole reason is at the top of the right side, in a frame (narrower than 100 columns, up to 3 lines of it above the list, and all of it at the top of what `enter` opens). Everything to send of the PR you opened starts picked; of the others, only the kinds asked for. What you have not seen is not picked, as with one PR.
- One `y` approves and sends just the rows picked, across the PRs. A part is fine: the rest waits in the group. Where a row says "goes with … (not one without the other)", taking out all the rows of one takes out the other, and putting one in puts in both.
- The row that connects a PR starts taken out; `space` puts it in, and takes out the PR's other rows. A merge is not in the list: `M` makes it, for the PR the cursor is on.
- `X` discards the group (asks y/N, naming the proposals thrown away and what waits alone again).
- When a PR is in two groups, the rows of the other one say so and cannot be picked: approve or discard this one first.
- The reason is text written by the agent; yugao does not check it. The heading says so, and control and direction characters are shown in a visible form such as `⟨U+202E⟩`.

### Reviews waiting for approval (`proposal:`, `is:reviewed`)

The dashboard's `4 approvals` also has the reviews of other people's PRs with something prepared to send (the design is `openspec/changes/archive/2026-12-23-approval-marks/`): those an agent proposed a kind for (`propose_review`), those with drafts to accept or ready, and those whose sending is held or failed. A PR only imported is not listed (`approval list` has it).

- The second line reads `proposed: approve · 0 to accept · 2 ready`. `proposed` is the kind an agent put (`approve`, `comment` or `request changes`; `no proposal` with none), `to accept` counts the agent's drafts you have not accepted, and `ready` the accepted ones and your own (local memos are not counted). `⚠ outdated proposal` is added when the PR's head moved after the proposal. When the times are known they are added dim, as in `proposed: request changes (5m ago) · 3 to accept · 1 ready · drafts 2m ago`: in brackets how long ago the kind was last proposed, and after `drafts` how long ago a draft was last changed (put, edited, picked again or accepted; the drafts on threads not handed to an agent too; discarding one does not count). `no proposal` takes no time, and with no draft `drafts` is left out. The line begins with how much there is to send (`6 to send · 1 not read`) and `@octocat's PR`. Without the width, the drafts' time goes first, then the proposal's, then `ready`, `to accept`, whose PR it is and how much there is to send; on a terminal too low the second line is not drawn.
- The kind proposed is a mark and sends nothing by itself: `S` opens the confirmation to send, where you check the kind to send (`v` picks another) and approve.
- The filter words `proposal:approve`, `proposal:comment`, `proposal:changes` and `proposal:none` narrow by the kind proposed. Joined with `,` (`proposal:approve,comment`) or written twice, they show what matches any of them.
- `is:reviewed` shows only the PRs an agent left a kind or a draft on that is not sent yet. Accepting the drafts keeps the PR there, sending takes it out. A PR with only drafts of your own does not match.
- Both work in `1 to review` and `4 approvals` only, and are refused in the other sections. A PR not imported yet never matches. In section 4, the rows that are not reviews (your changes, requests, results) are not shown.
- A repository whose marks could not be read is said above the table (`<repository>  the reviews waiting for approval could not be read`), and one with more than 200 live changes (yours included) as `only some of the reviews waiting for approval are shown`.

### Lanes (`lane:`)

An approval waiting can carry a mark, its "lane" (such as `prj-security`). It is put by the agent's `--lane` or `lane` when it asks for approval, or by `yugao mcp --lane` and `YUGAO_LANE`; and a TUI started with `yugao tui --lane <lane>` (or `yugao --lane <lane>`) puts its own lane on a change your actions there make wait for approval (starting to review another person's PR, `E`'s rewrite and so on) when the change has none (taking the turn back alone puts none). A lane is a mark that is not checked, and has no effect on approving (the design is `openspec/changes/archive/2026-12-19-approval-lane/`).

- The dashboard's `4 approvals` is narrowed by the filter words `lane:<lane>` (case counts) and `lane:-` (those with no lane). `lane:` works in section 4 only; in the other sections it is refused ("lane: works in section 4, the approvals, only"). The rows of requests and their results are not narrowed. In `f`'s screen, section 4 has a "lane (one)" column in place of "to" (by count, then `(no lane)`; a TUI with a lane lists its own lane even at 0, marked `(this TUI)`).
- While `lane:` narrows, the tab's count reads `4 approvals 2/5` (shown/all) and the filter line says `n more`. With nothing left, it says that there are no approvals of that lane, with the count of the others (`F` takes the filter off).
- A TUI with a lane starts with section 4's filter set to `lane:<its lane>`, and its title shows the lane. `F` takes it off.
- When not narrowed to one lane, the approval rows show their lane. The headings of the confirmation screens show it too.
- A PR waiting in a group follows the group's lane (not its change's).

### The conversation beside the diff (`A`)

`A` on the diff's tab shows the conversation beside the diff, and `A` again hides it (on the right from 120 columns, below when narrower). It shows the threads of the file on show whose proposal waits, a line each (their flows are under the diff's lines), and the change's talk (the words on no thread). The lines an agent's message or a waiting proposal points at are on a purple ground in the diff (when the range is the whole change).

- `i` writes pointing at the cursor's line (a line of the current head's side only; on a removed line it writes without a line and says so). On a line of someone else's PR it starts a question only thread, with the pane shown too (it is drawn under the line, and a removed line can be pointed at; the pane's heading says `i ask only`). Off the lines it writes in the change's talk.
- `a`, `e` and `x` act on the waiting proposal of the file on show (else another waiting one), outside the threads.

## Reloading, diff ranges and fix commits

- `ctrl+r` reads the head and merge-base of the open change's branch again. If they moved, the threads are moved to the positions in the new head (threads that cannot be placed become outdated), and fix commits are linked from commit trailers (`Yugao-Thread: th_…`). Trailers that could not be linked are shown with ⚠ on the bottom line. yugao does not fetch.
- `R` on the diff screen switches the range between "whole" (merge-base to head) and "since last time" (from the head when you last handed it to the agent to the current head). Before you have handed it over, "since last time" is not available. If the previous head is not in the current head's history (the history was rewritten), it shows the whole diff and says so.
- The diff screen's heading says the range. The whole is `range: whole (from main)`; since last time is `range: [since last time] 1111111…9999999 · 2 commits · + fixed` (how many commits came after you handed it over, about that many when there are merges, and whether a thread's fix commit is among them). What does not fit is left out from the end. In the since-last-time and fix-commit ranges, the title of the diff's frame has, after the file's name, the id and subject of the commit that last changed the file in the range (among the range's newest 200 commits). In the since-last-time range, a line under the diff says what the range is and how many files it has (not on a low screen).
- In the "since last time" range, threads are shown at their current positions; threads on lines outside the range and threads on the deleted side (LEFT) are not shown (switch to whole to see them). Comments can be added only to lines on the head side (RIGHT) that are also in the diff of the whole change.
- For your own PR that was opened or answered, `R` has a third range, "since last sent" (from the head last sent to GitHub to the current head). Its heading is `range: [since last sent] a41c0e2…7d13b90 · not pushed 1`. Files the whole change has but that did not change since the sending are listed under the files as "unchanged since last sent". If the head sent is not in the current head's history, it shows the whole diff and says so, as "since last time" does.
- Outdated threads are gathered under "outdated threads" at the top of the file, and every screen shows `outdated` before their state.
- A diff is read up to 16 MiB and 200,000 lines. Beyond that, the diff screen, the CLI and MCP refuse it with "the diff is too large to read (up to 16 MiB and 200,000 lines); see it with git diff". If the diff passes the limit when `ctrl+r` re-places threads, line threads become outdated and it moves on.
- Fix commits are shown under the thread, on the thread screen, and in the overview's commit list (`→ th_…`). `F` on a thread (or on the thread screen) shows one diff that combines that thread's fix commits (from the parent of the first fix commit to the last fix commit; if other commits are in between, a note says their changes are included), and `esc` returns to the previous range and place. Comments cannot be added to a fix-commit diff (the line above it says so). The heading is `range: [fix commits of th_…] 1111111…9999999 (2)`. The file tree shows each file's added and removed lines, and under it the thread fixed and its place, the plan accepted, and the fix commits (the newest three; those linked by the trailer are marked `Yugao-Thread`), not on a low screen. The preview (`p`) is available only when the range is whole.

## Markdown rendering

Thread comments, change descriptions and the agent's summaries are shown as rendered Markdown. `m` switches to the raw text. The choice is one for every screen and stays when you move to another (only what to send switches inside the screen). The raw text shows the marks `>` `|` `-` `` ` `` `#` `*` grey (the only colors are yugao's; the text's own control characters are removed). Input boxes take raw Markdown; `ctrl+p` shows how it will look rendered.

- Headings are shown without their `#`; the levels are told apart by color, weight and underline (the first has a colored ground, the second is bold and underlined in the accent color, the third bold in the accent color, the fourth bold in the text's color, the fifth bold in the muted color, the sixth in the muted color). Under `NO_COLOR`, every level from the first is bold with its `#` in front (#313).
- Links are not turned into terminal hyperlinks; the URL is always shown, as `text ⟨URL⟩`. Images are not fetched and are shown as `[image: alt] ⟨URL⟩`; HTML is shown as text (but for the closed comments below).
- GitHub's names of emoji (`:car:`) are shown as the emoji. These stay as written: names not known, emoji whose width depends on the terminal (flags, joined emoji, keycaps), a name with a letter or digit next to it (`main.go:100:`), names in code, URLs, HTML and an image's alt, and all of them on a terminal with the ASCII set (#313).
- HTML comments (`<!-- … -->`) are hidden, and the first line of the text tells how many: "1 hidden comment; m: raw text". `m` shows them. One that is not closed, one after which GitHub shows more text, and those in code are not hidden but shown as text (#313).
- A long `http` or `https` URL is cut in its middle with `…` to 60 columns (fewer on a narrow screen). The host and the port are always shown whole. A URL with an `@` in its host part, or with anything but letters, digits, `.` and `-` in its host, is not cut. Clicking a cut URL in the terminal opens another place on the same host: to copy one, show the raw text with `m` (#313).
- Comments are hidden and URLs cut only on the screens that take `m` and show texts already written (the overview, the comments, the diff, a thread and a response). What to send, proposals waiting to be accepted, drafts not sent yet, the input box's `ctrl+p`, files (the openspec tab and the Markdown preview) and the screens that take no `m` (the agent tab, the title and body, the dashboard's preview) show all of the text as it is.
- Rendering happens in the background. Until it finishes, the raw text is shown. Bodies over 65,536 bytes, nested more than 20 levels, with a table of more than 64 columns or 10,000 cells, with too much to render (estimated as the wrapped lines of paragraphs, list items and other blocks × their nesting depth × the screen width), with more than 3,000 link openings `](`, or taking more than 2 seconds to render are shown as raw text. So is a body with an HTML comment where rendering would drop it untold (in a link's title, after the language of a code block, in a cell past the table's columns, in a reference's definition) (#313). On the screens that show all of a text, such as what to send, a body with any text that rendering would drop is shown as raw text, comment or not (#315): the title of a link or an image, words after the language of a code block, a cell past the table's columns, a reference's definition that no link uses or that has a title (`[//]: # (…)` too), a link or an image in an image's alt, a URL cut because it is over 2,048 characters, and a character reference that would disappear or turn into something GitHub does not show (`&region` with no `;`, `&lt;` in code, a character that is not safe for the terminal). The language, and the name in `[text][name]`, do not count when they are at most 20 bytes of ASCII letters, digits, `+`, `-`, `_`, `.` and `#`; but the language of a code block with nothing in it does. A name in `[text][name]` that is the same as the text never counts. An image is shown with its URL, so a body with only images is still rendered. A body with a table that does not fit the screen's width, so that its header or its columns would be cut, is shown as raw text too: on the screens where `m` shows the raw text, only when that table has a comment, a link, an image or a URL; on the screens that show all of a text, such as what to send, whatever is in it. A table whose cells wrap and are all visible is still rendered.
- The style is set with `ui.theme` in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`). `auto` (the default) follows the terminal's background; `dark` and `light` fix it. Environment variables and style files in the repository are not read.

## Editor

The editor `ctrl+e` (its key can be changed with `input_editor` in [`[keys]`](#the-keys-of-the-input-box-keys)) opens from an input box is the first that is not blank of `ui.editor` in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`), `$VISUAL` and `$EDITOR`, or `vi` if none is set. The value is split on spaces into the command and its arguments (for example `editor = "code --wait"`). No shell is used. When the settings file can be written by someone else (not owned by you, `g+w` or `o+w`), `ui.editor` is not used and `$VISUAL` or `$EDITOR` is used instead (the status line says why after the editor closes).

## The keys of the input box (`[keys]`)

The keys of the input box that save, open the editor and check the rendering can be changed in `[keys]` of `$XDG_CONFIG_HOME/yugao/config.toml`: for example when the prefix of your terminal multiplexer is `ctrl+s`, which then never reaches yugao. The TUI's other keys cannot be changed.

```toml
[keys]
input_save = "ctrl+x"                 # one key
input_preview = ["ctrl+o", "f2"]      # or several (the screens show the first that works)
```

| Action | Default | Where it works |
|---|---|---|
| `input_save` | `ctrl+s` | Saving the input box (save as draft, put in the conversation, save the description or title; "save and accept" in the box that edits an agent's proposal), and "ask" on the screen of asking the agent (`@`) |
| `input_editor` | `ctrl+e` | The input box's editor |
| `input_preview` | `ctrl+p` | Check the rendering / back to input |

- An action written replaces its default keys (it does not add to them). Actions not written keep their defaults. The input box's line of keys, the heading of the rendering check, the line of keys of the screen of asking and the `?` key list show the keys set.
- A default key given up goes to the input box as it is. `ctrl+s` does nothing there, but `ctrl+e` moves to the end of the line and `ctrl+p` to the line above.
- Pick keys the input box does not use, as in the example (`ctrl+x`, `ctrl+o`, `f2`, `alt+s`...).
- Outside an input, `ctrl+o` goes to a place to open that arrived from outside ([above](#giving-a-running-tui-a-place-to-open-yugao-tui-open)). In an input it goes to the input, so `ctrl+o` may be bound.
- A key is written `[ctrl+][alt+][shift+]<key>` in lower case (`ctrl+x`, `alt+s`, `alt+shift+f1`, `f2`, `home`). `<key>` is one small letter, digit or sign (not `+` nor the space), or one of `f1` to `f12`, `home`, `end`, `pgup`, `pgdown`, `delete`, `insert`, `space`, `esc`, `enter`, `tab`, `backspace`, `up`, `down`, `left`, `right`. `shift+` goes only with the named keys (`shift+a` arrives as `A`).
- **Keys that cannot be used** (`yugao tui` then stops without opening the screen): `esc` and `ctrl+c` (cancel, quit), `enter`, `tab`, `backspace` and the arrows, `ctrl+h`, `ctrl+i`, `ctrl+m` and `ctrl+[` (which some terminals send as one of those), and one character or `space` without `ctrl` or `alt`. An unknown action, an empty list or a key written wrong stop it too. MCP, the CLI and `yugao web` do not read `[keys]`: they work as before even with a mistake in it.
- **When a note is shown** (the TUI starts, says "Note: ..." on the line below, and the setting wins):
  - Two actions have the same key (for example `input_save = "ctrl+p"` and the default `input_preview`). Only the action listed first (`input_save`, then `input_editor`, then `input_preview`) works with it; the later one keeps only its other keys.
  - A key written is one the input box already uses (for example `ctrl+a` start of line, `ctrl+k` delete to the end of the line, `ctrl+g` select all, `home`), or `shift+tab` (previous field) of the screen of asking. The setting's action works, and the key's own use is lost.
- In the macOS terminals, `alt+...` arrives as a character (such as `ß`) and does not work unless Option is set to send Meta.
- `ctrl+<digit>` and `ctrl+<sign>` (`ctrl+1`, `ctrl+/`...) do not reach yugao, or arrive as another key, in some terminals. If one does not work, use `ctrl+<letter>` or `f1` to `f12`.

## Look and colours

The parts of a screen (the dashboard's table and preview, the lists, the diff and the file tree, the input box, the pickers) are drawn in panels with rounded frames. A panel's ground is a little lighter than the terminal's, and its title sits on the frame's top edge. The frame of the part the keys act on is in the accent colour (purple); the other frames are subdued. The tabs at the top are pills, the one on show on the accent's ground. The line of keys at the bottom shows the keys bright and what they do dim. On the comments' tab and a thread there is no outer panel: each comment is in a rounded frame whose colour follows its writer.

- The colours come from one table (one for a dark background, one for a light one). Which one is used is set with `ui.theme`, as for Markdown (`auto` follows the terminal's background; `dark` and `light` fix it).

| Use | Dark | Light |
|---|---|---|
| Panel ground | `#1D1B25` | `#F4F2F9` |
| Text | `#E4E0EA` | `#2A2733` |
| Dim text, panel titles | `#8D88A0` | `#6E6880` |
| Frame the keys are not on | `#3D3852` | `#C8C1DC` |
| Accent (frame the keys are on, tab on show) | `#A48FFF` | `#6A4FD6` |
| Bar `▌` of the selected item, something new | `#F48FC9` | `#AA3475` |
| Ground of the selected item | `#2B2741` | `#E4DEF7` |
| Ground of every second item of a list (not the selected one; none with `NO_COLOR`) | `#282535` | `#EAE6F2` |
| Added lines, what you wrote (drafts too) | `#7BD8A5` | `#1A7142` |
| Deleted lines, errors | `#FF8C98` | `#B23343` |
| Warnings, your turn | `#F5C26B` | `#8A5800` |
| Hunk headings | `#7FB4FF` | `#2961B7` |
| What other people wrote (the pull request's author too) | `#C79BFF` | `#7C47BB` |
| What an agent wrote, its proposals | `#6FD3E0` | `#126C78` |
| The ground of a line the agent points at | `#3A2A4A` | `#EBDDF7` |
| The ground of the comment picked on the screen to send | `#1F2F4F` | `#DCE8FA` |
| Ground of an added line (the diff's tab and the screens named below, with 24-bit colour; the 8 below too) | `#1A3328` | `#D9F0E1` |
| Ground of a deleted line | `#40222C` | `#FADFE2` |
| Ground of the words changed in an added line (the diff's tab only) | `#2C6A4A` | `#9FDBB6` |
| Ground of the words changed in a deleted line (the diff's tab only) | `#7A3347` | `#F0AAB4` |
| Code: keywords | `#C4A7FF` | `#6A3FC0` |
| Code: strings | `#E6C08A` | `#7A4A00` |
| Code: numbers | `#F0A8C8` | `#9A2A68` |
| Code: comments | `#A29DB5` | `#5F5972` |
| Code: names of functions and types | `#8FBCFF` | `#1F55A8` |

- The colour of a mark, a count or a name goes by what it means, not by the glyph (#363). It stays on the selected row.
  - Pink: something new (`●` a new reply, unread, the agent's answer)
  - Yellow: your turn (`!` awaiting you, unresolved, your turn); the `⚠` of a warning is yellow too
  - Green: what you wrote (your name, the mark `✎` and the frame of your drafts)
  - Cyan: what an agent wrote (the mark `◆` and the frame of a proposal, "a plan to accept")
  - Purple: what other people wrote (names and frames)
  - No colour: what asks nothing of you now (`…` awaiting, `✓` resolved, `◉` watched, a count of 0), and the `●` in the diff's file tree
- The colours of the code in the diff's tab (#432): on a terminal with 24-bit colour, added and deleted lines have a ground of their own over the whole width, and the code's keywords, strings, numbers, comments and names of functions and types are coloured. A name is coloured when the language's grammar alone tells what it is (in Go, the names of functions and built-in types such as `int`); the names of your own types and constants stay in the text's colour in some languages.
  - An added or deleted line is told by its `+` or `-` and the colour of its number too. The ground of a selected range comes first, then that of a line the agent points at, then that of an added or deleted line. On these terminals the light table has slightly darker letters for added (`#17683C`) and deleted lines (`#A92C3C`).
  - The diff is shown first and the code is coloured once the file is read (no letter moves). Files of common languages (Go, JavaScript, TypeScript, Python and so on) are coloured. Markdown, a file over 512 KiB (told apart by its hunks alone), one with a line over 2,000 bytes, and one that cannot be told apart within a second have no colours of code, or only some. Every line of the diff is shown.
  - The same colours are used on the response screen (the lines a comment was made on, the fix's diff), for the lines of a thread on its own screen and on the agent tab, on the diff's tab for the lines an outdated thread was made on and those outside the diff, and in the diff of a push on the screen of what to send. There the code is told apart from the part shown alone, so a comment or a string that began above it may have other colours than on the diff's tab. The diff at the right of the dashboard has none.
  - With fewer colours (256, for example) or `NO_COLOR`, neither the grounds nor the code's colours are shown; added and deleted lines are told by the colour of their text (by `+` and `-` with `NO_COLOR`), and the words changed inside a line are underlined.
  - The words changed inside a line are in the text's colour on a stronger ground (the colours of code are not used on it). Unlike the colours of code, every file has them.
- When the environment variable `NO_COLOR` is set and not empty, no colour is shown (https://no-color.org). What a colour alone told apart is shown another way: the tab and the section on show are reversed, the frame the keys are on is bold, a bot's comment frame is dim, and Markdown headings have their `#`. The grounds of a line the agent points at and of the comment picked on the screen to send are not shown. Frames, titles, the bar `▌` and the marks stay.
- A part too narrow (under 24 columns) or too low (under 4 lines) is drawn without a frame.

## Frame and mark glyphs (ambiguous width)

Many of the frames, rules and marks (`╭─╮`, `│`, `●`, `◆`, `→`, `…` and so on) are characters whose width Unicode leaves open (East Asian Width Ambiguous). Terminals and multiplexers set up for East Asian text may draw them two cells wide, which pushes the frames and rules out of line, so on such a terminal the TUI draws with an ASCII set instead (`.-.`, `|`, `*`, `@`, `>`, `...` and so on).

- At start, the TUI writes one glyph of ambiguous width and asks the terminal for the cursor position; if the cursor moved two cells, the ASCII set is used. A terminal that does not answer, or does not answer within 2 seconds, keeps the usual glyphs. The screen drawn before the answer is drawn again after it.
- The environment variable `YUGAO_AMBIGUOUS_WIDTH` decides it instead: `1` for the usual glyphs, `2` for the ASCII set. With either, the terminal is not asked.
- Only what yugao draws itself goes ASCII (frames, rules, marks, the lines between the two sides of a diff side by side, the `...` where text is cut, the glyphs in yugao's own texts). What you review — the code in a diff, comment bodies, PR titles and descriptions, file names — is shown as it is, glyphs included (so a diff that turns `…` into `...` does not look the same on both sides). Its ambiguous-width characters are then counted two cells wide when lines are padded, cut and wrapped, so the frames stay in line.

## Markdown file preview

While looking at a Markdown file on the diff screen, `p` switches to a rendered preview of the whole file on the head side. `p` again goes back to the diff (to the lines of the block under the cursor).

- The cursor moves by Markdown block (paragraph, heading, code block, table, quote, horizontal rule; top-level lists by item).
- Marks on the left: `┃+` a block with added lines, `┃~` a block with changed lines (deleted and added lines next to each other), `┃ ` a block that overlaps only the context lines of the diff. Places where lines were only deleted show "n lines removed (see them in the diff: p)" between blocks.
- `c` adds a head-side (RIGHT) comment to the lines of the block that overlap a hunk of the (whole) diff. If two or more hunks overlap, it goes to the hunk with more added lines. The top of the input box says, for example, "on lines 41-42 of docs/design.md (RIGHT)". Blocks without a mark cannot take line comments (use `C` for a comment on the whole change).
- Threads added in the preview appear on the same lines on the diff screen, and threads added on the diff screen appear under their block in the preview. Base-side (LEFT) threads appear under "n lines removed", and outdated threads are gathered at the top.
- Files over 1 MiB and files with more than 5,000 blocks are not previewed. The file is read directly from git (`git cat-file`), without filters or text conversion.

## What to send (`S`)

`S` on any tab or screen of a change shows everything there is to send to GitHub in one list. `space` puts a row in or takes it out, and one `y` approves and sends all that is in. `esc` goes back to where you were. `P` (open the pull request) and `E` (title and body) on the overview start on their row of this list.

- **Only what you have seen is sent**: what an agent wrote, the push, and the pull request's title and body are not sent until their contents were shown to the end and you pressed `space`. `n` goes to the next one not read, and `enter` opens the contents. When the contents change, the row is out until you look again. Right after you upgrade from a version that did not record what you had seen, drafts and accepted proposals you already have are "not read" once: read them and press `space`, and from then on it is as usual.
- **Before the pull request**: the rows of the push and of the pull request always go together. `D` makes it a draft or not, `l` puts the Asana link in or out, and `a` adds a reviewer. A reviewer an agent recommends starts out for a draft and in for one that is not; switching with `D` changes only the rows you have not touched. The reviewers of the settings start out. While the pull request's row is out, the requests are not sent and not counted. With unresolved threads about the title and body, the row says how many and starts out.
- **Another person's pull request**: a row for the review (its kind and body), then rows for the line comments, the replies and the threads to resolve. `v` changes the kind of the review (comment → approve → request changes). Taking the review's row out takes its line comments out too. While the kind is still the agent's proposal, the screen says so, and it is not sent until you have seen the proposal. With `p` it is stacked on your pending review on GitHub, and the kind is chosen there. A row an agent suggests withdrawing has `⚠` and the reason and starts out; `w` withdraws all of them.
- **A merge is not in it**: it cannot be taken back, so it is done one pull request at a time on the screen of `M`. `M` opens also while the merge is not possible yet, and lists what is missing (`ctrl+r` reads it again).
- **The row of the stack** (before the pull request is made, when the one right below is an open pull request of your own): once yours is made, it is put in a GitHub stack with those below. `add to the stack of #364 (3 in all)` (that one is the top of a stack) starts in. `make a stack with #364 (2 in all)` (a new stack), and adding to a stack only a lower pull request is in, start out. `space` puts it in or out; `+` does not put it in. Out, the pull request is made and only joined by its base. When the one below is in the middle of a stack, GitHub does not tell, or your commits are not on its head, the row cannot be picked and says why; the pull request can still be made. When what it would be added to changed on reading again, the pick goes back to how it starts.
- **An agent's proposal**: an agent can propose what becomes of the row `stack`: add, make a new one, or none ([mcp.md](mcp.md#proposing-what-to-stack-on)). The proposal is how the row starts, marked `◆` and "the agent's proposal". You decide, with `space` and `y`. What you chose at an approval before comes first. A proposal that does not fit how things are now is not used, and "the agent's proposal is not used: …" says why. When it changes while the screen is open, the list is read again and a `y` right after sends nothing; a row you put in or out yourself stays so.
- **Only the stack is left**: when the pull request was made but GitHub refused the stack, only the row `stack` stays. `y` asks again for the very thing you approved (the pull request is not made again). `x` gives it up, and the pull request stays joined by its base. When the review request is not sent yet either, `⚠` names whom it asks, and giving up drops it too. Meanwhile replies and pushes can be approved, and do not throw it away. A merge, or bringing the base in line (`b`), waits until you did one of the two.
- A change with layers under it that have no pull request yet is approved on [the screen that opens them together](#opening-stacked-prs-together-from-the-bottom).

## Confirmation screen (opening a PR)

This is the screen of [stacked pull requests opened together](#opening-stacked-prs-together-from-the-bottom) (for one change alone, `P` opens [what to send](#what-to-send-s) above). It asks GitHub, then shows everything that approval will send.

```
 open a pull request ─ octo/hello
 GitHub     made as @you
 push to    https://github.com/octo/hello.git  no branch on the remote → made new
 base       main @ 1a2b3c4 (origin/main)
            ⚠ the local main is behind origin/main by 2 commits
 head       feat/x @ 5d6e7f8
 kind       [ ] draft (not by default)                  (D toggles)
 title      Change lines 3 and 4 of a.go
 Asana      [x] https://app.asana.com/0/0/1203455468597469   (t to leave out)
            from .worktrees/feat-x/.asana.json
── ask to review (2) ─ r to choose ─ a to add ──
  [✓] octocat                ◆ agent's
  [✓] octo/core              ◆ agent's        team
  [ ] hubot                  settings
      ghost                  ◆ agent's               not on GitHub
── commits to push (3) ────────────
   5d6e7f8  three and four
   0c1d2e3  handle the empty title  ◆ after plan v1 (th_9F2A)
 ⚠ 9a8b7c6  after the request  ← after the last request (unreviewed)
── what runs on push (check before you approve) ──
   hook    .git/hooks/pre-push  (sha256:3f2a…, 412 バイト)
           ⚠ in the repository · runs a command
   setting core.sshcommand = ssh -i ~/.ssh/work
           (global ~/.gitconfig)
   usual settings (every repository's, and includes of other files)
   setting remote.origin.url = https://github.com/octo/hello.git  (local .git/config)
   setting remote.origin.fetch = +refs/heads/*:refs/remotes/origin/*  (local .git/config)
   setting includeif.gitdir:~/work/.path = ~/.gitconfig-work  (global ~/.gitconfig)
── note ───────────────────────────
   1 thread on the title or body is not resolved (c opens it)
   3 local threads (with their talks with the agent) are not put on the PR · 1 unresolved
   1 commit is not reviewed
── body (whole) - drawn (m for the raw text) ──
   …
── what is sent ───────────────────
   push 3 commits · a pull request · 2 review requests
```

- `◆ after plan v1 (th_9F2A)` on a commit marks a fix commit linked after an accepted plan (its version and thread). After two or more plans it counts them (`and 1 more`), and without the room the thread's id is left out. It is only shown: it is not part of the approval's fingerprint.
- "what is sent" is the operations this approval sends. It follows the choices of `D` and `r`, and says `no push` when GitHub already has the same head. When the whole does not fit on the screen, it is kept at the foot as `sends: …`, so that it stays in sight while you scroll (on a terminal under 12 lines high it is only the last section).

In the request for reviews, `◆ agent's` is proposed by the agent, `team` a team, `settings` from the settings, and `not on GitHub` a name GitHub does not know. In the commits, ⚠ marks a commit after the last request, not reviewed. The size of a hook (`412 バイト`) is written the same in both languages, as it is part of the approval's fingerprint.

| Key | What it does |
|---|---|
| `y` | Approve and send right away (or add, when adding to a pending review) |
| `p` | Switch the way to send (right away / add to your pending review on GitHub; only for this approval) |
| `e` | Edit the title and body (the first line is the title; after a blank line, the body. `ctrl+e` opens the editor) |
| `c` | Open [the title and body's screen](#talking-on-the-lines-of-the-title-and-body-c). The choices of draft, reviewers and Asana stay. Not inside the reviewers section |
| `D` | Make it a draft PR or not |
| `t` | Include / remove the Asana task URL in the body (only when there is an `Asana` row) |
| `r` | Enter / leave the reviewers section. Inside it, move with `j`/`k` and include / exclude with `space`. `r` or `esc` leaves the section (`esc` inside the section does not close the screen) |
| `a` | Type a person (`octocat`) or a team (`octo/core`) to ask for review and press `enter` to add. yugao asks GitHub about the name (read only, at most once a second); if it can be asked, it is added as a selected line. If the form is wrong, it is not found, or it is you, the reason is shown under the input |
| `d` | Diff of the unreviewed commits / back to the body |
| `m` | Rendered / raw body (what you approve is the raw body; the rendered one too shows HTML comments and long URLs in full) |
| `j`/`k`, `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b` | Scroll |
| `esc` | Cancel (nothing is queued) |

- "What runs on push" is the hooks that run on push and the git settings that run commands or change where things are sent. Items marked `⚠ in the repository` can be rewritten by an agent inside a sandbox, so check their content before approving ([github.md](github.md#protecting-against-an-agent-inside-a-sandbox)). Hooks and settings that name a command (`core.sshCommand`, `credential.*.helper` and so on) are marked `· runs a command`. Values every repository has (the push remote's `url` when it is the same as the push target above, the default `fetch`) and `include.*` and `includeIf.*` outside the repository are shown last and dimmed as "usual settings", without marks. This affects only how they are shown: the list contains everything, and everything goes into the approval's fingerprint.
- The `Asana` row: if the top of the worktree that has the head branch checked out contains asagao's `.asana.json` (`{"task": "<task gid>"}`), yugao builds `https://app.asana.com/0/0/<gid>` from the gid and shows the body with an `Asana: <URL>` line (`Asana のタスク: <URL>` when approved in Japanese) added at the end (included by default). The change's description itself is not rewritten. If the description already contains the same task's URL, it is not added. Because agents can also write `.asana.json`, symbolic links, files that are not regular files, files over 64 KiB, files of the wrong shape, and gids that are not numbers are not used; only the reason is shown (you can still approve). If you remove it with `t` and approve again, it stays removed. Even if `.asana.json` changes after approval, the URL sent is the approved one.
- The "ask to review" section: the people and teams asked on GitHub to review after the PR is created. They come from the agent's proposals (`◆ agent's`, set with `propose_reviewers` / `yugao review reviewers`; selected from the start), `[review] reviewers` in the settings (`settings`; not selected at first), and names added with `a` (selected). Names that are not on GitHub or cannot be asked are grey, show the reason, and cannot be selected. You yourself are not shown. Only teams of the organization that owns the repository are shown.
- Only selected lines go into the approval. If none are selected, no review is requested and only the push and PR creation are sent. The selection lives only on the screen; the agent's proposals are not rewritten. A proposal disappears once a request for that name has been sent.
- If GitHub refuses the review request, the PR stays created and only the request becomes `✗ failed` ("the pull request was published; the review request could not be sent: …"). Approving again with `P` opens the screen with the previous approval's selection carried over (names asked in the previous approval are selected as `last approval`, and agent proposals you excluded then are shown unselected).
- While a thread on the title or body is not resolved, the note counts them and `y` asks once, "Send anyway? (y/N)". `N` or `esc` sends nothing and stays on the screen. Once they are resolved (`X`, or accepting a rewrite) it does not ask. The count is not part of the approval's fingerprint.
- Back from the screen of `c`, the content is read again. `y`, `e` and `c` are not taken while it is read. What you approve is the title and body shown after that.
- If the title, body, head or anything else changed after the screen was opened, it does not approve; it says "what the screen shows changed after it opened" and shows the screen again with the new content.
- Approved operations are queued locally; whatever could not be sent is sent the next time you open the TUI and on `ctrl+r`.
- How things are sent, and reconciling when it is unclear whether something was sent, are in [github.md](github.md).

### Opening stacked PRs together from the bottom

When there are changes of your own under the one you press `P` on (the changes of the local branches it is based on) with no PR yet, the screen opens them together, from the bottom (10 at most; the layers above are not opened).

```
 Open the PR ─ octo/hello · 2 from the bottom   feat/x below has no PR yet, and goes first
 ─ in this order ─ j/k to look at one ─       │ ① feat/x                                1/2
   ② feat/y  goes now  not seen yet           │ GitHub   made as @you
 ▌ ① feat/x  goes now  ✓ seen                 │ base     feat/w @ 1a2b3c4 (#364)
     feat/w  PR #364 (there already)          │ head     feat/x @ 5d6e7f8
     main                                     │ …
 ─ how they are joined ─ s toggles ─          │
 [✓] make them a GitHub stack (3 with #364)   │
```

- `j`/`k` picks a layer, and the right side shows what it sends. `D`, `t`, `r`, `a`, `e`, `d` and `m` work on that layer only. `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b` scroll the right side. Narrower than 100 cells, it goes below.
- **Nothing is approved until every layer was looked at.** A layer counts as seen once what it sends is on the screen (in a small terminal not even the lowest is when the screen opens). With one not seen, `y` goes to it and shows it. When a layer changed and is shown again, it is no longer seen.
- `s` chooses whether they become a GitHub stack (on at first). On the top of a GitHub stack they are added to it; on a PR of your own that is in none, a new one is made with that PR. On another person's PR, in the middle of a stack, or on a PR that cannot be checked, there is no stack, and the screen says why. Without it, the PRs are only joined by their bases. When an agent proposed no stack on the top change, it is off at first and says "the agent proposes no stack" (`s` puts it on).
- When a layer has to be stacked again because the lower one changed, nothing is opened, and [stacking again](#stacking-again-b) is suggested.
- If one fails, it stops there. The PRs already opened stay, and `r` (or approving again with `P`) goes on from there. When only making the stack is refused, the PRs stay too: `r` asks again, and `x` drops it and leaves them joined by their bases. When a PR already opened was closed or merged meanwhile, nothing is put on it and the rest is held. When only one layer is left, it is approved again on [what to send](#what-to-send-s), whose row `stack` keeps the choice.
- `c` (the title and body's screen) is only for the change that is open (the top layer).
- They cannot be in a group's approval: approve them on this screen or in `yugao web`.

### Reviewer settings

People and teams you always ask can be written in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`, outside the repository); they then appear as candidates on [what to send](#what-to-send-s) (not selected at first).

```toml
[review]
reviewers = ["octocat", "octo/core"]
```

- Users are login names (a leading `@` is allowed); teams are `<organization>/<team>`. Up to 50. Names of the wrong form, or 51 or more, are a loading error.
- The setting applies to all repositories. Only teams of the organization that owns the repository become candidates (teams of other organizations are not shown).
- The names are checked with GitHub every time the screen opens (read only).

### Send mode setting

How replies go at first can be written in the same settings.

```toml
[review]
send = "pending"   # "submit" (default, send right away) or "pending" (add to your pending review on GitHub)
```

- Values other than `"submit"` and `"pending"` are a loading error.
- `p` on the screen switches it for that approval only (it is written neither to the settings nor to the DB).
- This value appears in the agent's `get_review` as `pr.send_mode` (the agent cannot choose the way to send).

### Sending progress (overview)

After approval, the overview shows the sending progress.

```
── open a pull request ────────────
 push ✓ → create the pull request ✓ #13 https://github.com/octo/hello/pull/13 → review request (octocat, octo/core) ✓
   what you approved and GitHub's answers are recorded · yugao approval show prints them
```

Once every operation of the approval to open the PR is done, a line says how to read the record. The GitHub section has a `local` line (how many local threads, which are not on the PR, are unresolved and resolved). While there is no GitHub thread yet and nothing else was sent, "what happens next" is at the bottom of the overview (where the dashboard has it, where comments show once they come, how to send the replies).

`⏸ held` (held; for example, the content changed after approval) and `✗ failed` (failed; GitHub refused, or it could not be sent in 5 tries) come with a reason. Approve the current content again with `P`, or discard it with `x`.

## After opening a PR (responding to reviews)

A change with an opened PR shows the PR's state and threads pulled in from GitHub (when it pulls in, and the limits, are in [github.md](github.md#pulling-in-reading-github)).

### List

```
▌ ● your turn     Anchor map for moved lines
▌                  feat/anchor-map → main · PR #12  changes requested  open 3  send 2  CI ✗ · 3m ago
  ◆ agent         Strip control characters
                   fix/termsafe → main · PR #15  review required  open 0  CI ✓ · handed 12m ago
  ✗ PR closed     Old feature
                   feat/old → main · PR #10 · 3d ago
```

- A change takes 2 lines: the turn's mark and the title (the branch when there is no title), then dim, the branch, the counts and when. The change under the cursor has a bar `▌` on the left and a grey ground on both lines. On a terminal too low (not room for 4 rows of 2 lines) a change takes 1 line.
- The verdict is `changes requested`, `approved` or `review required`. `open` is the number of GitHub threads waiting for the agent, `send` is the number of reply drafts put in "send", and `CI` is `✓` success, `✗` failure, `…` running. `✓ merged` means merged.
- When yugao cannot tell which PR a change belongs to, it shows `cannot tell which PR (B)`.
- When a background pull-in (including the agent's `sync_reviews`) brings in new comments from others, the top of the screen shows "PR #12 has 2 new comments".

### Connecting a PR that is on GitHub (`B`) and starting from a PR (`N`)

Connecting tells yugao that this is the PR of the open change. Once connected, the PR's comments and CI show here, and you reply and merge from here. Nothing is sent to GitHub.

PRs created outside yugao (in the browser or with `gh pr create`) can be handled too. Nothing is written to GitHub.

**Connected automatically**: in a registered repository, the TUI connects an open change and its PR by itself (the design is `openspec/changes/archive/2026-12-26-send-all/design-link.md`). It checks when you open the change, on `ctrl+r`, on `P`, when the dashboard reads your PRs, and when an agent's proposal to connect one is found; except for `ctrl+r` and `P`, at most once every 5 minutes for one change.

- It connects only when all of these hold: an open PR of the registered repository, not from a fork, up to 1,000 commits, made by you, with the change's head and base, whose head commit is the one here; no other open PR of that head; no other change connected to it or with a proposal of it; nothing still being sent; and not a PR you took off before.
- It then says "✓ connected to PR #42 "title" · same branch and commit · B if that is wrong" and pulls it in at once. As before, only `y` on what to send and the like sends anything to GitHub.
- When one does not hold it does not connect, and says why, as in "⚠ PR #42 was found but not connected: the base differs (B to see it)". Meanwhile `P` does not open a second PR ("there is a PR #42 of this head already (B)").
- Nothing is connected automatically from MCP, the CLI or `yugao web`.

**`B`** on the overview:

- When the PR was connected automatically: it shows the PR, when it was connected and why. If it is not the one, `u` takes it off: the change goes back to before its PR, and the PR on GitHub does not change. If there are drafts or proposals made for that PR, it says which and how many and asks before discarding them. The local threads and the conversation with the agent stay. A PR taken off is not connected automatically again. It cannot be taken off after something was sent to GitHub, or while something is still being sent.
- When no PR is connected: it lists the open PRs of the head and says why none was connected automatically. `j`/`k` choose, and `y` connects the one chosen and pulls it in. `o` opens it on GitHub, and `b` opens the screen that changes the change's base. A PR that only differs in its commit, or that you took off before, can be connected by choosing it here. A PR of another base or connected to another change cannot. PRs from forks are not listed. If there is none, it says so.
- When a change with an opened PR says "cannot tell which PR this change belongs to; connect it again with B" (one opened by the stage-1 version, for example): choose it again on the same screen. It is not pulled in until then, and is not connected automatically.

**`N`** in the list: lists open PRs (the newest 50) that you created from branches of this repository, whose branch is in your local repository, and that are not connected yet (if there is only one, it asks y/N). Choosing one starts a change with the PR's title, connects it, and pulls it in. No detour of asking the agent to `start_review` is needed. `enter` on a line of "My PRs (not in yugao yet)" on the dashboard starts one too (reading again by head and base, so it can also start older PRs in repositories with many open PRs).

### An agent's proposal to connect a PR (`B`)

When an agent is given the number of your own PR opened outside yugao with `start_review`, it makes a proposal to connect it ([mcp.md](mcp.md#your-own-pr-proposal-to-connect)). When the TUI finds one it checks [the conditions above](#connecting-a-pr-that-is-on-github-b-and-starting-from-a-pr-n) and connects it without asking when they all hold. When they do not, you check it with `B` as follows.

- The overview shows "proposal to take in: PR #42 (fix-cache → main · agent:mcp:claude-code · 12/15 10:02)  B to check it". While there is a proposal, `P` does not open a PR ([what to send](#what-to-send-s), which `P` and `S` open, says to approve it with B; a proposal asked for together with other PRs is a row there).
- `B` opens the screen to check it (`link_pr`). It reads the PR again from GitHub when it opens and shows the repository, the PR's number and title, the branches, the head (GitHub's now), the author, and who proposed it when. If the head was pushed after the proposal, it says so ("! pushed after the proposal (proposed at abc1234)"). Nothing is sent to GitHub.
- `y` connects it (signs the connection) and pulls it in at once. If the PR changed after the screen opened (a push of the head, another author or token owner), it is not connected and you are asked to open it again with `B`. `d` discards the proposal (the change stays open). `esc` goes back.
- When it does not open (the PR closed, a fork, the author is not you, the PR is not the proposed one, no local branch, connected to another change, this repository is not the registered GitHub name), the reasons are listed and you are asked whether to discard the proposal with `d` or go back with `esc`.
- The proposal can also be approved in `yugao web` ([web.md](web.md)).

### Overview

```
 ─ GitHub ─ pulled in 2m ago ──────────────────────────────────────────────
   state    open · changes requested (○ github:octocat)  · approved (○ github:hubot)
   CI       ✗ failed 2: test (ubuntu-latest) ✗, lint ✗
   head     GitHub 9f8e7d6 · here c4d5e6f (2 commits ahead, not pushed)
   local    unresolved 1 (not on the pull request) · resolved 2
 ─ GitHub threads (open 1 / send 2 / addressed 1 / held 2 / resolved 4) ─────────
▌○ map.go:42       octocat  The end of the range is not…   ◆ reply draft ✓send · fixes 1   new
   ○ conversation  octocat  (changes requested) As a whole…  open                         new
 ─ local threads (unresolved 1) ──────────────────────────────────────────────
```

- The overview's tab shows a GitHub section on its right, and under it, the whole width, the threads split into GitHub and local ([Review screen tabs](#review-screen-tabs)).
- The "head" row shows whether the local and GitHub heads are the same, local is ahead (not pushed), GitHub is ahead, or they have diverged. When commits exist only on GitHub, neither replies nor the merge can be sent, and it suggests `F` (fast-forward). When they have diverged or the working tree is dirty, it suggests commands to type yourself (such as `git pull --rebase`).
- The "CI" row shows how many checks passed (`✓ passed 2`) and how many failed, with their names (among the 100 checks read from GitHub at most). When a request for changes was withdrawn on GitHub, the line under the "state" row says whose.
- The "sent" row shows the operations last sent (`push ✓ → reply 1/2 ✓ → …`) and when.
- The "merge" row shows whether the PR can be merged, or why not, from the local copy. The rules are those of the `M` screen (which reads GitHub again when it opens). Once the PR is approved and can be merged, the keys at the bottom begin with `M check and merge`.
- Once you have sent an answer, a "this pull request so far" part appears: `round 1    2 comments → talk with the agent 4 → fixes 7d13b90 · 2 replies   ✓ sent 25m ago`. The repository's people who approved are on its last line (an outside person's approval does not count). The right of the title shows the round you are in and how many new replies there are, or `✓ approved · can be merged`.
- A thread resolved on GitHub shows who resolved it.
- Comments on the whole PR and review bodies are gathered into one "conversation" (`conversation`) thread. Line comments are answered with a reply to their thread; the conversation is answered with a comment on the PR.
- The right of a thread also shows its plan (`◆ plan` waiting to be accepted, `✓ plan` accepted) and `… agent working` (it is in a request the agent took) or `… awaiting the agent` (your question is not answered yet). When there is no room, the plan shows its mark (`◆`, `✓`) only, and then the agent's words `…` only. `new` stays however narrow the row is.
- "New" (`new`) marks threads with comments from others you have not opened yet (newly arrived or edited). It disappears when you open the response screen (so does `●` on the comments' tab).
- Threads from bots, outside people, and approvals with no body start as "don't hand over". `n` cycles auto → don't hand over → hand over. A thread set to "don't hand over" goes back to auto when a new comment from others arrives (not with the setting `[agent] auto_request = "reply"`: it would then be handed over with nobody checking).
- Handing over with `s` shows one line at the top of the screen to paste to the agent (`c` copies it). Paste it to an agent in a new session ([agents.md](agents.md#after-opening-a-pr-responding-to-reviews)).

### Handing the pull request to your own command (`O`)

`O` on the overview runs your own command, written in the settings, with that change's pull request: for example, to open a page of your own that explains the PR. With no setting `O` does nothing, and is in neither the key hints nor the `?` list.

```toml
# $XDG_CONFIG_HOME/yugao/config.toml
[open]
command = ["my-explain", "open", "{target}"]   # {target} is owner/name#number (for example acme/api#52)
```

- **How to write it**: an array of strings; the first is the program, the rest its arguments. The first is a name looked up in `PATH` or an absolute path (a relative path such as `./tool` and `~` cannot be used). `{target}` is written at least once after the first, and may be a part of an argument (`"--pr={target}"`). `{target}` is the only mark: any other `{` or `}` is a mistake. At most 16 items of at most 1024 bytes each, with no line breaks or control characters. The settings are read at startup, so reopen yugao after changing them.
- **What is handed over**: `{target}` holds only the registration's `owner/name` and the pull request's number (what `y` copies: one word that does not begin with `-` and has no spaces or symbols). The pull request's title, body, branch name and URL, and the GitHub token yugao borrowed, are not handed over. The environment is the one yugao was started with (a `GH_TOKEN` you set yourself stays).
- **No shell.** The arguments are passed one by one as written, and replacing the mark does not change their number. For pipes or `$VAR`, write a script and name it.
- **No terminal.** It runs behind the screen, with empty standard input and output. The screen does not stop meanwhile and the other keys work. Tools that use the screen (a pager, an editor) cannot be run.
- **It runs in your home folder** (`HOME`; `PWD` is the home folder too), not in the repository yugao was opened in. When `HOME` is not an absolute path it is not run.
- **When it runs**: only on the overview (tab `1`) of a change with a pull request (yours or someone else's; closed and merged ones too). It runs on the agent's turn as well. A change with no pull request yet says "no pull request yet". Nothing is written to the store or to GitHub.
- **The result**: while it runs, the line below says `running my-explain… (acme/api#52)`. When it ends with 0, that line is just taken away. When it ends with anything else, the first non-blank line of its standard error is shown (colors and control characters removed, at most 200 characters): `my-explain failed (exit 2, acme/api#52): page is stale`. When it is not found: "my-explain was not found (check PATH)". The result is shown on the line below even after you moved to another screen or the dashboard.
- **After 60 seconds yugao stops waiting, without stopping the command** ("my-explain is still running; no longer waiting for it"). The command goes on, and `O` can be pressed again. `O` while it is waited for says "still running: my-explain" and runs no second one. Quitting yugao does not stop it either. **A command left running is yours to stop.** A command that writes to its standard error after yugao has quit may be stopped by the failed write.
- **When the setting is not used**: when others can write `config.toml`, the links to it cannot be followed, it is inside a registered repository, one of its worktrees or the repository yugao was opened in (where a link leads counts too), or it is written wrongly, nothing is run. Why is said in the note at startup and on the line below when `O` is pressed (`[open] command is not used: …`). A mistake in how it is written does not stop yugao.
- **Do not keep the command itself where an agent can write.** The command runs with your permissions, outside any sandbox. A file or script found through `PATH` that is inside a repository an agent works in can be rewritten.
- MCP and the CLI have no way to run this command, nor to read or change the setting. Opening the overview with `yugao tui open` does not run it.

### Aligning the base (`b`)

When a sync of the TUI finds that GitHub changed a PR's base, **yugao aligns its record without asking** and says so in one line. It checks what the screen of `b` below checks (GitHub read again, the signature of the link to the PR, the registered repository). Nothing is sent to GitHub, and your branches and files are not touched (for the PR's own branch, see [Following Update branch by itself](#following-update-branch-by-itself)).

- When the new base is not here, it is fetched from GitHub (only the remote-tracking ref moves). It is not fetched when the repository has settings of its own for git's connection or hooks: run `git fetch` and read again with `ctrl+r`, or align it with `b`.
- **With an approval that is not sent yet, it is not aligned.** Aligning would discard that approval, so yugao says why and leaves it to the screen of `b`.
- It does not start while a screen to confirm is open or something is being sent. It aligns once that is closed.
- What was aligned stays on the overview under "Aligned by yugao" (the newest 3 at first; for the rest, choose the last line with `j` and press `enter`). The first screen to merge opened after it warns that where the PR goes has changed.
- The agent's sync (`sync_reviews`), the CLI and `yugao web` never align it by themselves.

When it could not be aligned that way, align it by hand as follows.

When the PR's base changes on GitHub (GitHub moved it after the PR under it was merged, or someone edited it), the list says `⚠ base changed` and the overview `⚠ base changed to …`, and the screens to send replies, review, rewrite the title and body, and merge do not open. `b` on the overview (on the dashboard, `b` on that row) takes GitHub's base as the one yugao records. The same goes for another person's PR.

- **The confirmation screen**: it opens after reading GitHub again. It shows what changed (the base before and after, the PR's head) and what aligning does (the diff's size before and after, the comments whose position goes out of date, the approvals thrown away). Side by side from a width of 100, stacked when narrower.
- `y` approves: the base and the start of the diff are rewritten, the connection to the PR is signed again, and the change is synced right away. **Nothing is sent to GitHub.** Operations approved before the base changed and not yet sent are discarded (approve them again on their own screens).
- The head's line is there when the head here and GitHub's differ (it tells apart commits here that are not pushed, GitHub being ahead, and the two having gone apart). When they went apart (the branch was restacked on GitHub), the frame "The local branch" shows the commands that put it on GitHub's head (`git fetch`, which gets the new base too, and `git rebase --onto`). yugao does not run them: copy them with `c` and run them in your own terminal, or ask an agent in a line with `@`. When what was last pushed cannot be told (already fetched, or a bare repository without remote-tracking refs), no commands are shown, and the frame says why.
- `d` goes to the diff's tab and `@` to the screen of asking an agent (both close the screen without aligning).
- It does not open when: offline; yugao cannot tell which PR the change belongs to; the repository is not registered (register it with `a`, then press `b` again); it is not the registered one; the PR is closed; the new base's branch is not here (`git fetch` first); an operation is being sent, held or failed (finish it first); the base did not change.
- If GitHub's base or head changed again after the screen opened, `y` aligns nothing and says so. Open it again with `b`.
- The browser ([web.md](web.md)) can approve it too (with the passkey check). The commands are shown in the TUI only. Agents (CLI, MCP) cannot align.
- To start again without aligning, close the change with `X` as before.

### Changing the base (`b`)

On a change of your own before its PR, `b` on the overview or the diff (on the dashboard, on its row) opens the screen to change the base (when a layer is to be stacked again, that screen opens first). You can pick the branches whose head is in the middle of the head's history (up to 5, nearest first), the base now and the default branch. `j`/`k` pick, `y` changes it, `esc` cancels.

- Nothing is sent to GitHub, nor written to git. Where the diff begins and the threads' places are read again on the new base. A thread on a line not in the new diff becomes outdated, and changing the base back does not put it back.
- A base marked "not pushed" is a branch rewritten here and not pushed yet. Until the push, the diff begins at an earlier commit.
- It is refused while an approved operation (opening the PR) is not finished. A confirmation screen opened on the base before does not approve: open it again.
- An agent can change it too, with `set_base` (`yugao review base --set` in the CLI).

### Stacking again (`b`)

In a stack of PRs (the upper one's base is the lower one's head branch), when the lower layer changes (commits added, rewritten, or gone into the trunk squashed), the upper layer says `⚠ #n below changed` and what to do next says `b stacks it again`. `b` on the overview or the diff of a layer of your own (on the dashboard, on its row) opens the screen of stacking again. **It only reads: yugao runs no rebase and no push.**

- It shows: why, the lower layer that changed (its head before → now), the commits that came into it (up to 20), the files that may conflict (those both the lower layer's new commits and the layers to stack again change; by name only), the layers to stack again (the lowest of your own that is to be, and your own layers over it; another person's layer is never one), and the commands (`git fetch`, a `git rebase --onto <onto> <the lower head before> <branch>` for each layer, `git push --force-with-lease=refs/heads/<branch>:<oid> <remote> refs/heads/<branch>:refs/heads/<branch>`). Side by side from 100 columns, one under another when narrower.
- The commands are made only of branch and remote names and object ids that passed their checks, each quoted as one word of a shell. When a name does not pass, no command is shown. The push goes through only while GitHub's head is what was last synced (nobody else's push after the sync is overwritten).
- When GitHub's head of a layer is not in the history of the branch here (someone pushed to the PR and it was not brought in here; stacking again would lose those commits), no command is shown and the screen says which layer. Bring the commits in first, then press `b` again. The same is said after you stacked again yourself and before the push: then run the push you copied before.
- `c` copies the commands (the push's line is commented out with `#`: check the rebase, then run it yourself. The lines of explanation that begin with `#` hold no branch name and none of the shell's characters, so that nothing of a name runs when pasted into a shell that does not take `#` as a comment). `@` asks an agent after a confirmation (the agent runs the rebase only; you push). `o` is there only for a GitHub stack, and opens the PR in the browser (GitHub can rebase the stack there). `esc` closes it.
- Once stacked again, `ctrl+r` (or the next sync) takes the warning away.
- `b` is one key, in this order: when GitHub changed the base, [aligning the base](#aligning-the-base-b); when the layer below is merged, one line saying to change the base on GitHub; when a layer is to be stacked again, this screen; on a change of your own before its PR, [changing the base](#changing-the-base-b); otherwise "nothing to do".
- For agents, a change's `stack.restack` and `yugao review restack` tell the same ([cli.md](cli.md)).

### PR artifacts (`a`)

yugao shows a PR's artifacts (the Markdown and HTML documents GitHub keeps beside a PR; in public preview), on your own pull request and on another person's alike. With one or more, the overview has the line `artifacts 3 (2 not handed to the agent) · a opens them` and the key hints have `a artifacts` (with none they are not shown, but `a` still works). A change with no pull request yet has none.

- **The list** (`a`): the newest number first, each with its name, type, size, who wrote it and the commit it is bound to. The writer's mark is the one comments have (`● you`, `○ github:<login>`; never taken from a name or a body). One that another person changed last is `○` even if you made it. The commit is "on the head", "an older commit 1a2b3c4" or "bound to no commit". Under 90 columns, who wrote it and what follows go on a second line.
- **The body** (`enter`): Markdown is drawn by the rules of other people's comments (a link is `text ⟨URL⟩`, images are not fetched, HTML comments are hidden and counted; `m` shows the raw text). **HTML, and a type yugao does not know, are neither drawn nor run.** yugao shows the characters of the source, with line numbers, and nothing else. `o` opens GitHub to see it drawn. yugao never writes the HTML to a local file to open it. A body over 65,536 bytes is shown up to that ("the first 64 KiB only").
- **Hand it to the agent** (`n`, on the list or the body): anyone who may write to the pull request can attach an artifact, so of other people's, an agent (the CLI's `artifact list`, MCP's `list_artifacts`) sees only those you handed over with `n`. `n` again takes it back. When the name, type or body changes after you handed it over, it says "changed since it was handed" and the agent no longer sees it. `n` then only takes it back (read the new text, then hand it with `n` once more). One that changed after the screen showed it is not handed: the screen reads it again and asks for `n` once more. Your own artifacts are seen without handing. Only the TUI hands them (the browser, the CLI and MCP cannot).
- `o` opens the pull request's page in the browser (the form of an artifact's own URL is not documented). The only URL opened is the one yugao builds from the checked repository and PR number.
- Artifacts are read by **the pull-ins of the screen of an open change** (the TUI's own at most once every 5 minutes, `ctrl+r` every time). Pull-ins from the list or the dashboard do not read them. A PR whose artifacts were never read is pulled in once when you press `a`. When they could not be read (the feature preview Pull Request Artifacts is not on in your GitHub settings, for example), only this screen says why ([github.md](github.md#pr-artifacts)).
- **Proposals to attach** (`c`, `e`, `x`; your own PR only): `c` writes the proposal of an artifact (Markdown) to attach to the PR. Type its name on one line and press `enter`, then write the body in the input and save with `ctrl+s`. On a row of your own artifact, `c` fills in that one's name: kept, `enter` starts from that one's body; changed, it is another new proposal (for a copy that is not the whole body, one another person changed last, or a name a proposal cannot have, the name starts empty and nothing is carried over). A proposal of more than 10,000 lines cannot be edited here (replace it with `yugao artifact propose --body-file`). Proposals are listed first, under "Proposals (not on GitHub yet)", marked `✎`; those an agent put (the CLI's `artifact propose`, MCP's `propose_artifact`) are listed there too. `enter` opens its row of [what to send](#what-to-send-s), `e` edits, `x` discards (it asks once). When an agent replaced the proposal while you were on `e` or `x`, it is neither written over nor deleted: yugao refuses. With proposals, the overview's line adds `· proposals 1`. The rules of the name and the body are in [cli.md](cli.md#artifact-propose-proposals-to-attach).
- **Attaching** (`enter` on a proposal): [what to send](#what-to-send-s) opens on the row of the proposal. yugao reads the PR and its artifacts on GitHub, and shows the name, the body and the commit it is bound to (the head now). `y` approves and sends it at once, one time. The body is raw (HTML comments are in sight; `m` draws it on this screen alone). It cannot be sent until you have read it to the end and put it in with `space`. When you already have an artifact of that name it is replaced, and the screen shows the difference from GitHub's version (`d` for the whole). A `⚠` says when that version was changed by someone else. An artifact another person made is never replaced. Only the TUI can approve this (not the browser, the CLI, MCP or an approval group).
  - When the artifact of that name changed on GitHub after the proposal, when you have one with a very similar name (upper and lower case, for example), or on a PR from a fork, the screen says why and takes no `y`. When it changed on GitHub, `e` takes in GitHub's version and then edits the proposal; saved, the screen opens again with the difference.
  - GitHub is read again just before sending. If the head, GitHub's artifact or the proposal changed after the approval, nothing is sent and it is `⏸ held`. When a response is cut off and it is unclear whether it arrived, the next sending checks GitHub, so it is never attached twice.
  - An unfinished approval is shown on the proposal's row and on the overview. `r` sends a `✗ failed` one again, `enter` looks at a `⏸ held` one and approves it again, and `x` discards either. Sending a failed one again and discarding are done only on this artifacts screen (the overview's `r` and `x` are for the other operations, such as replies).
  - A change with proposals, or with held or failed ones, is also in the dashboard's "4 approvals" with how they stand. When artifacts are all that waits, `enter` or `S` opens this screen.

### Response screen

`enter` on a GitHub thread. From 120 columns, the comment (GitHub), the local discussion (talking with the agent) and the reply draft are on the left, and the plan (if there is one) and the diff of the fix on the right (narrower, from top to bottom). The comments of the review and of the local discussion are each in a rounded frame as on the comments' tab, with the writer, the kind and when ("new" for a new one) on its top edge (no frame when narrower than 24 columns). `tab` moves between sections; in the right ones, `j`/`k` scroll the right side.

On your own PR the title says the place, whose thread it is, which of GitHub's threads, and its state (`open`, `to send`, `resolved` and so on): `#31 › respond sort.go:9   octocat's thread · GitHub 1/2 · open`. Without room, whose thread is left out first, then which one. In the title of the reply draft, `[✓] send` means it is among what is sent (`a` changes it; `[ ] send` when it is not).

```
 ─ local exchange (not sent to GitHub) ──────── │ ▶ plan (not sent to GitHub) ──────────────
 ╭ you · 3m ago · question ──────────────────╮  │ ┏ ◆ plan v2 · waiting to be accepted · 2 li… ┓
 │ Is dueLess used outside sort.go?          │  │ ┃ Add dueLess and call it from byDue.        ┃
 ╰───────────────────────────────────────────╯  │ ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
 ─ reply draft (what is sent to GitHub) ─────── │  ▸ earlier version, plan v1 · ◆ agent:mcp:cl…
 ┏ ◆ reply proposal v1 · waiting to be acce… ┓  │ ─ Fix [commit that changed it] / … ───────
```

- `a`, `e` and `x` act on the proposal of the section you are in: the reply proposal in the reply draft's section (`a` accepts it and puts it in to send), the plan in the plan's. When not all of a waiting proposal is on the screen, the first `a` accepts nothing: it only shows the proposal (of one longer than the screen its end, or its beginning when the end was on the screen). Press it again to accept. A proposal the agent rewrote is to be read again. `a` on your own draft, include in / exclude from "send", takes one press. `e` edits and accepts it; `x` throws it away after asking y/N (its text stays in the conversation). An accepted plan can be thrown away with `x` too. `D` deletes your own draft and does nothing to a proposal (a reply proposal you accepted is your own draft, so `D` deletes it). If the draft changed on another screen while y/N was asked, it is not deleted: it says so and reads it again. In the local discussion's section `e` and `D` act on your local draft, as before. If the agent rewrote the proposal after the screen opened, nothing is done: it says so and reads it again.
- `V` shows the diff by lines between the version of now of the section's proposal and the one before it. Each press goes one version back, and closes it after the oldest. When either version is over 2,000 lines or the diff over 500, it says "the diff is too big". `2 lines from v1` in a proposal's heading counts the lines added and removed.
- `enter` in the plan's section opens the earlier versions one by one, the latest first, and folds them once all are open. Without an earlier version it goes to this line on the diff's tab, as in the other sections.
- ```` ```diff ```` blocks in proposals and comments have the lines added and removed colored. yugao neither applies nor checks that diff.
- While the agent has not answered your question, the heading shows `… awaiting the agent 20 s`. It goes away when the agent answers on the thread or writes a proposal.

- For a thread with a fix (pulling in found a commit that changed the thread's lines), the fix's diff first shows "commit that changed it" (that commit's diff of the thread's file only, with the commit's subject and which of the later commits it is); `v` switches to "since comment" (from the commit the thread was started on to the current head, up to 64 KiB). Without a fix it is "since comment" from the start.
- `d` (or `enter`) goes to this line on the diff's tab. `r` writes a reply and `X` resolves (as on the comments' tab).
- Opening it marks the thread as seen (`●` goes away).

- Reply drafts are written by the agent (`draft_reply`) or by you (`e`). All drafts appear in [what to send](#what-to-send-s) (`S`). Yours start in; the agent's start out (read them and put them in with `a`, or with `space` on that screen). Ones you took out before are local memos, which the "not sent" row brings back.
- `i` is a question to the agent and stays only locally (it is not sent to GitHub). The local discussion shows the local comments and the talk with the agent on this thread, in the order written.
- `t` (resolve too when sending) can be chosen only for threads you started. Threads others started are resolved by whoever started them, after reading the reply.
- Replies added to your pending review on GitHub show as "stacked on the pending review on GitHub (not submitted)". The other side cannot see them yet. When you submit on GitHub, the next pull-in brings them into the thread as GitHub comments. If you delete the pending review in the browser, the pull-in shows the body with "gone from the pending review on GitHub" and puts it back to unanswered (it is not sent again; you can rewrite it with `e`). Threads with replies added to a pending review are not counted as waiting for the agent.

## Sending replies

Replies, resolutions and review requests are sent from [what to send](#what-to-send-s), `S` on a change. Each time it opens, it pulls in from GitHub and builds the list from the result (it does not use the copy in the local DB). These are the rules on how they are sent.

- `space`, `+` and `-` only change the screen and write nothing. On approval, in the same transaction, the drafts are settled: what was sent is accepted (an agent's proposal becomes yours), and your own drafts and accepted proposals that you took out become local memos, which `enter` on the "not sent" row brings back. An agent's proposal taken out stays a proposal. Approving in the browser does the same.
- New line comments on your own PR (`c` on the diff) are local memos and cannot be sent; the "not sent" row shows only their count.
- When nothing can be sent (no connection, the PR is closed, its branch does not exist on GitHub, commits exist only on GitHub (pull them in with `F` first), yugao cannot tell which PR the change belongs to (connect it again with `B` first), and so on), the reason and what to do next are shown in place of the rows. On the agent's turn, it asks whether to take the turn back before it opens.
- Replies are shown in full. What is sent is "body + link to the fix commit (`Fixed in …`) + reconciliation mark", and the screen shows everything except the mark. Parts not visible on GitHub's page (link reference definitions, HTML comments, `<details>`) and image URLs not on github.com are marked ⚠.
- When the fix commit a reply points to is not on GitHub yet, the reply goes with the push. While the push's row is out, that reply cannot be chosen.
- Resolving can be chosen only for threads that, according to what was read from GitHub on opening, you started.
- The request rows list people who reviewed before (collaborators who left a "changes requested" or "comment" review; only those with no open items left in their threads after sending are selected at first), together with the agent's proposals, the settings, and names and teams added with `a`. If someone who reviewed before is also proposed, they are merged into one row and the rule for previous reviewers applies. People and teams GitHub is currently asking cannot be selected. The PR's author and you yourself are not shown.
- Adding to a pending review (`p`, or `[review] send = "pending"` in the settings): replies are added to your pending review on GitHub. The other side cannot see them until you submit on GitHub.
  - A pending review is created when there is none, and added to when there is one, also one created in the browser.
  - A reply to the conversation is put in the pending review's body instead of a comment on the PR. If a pending review already exists, that row cannot be selected. If it has a body, it says "the pending review on GitHub has a body"; if its body is empty, "GitHub's pending review has no body, so a body cannot be added to it; write the body on GitHub" (GitHub does not let you add a body later to a pending review created without one). Remove the reply to the conversation, or submit or write the body on GitHub. While a pending review exists, replies to review threads and reviews of other people's PRs cannot be switched to sending right away. The same applies to review bodies on other people's PRs.
  - The push, the title and body, resolutions, review requests and artifacts still arrive right away.
  - Progress shows as `push ✓ → pending review ✓ → reply 1/2 ✓ … → review comment ✓ → resolve ✓`, and when done it says "stacked on the pending review on GitHub; submit it on GitHub (o opens it)".
  - If you delete or submit the pending review in the browser before sending, the remaining replies become `held` ("GitHub's pending review is gone; approve again"). Approving again starts over from looking for the pending review.
- Up to 20 replies, resolutions and requests together are sent at a time. Progress shows on the overview as `push ✓ → reply 1/2 ✓ → reply 2/2 … → resolve ✓ → review request (octocat) ✓`. How they are sent and reconciled is in [github.md](github.md#sending-replies).

## merge

`M` on the overview of a change with an opened PR. On opening, it always pulls in from GitHub and decides from the result (it does not use the copy in the local DB). It opens only when all of the following hold; otherwise it lists what is missing.

- The signature of the connection to the PR matches, and the PR is open and not a draft
- It is your turn (if it is the agent's, take it back with `T` first)
- The local head and GitHub's head are the same (send unpushed commits with `S` first; pull in commits that exist only on GitHub with `F` first)
- No sending operations are unfinished (a held or failed merge is discarded when you approve again)
- No change requests (`CHANGES_REQUESTED`) remain
- The base is not another PR's branch (a stack of PRs). When a PR whose head is the base is open, it says "#n below is merged first"; when none is open and a merged PR's branch has not moved since it was merged, it says to change the base on GitHub and align it with `b`; the screen does not open (GitHub is asked once; not when the base is the repository's default branch). An integration branch that is not the default one and has an open PR from it is refused with the same words: to merge this PR alone first, merge it on GitHub (`o`)
- GitHub's merge verdict (`mergeStateStatus`) is `CLEAN`, `HAS_HOOKS`, or `UNSTABLE` (a non-required check failed; it opens with a warning). It does not open on `BLOCKED` (protection rules), `BEHIND` (behind base), `DIRTY` (conflict), `DRAFT`, or `UNKNOWN` (GitHub is still computing; wait a little. While the overview is open, it pulls in every 30 seconds). When no verdict is returned, it opens only when `mergeable` is `MERGEABLE`, CI succeeded or there is no CI, and no required reviews remain
- Even on a draft PR, GitHub may return `CLEAN` rather than `DRAFT` for `mergeStateStatus`. So whether the PR is a draft is checked apart from the verdict, with the PR's `isDraft` ("not a draft" above)

```
 merge ─ octo/hello PR #12  feat/anchor-map → main · read from GitHub on opening
 GitHub     merged as @me
 head       9f8e7d6 (GitHub and here agree; merged only at this head)
 base       main (octo/hello)
 review     approved (✓ github:octocat)    CI ✓ passed    mergeable (CLEAN)
 method     ( ) merge commit   (●) squash   ( ) rebase        1, 2, 3 to choose
 ─ cleanup after the merge ─ space in/out ─────────
 [✓] remove the worktree       ~/src/hello/.worktrees/feat-anchor-map
       clean · no commit not pushed · no request being worked on
 [✓] delete the local branch   feat/anchor-map (only at the head merged)
 [✓] delete GitHub's branch    feat/anchor-map (the repository's setting: not deleted by itself)
 [✓] fast-forward main         ~/src/hello (where main is open, clean)
       from https://github.com/octo/hello.git · up to the merge's commit · no hooks run
 [ ] remove @f's worktree      ─ none
 ─ note ──────────────────────────────────
   whether an editor or another terminal has this worktree open cannot be told
   a shell in it stays in a folder that is gone
   the cleanup runs once GitHub confirms the merge; if it fails, the merge is not undone
   4 local conversations can still be read after the change is closed (1 not resolved)
```

- Only methods the repository allows can be chosen. The default is squash (if it is not allowed, the first allowed one). The commit message is GitHub's default.
- Approving with `y` sends right away. Once merged, the change is closed and it says "merged". How it is sent is in [github.md](github.md#merge).

### Merging a GitHub stack

When the change's PR is a layer of a GitHub stack (stacked PRs), `M` opens a screen that merges the layers from the bottom up to that one together.

- `K` puts one more layer in, `J` one fewer. No layer between is skipped. Layers above one whose approval or checks are not ready cannot go in; the layer says why. At most 10 at once.
- Only your own PRs taken in to yugao can go in. When a layer below is another person's or not taken in, the screen does not open and says why.
- Approving with `y` asks GitHub once. All of the chosen layers go in, or none does. Until the result is known it says "GitHub is merging…". Closing it with `esc` does not stop it: the result is still waited for while the repository is open, and for up to two minutes after you go back to the list of repositories, which then says it. When it takes longer or the TUI is closed, it is looked at again the next time the repository is opened. yugao cannot cancel a merge once it was asked for.
- While it waits, no reply or other merge can be approved on the changes going in, and they cannot be closed. Other changes work as usual.
- [The cleanup after the merge](#cleanup-after-the-merge) is chosen for all the layers that go in at once. A row says how many, as in `[✓] remove the worktree (2)`, and `space` puts all the layers in or out. A layer that is kept is named under the row with why. A layer you add joins the rows (a row you took out stays out).
  - It runs from the bottom layer up, once all the layers chosen are merged. A layer merged at another head than the approved one is not cleaned up.
  - The branch of the topmost layer that went in is the base of the layer that stays. GitHub's branch is deleted once a sync saw that GitHub changed that base, and the local one after you align the layer that stays with `b`. It goes by itself only within 10 minutes of the merge: when you align later, remove it with `X` on the `⚠` row of `2 my PRs`.
- When GitHub merged only a part of the layers, only the changes of those are closed, with why, and nothing is cleaned up.
- Once merged, the result names the PRs merged and the layers that stay (`1 left: #368`). When GitHub is seen to have changed their base, it adds that GitHub restacked them on main, and their rows say `⚠ base changed`: align them with `b`. The merged layers stay in the stack as grey rows for 24 hours.
- The browser ([web.md](web.md)) can choose the layers and the cleanup and approve too. A group of approvals cannot take it.
- PRs only joined by their bases (not a GitHub stack) are merged one at a time from the bottom. The screen lists the PR above under "layers that stay".

### Cleanup after the merge

The merged change's worktree, its local branch, its branch on GitHub and `@f`'s worktree are removed, and the local base branch is fast-forwarded to the merge's commit, as chosen on the confirmation screen.

- Pick a row with `↑` and `↓` (`j`, `k`), and put it in or take it out with `space`. A `[-]` row cannot be chosen; why is under it. The branch stays when its worktree does.
- Only worktrees right under the folders the registration keeps them in can be removed (`p` in the repositories, or `[planned] worktrees` for the normal form with none set). The main work tree, another repository's worktree and symbolic links never are.
- A worktree is kept when any of these holds: a change not committed or a file not tracked, a commit that is not in the merged head, `git worktree lock`, a request being worked on, a watch narrowed to this change, another yugao TUI that has it open, the repository's git settings that run a command, or a folder that cannot be read or written.
- GitHub's branch is deleted once GitHub confirms the merge, and only while it is at the merged head: it is read again right before. It is kept when something was pushed to it, when it is the default branch, when a protection rule (a ruleset too) is of it, when another open PR uses it, when it is a fork's, and when any of this cannot be told. When the repository's setting has GitHub delete it by itself, the row cannot be chosen. More in [github.md](github.md#merge).
- If deleting GitHub's branch fails, the merge stays done: on the change's overview, `r` sends the deletion again and `x` discards it. The rest of the cleanup goes on. If you press `x` in a yugao other than the one that sent the merge (after reopening the TUI, for example), though, the rest of the automatic cleanup is dropped too.
- The base is fast-forwarded the way `F` does, up to the merge's commit. When git settings set inside the repository go into it (such as `core.sshCommand`), it is not chosen at first: check the settings under the row, then put it in with `space`. It is not moved when the work tree it is open in is not clean, when it has commits only here, or when the local branch or git's way to GitHub is not as approved. The rest of the cleanup goes on without it.
- When there are ignored files (such as `.env`), their number and names are shown and the row is not chosen at first; they go only when you put it in. If their number or names changed after the approval, the worktree is kept (changes in their contents are not seen).
- Removal comes after the merge is confirmed on GitHub. Everything is checked again right before. The branch is deleted only while it is at the commit that was checked. A file written to the worktree in the very short time between the check and the removal goes with it ([github.md](github.md#merge)).
- If the TUI is open in the worktree to remove, it first moves to the main work tree (the dashboard for a bare repository), after whatever you are typing or confirming. If it cannot move, the worktree is kept.
- The TUI that approved the merge goes back to the dashboard's `2 my PRs` once it is sent, with the result on top in 3 lines: the PR merged with the method and the commit; how each step of the cleanup goes (`merge ✓ → GitHub's branch ✓ → fast-forward main ✓ → worktree ✓ → local branch ✓`, in the order they are done; `…` is still to do, `─ kept` and `✗` are what was left); and the worktree removed, or why something was left. What else went wrong in the sending has a line too. The next key, or a minute, takes it away. While you type, confirm or look at another change, it waits till you go back. A cleanup started elsewhere is said on one line. A cleanup that fails does not undo the merge.
- A merged change stays in `2 my PRs` for 24 hours as a grey row, `✓ merged (n hours ago)`. It is not in the section's count. After that, `is:closed` shows it.
- What was left stays at the end of `2 my PRs` till it is gone, as a row `⚠ the worktree was kept · tasknote #31 · why` (one a change; the preview has every reason). A cleanup that stopped halfway shows here too, 10 minutes after the merge. What you removed by hand goes from the rows as well.
  - `X` removes the worktree (`@f`'s too) and the local branch that were left. It shows what it would remove and asks `y/N`; after `y`, all of the conditions above are checked again. If there are still changes, or commits that are not in the merge, nothing is removed and the reason is shown; nor is anything while GitHub cannot confirm the merge (offline, for example). Only what you approved with the merge can be removed. If the TUI is open in that very worktree, it first moves to the main work tree.
  - `enter` opens the closed change's overview. For a branch on GitHub that could not be deleted, choose `r` or `x` there.
- If you close the TUI while a worktree is being removed, it ends after that worktree is gone. The rest is done, within 10 minutes of the merge, by a TUI that has the repository open or opens it next (looking again every minute). After that nothing is removed by itself; `X` on the dashboard's `⚠` row removes it.
- The browser's confirmation screen (`yugao web`) offers the same choices ([web.md](web.md)). The TUI's approval of a group has no cleanup. Agents (MCP, CLI) can neither ask for one nor do one.

What is chosen at first can be set.

```toml
[merge]
cleanup = ["worktree", "branch"]   # from "worktree", "branch", "gh_branch", "base" and "fix"; [] chooses nothing; all when not written
```

## Rewriting the title and body (`E`)

After the PR is opened, this rewrites the PR's title and body on GitHub. It is sent only when you check and approve the **proposal** an agent (MCP's `update_description`, `yugao review describe`) or you put. When there is one, the overview shows a line; on the cross-repository screen the change's row starts with `✎`.

```
 ✎ a proposal of a rewrite (agent:mcp:claude-code, 3m ago) — E to check it
```

`E` on the overview of your own published change opens [what to send](#what-to-send-s) on the row of the title and body. It reads the title and body on GitHub again and shows how the proposal differs from them.

- `d` switches to the whole body after the rewrite (its lines as they are, Markdown not drawn). Parts GitHub's page does not show, such as HTML comments, are seen too.
- `e` opens the input: the first line is the title, the body follows a blank line. Once saved the proposal is yours (`user:tui`), and an agent can neither change nor take it away. A field put back to GitHub's is taken out of the proposal.
- `c` opens [the title and body's screen](#talking-on-the-lines-of-the-title-and-body-c) to talk with the agent on a line (of the proposal, or of GitHub's title and body without one). Accepting a rewrite there only goes into the proposal; it is sent after `y`. Back, the row is read again and shows the diff. While a thread is not resolved, the row says how many and starts out.
- `x` on the contents (`enter`) discards the proposal (it asks once).
- `y` approves and sends at once. Right before sending, GitHub's title and body are read again; if they changed on GitHub after the approval, nothing is sent and it is held. Held and failed show on the overview's line of the outbox and on the row of what to send: look again and approve with `y`, or stop sending with `x`.
- yugao's markers (`<!-- yugao:op=… -->`) cannot be written in a proposal: they are carried over from GitHub's body. A body's line breaks edited on GitHub's page (CRLF) are sent as LF.

When it cannot be sent, the row says why (GitHub changed after the proposal was made, GitHub's title or body has a character the screen cannot show, the body is too large, another approval is not finished, the PR is not open, a rewrite is being sent). When it is only that GitHub changed after the proposal was made, `e` writes it again on GitHub's current title and body. The proposal stays until that is saved.

## Fast-forward (pulling in commits that exist only on GitHub)

When a commit was made only on the GitHub branch (for example with "Commit suggestion" on GitHub), pressing `F` on the overview of a change with an opened PR shows a confirmation screen.

```
 take in GitHub's commits (fast-forward) ─ feat/x (octo/hello PR #12)
 ─ commits to take in (1) ───────────────────────────
   here         c4d5e6f → GitHub 9f8e7d6
   9f8e7d6  Apply suggestions from code review        ○ github:octocat
 ─ taken into ──────────────────────────────────────
   branch       feat/x
   worktree     ~/src/hello (clean)
   from         https://github.com/octo/hello.git (from the PR connected)
 ─ what runs (check, then y) ─────────────────────────
   ⚠ in the repository  core.sshcommand = ssh -i ~/.ssh/work  (.git/config)  · runs a command
   not used: credential.helper (.git/config)
   no hooks run (post-merge, post-checkout, reference-transaction, …)
```

- `y` pulls them in. Your local branch (and the working tree that has it checked out, if any) moves to the GitHub head shown on the screen. Nothing is written to GitHub.
- When it cannot fast-forward, the screen shows the reason and a command to type yourself: you also have unpushed commits (`git pull --rebase`); the working tree has uncommitted changes or an operation in progress (such as a rebase); a path added by the incoming commits has a local file (such as an ignored `.env`); or the repository has `filter`, `lfs.*` or `hook.*` settings (`git pull --ff-only`).
- If the settings change after the screen opens, it does nothing and reopens the screen with "The settings changed. Check them again". What runs and what does not is in [github.md](github.md#fast-forwarding-commits-that-exist-only-on-github).

### Following Update branch by itself

When GitHub's "Update branch" took the base in, you need no `F`: **opening the change, or `ctrl+r`, moves the branch here too**. It says "GitHub took main in, and the branch here was moved too (12 commits)", and the overview keeps it under "Aligned by yugao". Only for your own PRs.

It moves only when all of these hold. When one does not, your branch and files are not touched, and one line says why (the "head" row of the overview keeps it).

- All that is new on GitHub is merges of the base. The base is GitHub's default branch, or the branch of another change of yours in yugao. With an ordinary commit among them, or a merge whose conflict was resolved by hand, look at it and take it in with `F`.
- There are no commits here that are not pushed.
- There are no uncommitted changes, no new files git does not know, and nothing under way (a rebase, for example).
- It is not the agent's turn, no request is under way, and there is no result of `@f` that is not accepted or not pushed. Nothing is being sent.
- There is no setting the screen of `F` would have you check (a connection setting inside the repository, for example).

| What it says | What to do |
|---|---|
| once the agent's work is done, ctrl+r moves the branch here too | `ctrl+r` when the work is done |
| the agent's fix (@f) is still here, so nothing was moved | Discard it on the dashboard (`x`) if you do not need it, then `ctrl+r`. To take the commits in first, `F` |
| something approved is not sent to the end, so nothing was moved | `ctrl+r` once it is sent, or what is held or failed is settled |
| 3 files here are not committed, so nothing was moved | Commit or put them away, then `ctrl+r` |
| the branch here diverged from it: it is to be stacked again | `@` opens the request with a note asking to stack it again (you read it, change it and send it). The command to type yourself is on the overview |
| GitHub has 2 new commits of @mona | Look at them and take them in with `F` |

- The list, the start, and the sync every 5 minutes never move your branch or files. Nor does it start while a screen to confirm or an input is open.
- Stacked PRs are moved one by one from the bottom. When one stops, the others still go on.
- Agents (CLI, MCP) and `yugao web` never move it.
- To turn it off, write `follow_branch = false` under `[github]` in the settings ([github.md](github.md#following-update-branch)).

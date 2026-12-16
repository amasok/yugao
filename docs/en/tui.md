# TUI

[日本語](../tui.md)

`yugao` (or `yugao tui`) opens the reviews of the repository in the directory you start it in. The author is always `user:tui`. Comments are saved as drafts, and the agent cannot see them until you hand them over with `s`. Press `?` on any screen to see its keys. The first run is in [Getting started](getting-started.md), and the flow of each stage in [Workflow](workflow.md).

The screens are in Japanese for now. This page quotes the Japanese on the screen and gives the meaning in English.

Opened inside a repository, it starts on the [dashboard](#cross-repository-screen) of that repository alone (the heading says "(<name> only)" and the repository column is not shown; it stays on this repository till the filters can be changed. The design is in `openspec/changes/archive/2026-12-15-cross-repo-first/design-inrepo.md` and `openspec/changes/tui-redesign/design-dashboard.md`). "Screen 2" below means this dashboard. The closed changes and the list as it was (`N`, `O`, `r`) are opened by `enter` on this repository's line of `R`, the repositories.

- `enter` on a line goes into the repository's screen opened in the folder you started in. Started in `.worktrees/feat-x`, it goes in on `feat-x`, so the fast-forward, the merge, planned PRs and how the base is decided are as they were when yugao was opened in a repository before. The line 「すべての変更 (閉じたものも・N・O) を開く」 (open every change) opens the list as before (`N`, `O`, `r` to pull in, closed changes).
- The sending of this repository's approved operations not sent yet and the pulling in of its PRs run behind screen 2 too. That something was sent, or that there are new comments, is said on top of screen 2. The cross-repository pulling in of your own PRs leaves this repository alone (its screen pulls it in; not twice).
- Other people's PRs are read from GitHub only when it opens and on `g`, never every 5 minutes, and only this repository's (also on screen 1, which then says 「ほかの人の PR は、開いたリポジトリの分だけを読んでいます」 (other people's PRs are read of the repository opened in only) at the top). When this or another terminal read the same repository less than 60 seconds ago, they are not read, and 「ほかの人の PR は n 秒後に g で読めます」 (other people's PRs can be read with g in n seconds) is shown.
- `R` opens [the repositories](#cross-repository-screen) (`esc` comes back to the dashboard). When the repository is not registered, 「登録していません (a で登録すると、リポジトリの外でも出ます)」 (not registered; register it with a to see it outside the repository too) is shown on top, and `a` on the dashboard checks this repository and registers it (the same checks as the folder tab of the registration screen). A repository not registered is not written to the registration, and its planned PRs are looked for in the default place (`[planned] worktrees` in `repos.toml`).
- When the repository's folder cannot be used in the registration (a symbolic link, someone else's, a `.git` others can write, and so on), it starts on the repository's list as before.

Opened in a folder that is not a repository (an org folder such as ghq's `github.com/acme`), it shows the [cross-repository screen](#cross-repository-screen).

## Cross-repository screen

Run `yugao` in a folder outside a repository, and the changes of all repositories registered on this computer are shown in one list (the global cross-repository screen; the design is in `openspec/changes/archive/2026-12-05-cross-repo-view/` and `openspec/changes/archive/2026-12-14-ghq-anywhere/`, ADR 0111 and ADR 0113).

- **The repositories** (`R` on the dashboard; the screen to choose a repository as it was. The design is chapter 2 of `openspec/changes/archive/2026-12-15-cross-repo-first/` and 8-2 of `openspec/changes/tui-redesign/design.md`): one line per registered repository, with its name, GitHub `owner/name` (not shown at width 80 or less), the counts of your changes by mark (`✗ 失敗 n` failed, `⏸ 保留 n` held, `⇡ 送り出し中 n` sending, `● n` your turn (including others' pull requests under review), `返事がまだ n` awaiting your reply, `◆ n` the agent's, `✗ PR 閉じた n` PR closed) or its state (`変更なし` no changes, `データなし` no data, `手元にありません` not here, `版が違います …` another version, `読めません: …` unreadable, `読んでいます…` reading; `bare・worktree n` first for a bare repository), then `依頼 n (あなた m)` (asked of you or your team), `返事あり n` (answered), `新しい push n` (new push), `自分の PR n` (my PRs) and `予定 n` (planned). Zero counts are not shown. Before GitHub is read, and when it cannot be, the asks are empty and the reason is on the top right; a repository that alone could not be read, or has more than was read, shows `依頼 ?`. The top right is the sum of all (`あなたの番 n ・ 依頼 n ・ 返事あり n`). The lines are in the order of what there is to do (failed, held, sending → your turn and the like → the agent's turn, asked of a team, my PRs, planned → a state only → nothing; by name within each), sorted again only on opening, on coming back, on `ctrl+r` and after `g`'s reading (the readings every 2 seconds change the counts only). More than 5 repositories with nothing to do are folded after the first 3 into one line `… (n 件は、やることがありません)` (`enter` shows them; `/` searches the folded ones too). The cursor starts on the first line (on the first of the owner when the folder you started in is under `github.com/<owner>`). Keys: `enter` go into the repository (with no data, not here or another version, asked first as on the state line below; a bare one has its worktree chosen), `/` filter by name and `owner/name`, `a`, `x`, `p`, `P`, `g`, `ctrl+r`, `W`, `esc` (with no filter), `d` and `R` back to the dashboard, `?`, `q`.

```
 yugao ─ リポジトリの管理 (登録 12)                     あなたの番 3 ・ 依頼 5 ・ 返事あり 1
 ──────────────────────────────────────────────────────────────────────────────────
 ▶ api        acme/api     ✗ 失敗 1  ● 2  ◆ 1     依頼 3 (あなた 1)  返事あり 1  自分の PR 1  予定 2
   web        acme/web     ● 1                     依頼 1  新しい push 1
   docs       acme/docs    データなし              依頼 2
   … (4 件は、やることがありません)
```

- **The dashboard** (the first screen; the design is `openspec/changes/tui-redesign/design-dashboard.md`): every registered repository's pull requests and changes in one table, in sections `1 レビュー待ち` (to review: other people's PRs asked of you or your team, and those under review), `2 自分の PR` (your PRs: published changes, and your PRs yugao has no change of yet) `3 ローカルの変更` (local changes before a PR, and planned branches) and `4 承認待ち` (approvals: what the agents were asked, and the approvals waiting as in `approval list`; "Asking the agent" below). The columns are the repository, number, title, author (left out when too narrow), updated, CI (`✓`, `✗`, `○`), threads (`●n` new reply, `!n` awaiting your reply, `…n` awaiting theirs, `+` fixed, `✓n` resolved, `ほかn` others' only; `-` for a PR not imported yet, `多数` (many) for a repository with more than 5,000 threads) and local (`✎n` drafts, `◆n` the agent's proposals; local memos are not counted). The counts come from the stores only: neither git nor GitHub is run. Section 1 is sorted by the newest update, 2 by the most threads awaiting your reply, 3 with your turn first; `s` switches. Rows are sorted only on opening, on changing the section, on `s` and on `ctrl+r`: the readings every 2 seconds do not move them (new rows go at the bottom). At 100 columns or more a preview is on the right; `p` shows or hides it. The preview has the review screen's tabs (overview, comments, diff, openspec, agent): `gt`/`gT` switch them, and `enter` opens the review screen on the tab shown. The tabs other than the overview show the change of the row the cursor rests on, read only from its repository's store and git (the store is neither made nor migrated; a store of another version is not opened, and the counts are shown). The diff shows the file list and the first hunk only. The agent tab shows the waiting proposals and the end of the conversation: `a` accept, `e` edit and accept, `x` throw away, `]p`/`[p` pick a proposal (accepting without leaving the table). A PR not imported yet shows its summary only. Keys: `1`-`4` and `h`/`l` sections, `j`/`k`, `@` open the screen of asking the agent about the row's PR, `]u`/`[u` next/previous PR with a new reply, `]r`/`[r` next/previous PR awaiting your reply, `enter` open (as the rows of the screen of pull requests and changes; `esc` on the overview opened comes back to the dashboard), `g` read GitHub again, `R` the repositories. The lo column also marks the state of the line's repository, `?` (no data), `↓` (not here) and `!v` (another version), and `enter` on that line asks as the state line below does (a store of an older yugao is offered to be migrated; another person's pull request with no data or not here asks to make the data or fetch it, then starts). With nothing registered yet it says to press a on R, the repositories.
- **The screen of pull requests and changes** (no longer opened: the dashboard replaced it. The design is chapter 3 of the same change. The confirmation of the state line below is used by `enter` on the dashboard's lines and the repositories' lines): one repository's sections, by the same rules as the summary below (without the column of repository names on the left, and without the "repositories' states" section). The top line is `yugao › api (acme/api)`, with this repository's `あなたの番 n ・ 依頼 n ・ 返事あり n` (your turn, asked, answered) and when GitHub was read on the right.
  - **The state line**: when the store cannot be read as it is, one line above the sections: `データなし ─ enter で yugao のデータを作って開く` (no data: enter makes it and opens it), `手元にありません ─ enter で取ってくる` (not here: enter fetches it), `版が違います (古い yugao のデータ) ─ enter で移す` (older data: enter migrates it, then comes back to this screen), and `版が違います (新しい yugao のデータ)` (newer data) or `読めません: <reason>` (unreadable), which are not entered. `enter` checks as in the "State lines" table below. A bare repository has none. Even with no store, another version or an unreadable store, the lines read from GitHub and the planned branches are shown. In a repository of older data, `enter` on another person's pull request, your own pull request or a planned branch is refused with "migrate it with enter first".
  - **Pull requests under review that GitHub's list does not have**: other people's pull requests you have a change under review of that GitHub's list does not show (closed, beyond the list's bound, unreadable) come at the end of the "other people's PRs" section, with `(GitHub の一覧にありません)` (not in GitHub's list) when the repository's list was read whole, else `(GitHub を読めていません)` (GitHub not read). `enter` opens the change's overview. Its author is not known, so filtering by author (`u`, `/@login`) hides it.
  - **The last line**: `すべての変更 (閉じたものも・N・O) を開く` (open every change). `enter` goes into the repository and opens its list (`esc` on the list comes back to this screen), with `ほか n 件` (n more) when there are changes beyond those read.
  - **Going back**: on an overview opened from a change's line, another person's PR, one of your PRs or a planned PR, `esc` and `q` come back to this screen without showing the repository's list (what is over the overview, such as the help, a confirmation or an input, is closed first). `esc` on the diff, a thread or a confirmation screen still goes back one screen at a time. It does not go back while sending, and if a background pull-in is running, it waits for it to finish before going back. Back here, the cursor is on the line gone into; if that line is gone (closed, or started from a planned PR and now one of your changes), on the first line of its section. Gone into from the summary, `esc` on the overview still goes to the repository's list.
  - **A bare repository**: opened without choosing a worktree. The worktree is chosen when going in from a line: a change's in the worktree of its branch (else the screen to choose one), another person's pull request and the last line by the screen to choose one (when there is only one, it is gone into). `esc` on that screen comes back here.
  - **Keys**: `enter` open (on a heading, fold), `z`/`Z` fold (the folded state is apart from the summary's, one for every repository), `u` filter by author, `/` filter, `esc` clear the filters, or else back to the screen to choose a repository, `g` read GitHub again (the reading of every repository), `ctrl+r`, `p` this repository's place of planned PRs, `x` unregister this repository (then back to the screen to choose a repository), `W`, `?`, `q`. `a` and `P` say "press it on the repositories' screen (esc)", and `r` says it works on the summary (`v`).
  - **When the registration is gone** (another process, `yugao repos rm`): back to the screen to choose a repository, saying "<name> is no longer registered". When it is gone while you are in the repository, going back goes to the screen to choose a repository.

```
 yugao › api (acme/api)                        あなたの番 2 ・ 依頼 3 ・ 返事あり 1   GitHub 2 分前
 ──────────────────────────────────────────────────────────────────────────────────
 ▾ 自分の変更 2
 ▶ ✗ 失敗       fix/timeout → main     PR を出す: 失敗しました                      3 分前
   ● あなたの番  feat/cache → main      ラウンド 2  未解決 3                          1 時間前
 ▾ ほかの人の PR
   ▾ あなたに依頼 1
     #41    Fix parser             @octocat         ▸ レビュー中 返事あり 1 新しい push
   ▸ 指定なし・見るだけ 1
   #29    Old refactor    ▸ レビュー中  (GitHub の一覧にありません)
   すべての変更 (閉じたものも・N・O) を開く
```

- What follows is about the summary (`v`; no longer opened, the dashboard replaced it). The sections, lines and `enter` of the screen of pull requests and changes follow the same rules.

- **Opening it**: run `yugao` in any folder outside a repository, and the same global registration appears. Even if a parent folder is a repository (for example, a home folder that is a dotfiles repository), the cross-repository screen opens if there are repositories directly under the current folder, and it says so (no `.git/yugao` is made in the parent repository). If there are none, the parent repository is opened as before. Inside a worktree attached to a bare repository (form 4), it opens that repository's screen and keeps the store under the bare common directory (`G/yugao/yugao.db`). Inside a bare repository itself (without a work tree: the container of forms 1 and 2, `.git`, `.bare`, or form 3's `name.git`), it opens that bare repository's screen when it is registered (`esc` goes to the screen to choose a repository; the worktree is chosen with `enter` on a line, "Choosing a bare repository's worktree" below). Forms 1 and 2 not registered show the screen to choose one of their worktrees over the screen to choose a repository (nothing is written to the registration). Form 3 not registered or without a place, and git's `safe.bareRepository` refusing the bare repository, open the cross-repository screen with the reason. Without git, or when `safe.directory` refuses, it stops and says why. `yugao mcp` and the CLI stop outside a work tree (except `yugao status`).
- **Registering (`a`, `x`)**: one global registration is kept in this computer's settings (`$XDG_CONFIG_HOME/yugao/repos.toml`, up to 1,000 entries and 1 MiB); nothing is written to folders or repositories. While `repos.toml` does not exist, it reads `$XDG_CONFIG_HOME/yugao/folders.toml` read-only (and shows the count at the top), migrating into `repos.toml` under a lock on the first write (`folders.toml` is kept untouched, so if you run an older yugao alongside it, edits made after `repos.toml` exists are not visible to the other). Reading checks each registered `path` with `Lstat` only and does not run `ghq` or read `GHQ_ROOT` or `PATH` (if two entries share the same common directory, neither is read). `a` lets you choose repositories directly under the current folder (normal and bare forms 1, 2, 3), and `x` unregisters the repository of the selected line (its data is not deleted).
- **The registration screen (`a`)**: two tabs, "GitHub" and "Folder" (`tab` switches). In the GitHub tab, type an owner (or `owner/name`) and press `enter` to read it from GitHub (when the folder you started in is under `github.com/<owner>` of a ghq root, that owner is filled in at first; nothing is read before `enter`); the repositories are listed most recently pushed first. Inside the input, `.`, `g`, `-` and so on are characters. In the list, `space` chooses, `enter` registers, `/` filters by name (GitHub is not asked), `.` shows / hides archived ones, `g` reads again (the same owner within 60 seconds comes from memory; nothing is written to a file), and `i` goes back to the input. What you chose stays when you read another owner (`esc` cancels and drops it). The marks are `手元` (here), `手元 (bare)`, `手元 2 か所` (two places: you pick one when registering), `—` (not here: its size is shown), `読めません` (unreadable) and `登録済み` (registered; cannot be chosen), with `private`, `internal`, `fork` and `archived`. Without gh or a login it says "GitHub から読めません (gh auth login)" and, only for an `owner/name` typed, looks it up locally and shows one line (size "unknown"). The Folder tab is the existing screen that searches directly under the folder you started in.
- **Fetching (`ghq get`)**: when something chosen is not here, a confirmation lists where it is fetched to (`~/ghq/github.com/acme/web`), the command (`ghq get --no-recursive https://github.com/acme/web`), the size (LFS files not counted), fork and archived. `y` registers and fetches, `r` registers only (the line shows "not found locally"), `n` cancels. Beyond 1 GiB it asks once more after `y`. If something is already where it would go, it is not fetched. After `y` the terminal is handed to ghq for each in turn (the TUI is suspended; what ghq and git write is shown with terminal control characters removed, and git's progress display does not appear); after each, the ghq roots are looked up again and the place is written into the registration. If one fails, the rest are not run and it says "ghq get failed (exit code n); the registration is kept" (a half-made folder is not removed). No store is made after fetching.
- **Lines**: one line per change. A repository's label is its registered `name` (disambiguated with `owner/name`, and with its shortened path when two entries share the same `github`). The marks are ordered `✗ 失敗` (failed), `⏸ 保留` (held), `⇡ 送り出し中` (sending), `● あなたの番` (your turn), `◆ エージェント` (the agent's), `✗ PR 閉じた` (PR closed). Within the same mark, lines with "awaiting your reply" (`返事がまだ`: threads on GitHub where the other side is waiting for your reply) come first. Repositories without changes are shown in the 「リポジトリの状態」 (Repositories) section with 「変更なし」 (no changes) or a reason (the table below), and bare repositories show `bare・worktree n`. Each repository's store is checked every 2 seconds by size and time only, and only the changed ones are read again (writes by other processes show up within seconds). `ctrl+r` reads everything again (without asking GitHub).
- **Sections and headings** (the design is in chapters 1 and 5 of `openspec/changes/archive/2026-12-10-cross-organize/`): the screen is split, from the top, into the sections 「自分の変更」 (my changes), 「リポジトリの状態」 (repositories), 「自分の PR (まだ yugao にない)」 (my PRs not in yugao yet), 「PR 予定」 (planned PRs) and 「ほかの人の PR」 (others' PRs, holding 「あなたに依頼」 (asked of you), 「チームに依頼」 (asked of your team) with per-team subheadings `owner/slug` and 「どのチームか分かりません」 (team unknown), and 「指定なし・見るだけ」 (no one asked)), and every section has a heading line (`▾ 自分の変更 3`). `▾` marks an open section and `▸` a folded one; the number is how many lines the section has (the count on 「チームに依頼」 is the number of PRs, not counting the same PR twice). Sections without lines are not shown (「ほかの人の PR」 is, to say why nothing was read). The cursor stops on headings too. `enter` or `z` on a heading folds or opens its section. `z` on a line folds the innermost section it is in and moves the cursor to that heading. `Z` folds every section if any is open, and otherwise opens them all. At first only 「指定なし・見るだけ」 is folded. What is folded is remembered only while yugao is open (it stays after entering a repository and coming back) and is not written to a file (when other people's PRs are read again, the folded state of teams that disappeared is discarded, and newly added teams start open). When the screen opens and on `home`, the cursor is on the first line that is not a heading; `G` and `end` go to the last line that is not a heading (`ctrl+f` and the like count headings as lines). `x` on a heading shows 「リポジトリの行で押してください」 (press it on a repository's line).
- **Filters (`r`, `u`, `/`, `esc`)** (the design is in chapter 2 of the same change): `r` filters by the line's repository (also on 「変更なし」, 「データなし」 and 「読めません」 lines), and `u` by the line's author. On another person's PR, `u` filters by that login; on your own change, your own PR or planned PR, by "you". It is refused on a PR whose author is not known (`?`) and on lines with no author. If the same filter is already on, pressing the key on any line takes it off. Pressing it on a heading shows 「行の上で押してください」 (press it on a line). The `/` text still matches a part of names, branches, titles and logins; a single word that starts with `@` and has no space, such as `/@ali`, matches only the start of the author's login (case is ignored; `/@me` and your own login mean "you"; your login is known once other people's PRs were read from GitHub). The three work together and on every section. While filtering by author, the 「リポジトリの状態」 section is not shown. While filtering, the top of the screen shows `絞り込み: リポジトリ api (acme/api) ・ 作者 @alice ・ 文字 "cache"    r・u・esc で戻す` (filter: repository, author, text; r/u/esc to undo), headings show "matches / all" (`▾ 自分の変更 1 / 3`), and sections with no matching line are not shown (with none at all, 「絞り込みに合う行はありません」, no line matches). Changing a filter moves the cursor to the first line that is not a heading. `esc` takes off all three (folded sections stay; `esc` while typing `/` clears only the text). Filters are not remembered; they stay only when you enter a repository and come back. When the filtered repository is no longer registered (`x`, another process), the filter is taken off with 「<name> の登録がなくなったので、絞り込みを戻しました」. The counts at the top right are always of everything.
- **`enter`**: on a change's line, enters that repository and opens the overview. On 「変更なし」 (no changes) and 「ほか n 件」 (n more) lines, opens the list. On a line in your own PRs or planned PRs, starts its review after a confirmation ("My PRs (not in yugao yet)" and "Planned PRs" below). In the list of a repository you entered, `esc` (with no filter) goes back to the cross-repository screen. It does not go back while sending. If a background pull-in is running, it waits for it to finish before going back. `q` quits yugao.
- **State lines**:

| Line | `enter` |
|---|---|
| 手元にありません (not found locally) | Registered repository not here yet. Found under a ghq root, it asks "found in …; write the place into the registration?" (`y` writes it); otherwise the fetch confirmation (without `r`), then the same confirmation as "no data" once fetched. `enter` on a line of your own PR or another person's PR of such a repository also fetches it first, then starts (another person's PR after the "makes the data" confirmation below) |
| bare・worktree n | Bare repository. Shows the screen to choose a worktree (with only one, goes straight in; "Choosing a bare repository's worktree" below) |
| データなし (no data) | Asks "make yugao's data in api and open it (makes .git/yugao)?"; only on `y`, after git checks it opens, the store is made and it enters (a store put there after the check is not opened) |
| 版が違います (古い yugao のデータ) (different version: data from an older yugao) | Shows a confirmation screen, migrates with `y`, then enters ("Migrating an old-version store and entering" below) |
| 版が違います (新しい yugao のデータ) (different version: data from a newer yugao) | Does not enter. Open it with a newer yugao |
| 読めません: <reason> (cannot read), 見つかりません (not found) | Does not enter (a symbolic link, a different owner, an invalid `.git` file, `commondir` or `core.worktree` present, permissions too wide, too large, wrong shape, the same repository registered twice, timeout, and so on) |

- **Pulling in your own PRs**: when the cross-repository screen opens, on `g`, and every 5 minutes while it is open, it pulls in the changes with opened PRs (PRs that are open) in the registered repositories. It writes only to stores whose version is exactly this yugao's, that already exist, and that have no views or triggers (it does not create or migrate them). It runs no git commands. Changes pulled in (by any process) less than 4 minutes ago (automatically) or 60 seconds ago (`g`) are skipped. Up to 30 changes at a time, one by one. It does not pull in a change whose `owner/name` differs from the registration or whose PR link signature does not match (the reason is shown at the right of the line). The positions of threads whose local head differs from GitHub's head are fixed by the pull-in when you enter that repository.
- **Other people's PRs**: the lower section shows open PRs by other people in the registered repositories (those with a GitHub `owner/name`), split into 「あなたに依頼」 (requested from you), 「チームに依頼」 (requested from your team) and 「指定なし・見るだけ」 (no request, view only). They are only read from GitHub and saved nowhere. They are read on opening, on `g` and every 5 minutes; `g` within 60 seconds is refused. 「チームに依頼」 is split into subheadings by the requested teams you belong to (`owner/slug` in alphabetical order, up to 50). A PR requested from multiple teams of yours appears under each with your other teams shown as `+slug`, and is counted once in 「チームに依頼」; PRs that match none go into 「どのチームか分かりません」 (team unknown) at the end. Team requests are decided with GitHub's search `review-requested:@me` and your teams by reading organization teams, so without the `read:org` scope on the gh token they may not be confirmable (for an owner whose teams cannot be confirmed, all requested teams are shown as subheadings with 「入っているチームを確かめられないので、依頼されたチームをすべて出しています (owner: …)」 on the 「チームに依頼」 heading, automatic re-reads skip asking for organization teams for the rest of the process, and only `g` tries again; when team requests themselves cannot be confirmed, they are shown under "no request" with a `チーム?` (team?) mark, the section heading says why, and no team subheading is created; run `gh auth refresh -s read:org`). `enter` on a line starts reviewing that PR ("Reviewing other people's PRs" below). If you already have an open change for that PR, the line shows `▸ レビュー中` (reviewing), and `enter` enters that repository and opens the overview. There is no key to open it in the browser.
- When GitHub's rate limits (429, secondary limits) are hit, pulling in your PRs and reading other people's PRs together pause, starting at 1 minute and doubling up to 15 minutes. When less than 20% of the quota is left, the cross-repository screen stops asking until the reset time.

### Migrating an old-version store and entering

Pressing `enter` on a 「版が違います (古い yugao のデータ)」 (data from an older yugao) line shows the current version and the version it will be migrated to, that an older yugao cannot open it after the migration, and that a copy is kept in `<repository>/.git/yugao/backups/`. Only on `y`, it checks the path, `.git/commondir`, the common directory git found, the store's type and permissions, the opened file, that there are no views or triggers, and that the version is the one it showed; then it makes the copy, migrates, and opens that repository's list. No keys are accepted while migrating.

- If the copy cannot be made, nothing is migrated. The migrations are committed together at once, so if a migration step fails, the store stays at its old version; it shows which step failed and the copy's file name, and does not enter. If another yugao holds the write lock, it does not migrate. If the version changed after the confirmation screen, it does not migrate.
- To go back: stop every yugao (the TUI and MCP servers, including those inside a sandbox), move that repository's `.git/yugao/yugao.db` and the `yugao.db-wal` and `yugao.db-shm` next to it out of the way, and put the copy from `backups/` in place under the name `yugao.db` (anything written after the migration is lost). If an agent inside a sandbox uses an old yugao, upgrade that first.

### My PRs (not in yugao yet)

Open PRs you created on GitHub that are not linked to a yugao change yet are shown in the 「自分の PR (まだ yugao にない)」 (My PRs not in yugao yet) section, and their reviews can be started from there (the design is in chapter 4 of `openspec/changes/archive/2026-12-10-cross-organize/` and chapters 2 and 8 of `design-read.md`).

- **How they appear**: within the same GitHub read as other people's PRs (on opening, `g`, and every 5 minutes; includes the `author:@me` search, so the number of queries does not increase and nothing is saved anywhere), it shows open PRs you authored in registered repositories that are not from a fork and are not linked to any unclosed change in that repository's store. Repositories without a store show all of them; repositories whose store is of another version or cannot be read show only the count 「確かめられない自分の PR n 件」 (unconfirmable own PRs) (when the same `owner/name` is registered under multiple names, the union across all of their stores decides). PRs from a fork show only the count 「fork からの PR n 件は出していません」 (fork PRs not shown). A PR whose branch matches a worktree in planned PRs appears only here, with `worktree <relative path>` at the end of its line. When other people's PRs have not been read or cannot be read, the section is not shown.
- **Starting (`enter`)**: `enter` on a line opens a confirmation screen showing the PR number, head, base and title (and, for a repository without a store, that `.git/yugao` will be created). Only on `y`, it enters that repository's screen the same way as a change's line, reads GitHub again by that head and base (so PRs older than `N`'s newest 50 can also be started), starts a change as `user:tui`, links it, pulls it in, and opens its overview. Nothing is written to GitHub.
  - For a repository without a store, it checks with git that the local head branch exists and that the review can start on the PR's base before creating `.git/yugao`. If a store appeared after the confirmation, it neither creates nor migrates and says 「<name> にデータができました。読み直します」 (data appeared; reading again); with an old-version store it does not start and says 「先に enter で移してください」 (migrate with enter first).
  - If the repository differs from the registered `owner/name`, the PR closed, another PR took its place, it is already linked (its overview opens), or the local head branch is missing, it does not start and says why.

### Choosing a bare repository's worktree

A bare repository (form 1: `P/.git` is bare; form 2: `P/.bare` with a `P/.git` file saying `gitdir: ./.bare`; form 3: `name.git`) has no work tree, so it is gone into by one of its worktrees (the design is chapter 3 of `openspec/changes/archive/2026-12-14-ghq-anywhere/design-tui.md`).

```
 infra (acme/infra) の worktree を選ぶ                                    bare・データあり
 ────────────────────────────────────────────────────────────────────────────────────
 ▶ main        main            既定のブランチ
   feat-x      feat-x
   fix-12      fix-12          変更 1
   対象外 1 件 (gitfile が別のリポジトリを指す など)
 enter 開く  esc 戻る
```

- **What is listed**: the worktrees right under `P` and the places added with `p` (forms 1 and 2), or right under the absolute places set with `p` (form 3), found as planned PRs are (no git runs). Adding `P`'s parent (ghq's owner folder) lists the `<name>-wt-<branch>` folders kept beside it too. A place that cannot be used (a link, another user's, unreadable) is left out alone and counted as 「使えない置き場所 n」 (unusable places). Only those whose `.git` points to that bare repository's `worktrees/<id>` and leads back are listed; those pointing to another repository are counted as 「対象外」 (excluded). Form 3 without a place says 「worktree の場所が決まっていません (p で決めてください)」 (the place of the worktrees is not set). With only one worktree, it goes straight in without the screen; with none, it says 「worktree がありません (git worktree add で作ってください)」 (no worktree; make one with git worktree add) and does not go in.
- **The cursor at first**: the worktree gone into before in this yugao, then the worktree of the branch the bare repository's `HEAD` names, then the first.
- **`enter`**: the chosen worktree is checked again, and it goes in only when git answers the same common directory there as was read (if the worktree's `.git` was changed to point to another repository after the check, it does not go in). The store is under the bare repository's folder (`.git/yugao`, `.bare/yugao`, `name.git/yugao`), with the same confirmations as 「データなし」 and 「版が違います」 in the table above (「データなし」 says `<.git, .bare or name.git>/yugao` is made). `esc` goes back to the cross-repository screen.
- **From the rows**: a change's line goes into the worktree of its branch when there is one, else through this screen. A planned PR's line starts in its worktree, and your own PR's line in the worktree of its head branch (else through this screen).

### Planned PRs (starting from a worktree)

Branches you are working on in worktrees but have not started a yugao review of are shown in the 「PR 予定」 (planned PRs) section, and their reviews can be started from there (the design is in `openspec/changes/archive/2026-12-09-cross-planned/`).

- **The default place (`P`)**: not shown at first (bare forms 1 and 2 look right under the repository without one). `P` opens an entry (`.worktrees` to begin with), and `enter` saves it. The value is a path relative to each registered repository (1 to 3 names, none of them `.git`) and is the default of every registered repository (not of bare forms 1 and 2). It is written only in this computer's settings (`[planned] worktrees` in `repos.toml`); nothing is written to the repositories or the worktrees. With a place set, `P` asks 「PR 予定を出さないようにしますか」 (stop showing planned PRs?): `y` removes the setting, `e` changes the place. When the registration cannot be used (a broken `repos.toml`, and so on), it is refused as `a` and `x` are.
- **A repository's own place (`p`)**: sets the places of the line's repository (that entry's `worktrees` in `repos.toml`) in an entry. Empty takes the entry's value away and puts the default back. A normal repository takes one relative path. Bare forms 1 and 2 (`.git`, `.bare`) always look right under `P`, and take up to 8 more places separated by `,` (`.`, relative or absolute paths). Bare form 3 (`name.git`) takes up to 8 absolute paths separated by `,`. An absolute place may not be the home folder, `/`, the settings' or the state's folder, inside one, or a folder holding one.
  - The entry starts with the places now joined with `, `. When a place holds `,` or spaces around it, `p` cannot give it back as it is: fix it with `yugao repos set-worktrees`. `enter` without a change writes nothing. An empty element (`a,,b`) is refused.
  - With 2 places or more saved, an older yugao cannot read the registration (`repos.toml`); this is shown under the entry. When a place holds the way to `config.toml`, the MCP server's `[mcp] repos` can no longer be used: this is said first, and `enter` again saves.
- **Section**: between your own changes and other people's PRs, lines of `<repository>  <branch>  <the worktree's relative path>`. Shown are the worktrees directly under `<repository>/<place>` (for bare forms 1 and 2 always right under the repository and then every place added with `p`, for form 3 the absolute paths set with `p`), except the one on the branch a bare repository's `HEAD` names (it stands for the main work tree), whose branch has no change of yours in the repository's store (all of them in a repository without a store). Repositories whose store is of another version or cannot be read show no lines. They are in the registration's order, and within one repository in the order of the worktrees' folder names, up to 200 lines in all. The heading says 「PR 予定 n」. The `/` filter applies to repository names and branches (`↑`/`↓` still move while typing).
- **How they are found**: worktrees are found by reading a few small files only; no git runs and nothing is created. Used are only those whose `.git` file points to the repository's `.git/worktrees/<id>`, whose `commondir` there leads back to the repository's `.git` and `gitdir` to the worktree, and whose `HEAD` is `refs/heads/<branch>`. Symbolic links, other people's files and files too large are not used; only their counts are shown as 「対象外 n」 (excluded) and 「ブランチなし n」 (no branch, such as detached). Up to 50 entries and 1 second per repository.
- **Reading again**: on opening, `ctrl+r`, after `p` or `P`, on coming back from a repository's screen, when that repository's store changed, and every 30 seconds. GitHub is not asked (while your own PRs are read, a branch that also has a row under "My PRs" appears only there).
- **Starting (`enter`)**: `enter` on a line shows 「api の add-cache のレビューを始めますか」 (start reviewing add-cache in api?) with the head, the base (the repository's default branch) and the title (the branch name; it can be changed on the confirmation screen for opening the PR). For a repository without a store it also shows 「api に yugao のデータを作ります (.git/yugao)」 (yugao's data will be created in api). Only on `y`, it checks the worktree again and that its branch is the one shown, checks with git that the review can start (the branch has commits the base does not, and so on), then enters that repository's screen (the registered repository, not the worktree; for a bare repository, that worktree) the same way as a change's line, starts a change as `user:tui` and opens its overview.
  - If the branch changed, it says 「ブランチが変わりました」 (the branch changed); if there are no commits, it says why. Nothing is created and it stays on the cross-repository screen.
  - If a store appeared after the confirmation, it neither creates nor migrates and says 「api にデータができました。読み直します」 (data appeared in api; reading again). With an old-version store it does not start and says 「先に enter で移してください」 (migrate with enter first). If a change already exists, its overview is opened.

## Reviewing other people's PRs

Fetch a PR someone else opened and review it locally (the design is in `openspec/changes/archive/2026-12-06-review-others/design-theirs.md`). The only things written to GitHub are the reviews, replies and resolutions you approve on the `S` confirmation screen (the design is in `design-review.md`).

- **Starting**: `enter` on another person's PR line on the cross-repository screen (including the screen of pull requests and changes opened inside a repository), or `O` in a repository's list opened by the "every change" line (reads this repository's open PRs by other people from GitHub and lists them, split by how you were asked, the same as on the cross-repository screen), then choose one and `enter`. At the confirmation 「PR #34 (octocat: Fix parser) のレビューを始めます。head を取ってきます (チェックアウトしません)」 ("Start reviewing PR #34 (octocat: Fix parser). The head will be fetched (not checked out)"), press `y`; the PR's head is fetched, a change is created and the overview opens. If an open change already exists, it opens without asking. In a repository with no store the confirmation also says "yugao's data is made in api (.git/yugao)", and only on `y` the store is made, after checking that git opens the repository, and the review started (a store put there after the confirmation is not opened, and the start refused; `n` makes nothing). When the head could not be fetched, the store made stays, and `enter` again fetches it again. In a repository not here, this confirmation follows the fetch confirmation. In a bare repository, the "no data" confirmation comes after the worktree is chosen.
- **Fetching**: the PR's head and base are fetched to `refs/yugao/pr/<number>/{head,base}`. Branches, HEAD, the working tree and the index are not touched (nothing is checked out). The fetch happens in a temporary repository outside yours, so your repository's hooks and `filter.*` do not run. When your repository's own network settings (`core.sshCommand`, `url.*.insteadOf` and so on) would be used, it asks each time with 「⚠ リポジトリの中の設定 … を使って取ってきます」 ("will fetch using the repository's setting …"). A PR with more than 1,000 commits, or a pack larger than 512 MiB, is refused with 「大きすぎる PR です」 (the PR is too large). Up to 50 open changes per repository. A PR whose author is you is refused (start your own PRs with `N`).
- **List**: listed under your own changes with a mark like `○ PR #34 octocat`. When the author pushes, it shows 「新しい push」 (new push).
- **Overview**: shows the PR number, its author (a member of the repository, an outside person, or a bot) and the URL, and the mark 「⚠ 外部: 題・本文・コード・コミットメッセージは PR の作者が書いたもの」 ("⚠ External: the title, body, code and commit messages were written by the PR's author"). If the body has parts not visible on GitHub's page, it says so (`m` shows the raw text). The title and body are GitHub's and cannot be edited. You can write threads and hand them to the agent with `s`. `ctrl+r` pulls in, and `F` fetches a new push. `P`, `B` and `M` (keys for your own PRs) are not available.
- **When the author pushes**: if pulling in (on opening, every 5 minutes, `ctrl+r`) finds that the head on GitHub has changed, the new head is fetched and the threads' positions are moved onto it. The previous head and the commits threads point to are kept in `refs/yugao/pr/<number>/keep/` (up to 50). When your repository's own network settings are needed, it does not fetch automatically and shows 「新しい push があります。F で取ってきます」 ("There is a new push. Fetch it with F").
- **Drafting a review**: `c` on the diff screen opens an input under the cursor's line (or the `V` range) to draft a line comment to send to GitHub (its content becomes a local thread; only on the PR's whole diff). The input's heading is 「✎ 行のコメント (下書き) ・ a.go:3 ・ あなた」. Your overall opinion goes into a reply draft to the conversation thread (the review body). The conversation thread is created from the start even for PRs whose conversation has no comments yet, so you can write a body in your first review (write a reply from "conversation" (`会話`) in the comments' tab). A review with only a body and no line comments (comment, approve, request changes) can also be sent. `C` on the diff screen (a comment on the whole change) is a local thread and is not sent to GitHub. The agent can draft the same way with `draft_reply`, but cannot send. Line comment drafts, yours and the agent's, show their body under the line on the diff screen and on the thread screen, with who wrote them and a not-sent mark, like 「✎ ◆ agent:mcp:claude-code ─ 行のコメントの下書き (未送信)」 ("line comment draft (not sent)") (the comments' tab shows the first line). They are sent from the `S` confirmation screen. Ones removed from the pending review on GitHub show with 「!」 and 「届いていません」 (not reached). Reply drafts of GitHub threads placed on the diff show under their line the same way, as 「返信の下書き (未送信)」 ("reply draft (not sent)") (on your own PRs too).
- **Sending the review (`S`)**: `S` on the overview pulls in from GitHub and then opens the confirmation screen. It does not open if the author has pushed something new (fetch it with `F` first).
  - `p`, the way to send: send right away (create one review and submit it), or add to your pending review on GitHub (submit on GitHub). It starts with the way set in the settings.
  - `v`, the type: comment → approve → request changes (only when sending right away; it starts as comment). Only you can choose the type.
  - The agent's proposal (`propose_review` / `yugao review propose`): when the agent has proposed a type and a way to send, they are the first choice, and while the choice is the proposal's, the way-to-send and type lines are marked `[agent's proposal]` (it goes away when you change it with `v` or `p`, and comes back when you change it back). Below them, `agent:mcp:<name>'s reason: …` is shown on one line (up to 120 characters). An approve (`APPROVE`) proposal is not made the first choice (it stays comment); instead "⚠ the agent recommends approving. To approve, pick it with v" is shown. A proposal for a head before the author's push is not used, and the notes say "there is an agent's proposal for an earlier head (not used)"; when you approved a review after the proposal, they say "a review was sent after the agent's proposal". The proposal changing while the screen is open does not change your choice.
  - The screen and keys are those of "Sending replies" below (the screen before sending). `space` includes or excludes, `e` edits, `m` switches raw / rendered, and `y` approves and sends. A comment or a change request with no body and no line comments cannot be sent (only an approval can be empty). Up to 50 line comments are sent at a time.
  - If you have a pending review on GitHub, sending right away is not possible (switch to adding with `p`, or submit or delete it on GitHub). Line comments cannot be added to a pending review on an old commit.
  - After approval, and again just before sending, it checks the head, positions and body; if the author has pushed, it does not send and holds it (approve again with `S`). When it is unclear whether it was sent, it looks for the mark in the body on GitHub to reconcile, and never sends twice.
- **Replies and fixes on your threads** (the design is chapter 4 of `design-review.md`): when someone else (such as the author) replies to a GitHub thread you started, it gets a "replied" mark (「返事あり n」 on the list line, the overview, and the `▸ レビュー中` line on the cross-repository screen). Only threads you started whose last comment is not yours are counted (threads others started are not). If the author pushed after you started a thread, the thread shows 「新しい push」 (new push).
  - `enter` on a thread opens the response screen. The "diff of the fix" (`修正の差分`) at the bottom is the diff of that thread's file only, from the commit when the thread was started (GitHub's `originalCommit`) to the current head (up to 64 KiB; `F` shows all of it on the diff screen). If the original commit is not on your machine (lost to a force push), it only says 「元のコミットが手元にありません」 (the original commit is not here).
  - `e` drafts a reply (your drafts start in "send"; the agent's are put in with `a` or with `space` on the screen before sending). `x` chooses "resolve too" (`解決も`; only threads you started; threads others started are resolved by whoever started them). You can also resolve without replying. If you hand it to the agent (`s`), the agent can read the other person's reply and the diff and answer "it is fixed / not yet", but it cannot choose to resolve.
  - Sending is done from the `S` confirmation screen. Items appear as "reply to a thread" (`スレッドへの返事`) and "resolve" (`解決にする`) rows; `space` includes or excludes them and `x` toggles "resolve too" on a reply line. A resolution can be added only for threads that, when GitHub was read again on opening the screen, turned out to have been started by you (local records alone are not enough; just before sending, GitHub is asked again who started it). If there is no body or line comment and the type is comment, it sends only the replies and resolutions without creating a review. When adding to a pending review, the replies are added to it and resolutions arrive right away.
- **Closing**: when the PR is merged or closed, pulling in closes the change and deletes `refs/yugao/pr/<number>/`. `X` closes it at any time.

## Keys

| Screen | Keys |
|---|---|
| Everywhere | `?` help, `q` back (quits in the list), `ctrl+r` reload (reads the open change's head again and sends approved operations that have not been sent; on a change with an opened PR and on other people's PRs, pulls in from GitHub), `H`/`ctrl+o` back, `L` forward, `gh` the history ([below](#moving)), `ctrl+c` quit |
| Review screen (the overview's, the comments' and the diff's tabs) | `1`–`5` tabs (1 overview, 2 comments, 3 diff, 4 openspec, 5 agent), `gt`/`gT` next / previous tab, `esc`/`q` to the list ([below](#review-screen-tabs)) |
| The repositories (`R`) | `j`/`k`/`ctrl+f`/`ctrl+b`/`ctrl+d`/`ctrl+u`/`home`/`G`, `enter` go into the repository, `esc`/`d`/`R` back to the dashboard, `/` filter by name, `a` register, `x` unregister the line's repository, `p` the line's repository's place of planned PRs, `P` the default place of planned PRs, `g` read GitHub again, `ctrl+r` reload, `W` the keys for approving in the browser |
| Dashboard | `1`-`4` and `h`/`l` sections, `@` ask the agent, on 4 (approvals) `}`/`{` next/previous request, `a`, `e`, `x` and `enter` on a result, `S` the confirmation before sending and `c` cancel a request, `j`/`k`/`home`/`G`/`ctrl+d`/`ctrl+u`, `]u`/`[u` and `]r`/`[r` next/previous PR with a new reply / awaiting your reply, `s` order, `p` preview, `gt`/`gT` the preview's tab, `a`, `e`, `x` and `]p`/`[p` the proposals on the preview's agent tab, `enter` open, `g` read GitHub again, `ctrl+r` reload and sort again, `R` the repositories, `a` register the repository opened in (inside one not registered) |
| Screen of pull requests and changes (no longer opened) | `j`/`k` and the like, `enter` open (on a heading, fold / open), `z`/`Z` fold, `u` filter by author / undo, `/` filter (`/@login` for the author), `esc` clear the filters, or back to the screen to choose a repository, `p` this repository's place of planned PRs, `x` unregister this repository, `g` read GitHub again, `ctrl+r` reload, `W` the keys for approving in the browser |
| Summary (no longer opened) | `j`/`k`/`ctrl+f`/`ctrl+b`/`ctrl+d`/`ctrl+u`/`home`/`G`, `enter` enter (on a heading, fold / open), `z` fold / open a section, `Z` fold all / open all, `r` filter by repository / undo, `u` filter by author / undo, `/` filter (`/@login` for the author), `esc` clear all filters, `a` register, `x` unregister, `p` the line's repository's place of planned PRs, `P` the default place of planned PRs, `g` read GitHub again, `ctrl+r` reload, `W` the keys for approving in the browser |
| List | `j`/`k`/`ctrl+f`/`ctrl+b`/`ctrl+d`/`ctrl+u`/`gg`/`G`, `enter` open, `/` filter (`↑`/`↓` still move while typing), `r` pull in PRs, `N` start from an existing PR, `O` other people's PRs (choose one to start reviewing), `W` the keys for approving in the browser ([web.md](web.md)) |
| Overview | `@` ask the agent ("Asking the agent" below), `A` the agent's tab ("The conversation with the agent" below), `d` the diff's tab, `t` the comments' tab, `C` comment on the whole change, `s` hand over to the agent, `T` take back, `X` close the change, `m` rendered / raw description and summary, `P` open a PR (approve again when held or failed), `r` send / retry, `x` discard a held or failed operation, `o` open the PR in the browser, `B` link an existing PR (for open changes, and changes whose PR link cannot be confirmed), `j`/`k`/`gg`/`G` scroll. On changes for other people's PRs: `ctrl+r` pull in, `F` fetch a new push, `S` send the review |
| Diff | `A` show / hide the conversation beside it (while shown, `i` writes about the cursor's line and `a`, `e`, `x` act on the proposal; "The conversation beside the diff" below), `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G`, `:42` line 42 on the right (or the nearest), `n`/`N` file, `}`/`{` thread, `V` range, `c` comment (opens an input under the line: on other people's PRs a line comment draft to send to GitHub, on your own change with an opened PR a local memo; `ctrl+g` in the input asks the agent about the line), `C` comment on the whole change, `enter` thread, `R` range (whole / since last time), `F` diff of the thread's fix commits (on other people's PRs, the diff of that file since the thread was started; `esc` goes back), `f` file list, `t` show / hide the file tree (under a width of 100; from 100 it is always shown), `z` fold threads, `p` Markdown preview (for `.md` and `.markdown`). Opened with `enter` from the screen before sending, `}`/`{` move over the comments being sent only, and `H`/`esc` go back |
| Preview | `j`/`k` block, `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G`, `c` comment on a block, `C` comment on the whole change, `enter` thread, `}`/`{` thread, `m` rendered / raw, `p` back to the diff |
| Comments' tab | `j`/`k` and `}`/`{` next / previous thread, `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`home`/`G`, `]u`/`[u` next / previous new reply, `]r`/`[r` next / previous thread awaiting your reply, `s` order (by state / by time), `f` filter by a mark (the next mark), `F` drop the filter, `enter` open, `d` that line on the diff's tab, `r` write a reply, `X` resolve, `c` comment on the whole change, `m` rendered / raw |
| Thread | `A` the agent's tab (this thread's proposal picked), `r` reply, `e` edit a draft, `D` delete a draft, `x` resolve / reopen, `F` diff of the fix commits, `m` rendered / raw |
| Confirmation screen | `y` approve and send, `e` edit title and body, `D` draft PR or not, `t` include / remove the Asana link, `r` enter / leave the reviewers section (inside it, `j`/`k` and `space` include / exclude), `+` add a reviewer, `d` unreviewed diff / back to the body, `m` rendered / raw body, `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`, `esc` cancel |
| Input box | `ctrl+s` save as draft (kept, in the conversation), `ctrl+e` editor ([below](#editor)), `ctrl+p` check the rendering / back to input, `esc` cancel |
| Overview (change with an opened PR) | `j`/`k` choose a thread, `enter` open (a GitHub thread opens the response screen), `n` don't hand over (auto → don't hand over → hand over), `ctrl+r` pull in, `s` hand over (also shows the number of threads not handed over; after handing over, shows one line to paste to the agent), `c` copy that line, `T` take back, `S` send replies (approve again when held or failed), `o` open the PR, `X` close the change (when the PR was closed or merged, or its link cannot be confirmed; unsent operations are discarded), `F` fast-forward (pull in commits that exist only on the GitHub branch), `M` merge (the confirmation screen opens only when the conditions are met; approve again when held or failed), `E` rewrite the title and body (check the proposal and approve it; approve again when held or failed) |
| Before sending (`S`) | `y` approve and send (or add), `p` way to send, `v` type (other people's PRs: comment, approve, request changes), `space` include / exclude, `+` all (not the proposals), `-` none, `x` "resolve too" on a reply line (other people's PRs), `enter` the row's line on the diff, `a` add a reviewer (your PR), `e` edit the text, `d` unreviewed diff (your PR), `m` raw / rendered, `j`/`k` rows, `ctrl+d`/`ctrl+u` scroll the whole text, `tab` list / whole text (under a width of 100), `esc` cancel |
| merge | `y` approve and merge, `1`/`2`/`3` method (merge commit, squash, rebase), `j`/`k` scroll, `esc` cancel |
| Rewriting the title and body | `y` approve and send, `e` edit (it becomes your proposal), `d` diff / whole, `x` discard the proposal, `j`/`k` scroll, `esc` back. When it does not open: `e` write it again on GitHub's current title and body (only when GitHub changed after the proposal) |
| Response screen | `A` the agent's tab (this thread's proposal picked). Shows the comment (GitHub), the local discussion, the reply draft and the diff of the fix (side by side from 120 columns, from top to bottom when narrower). `a` include in / exclude from "send", `x` resolve too when sending (only threads you started; threads others started are resolved by whoever started them, so pressing it shows 「解決はスレッドを立てた人が行います」, "the person who started the thread resolves it"), `e` edit (in the reply section, the reply to send to GitHub; writes one if there is none), `r` write a reply, `X` resolve (as on the comments' tab), `v` switch the fix's diff between "the commit that changed this line" and "from the comment to now", `enter` this line on the diff's tab, `Q` ask the agent (local; not sent to GitHub), `D` delete, `s` hand over, `n` don't hand over, `tab` section, `F` the whole diff of the fix, `]u`/`[u` and `]r`/`[r` next / previous thread, `m` rendered / raw, `o` open on GitHub, `j`/`k`/`ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b`/`gg`/`G` scroll. External comments show the kind of author (you, collaborator, outside person, bot) and a note; HTML comments that are not visible on GitHub (other than yugao's matching marker) are marked ⚠ |
| Fast-forward | `y` pull in, `j`/`k` scroll, `esc` cancel |
| Agent's tab | `i` write, `a` accept, `e` edit, `x` throw away, `]p`/`[p` next / previous proposal, `d` its line in the diff, `j`/`k`/`G` scroll the conversation ([below](#the-conversation-with-the-agent-5-a)) |

- `ctrl+f`/`ctrl+b` move a screen down / up, and `ctrl+d`/`ctrl+u` half a screen. On the overview and a thread they scroll; on the list, the comments' tab, the file list, the history list (`gh`), the cross-repository screen and the screen to register repositories, they move the cursor by the number of rows shown and stop at the ends. They do nothing inside an input (a comment, a filter and so on).

## Moving

On the repository's screens (the list, the overview, the comments' tab, a thread, the diff, the preview), the places you moved to are remembered. The design is chapter 3 of design.md in `openspec/changes/tui-redesign/`.

- **History**: changing the screen, the tab, the change, the diff's file or the thread records the place (up to 100; `j`/`k` and scrolling record nothing, they rewrite the cursor and the scroll of the place on show). `H` or `ctrl+o` goes back one, `L` goes forward one. The place gone back to has its row, its scroll and the list's filter back (the first row when its row is gone). Moving somewhere else after going back drops the places ahead (as a browser does). The history is not saved to a file.
- The right of the bottom line says where they go, like `H ← 概要 feat/x ・ L → 差分 a.go` (narrower than 100 columns, the kind alone, like `H ← 概要`).
- `gh` opens the list of the history (`●` is the place on show); `enter` goes to a place. The place of a change that was closed or is gone is grey with 「もう開けません」 (cannot be opened any more) and is not gone to. `H` and `L` pass over it and say 「この変更はもう開けません」.
- **Keys of two letters**: `gg` first, `gh` the history, `gt`/`gT` next / previous tab, `]u`/`[u` and `]r`/`[r` next / previous thread (on the response screen in the order of the GitHub threads; on the comments' tab, the threads with a new reply / awaiting your reply). The first letter shows the choices in the bottom line; without the second within a second, they go.
- `:42` (the diff): goes to line 42 on the right (the head). For a line the diff does not show, it goes to the nearest and says so. `esc` stops.
- While typing in an input, the list's filter or a reviewer's name line, `H`, `L`, `g` and the like are typed as letters.
- Changed from the version before: pulling in from GitHub moved from `g` to `r` on the list and to `ctrl+r` on the overview; linking an existing PR and checking a link proposal moved from `L` to `B`; the next / previous thread moved from `]`/`[` to `}`/`{` on the diff and the preview, and to `]u`/`[u` on the response screen.

## Review screen tabs

Opening a change shows the review screen with its tabs. The design is chapters 1, 2 and 6 of design-review.md in `openspec/changes/tui-redesign/`.

```
 1 概要 │ 2 コメント 5 │ 3 差分 4 │ 4 openspec │ 5 agent                1-5・gt/gT ・ esc 一覧へ
```

(`概要` = overview, `コメント` = comments, `差分` = diff, `esc 一覧へ` = esc to the list.)

- `1`–`5` and `gt`/`gT` change the tab. Changing the tab does not stack screens, and the history (`H`, `L`) records it. `esc` and `q` go back to the list from any tab (with a range chosen on the diff, they end the range first).
- The numbers by the headings are the threads for the comments, the files for the diff and the changes found for openspec. When no openspec change is found, the openspec tab is grey (`4` opens it and says none was found; `gt`/`gT` pass it over). The agent's number is its proposals. Narrower than 100 columns, the headings are short, like `1概要 2コメ5 3差分4`.
- **The overview's tab**: on the left, the PR's description, drawn (the title and description of the PR as last pulled in; 「まだ読んでいません」 (not read yet) before the first pull; before the PR, the change's description). On the right, GitHub, CI, the reviewers, the approval and what was sent, and the files (long lines on the right wrap). Below both, the whole width: a published change's GitHub and local thread lists (`j`/`k`, `enter`) and the commits. Narrower than 100 columns, the right comes under the left.
- **The comments' tab** (`t` on the overview opens it too): the open change's threads in one list. The top line has the number of each mark and the filter (`f` the next mark, `F` drop it), and the order (`s`) on the right.
  - The order is "by state" (the default: sections for awaiting your reply, new reply, awaiting their reply, fixed, the rest and resolved; comments on no line last) or "by time" (by the first comment; line threads have the lines around them in the diff).
  - A row shows the three columns of marks (`●` new reply; `!` awaiting your reply / `…` awaiting their reply / `✓` resolved; `+` fixed), the place, who started it → who wrote last (from 100 columns), how long ago, and the first line of the last comment. The marks come only from the thread's state (chapter 3 of design-review.md): a comment whose text says 「● あなた:」 does not make a mark.
  - From 120 columns, the right side shows the people of the PR and the selected thread's place, count and marks.
  - Selecting a row does not change the seen mark. `enter` opens the thread (a GitHub thread on the response screen, a local thread on the thread screen) and `●` goes away.
  - A comment's text is shown up to 64 KiB; past that, 「… (64 KiB で切りました。続きは o でブラウザで)」 (cut at 64 KiB; `o` shows the rest in the browser) is shown.
- Opening the review screen remembers the change's head as "the head seen last". When you open it again after the head moved, the tab bar shows 「前に見た: a1b2c3d」 (seen last) on the right (from 100 columns).
- **The diff's tab**: the file tree on the left (by folder, with the numbers of `✎` drafts, `●` GitHub threads and `◆` the agent's proposals). Narrower than 100 columns, `t` shows and hides it. The line comments are told apart by their line: a draft has a thick yellow `┃` and 「未送信」 (not sent), a sent comment or a GitHub comment a thin grey `│`, a draft the agent wrote (its proposal) a purple `◆`. The right of a thread's heading shows who started it (author, you, reviewer, bot, agent) and its marks (`●` new reply, `!` awaiting you, `…` awaiting the other, `+` fixed, `✓` resolved).
- **The openspec tab** (the design is chapter 7 of design-review.md): openspec changes, up to 8, are found from the `openspec/changes/<name>/` and `openspec/changes/archive/<name>/` paths written in the PR's description and GitHub comments (the newest 200), and from change names in backquotes (only those in the repository). A name is up to 100 characters of `a-z`, `0-9`, `.`, `_`, `-`; one with `..` is not picked up.
  - The left shows the tree of the change's folder and files (`.md` only, depth 4, up to 64 files), and under it where the change was found (which line of the PR's description, which line of whose comment). By a file are the counts of the boxes of `tasks.md` (`5/8`) and `差分にあり M` (in the diff), `差分になし` (not in the diff), `この PR で消した` (deleted in this PR), `リンク` (link) or `submodule`.
  - Files are read from git's objects, not from the work tree: a file in the PR's diff from the PR's head, one deleted in the diff from the merge-base, others from the remote-tracking default branch (or the local default branch when there is none). When the default branch is not here, only the files in the diff are listed. Symbolic links and submodules are not read (「読めない種類のファイルです」). A file is read up to 256 KiB and shown up to 64 KiB.
  - `j`/`k` choose a file and `enter` opens it on the right (narrower than 100 columns, the content is shown alone and `tab` goes back to the tree). `tab` moves between the tree and the content, where `j`/`k` and `ctrl+d`/`ctrl+u` scroll. `m` is the raw text, and `d` goes to the file in the diff's tab (only for a file in the diff).
  - Opening `tasks.md` shows its progress (`■■■■■□□□ 5/8`) and the boxes ticked in this PR (`+ 1.3 …`, when the file is in both the merge-base and the head) at the top.

## The conversation with the agent (`5`, `A`)

On the review screen, `5` (the agent's tab) is the conversation with the agent connected over MCP. What is said is kept in the local store only and never sent to GitHub. The agent reads it with `list_messages` and answers with `post_message` ([mcp.md](mcp.md)). `A` on the overview, a thread and the response screen opens the agent's tab (from a thread, with that thread's proposal picked).

```
 agent との会話                                       │ 提案 (2 ・ 受け入れ待ち 1)
 あなた 12/17 10:00                                   │ ▶ 1 limiter.go:30 止める側に倒し…   受け入れ待ち
    PR 全体を見て                                      │ ▸ 2 レビュー全体のコメント 全体…    ✓ 受け入れた
 ◆ agent:mcp:claude 12/17 10:03                       │ ── 選んだ提案 ── limiter.go:30
    limiter.go:30 を指す                               │   store のエラーのときは止める側に…
    4 点を見ました。一番重いのは…                      │
```

- On the left the conversation (in the order said; a message pointing at a line shows `path:line を指す`, points at), on the right the agent's proposals (drafts to GitHub the agent wrote, not sent) and the whole text of the one picked. Narrower than 100 columns, the proposals are above and the conversation below.
- `i` write (in the input box, then `ctrl+s`; only kept in the conversation).
- `a` accept: the proposal picked goes into what is sent. The agent can no longer rewrite an accepted proposal. The writer recorded stays the agent.
- `e` edit: opens the input box with the proposal's text. Saving accepts it, written as yours (the agent's text stays in the conversation as 「直して受け入れた提案」, edited and accepted).
- `x` throw away: deletes the proposal's draft. Its text stays in the conversation as 「捨てた提案」 (thrown away).
- `]p`/`[p` next / previous proposal, `d` its line on the diff's tab (a proposal on a line only), `j`/`k` scroll the conversation (`G` to its end).
- Only you accept, edit or throw away a proposal (the agent cannot, from MCP or the CLI).

### Asking the agent (`@`)

On your own published change and on another person's PR under review, `@` on the overview and on the dashboard's row queues a request to the agent connected over MCP (the design is `openspec/changes/tui-redesign/design-agent.md` sections 3 and 4). The field "ask the agent" (what can be asked, and how the last request went) shows at the top right of the overview and in the dashboard's preview.

- On your own PR, `r` drafts the replies: pick the threads (GitHub's, not resolved, not held back from the agent). Those awaiting your reply are put in at first (`tab` moves between the fields, `j`/`k` and `space` put a thread in or take it out).
- On another person's PR, `v` reviews the whole PR: no threads are picked.
- Write a note (up to 2 KiB, may be empty) and press `ctrl+s` to ask (`esc` cancels). The request stays in the conversation as yours, and the threads asked about are handed to the agent.
- A change has at most 3 open requests, one of each kind. A fix (`@f`) is not available yet.
- Only you ask. The agent takes a request (`take_request`), puts its proposals, and says it finished (`finish_request`). The agent cannot send to GitHub.

The dashboard's `4 承認待ち` (approvals) has a band for each request (`── ◆ 返信案 api #61 ・ time ・ note ・ state ・ スレッド n ・ 受け入れ待ち n ──`; the state is queued, the agent is on it, done, failed, withdrawn or canceled) with its results on rows below it (a reply draft with its thread's place and the comment it answers and the draft's first words, a line proposal with its place and first words, the ones thrown away from the conversation; on the right `受け入れ待ち` waiting, `受け入れた` accepted, `直して受け入れた` edited and accepted or `捨てた` thrown away). Below them are the approvals waiting as in `approval list` (`── 送り出し …`; `● あなたの番` your turn, `⏸ 保留` held, `✗ 失敗した` failed). All of it is in the store only: nothing is sent to GitHub yet. `j`/`k` pick the bands and the results, `}`/`{` go to the next/previous request. On a result `a` accepts, `e` edits (saving accepts it) and `x` throws it away (its text stays in the conversation), also with the preview hidden; `enter` opens its change with its thread shown. `enter` on a band opens its change on the agent tab. `S` opens the change's confirmation before sending (by the same rules as `S` on the review screen: on the agent's turn it is not opened and says why; a request does not change the turn). The preview of a band or a result is its change's agent tab showing that request's proposals and messages only (with the note and the agent's own word, not checked, above it). A request the agent took and did not move for 30 minutes shows `⚠` on its band and "maybe stuck (c cancels it)" in the preview. `c` cancels a queued or taken request (the agent cannot finish it then; pressing it again only says it is canceled already). The replies accepted go to GitHub only when you approve them on the confirmation before sending (`S`), as before.

### The conversation beside the diff (`A`)

`A` on the diff's tab shows the conversation beside the diff, and `A` again hides it (on the right from 120 columns, below when narrower). It shows the waiting proposal of the file on show (else another waiting one) and the conversation: the messages pointing at the file on show first, then the end of the others. The lines an agent's message or a waiting proposal points at are on a purple ground in the diff (when the range is the whole change).

- `i` writes pointing at the cursor's line (a line of the current head's side only; on a removed line it writes without a line and says so).
- `a`, `e` and `x` act on the proposal shown.

## Reloading, diff ranges and fix commits

- `ctrl+r` reads the head and merge-base of the open change's branch again. If they moved, the threads are moved to the positions in the new head (threads that cannot be placed become outdated), and fix commits are linked from commit trailers (`Yugao-Thread: th_…`). Trailers that could not be linked are shown with ⚠ on the bottom line. yugao does not fetch.
- `R` on the diff screen switches the range between "whole" (`全体`: merge-base to head) and "since last time" (`前回から`: from the head when you last handed it to the agent to the current head). Before you have handed it over, "since last time" is not available. If the previous head is not in the current head's history (the history was rewritten), it shows the whole diff and says so.
- In the "since last time" range, threads are shown at their current positions; threads on lines outside the range and threads on the deleted side (LEFT) are not shown (switch to whole to see them). Comments can be added only to lines on the head side (RIGHT) that are also in the diff of the whole change.
- Outdated threads are gathered under "outdated threads" at the top of the file, and every screen shows `outdated` before their state.
- A diff is read up to 16 MiB and 200,000 lines. Beyond that, the diff screen, the CLI and MCP refuse it with 「差分が大きすぎるので読みません (16 MiB・20 万行まで)。git diff で見てください」 ("the diff is too large to read (up to 16 MiB and 200,000 lines); view it with git diff"). If the diff passes the limit when `ctrl+r` re-places threads, line threads become outdated and it moves on.
- Fix commits are shown under the thread, on the thread screen, and in the overview's commit list (`→ th_…`). `F` on a thread (or on the thread screen) shows one diff that combines that thread's fix commits (from the parent of the first fix commit to the last fix commit; if other commits are in between, a note says their changes are included), and `esc` returns to the previous range and place. Comments cannot be added to a fix-commit diff. The preview (`p`) is available only when the range is whole.

## Markdown rendering

Thread comments, change descriptions and the agent's summaries are shown as rendered Markdown. `m` switches to the raw text. The choice is one for every screen and stays when you move to another (only the confirmation screens before sending switch inside the screen). The raw text shows the marks `>` `|` `-` `` ` `` `#` `*` grey (the only colors are yugao's; the text's own control characters are removed). Input boxes take raw Markdown; `ctrl+p` shows how it will look rendered.

- Links are not turned into terminal hyperlinks; the URL is always shown, as `text ⟨URL⟩`. Images are not fetched and are shown as `[画像: alt] ⟨URL⟩` (`画像` = image); HTML is shown as text.
- Rendering happens in the background. Until it finishes, the raw text is shown. Bodies over 65,536 bytes, nested more than 20 levels, with a table of more than 64 columns or 10,000 cells, with too much to render (estimated as the wrapped lines of paragraphs, list items and other blocks × their nesting depth × the screen width), with more than 3,000 link openings `](`, or taking more than 2 seconds to render are shown as raw text.
- The style is set with `ui.theme` in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`). `auto` (the default) follows the terminal's background; `dark` and `light` fix it. Environment variables and style files in the repository are not read.

## Editor

The editor `ctrl+e` opens from an input box is the first that is not blank of `ui.editor` in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`), `$VISUAL` and `$EDITOR`, or `vi` if none is set. The value is split on spaces into the command and its arguments (for example `editor = "code --wait"`). No shell is used. When the settings file can be written by someone else (not owned by you, `g+w` or `o+w`), `ui.editor` is not used and `$VISUAL` or `$EDITOR` is used instead (the status line says why after the editor closes).

## Markdown file preview

While looking at a Markdown file on the diff screen, `p` switches to a rendered preview of the whole file on the head side. `p` again goes back to the diff (to the lines of the block under the cursor).

- The cursor moves by Markdown block (paragraph, heading, code block, table, quote, horizontal rule; top-level lists by item).
- Marks on the left: `┃+` a block with added lines, `┃~` a block with changed lines (deleted and added lines next to each other), `┃ ` a block that overlaps only the context lines of the diff. Places where lines were only deleted show 「消えた n 行」 (n lines removed) between blocks.
- `c` adds a head-side (RIGHT) comment to the lines of the block that overlap a hunk of the (whole) diff. If two or more hunks overlap, it goes to the hunk with more added lines. The top of the input box says, for example, 「docs/design.md の 41〜42 行 (RIGHT) に付けます」 ("will be added to lines 41–42 (RIGHT) of docs/design.md"). Blocks without a mark cannot take line comments (use `C` for a comment on the whole change).
- Threads added in the preview appear on the same lines on the diff screen, and threads added on the diff screen appear under their block in the preview. Base-side (LEFT) threads appear under 「消えた n 行」, and outdated threads are gathered at the top.
- Files over 1 MiB and files with more than 5,000 blocks are not previewed. The file is read directly from git (`git cat-file`), without filters or text conversion.

## Confirmation screen (opening a PR)

Pressing `P` on the overview asks GitHub, then shows everything that approval will send.

```
 PR を出す ─ octo/hello
 GitHub     @you として作る
 push 先    https://github.com/octo/hello.git  リモートにブランチがない → 新しく作る
 base       main @ 1a2b3c4 (origin/main)
            ⚠ 手元の main は origin/main より 2 コミット後ろ
 head       feat/x @ 5d6e7f8
 種類       [ ] draft (既定はしない)                    (D で切り替え)
 題         a.go の 3 行と 4 行を変える
 Asana      [x] https://app.asana.com/0/0/1203455468597469   (t で外す)
            .worktrees/feat-x/.asana.json から
── レビューを頼む (2) ─ r で選ぶ ─ + で足す ──
  [✓] octocat                ◆ agent の案
  [✓] octo/core              ◆ agent の案     チーム
  [ ] hubot                  設定
      ghost                  ◆ agent の案            GitHub にいません
── push するコミット (2) ──────────
   5d6e7f8  three と four
 ⚠ 9a8b7c6  after the request  ← 最後に頼まれたあとのコミット (未レビュー)
── push のときに動くもの (承認の前に確かめてください) ──
   フック  .git/hooks/pre-push  (sha256:3f2a…, 412 バイト)
           ⚠ リポジトリの中・コマンドを動かす
   設定    core.sshcommand = ssh -i ~/.ssh/work
           (global ~/.gitconfig)
   ふつうの設定 (どのリポジトリにもあるもの・ほかのファイルの読み込み)
   設定    remote.origin.url = https://github.com/octo/hello.git  (local .git/config)
   設定    remote.origin.fetch = +refs/heads/*:refs/remotes/origin/*  (local .git/config)
   設定    includeif.gitdir:~/work/.path = ~/.gitconfig-work  (global ~/.gitconfig)
── 本文 (全文) ────────────────────
   …
── 注意 ───────────────────────────
   未解決のスレッドが 1 件あります (ローカルにだけ残り、PR には載りません)
   レビューしていないコミットが 1 件あります
```

The rows are: `PR を出す` (open a PR), `GitHub` (created as @you), `push 先` (push target; no branch on the remote → create one), `base` (⚠ your local main is 2 commits behind origin/main), `head`, `種類` (type: draft, off by default), `題` (title), `Asana` (from `.worktrees/feat-x/.asana.json`), `レビューを頼む` (request reviews: `agent の案` = proposed by the agent, `チーム` = team, `設定` = from the settings, `GitHub にいません` = not on GitHub), `push するコミット` (commits to push; ⚠ marks a commit after the last request, not reviewed), `push のときに動くもの` (what runs on push, check before approving: `フック` = hook, `リポジトリの中・コマンドを動かす` = inside the repository, runs a command, `設定` = setting, `ふつうの設定` = ordinary settings), `本文 (全文)` (body, in full) and `注意` (notes: 1 unresolved thread, kept only locally and not put on the PR; 1 commit not reviewed).

| Key | What it does |
|---|---|
| `y` | Approve and send right away (or add, when adding to a pending review) |
| `p` | Switch the way to send (right away / add to your pending review on GitHub; only for this approval) |
| `e` | Edit the title and body (the first line is the title; after a blank line, the body. `ctrl+e` opens the editor) |
| `D` | Make it a draft PR or not |
| `t` | Include / remove the Asana task URL in the body (only when there is an `Asana` row) |
| `r` | Enter / leave the reviewers section. Inside it, move with `j`/`k` and include / exclude with `space`. `r` or `esc` leaves the section (`esc` inside the section does not close the screen) |
| `+` | Type a person (`octocat`) or a team (`octo/core`) to ask for review and press `enter` to add. yugao asks GitHub about the name (read only, at most once a second); if it can be asked, it is added as a selected line. If the form is wrong, it is not found, or it is you, the reason is shown under the input |
| `d` | Diff of the unreviewed commits / back to the body |
| `m` | Rendered / raw body (what you approve is the raw body) |
| `j`/`k`, `ctrl+d`/`ctrl+u`/`ctrl+f`/`ctrl+b` | Scroll |
| `esc` | Cancel (nothing is queued) |

- "What runs on push" (`push のときに動くもの`) is the hooks that run on push and the git settings that run commands or change where things are sent. Items marked `⚠ リポジトリの中` (inside the repository) can be rewritten by an agent inside a sandbox, so check their content before approving ([github.md](github.md#protecting-against-an-agent-inside-a-sandbox)). Hooks and settings that name a command (`core.sshCommand`, `credential.*.helper` and so on) are marked `・コマンドを動かす` (runs a command). Values every repository has (the push remote's `url` when it is the same as the push target above, the default `fetch`) and `include.*` and `includeIf.*` outside the repository are shown last and dimmed as "ordinary settings" (`ふつうの設定`), without marks. This affects only how they are shown: the list contains everything, and everything goes into the approval's fingerprint.
- The `Asana` row: if the top of the worktree that has the head branch checked out contains asagao's `.asana.json` (`{"task": "<task gid>"}`), yugao builds `https://app.asana.com/0/0/<gid>` from the gid and shows the body with an `Asana: <URL>` line added at the end (included by default). The change's description itself is not rewritten. If the description already contains the same task's URL, it is not added. Because agents can also write `.asana.json`, symbolic links, files that are not regular files, files over 64 KiB, files of the wrong shape, and gids that are not numbers are not used; only the reason is shown (you can still approve). If you remove it with `t` and approve again, it stays removed. Even if `.asana.json` changes after approval, the URL sent is the approved one.
- The "request reviews" (`レビューを頼む`) section: the people and teams asked on GitHub to review after the PR is created. They come from the agent's proposals (`◆ agent の案`, set with `propose_reviewers` / `yugao review reviewers`; selected from the start), `[review] reviewers` in the settings (`設定`; not selected at first), and names added with `+` (selected). Names that are not on GitHub or cannot be asked are grey, show the reason, and cannot be selected. You yourself are not shown. Only teams of the organization that owns the repository are shown.
- Only selected lines go into the approval. If none are selected, no review is requested and only the push and PR creation are sent. The selection lives only on the screen; the agent's proposals are not rewritten. A proposal disappears once a request for that name has been sent.
- If GitHub refuses the review request, the PR stays created and only the request becomes `✗ 失敗` (failed) (「PR は出しました。レビューの依頼は送れませんでした…」, "The PR was opened. The review request could not be sent…"). Approving again with `P` opens the screen with the previous approval's selection carried over (names asked in the previous approval are selected as `前の承認` (previous approval), and agent proposals you excluded then are shown unselected).
- If the title, body, head or anything else changed after the screen was opened, it does not approve; it says 「画面を開いたあとに内容が変わりました」 ("the content changed after the screen was opened") and shows the screen again with the new content.
- Approved operations are queued locally; whatever could not be sent is sent the next time you open the TUI and on `ctrl+r`.
- How things are sent, and reconciling when it is unclear whether something was sent, are in [github.md](github.md).

### Reviewer settings

People and teams you always ask can be written in the settings (`$XDG_CONFIG_HOME/yugao/config.toml`, outside the repository); they then appear as candidates on both confirmation screens (not selected at first).

```toml
[review]
reviewers = ["octocat", "octo/core"]
```

- Users are login names (a leading `@` is allowed); teams are `<organization>/<team>`. Up to 50. Names of the wrong form, or 51 or more, are a loading error.
- The setting applies to all repositories. Only teams of the organization that owns the repository become candidates (teams of other organizations are not shown).
- The names are checked with GitHub every time the screen opens (read only).

### Send mode setting

The initial way to send on the sending replies confirmation screen can be written in the same settings.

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
── PR を出す ──────────────────────
 push ✓ → PR の作成 ✓ #13 https://github.com/octo/hello/pull/13 → レビューの依頼 (octocat, octo/core) ✓
```

(`PR を出す` = open a PR, `PR の作成` = create the PR, `レビューの依頼` = review request.)

`⏸ 保留` (held; for example, the content changed after approval) and `✗ 失敗` (failed; GitHub refused, or it could not be sent in 5 tries) come with a reason. Approve the current content again with `P`, or discard it with `x`.

## After opening a PR (responding to reviews)

A change with an opened PR shows the PR's state and threads pulled in from GitHub (when it pulls in, and the limits, are in [github.md](github.md#pulling-in-reading-github)).

### List

```
 ▶ ● あなたの番    feat/anchor-map → main   PR #12  変更の依頼  未対応 3  送る 2  CI ✗  3 分前
   ◆ エージェント   fix/termsafe → main      PR #15  レビュー待ち  未対応 0  CI ✓       12 分前に渡した
   ✗ PR 閉じた     feat/old → main          PR #10                                   3 日前
   ✓ merge 済み    feat/store → main        PR #9                                    昨日
```

- The verdict is `変更の依頼` (changes requested), `承認済み` (approved) or `レビュー待ち` (review pending). `未対応` (open) is the number of GitHub threads waiting for the agent, `送る` (send) is the number of reply drafts put in "send", and `CI` is `✓` success, `✗` failure, `…` running. `✓ merge 済み` means merged.
- When the PR link cannot be confirmed, it shows `結び付きを確かめられません (B)` (cannot confirm the link).
- When a background pull-in (including the agent's `sync_reviews`) brings in new comments from others, the top of the screen shows 「PR #12 に新しい指摘が 2 件」 (2 new comments on PR #12).

### Linking an existing PR (`B`) and starting from a PR (`N`)

PRs created outside yugao (in the browser or with `gh pr create`) can be handled too. Nothing is written to GitHub.

- `B` on an open change's overview: looks for an open PR in this repository with the same head and base branches, and asks 「… の PR #12「題」(feat/x → main) ・ 作った人 … と結び、取り込みます (y/N)」 ("Link to … PR #12 "title" (feat/x → main), created by …, and pull it in (y/N)"). If none or more than one is found, it says so. PRs from forks and PRs linked to other changes are not linked.
- Changes whose PR was opened by the stage-1 version have no link signature, so the overview shows 「PR の結び付きが確かめられません。B で結び直してください」 ("The PR link cannot be confirmed. Link it again with B"). They are not pulled in until you link them again with `B`.
- `N` in the list: lists open PRs (the newest 50) that you created from branches of this repository and that are not linked yet (if there is only one, it asks y/N). Choosing one starts a change with the PR's title, links it, and pulls it in. No detour of asking the agent to `start_review` is needed. Pressing `enter` on a line in 「自分の PR (まだ yugao にない)」 (My PRs) on the cross-repository screen starts with the same flow (reading again by head and base, so it can also start older PRs in repositories with many open PRs).

### An agent's link proposal (`B`)

When an agent is given the number of your own PR opened outside yugao with `start_review`, it makes a link proposal ([mcp.md](mcp.md#your-own-pr-link-proposal)).

- The overview shows 「取り込みの案: PR #42 (fix-cache → main・agent:mcp:claude-code・12/15 10:02)  B で確かめる」 ("link proposal: PR #42 ... check it with B"). While there is a proposal, `P` does not open a PR ("waiting for the link's approval; check it with B").
- `B` opens the confirmation screen (`link_pr`). It reads the PR again from GitHub when it opens and shows the repository, the PR's number and title, the branches, the head (GitHub's now), the author, and who proposed it when. If the head was pushed after the proposal, it says so (「案の後に push されています (案 abc1234)」). Nothing is sent to GitHub.
- `y` links it (signs the link) and pulls it in at once. If the PR changed after the screen opened (a push of the head, another author or token owner), it is not linked and you are asked to open it again with `B`. `d` discards the proposal (the change stays open). `esc` goes back.
- When it does not open (the PR closed, a fork, the author is not you, the PR is not the proposed one, no local branch, linked to another change, this repository is not the registered GitHub name), the reasons are listed and you are asked whether to discard the proposal with `d` or go back with `esc`.
- The proposal can also be approved in `yugao web` ([web.md](web.md)).

### Overview

```
 ─ GitHub ─ 取り込んだ 2 分前 ──────────────────────────────────────────────
   状態     開いている ・ 変更の依頼 (○ github:octocat)  ・ 承認 (○ github:hubot)
   CI       ✗ 失敗 2: test (ubuntu-latest) ✗、lint ✗
   head     GitHub 9f8e7d6 ・ 手元 c4d5e6f (2 コミット先、未 push)
 ─ GitHub のスレッド (未対応 1 / 送る 2 / 対応済み 1 / 渡さない 2 / 解決 4) ─────────
 ▶ ○ map.go:42       octocat  範囲の端が含まれていない…   ◆ 返信の下書き ✓送る ・ 修正 1   新
   ○ 会話            octocat  (変更の依頼) 全体として…     未対応                          新
 ─ ローカルのスレッド (未解決 1) ─────────────────────────────────────────────
```

(`取り込んだ 2 分前` = pulled in 2 minutes ago; `状態` = state: open, changes requested, approved; `CI ✗ 失敗 2` = 2 failed; `head`: GitHub vs local (`手元`), 2 commits ahead, not pushed; `GitHub のスレッド` = GitHub threads (open / send / addressed / don't hand over / resolved); `返信の下書き` = reply draft, `修正 1` = 1 fix, `新` = new; `会話` = conversation; `ローカルのスレッド` = local threads (1 unresolved).)

- The overview's tab shows a GitHub section on its right, and under it, the whole width, the threads split into GitHub and local ([Review screen tabs](#review-screen-tabs)).
- The "head" row shows whether the local and GitHub heads are the same, local is ahead (not pushed), GitHub is ahead, or they have diverged. When commits exist only on GitHub, the sending replies and merge confirmation screens do not open, and it suggests `F` (fast-forward). When they have diverged or the working tree is dirty, it suggests commands to type yourself (such as `git pull --rebase`).
- Comments on the whole PR and review bodies are gathered into one "conversation" (`会話`) thread. Line comments are answered with a reply to their thread; the conversation is answered with a comment on the PR.
- "New" (`新`) marks threads with comments from others you have not opened yet (newly arrived or edited). It disappears when you open the response screen (so does `●` on the comments' tab).
- Threads from bots, outside people, and approvals with no body start as "don't hand over". `n` cycles auto → don't hand over → hand over. A thread set to "don't hand over" goes back to auto when a new comment from others arrives.
- Handing over with `s` shows one line at the top of the screen to paste to the agent (`c` copies it). Paste it to an agent in a new session ([agents.md](agents.md#after-opening-a-pr-responding-to-reviews)).

### Response screen

`enter` on a GitHub thread. From 120 columns, the comment (GitHub), the local discussion (talking with the agent) and the reply draft are on the left and the diff of the fix on the right (narrower, from top to bottom). `tab` moves between sections; in the right one, `j`/`k` scroll the diff.

- For a thread with a fix (pulling in found a commit that changed the thread's lines), the fix's diff first shows "the commit that changed this line" (that commit's diff of the thread's file only, with the commit's subject and which of the later commits it is); `v` switches to "from the comment to now" (from the commit the thread was started on to the current head, up to 64 KiB). Without a fix it is "from the comment to now" from the start.
- `enter` goes to this line on the diff's tab. `r` writes a reply and `X` resolves (as on the comments' tab).
- Opening it marks the thread as seen (`●` goes away).

- Reply drafts are written by the agent (`draft_reply`) or by you (`e`). All drafts appear on the screen before sending (`S`). Yours start in "to send"; the agent's appear left out, as proposals (put them in with `a`, or with `space` on that screen). Ones you left out on an earlier approval appear in the "not sent" (`送らないもの`) section as local memos.
- `Q` is a question to the agent and stays only locally (it is not sent to GitHub).
- `x` (resolve too when sending) can be chosen only for threads you started. Threads others started are resolved by whoever started them, after reading the reply.
- Replies added to your pending review on GitHub show as 「GitHub の下書きのレビューに積んだ (未提出)」 ("added to the pending review on GitHub (not submitted)"). The other side cannot see them yet. When you submit on GitHub, the next pull-in brings them into the thread as GitHub comments. If you delete the pending review in the browser, the pull-in shows the body with 「GitHub の下書きのレビューから消えました」 ("removed from the pending review on GitHub") and puts it back to unanswered (it is not sent again; you can rewrite it with `e`). Threads with replies added to a pending review are not counted as waiting for the agent.

## Sending replies

`S` on the overview of a change with an opened PR (on another person's PR, `S` on its overview opens the same screen). On opening, it always pulls in from GitHub and builds the screen from the result (it does not use the copy in the local DB). The list of what is sent is on the left and the whole text of the cursor's row on the right (the design is chapter 2 of `openspec/changes/tui-redesign/design-send.md`).

```
 送る前の確認 ─ amasok/yugao PR #12
 ここで承認したものだけを GitHub に送ります。
 GitHub     @you として送る
 送り方     ○ 下書きのレビューに積む (pending)   ◉ すぐ送る   p で切り替え
 push       feat/anchor-map  GitHub 9f8e7d6 → 手元 c4d5e6f (2 コミット、fast-forward)
 ─ 送るもの (2/3)  space 入れる/外す  + 全部  - 全部外す ─ │ スレッドへの返事 map.go:42 (octocat)   1/5
 ▶[✓] スレッドへの返事  map.go:42 (octocat)    ◆→あなた 3 行 │ ◆ agent の提案から → あなた
  [✓] 会話のコメント  (行に付かない)            あなた 1 行 │ GitHub ではスレッドへの reply (review comment)
  [ ] スレッドへの返事  util.go:7 (octocat)      ◆ agent 2 行 │ ─ 送る文 (全文) ─ 原文 (m で整形) ─ 1–3/3 行 ─
  [✓] 解決にする  map.go:42 (octocat)             あなた - │ ご指摘ありがとうございます。範囲の端を
 ─ レビューを頼む (1) ─ a で足す ─────────────────────── │ 含めるよう直しました。
  [ ] octocat (変更の依頼)  未対応が 1 件残るので、初めは選びません
    [✓] octo/core              ◆ agent の案     チーム
 ─ 送らないもの ───────────────────────────────
  ローカルのメモ 1 件 (space で入れ直す)
  [ ] スレッドへの返事  a.go:3 (octocat)         あなた 1 行
 ⚠ 解決とレビューの依頼はすぐ届きます。…
```

| Key | What it does |
|---|---|
| `y` | Approve and send (or add) |
| `space` | Include / exclude. An agent's proposal is put in here, one at a time |
| `+` | Include everything that can be (the local memos too, but not the agent's proposals) |
| `-` | Exclude everything |
| `enter` | Go to the row's line on the diff (line comments and replies to threads). The comments being sent show on a blue ground, and `}`/`{` move over them only. `H` or `esc` comes back with the choices and the row as they were |
| `a` | Add a person or team to ask for review (the same as `+` on the PR confirmation screen) |
| `e` | Edit the text of the cursor's row |
| `d` | Diff of unreviewed commits |
| `m` | Raw / rendered whole text (raw at first; the raw text is what is sent) |
| `ctrl+d`/`ctrl+u` | Scroll the whole text |
| `tab` | Switch between the list and the whole text (under a width of 100) |
| `j`/`k` | Move between rows |
| `esc` | Cancel |

- `space`, `+` and `-` only change the screen and write nothing. On approval, in the same transaction, the drafts are settled: what was sent is accepted (an agent's proposal becomes yours), your drafts and accepted proposals that were excluded become local memos (the "not sent" (`送らないもの`) section), and a memo put back starts included from then on. An agent's proposal left out stays a proposal. Approving in the browser does the same.
- New line comments on your own PR (`c` on the diff) are local memos and cannot be sent; the "not sent" section shows only their count.

- It does not open when: there is no connection, it is the agent's turn, a sending operation has not finished, the PR link cannot be confirmed, the PR is closed, the PR's branch does not exist on GitHub, commits exist only on GitHub (pull them in with `F` first), or there is nothing to send (including selectable reviewer candidates) and no commits to push. If there are agent proposals or reviewers from the settings, it opens just to request reviews. If you press `y` without choosing anything, it says 「送るものがありません」 (nothing to send) and queues nothing.
- Replies are shown in full. What is sent is "body + link to the fix commit (`Fixed in …`) + reconciliation mark", and the screen shows everything except the mark. Parts not visible on GitHub's page (link reference definitions, HTML comments, `<details>`) and image URLs not on github.com are marked ⚠.
- If the local head is ahead of GitHub's head, a push is always included (because the replies point to the fix commits).
- Resolving can be chosen only for threads that, according to what was read from GitHub on opening, you started.
- The "request reviews" section lists people who reviewed before (collaborators who left a "changes requested" or "comment" review; only those with no open items left in their threads after sending are selected at first), together with the agent's proposals, the settings, and names and teams added with `a`. If someone who reviewed before is also proposed, they are merged into one line and the rule for previous reviewers applies. People and teams GitHub is currently asking are grey with 「頼み済み」 (already requested) and cannot be selected. The PR's author and you yourself are not shown.
- Adding to a pending review (`p`, or `[review] send = "pending"` in the settings): replies are added to your pending review on GitHub. The other side cannot see them until you submit on GitHub.
  - The screen shows either 「GitHub の下書きのレビュー: なし (作ります)」 ("pending review on GitHub: none (will create one)") or 「あり (コメント n 件、コミット 1a2b3c4 のもの) → 足します。Submit は GitHub で」 ("exists (n comments, on commit 1a2b3c4) → will add to it; submit on GitHub"). It also adds to pending reviews created in the browser.
  - A reply to the conversation is put in the pending review's body instead of a comment on the PR (「→ 下書きのレビューの本文に置きます」, "→ will be put in the pending review's body"). If a pending review already exists, that line is grey and cannot be selected. If it has a body, it says 「GitHub の下書きのレビューに本文があります」 ("the pending review on GitHub has a body"); if its body is empty, 「GitHub の下書きのレビューに本文がないため、本文は積めません。本文は GitHub の画面で書いてください」 ("the pending review on GitHub has no body, so a body cannot be added. Write the body on GitHub") (GitHub does not let you add a body later to a pending review created without one). Remove the reply to the conversation, or submit or write the body on GitHub. While a pending review exists, replies to review threads and reviews of other people's PRs cannot be switched to sending right away. The same applies to review bodies on other people's PRs.
  - Resolutions and review requests still arrive right away (the notes section says 「解決とレビューの依頼はすぐ届きます。返信は GitHub で Submit するまで相手に見えません」, "Resolutions and review requests arrive right away. Replies are not visible to the other side until you submit on GitHub").
  - Progress shows as `push ✓ → 下書きのレビュー ✓ → 返信 1/2 ✓ … → 本文 ✓ → 解決 ✓` (pending review, reply, body, resolve), and when done it says 「GitHub の下書きのレビューに積みました。Submit は GitHub で (o で開く)」 ("Added to the pending review on GitHub. Submit on GitHub (open with o)").
  - If you delete or submit the pending review in the browser before sending, the remaining replies become `保留` (held) (「GitHub の下書きのレビューがなくなりました。承認し直してください」, "The pending review on GitHub is gone. Approve again"). Approving again starts over from looking for the pending review.
- Up to 20 operations are sent at a time. Progress shows on the overview as `push ✓ → 返信 1/2 ✓ → 返信 2/2 … → 解決 ✓ → レビューの依頼 (octocat) ✓` (reply, resolve, review request). How they are sent and reconciled is in [github.md](github.md#sending-replies).

## merge

`M` on the overview of a change with an opened PR. On opening, it always pulls in from GitHub and decides from the result (it does not use the copy in the local DB). It opens only when all of the following hold; otherwise it lists what is missing.

- The PR link signature matches, and the PR is open and not a draft
- It is your turn (if it is the agent's, take it back with `T` first)
- The local head and GitHub's head are the same (send unpushed commits with `S` first; pull in commits that exist only on GitHub with `F` first)
- No sending operations are unfinished (a held or failed merge is discarded when you approve again)
- No change requests (`CHANGES_REQUESTED`) remain
- GitHub's merge verdict (`mergeStateStatus`) is `CLEAN`, `HAS_HOOKS`, or `UNSTABLE` (a non-required check failed; it opens with a warning). It does not open on `BLOCKED` (protection rules), `BEHIND` (behind base), `DIRTY` (conflict), `DRAFT`, or `UNKNOWN` (GitHub is still computing; wait a little. While the overview is open, it pulls in every 30 seconds). When no verdict is returned, it opens only when `mergeable` is `MERGEABLE`, CI succeeded or there is no CI, and no required reviews remain
- Even on a draft PR, GitHub may return `CLEAN` rather than `DRAFT` for `mergeStateStatus`. So whether the PR is a draft is checked apart from the verdict, with the PR's `isDraft` ("not a draft" above)

```
 merge ─ octo/hello PR #12  feat/anchor-map → main
 GitHub     @me として merge する
 head       9f8e7d6 (GitHub と手元が同じ。この head のときだけ merge します)
 base       main (octo/hello)
 レビュー   承認済み (○ github:octocat)    CI ✓ 成功    merge できる (CLEAN)
 方法       ( ) merge commit   (●) squash   ( ) rebase                    (1・2・3 で選ぶ)
 ─ 注意 ─────────────────────────────────
   未解決のローカルのスレッドが 1 件あります (ローカルにだけ残ります)
   merge したあと、ブランチは消しません (GitHub の設定に任せます)
```

(`head`: GitHub and local are the same; merges only at this head. `レビュー` = review: approved, CI success, can be merged. `方法` = method, chosen with 1, 2, 3. `注意` = notes: 1 unresolved local thread (kept only locally); the branch is not deleted after the merge (left to GitHub's settings).)

- Only methods the repository allows can be chosen. The default is squash (if it is not allowed, the first allowed one). The commit message is GitHub's default.
- Approving with `y` sends right away. Once merged, the change is closed and it says 「merge しました」 (merged). How it is sent is in [github.md](github.md#merge).

## Rewriting the title and body (`E`)

After the PR is opened, this rewrites the PR's title and body on GitHub. It is sent only when you check and approve the **proposal** an agent (MCP's `update_description`, `yugao review describe`) or you put. When there is one, the overview shows a line; on the cross-repository screen the change's row starts with `✎`.

```
 ✎ 書き換えの案があります (agent:mcp:claude-code、3 分前) — E で確かめる
```

Press `E` on the overview of your own published change. On opening it reads the title and body on GitHub again and compares them with the proposal. It opens without a proposal too (write one with `e`).

```
 題と本文の書き換え ─ acme/api #42
 案       agent:mcp:claude-code (12-14 10:31)
 GitHub   @octocat として書き換える   GitHub を読んだ: 10:40:02

 題       (変えない) Retry the upload on a 503

 ─ 本文 (置き換える)  +1 −0 行 ─────────────────
     Why: uploads fail on a transient 503.

     Refs: https://app.asana.com/0/1/2
   + Refs: https://app.asana.com/0/1/3

 ⓘ yugao の印 1 つを引き継ぎます
```

- `d` switches to the whole body after the rewrite (its lines as they are, Markdown not drawn). Parts GitHub's page does not show, such as HTML comments, are seen too.
- `e` opens the input: the first line is the title, the body follows a blank line. Once saved the proposal is yours (`user:tui`), and an agent can neither change nor take it away. A field put back to GitHub's is taken out of the proposal.
- `x` discards the proposal (it asks once).
- `y` approves and sends at once. Right before sending, GitHub's title and body are read again; if they changed on GitHub after the approval, nothing is sent and it is held. Held and failed show on the overview's line of the outbox: `E` approves again, `x` discards.
- yugao's markers (`<!-- yugao:op=… -->`) cannot be written in a proposal: they are carried over from GitHub's body. A body's line breaks edited on GitHub's page (CRLF) are sent as LF.

When it does not open, it lists why (GitHub changed after the proposal was made, GitHub's title or body has a character the screen cannot show, the body is too large, another approval is not finished, the PR is not open, a rewrite is being sent). When the only reason is that GitHub changed after the proposal was made, it shows how the proposal differs from GitHub's current text, and `e` writes it again on GitHub's current title and body. The proposal stays until that is saved.

## Fast-forward (pulling in commits that exist only on GitHub)

When a commit was made only on the GitHub branch (for example with "Commit suggestion" on GitHub), pressing `F` on the overview of a change with an opened PR shows a confirmation screen.

```
 GitHub のコミットを取り込む (早送り) ─ feat/x (octo/hello PR #12)
 ─ 取り込むコミット (1) ─────────────────────────────
   手元         c4d5e6f → GitHub 9f8e7d6
   9f8e7d6  Apply suggestions from code review        ○ github:octocat
 ─ 取り込み先 ──────────────────────────────────────
   ブランチ     feat/x
   作業ツリー   ~/src/hello (きれい)
   取り先       https://github.com/octo/hello.git (PR の結び付きから)
 ─ 動くもの (確かめてから y) ─────────────────────────
   ⚠ リポジトリの中  core.sshcommand = ssh -i ~/.ssh/work  (.git/config)  ・コマンドを動かす
   使わない: credential.helper (.git/config)
   フックは動かしません (post-merge・post-checkout・reference-transaction など)
```

(`GitHub のコミットを取り込む (早送り)` = pull in GitHub's commits (fast-forward); `取り込むコミット` = commits to pull in; `取り込み先` = destination: branch, working tree (clean), fetched from (from the PR link); `動くもの` = what runs (check before y): a setting inside the repository that runs a command; `使わない` = not used; hooks are not run.)

- `y` pulls them in. Your local branch (and the working tree that has it checked out, if any) moves to the GitHub head shown on the screen. Nothing is written to GitHub.
- When it cannot fast-forward, the screen shows the reason and a command to type yourself: you also have unpushed commits (`git pull --rebase`); the working tree has uncommitted changes or an operation in progress (such as a rebase); a path added by the incoming commits has a local file (such as an ignored `.env`); or the repository has `filter`, `lfs.*` or `hook.*` settings (`git pull --ff-only`).
- If the settings change after the screen opens, it does nothing and reopens the screen with 「設定が変わりました」 ("the settings changed"). What runs and what does not is in [github.md](github.md#fast-forwarding-commits-that-exist-only-on-github).

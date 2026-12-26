# Approving in the browser (`yugao web`)

[日本語](../web.md)

See the same contents as the TUI's what to send and merge screens in your own browser, and approve them with a user verification such as Touch ID (a passkey, WebAuthn). What is approved is sent to GitHub, as from the TUI. The author is `user:web`. The design is in `openspec/changes/archive/2026-12-07-web-approval/` (ADR 0112, Japanese).

It is off by default. Using it takes two things:

1. Turn it on in the settings
2. Register a user-verification key (passkey) with `W` in the TUI (this makes the approval key `approval.key` if there is none yet)

An agent can run `yugao web`, but without the user verification it cannot approve anything. The CLI and MCP have no way to approve, to register a key or to remove one.

## Turning it on

Write in `$XDG_CONFIG_HOME/yugao/config.toml` (usually `~/.config/yugao/config.toml`):

```toml
[web_approval]
enabled = true   # only when true do `yugao web` and the TUI's W registration work
```

- A `config.toml` that others can write turns it off even when it says `true` (the error says why).
- The port, the address and the time before it stops are not settings.
- `enabled` is read at start only. A running `yugao web` does not stop when the setting becomes `false` (the next start refuses).

## Registering a key (`W` in the TUI)

Press `W` on a TUI list (a repository's screen or the cross-repository screen) to open the key screen.

```
┌ web approval keys ───────────────────────────────────────┐
│ registered keys                                          │
│ ▸ 1f3c9a02  iCloud Keychain (declared)  2026-12-08 10:12 │
│                                                          │
│ a add a key  x remove the chosen key  esc back           │
└──────────────────────────────────────────────────────────┘
```

1. **Turn off browser automation extensions and remote debugging while registering.** Pressing `a` asks you to; turn them off, then press `y`.
2. The TUI starts a local Web server for the registration only and opens the registration page in your default browser.
3. Press "1. Create a key (Touch ID)" on the page and create the key with Touch ID, then press "2. Check with the key created (Touch ID)" and touch Touch ID once more (this checks that the new key really signs).
4. Back in the TUI, you see the key id's first 8 hex digits, the authenticator's name (marked "(declared)": it is what the authenticator says of itself), when it was received, and this question:

   > did the system's Touch ID (fingerprint) prompt show, and did you put your finger on it?
   > if it did not show or you did not, press n.

   **Press `y` only when the OS's Touch ID dialog appeared and you put your own finger on it.** If it did not appear, the browser may be driven automatically with a virtual authenticator added: press `n`.
   For 10 seconds after the browser was opened, `y` is not taken ("waiting for the browser to open (watching for a break-in); press y in n s"). This is so that if another program uses the token to break in before a browser that is slow to start arrives, you see it.
5. Only on `y` is the key saved in `$XDG_CONFIG_HOME/yugao/web-credentials.json` (0600, signed with the approval key).

The registration is called off, and nothing is saved, on any of these:

- No key arrives within 2 minutes
- `n` or `esc`
- Something breaks into the registration: a second registration, a second use of the URL's token, a request without the cookie, a request whose CSRF token or Origin does not match ("a request broke into the registration; nothing was registered"). Reloading the registration page or opening it in another tab calls it off too
- The page sees `navigator.webdriver` (the sign of automation): "a browser driven automatically cannot register"

`x` removes the selected key. After removing the last one, `yugao web` no longer starts. A removed key stops working at once even for a running `yugao web` (the file is read again at every check).

`W` on the cross-repository screen neither reads nor writes the keys, and says why, when the settings folder (`$XDG_CONFIG_HOME/yugao`) is inside a registered repository or the registration cannot be read.

### Which passkey to use

- **For approving, the OS's Touch ID is recommended** (iCloud Keychain on a Mac, or a passkey the browser keeps in the OS). The OS draws the verification dialog, so neither the page nor a browser extension can imitate it.
- Passkeys of password managers such as 1Password can be registered too. But while the password manager is unlocked they may pass without a fingerprint, and their dialog is drawn inside the browser (hard to tell from the page), so they are not recommended for approving.
- A fingerprint is recommended over a PIN. A PIN can be seen over your shoulder or recorded as it is typed.
- On Linux there is usually no OS authenticator like Touch ID. A security key (a FIDO2 USB key, for example) is needed.

## Using `yugao web`

```
$ yugao web            # shows what waits for approval in the repository it started in
yugao web: opened in the browser (it stops after 15 minutes of nothing; ctrl+c stops it)
```

- Started inside a repository, it covers that one repository. Started outside one, it covers every repository of the global registration (`repos.toml`; see "Using it outside a repository" below). One `yugao web` may handle a repository (it may run alongside the TUI; sends go one at a time).
- Conditions to start (if any is missing it listens to nothing, says why, and exits with code 2): turned on in the settings; one key or more; the approval key is not a symbolic link, is yours, is 0600 and is outside the repository; the key file's signature checks.
- Open a screen's contents from the list, choose the screens to approve, and press "Approve the chosen screens with Touch ID". **Only a screen that you opened on this page, with all of its contents shown, can be approved.** When one that was not opened is among them, it says which and approves nothing. The server keeps the record in memory for each page, so open a screen again after you reload the page or when you opened it on another tab. Opening it in the browser does not make it "read" in the TUI's [what to send](tui.md#what-to-send-s). Before approving, the contents are made again and compared with what you saw; a screen that changed is left out.
- Screens that cannot be approved in the browser (re-approving an operation held because its signature did not check, or one with contents the page does not show) are listed under "Approve in the TUI". An opened screen lets you pick what the TUI lets you pick: the lines to send, replies and resolving their threads, the verdict (including `APPROVE`), the way to send, the merge method, draft, the Asana link, and including or leaving out the suggested reviewers. Each pick makes the screen and its approval fingerprint again (GitHub is not read again then; it is read just before approving). Picks live in the server's memory only and are not saved; "Make again" reads the list again and puts them back to the first values. Adding a reviewer by name and editing a body are done in the TUI. A screen whose picks were changed by another tab or process is left out before approving ("the picks changed; look it over again"), and the dialog before the identity check shows only the values the server put on again.
- On a merge's screen, [the cleanup after the merge](tui.md#cleanup-after-the-merge) is chosen from the same rows as in the TUI. What is chosen is listed in the confirmation before the user verification and is part of the approval. The `yugao web` process does it once GitHub confirms the merge, and says how it went with the result. What is left is looked at again every minute while the section is open (for 10 minutes after the merge). When deleting GitHub's branch failed, send it again with `r` on the TUI's overview. Approving a group cleans up what is chosen on its screens too. The work tree `yugao web` itself runs in is never removed. When the base's fast-forward uses git settings set inside the repository, it cannot be chosen in the browser (choose it in the TUI).
- PRs opened together with their lower layers ([tui.md](tui.md#opening-stacked-prs-together-from-the-bottom)) show the order and everything each layer sends, from the bottom. Draft, Asana and reviewers are chosen for each layer, and whether they become a GitHub stack once for all. The confirmation before the identity check lists every layer too. When one of the layers cannot be approved in the browser (not all of it can be shown, for example), approve them in the TUI. They cannot be in a group's approval.
- For one PR stacked on a PR of your own, whether it goes in a GitHub stack is a check under "How they are joined", the same as the row `stack` of the TUI's `S`. It is in from the first when the PR below is the top of a stack, and out where a new stack would be made. An agent's proposal, when there is one, is how it starts and is marked "agent's proposal" (one that does not fit is not used, and the screen says why). When it cannot go in, or the stack cannot be read from GitHub, the screen says why and the PR alone can be approved. The confirmation before the user verification also says whether it goes in the stack or is only joined by its base. It can be approved in a group too. When the PR was made and only the stack is left, settle it on that change's `S` in the TUI ([troubleshooting.md](troubleshooting.md#the-pr-was-made-but-is-not-in-the-github-stack)).
- For the merge of a GitHub stack's layers ([tui.md](tui.md#merging-a-github-stack)), you choose how many go in from the bottom. Each layer is listed with its approval, its checks and why it cannot go in, and the ones that stay are listed too. Changing the layers changes the cleanup's rows to theirs (a row you put in goes back to its first value; one you took out stays out). The confirmation before the user verification lists the layers that go in, those that stay and each layer's cleanup. After the approval the result says "GitHub is merging…"; the `yugao web` process looks for up to two minutes and the result then says how the merge and the cleanup went (closing the page does not stop it). When it takes longer, or `yugao web` was started again, it is looked at every minute while the repository's section is open, and by the TUI. When GitHub merged only a part of the layers, the result says which and why, and nothing is cleaned up. A group's approval cannot take it.
- The rewrite of a PR's title and body (`edit_pr`) can be approved too. The page shows the title before and after, the body's lines from before to after and the whole body after the rewrite, as text. GitHub's text is marked `[text from GitHub]`. Changing or discarding the proposal is done with `E` in the TUI.
- On the screens to open a PR and to rewrite the title and body, a warning counts the threads on the title or body that are not resolved. The browser does not open them and does not ask once more before approving (talk on them with `c` in the TUI).
- A change whose PR's base changed on GitHub has only the screen to align the base (`align_base`, [tui.md](tui.md#aligning-the-base-b)) in the list (until it is aligned, the change's other screens are not listed). It shows the base before and after, the head here and on GitHub, the diff's size before and after, the threads that go out of date, and the approvals that are no longer used. Nothing is sent to GitHub. Approved with the user verification, the base is aligned only when GitHub, read again just before, still has the base and head you saw (the connection to the PR is signed again). The change is synced the next time the TUI opens it (or with `ctrl+r`). The commands that put the local branch on GitHub's head are shown on the TUI's `b` screen only. It is never part of an agent's group.
- With `--print-url` it prints the URL (with its one-time token) instead of opening the browser. This is the only time the token goes to the terminal.
- It stops on `ctrl+c`, after 15 minutes with nothing done (no request that changes state, and no reading of the list or the results), and when another yugao migrated the repository's store to another version. When it stops, everything in memory (screens, challenges, tokens) is dropped.
- For another person's PR's review (the `submit_review` line), the type and way to send that came from the agent's proposal (`propose_review`) are marked `[agent's proposal]`, and the proposal's reason and writer are shown as plain text. Unless the setting [`approve_proposal`](tui.md#taking-an-agents-approve-proposal-approve_proposal) is on, an approve (`APPROVE`) proposal is not the first choice, and "… to approve, pick it yourself in the kind above" is shown. With it on, it is the first choice, and the verdict's line says "⚠ approving as the agent proposed" in the warning colour (when it is on but cannot be used, the screen says why). The type and way to send can be picked on the screen, and a value you picked is not marked as the proposal. Picking `APPROVE` colours the screen's frame as a warning and shows "Sent as Approve; it cannot be taken back once sent" (it is sent as an approval and cannot be taken back). The dialog before the identity check shows the type and way to send (and the proposal's marks) of the screen made again just before approving; when something is sent as an approval, "⚠ sent as APPROVE: 2 (1 as the agent proposed)" is on top, and each one sent as proposed has its reason (up to 120 characters).
- An approval made here shows as `recorded.approved_by` (`user:web`) in `approval show --json` and MCP's `get_approval`, and as "approved on the web" on the sending line of the TUI's overview.

### The agents' groups (groups of approvals and their reason)

When an agent puts screens waiting for approval in a group with a reason, with `group_approvals` (on the CLI, `yugao approval group`; see [agents.md](agents.md)), the group is listed under "Agents' groups" in the repository's section.

- Each group shows the agent that made it, when, how many items, the reason it asks for the approval (in a frame saying "Why it asks for approval (written by …; not checked)": the first line and "show it whole", each line starting with `│`; drawn as text, never as HTML), and each item's screen and state (waiting, excluded, changed, cannot open, sending, sent, held, failed, gone).
- A screen waiting in a group is not among the check boxes of "Can be approved". Approve it with its group, or exclude it from the group and approve it alone. Excluded and changed items are also in the usual list.
- **[Approve this group (n)]**: approves the items the group's approval takes (those waiting; but when an item of the same `group` changed or cannot open, none of that label) together, with one Touch ID. It first shows each item's gist (the PR's title, a reply's first line, a rewrite's title before and after, how many things are sent). If even one is refused, none is approved. If the group changes after this (excluded or restored in the TUI, another approval), nothing is approved. It cannot be pressed when a screen that cannot be approved in the browser is in it (approve it on the TUI's group screen).
- **[Exclude], [Restore]**: excludes or restores the item and the items of the same `group` (e.g. `req-7`). When others go with it, it first asks ("[2] of req-7 go out with it. Exclude them?"). No passkey is needed (it only narrows what is approved). When every item is excluded, the group leaves the list.
- **[Discard the group]**: lists the proposals thrown away (the rewrite, the link, the review's type and way to send of waiting items) and the items that go back to waiting alone, and asks. Drafts are kept. No passkey is needed.
- After excluding, restoring or discarding, the list is made again and an identity check in progress is dropped. When the group's version (`rev`) differs from the one the page was made with (the TUI excluded first, say), it is refused and the list is read again.
- Opening the screen of an item that waits or changed shows the group's band and the whole reason above it (an excluded item's does not). Each read of the list reads the groups again from the store (GitHub is not read). On a waiting item, the screen cannot be chosen; "Approve from the group (to the list)" is shown instead.
- Approving, excluding, restoring and discarding are the user's only (the TUI and the browser). Agents cannot.

### Using it outside a repository

```
$ cd /tmp && yugao web
yugao web: opened in the browser. Of the 12 registered repositories, 3 have approvals waiting
           (it stops after 15 minutes of nothing; ctrl+c stops it)
```

- The registered repositories are the page's sections (`owner/name`). At the start it only reads each repository's store: it runs no git and neither makes nor migrates a store. The sections with nothing waiting are counted on one line.
- A repository is opened only when its section is pressed (git is read and the repository's `web.lock` taken). Up to 20 repositories are open at once; past that, the section used longest ago that is not in an approval under way is closed.
- A section that cannot be opened shows ⊘ with why, and cannot be chosen: two registrations of it, a store sending to another `owner/name`, no store, a store of an older version (open it in the TUI to migrate it) or a newer one (start a newer yugao), no GitHub name yet (open it in the TUI), a bare form (not yet opened on the web), another `yugao web` holding it, or past the 20.
- Screens of several repositories are approved with one Touch ID. The confirmation dialog and the results show each one's `owner/name`. The approval's record (`approval show --json`) keeps only that repository's part.
- When another yugao migrates the store of an open repository, only that section is closed (the server goes on).
- It starts on the conditions inside a repository, and two more: no other `yugao web` outside a repository runs (the `web.lock` in `$XDG_RUNTIME_DIR/yugao` and `$XDG_STATE_HOME/yugao/run`), and the approval key, the keys' file and the lock's folders are inside no registered repository.
- `http://localhost:<port>/c/<owner>%2F<name>/<change>` opens that section and screen (only in a browser that came in by the start's URL).
- `http://localhost:<port>/l/<lane>` opens the list narrowed to that lane (next, "Narrowing by lane").
- When a `yugao web` started outside a repository runs, running `yugao web` outside a repository again opens the running one (with `--print-url`, prints its URL).

### Narrowing by lane

The list can be narrowed by the lane agents put on approvals waiting ([cli.md](cli.md#--lane-the-lane-of-an-approval-waiting)).

```
Narrowed to lane prj-security (2) · 3 others
Lane [ prj-security  2 ▾ ]   [Show all]
```

- When at least one item has a lane, the choice of the lane (`(all)`, each lane, `(no lane)`, with their counts) is shown above the list. Choosing one changes the page's path to `/l/<lane>` (`/` for all). `(no lane)` narrows within the page only: reading the page again goes back to all.
- An item is narrowed by the lane it shows: the group's when it waits in an agent's group, else its change's. A group is narrowed by its own lane. The server returns everything; the page narrows.
- While narrowed, a band shows the lane, how many are shown, how many are hidden ("N others") and "Show all". A repository's section left with none is folded to one line "(acme/web: none with this narrowing)".
- Changing the lane lets go of the screens picked (checked) and drops the user verification under way. Only screens shown are approved.
- While an approval is being sent (after the user verification, until the results come), the lane cannot be changed (its menu and "Show all" cannot be pressed).
- The lane is shown on the rows, the group headings and the screen's heading. Opening a screen changes the path to its `/c/…`, and closing it goes back to the list it came from (`/l/<lane>` or `/`; `/` for a screen opened directly).
- A lane is a mark nobody checked: it only narrows and shows. It has no effect on approving.

### Opening a screen directly (`yugao web open`)

```
$ yugao web open acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ
yugao web: opened in the running yugao web

$ yugao web open --print-url /c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ
http://localhost:51234/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ?t=Q2x5...

$ yugao web open --lane prj-security --print-url
http://localhost:51234/l/prj-security?t=Zk3...

$ yugao web open acme/infra:chg_01HYYYYYYYYYYYYYYYYYYYYYYY
held: another yugao web has that repository open; open it in that yugao web's page
```

- The argument is `<owner/name>:<change id>` or a `web_path` of `yugao approval list` (`/c/…`). No argument opens the list (`/`).
- `--lane <lane>` (the root's flag) opens the list narrowed to that lane (`/l/<lane>`). It is not given with a place to open (exit code 2). `YUGAO_LANE` is not read. A `yugao web` started inside a repository is not asked (`not_registered`).
- When a `yugao web` started outside a repository runs, it is asked (also when run inside a repository; a `yugao web` started inside one is not asked). When none runs, one is started in the background first (it too stops after 15 minutes with nothing done; its log is `$XDG_STATE_HOME/yugao/web.log`).
- The browser is opened by the `yugao web` process (`open` / `xdg-open` of the environment of the user who started it). `web open` never gets the token.
- An agent's proposal to connect a PR (`link_pr`, [tui.md](tui.md#an-agents-proposal-to-connect-a-pr-b)) can be approved too. The PR is read again from GitHub when the list is made (only of this repository; in the cross-repository web, only of the section's registered GitHub name), and the page shows the PR's number and title, the branches, the head, the author, and who proposed it when. Nothing is sent to GitHub. Approved with the user verification, it is connected (signed) only when GitHub, read again just before, still has the PR you saw, and pulled in at once. If pulling in fails, it stays connected and the result says "connected; the sync failed: …" (pull it in again with `ctrl+r` on the TUI overview). It is listed whoever's turn it is. Discarding the proposal is done with `d` on the TUI's `B` screen.
- `--print-url` opens no browser and prints the URL as the only line of the standard output. Its token works once, for 60 seconds, on that path only.
- On a refusal nothing is printed on the standard output and one line `<code>: <words>` on the standard error. The code does not change with the language (`bad_path`, `not_registered`, `no_change`, a section's state such as `held` or `older`, `busy`, `no_browser`, `disabled`, `no_passkey`, ...). Exit codes: 0 opened (printed), 2 refused, 1 otherwise (`busy`, `no_browser`, could not start one).
- It talks to `yugao web` over `$XDG_RUNTIME_DIR/yugao/web.sock` and `$XDG_STATE_HOME/yugao/run/web.sock` (in a 0700 folder of the user's own, 0600, the peer's uid checked). At most 10 requests a minute (callers of the same user cannot be told apart, so they are counted together). Making a token does not count as using the server for its 15 minutes, but it does not stop within 90 seconds of one.
- When the running `yugao web` was started with other settings folders (a different `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_CACHE_HOME` or `HOME`), it is not used: the request is refused with `other_home` (exit code 2). Stop that web (ctrl+c where it runs in the foreground, or stop the process of `yugao web --serve` started in the background; it stops after 15 minutes unused) and try again.
- Not available on Windows (use `yugao web --print-url`).
- The MCP tool `open_in_tui` with `web: true` opens screens the same way ([mcp.md](mcp.md)).

#### Rules for a dashboard that uses it

- Do not log or show the URL of `yugao web open --print-url` (it holds the token) or the `yugao_<port>` cookie.
- Open the URL in the same tab as it is. When the token is used, yugao moves to the screen again from a small page of the same origin (a navigation that came from another site carries no `SameSite=Strict` cookie).

## Protections

`yugao web` and the TUI's registration server have the same protections.

- **Local only**: it listens on `127.0.0.1` and `::1` only (the OS picks the port at each start). Other machines and containers cannot reach it. A request whose `Host` is not `localhost:<port>` is refused (DNS rebinding).
- **Token**: a random token made at each start is passed once in the URL and moved into a cookie (`HttpOnly`, `SameSite=Strict`, the port in its name). Requests without the cookie are refused. A token of `yugao web open` works once, for 60 seconds, on one path, and is kept in memory only (16 at most).
- **The token is no secret to processes of the same user**: a process running outside a sandbox as the same OS user (an agent with a shell included) can get a URL with a token by `yugao web open --print-url`. With it, it can read the screens or disturb an approval going on, but it cannot approve (the passkey's check is needed).
- **No calls from other sites**: requests that change state are `POST` only, and need the cookie, the page's CSRF token, exactly the same `Origin`, and `Content-Type: application/json`. No CORS headers are sent.
- **The page**: the HTML, JS and CSS are built into yugao, and no outside URL is loaded. Contents are drawn as text only. CSP and other headers are set.
- **User verification**: each approval has a one-time challenge (2 minutes) made by the server, signed by a registered key with user verification (UV); the origin, rpId, signature and sign count are checked. The challenge is made from the fingerprints of the chosen screens, so contents that change after the check are not approved.

### Things to watch

- **Do not touch a Touch ID dialog you did not start.** If one appears while you did not start an approval or a registration, cancel it.
- **Turn off browser automation extensions and remote debugging while registering.** An agent that can drive the browser (CDP, an extension's `chrome.debugger`) can add a virtual authenticator to the registration page. The OS's Touch ID dialog then does not appear, so press `n` at the TUI's question.
- Processes outside the sandbox running as the same OS user cannot be stopped (such a process can do what the TUI does). What is protected against are agents inside a sandbox, other machines and other sites.

### Known weaknesses

- **Cookies are not kept apart by port.** Browsers do not separate cookies by port, so yugao's cookie is also sent to servers running on other ports of `localhost`. If you run another Web server locally, that server can read the cookie. The cookie gives access to the screens only (an approval needs a passkey signature), and it stops working once yugao stops.
- **The one-time token is visible in `ps`.** To open the browser, the URL with the token is passed as an argument to `open` (macOS) or `xdg-open` (Linux), so while that runs, other processes on the same machine can read it with `ps`. If it is used first, the request of the browser that comes later is refused as a break-in and the registration is called off (that is why key registration waits 10 seconds before taking `y`). If this worries you, use `yugao web --print-url` to print the URL in the terminal and paste it into the browser yourself (key registration with `W` in the TUI has no such option; with a browser that takes more than 10 seconds to start, `y` may be taken before a break-in is seen).

## Browsers

- Chrome, Edge and Firefox treat `http://localhost` as a secure context, where WebAuthn can be used.
- Safari treats `http://localhost` as a secure context too, but registering and approving have not been tried in a real Safari with yugao. If Safari cannot create the key, register and approve in Chrome or another browser (the key is kept by the browser or password manager it was registered with).
- The registration page reads the new key's public key with `getPublicKey()`. Old browsers without it cannot register.
- The passkey's RP ID is `localhost`, shared with other local apps. yugao compares the origin (`http://localhost:<port>`) exactly and does not use answers made for an app on another port.

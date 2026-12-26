# Working with GitHub

[日本語](../github.md)

yugao writes to GitHub only what the user approves on what to send (`S`) or the merge's screen in the TUI: **pushing the branch**, **creating the PR**, **replies and comments on the PR**, **resolving threads**, **re-requesting reviews**, **merging**, and **deleting a merged PR's branch**. Local threads and comments from before the PR stay only on your machine and are not put on the PR.

Reading from GitHub (**pulling in**) is done by the TUI and by the agent's `sync_reviews` (MCP). It only reads and writes nothing to GitHub.

What to look at when something is held or failed is also in [Troubleshooting](troubleshooting.md#sending-to-github).

## Token

- yugao borrows the token from `gh auth token`. It never stores a token itself. If you are not logged in, it says "not logged in to GitHub; run `gh auth login`".
- The token is sent only to `https://api.github.com` (GraphQL's `/graphql`, and REST's `/repos/…/pulls/…/artifacts` for reading and attaching a PR's artifacts). Redirects are not followed. A token GitHub rejected (401) is borrowed again from gh the next time.
- Pushing is left to git. git's authentication (credential helper, SSH keys) is used as it is; yugao does not hand the token to git. So which account pushes is decided by git's authentication, not by the gh login. If you use more than one account, keep both on the same one (what yugao checks at the approval and before sending is only the gh account).
- The token is borrowed by the host's TUI and by the host's MCP server (`yugao mcp`) when pulling in with `sync_reviews`. The MCP server uses it only for read queries, and never shows the token in tool output or errors. The CLI does not borrow the token. The token never enters an sbx sandbox.
- Permissions needed: reading PRs and reviews, and replying, commenting on PRs, resolving threads, re-requesting reviews, merging and deleting a branch. The default token from `gh auth login` (the `repo` scope) is enough. A merge may be refused by GitHub's protection rules or your repository permissions ("merge" below).

## Pulling in (reading GitHub)

For a change with an opened PR, yugao reads the PR's state, reviews, threads, comments and a summary of CI results, and copies them into the local store. It reads only PRs whose connection's signature (see "Connections to PRs" in "Protecting against an agent inside a sandbox" below) matches. If it does not match, it says "cannot tell which PR this change belongs to; connect it again with B on the overview".

- When the TUI pulls in: at startup (each change with an opened PR, one by one, including those with closed PRs), when you open the overview (if 60 seconds have passed since the last pull-in), on `r` in the list or `ctrl+r` on the overview, every 5 minutes while the TUI is open (for open PRs), and when opening what to send or the merge's screen (always). While the overview is open and CI is running or GitHub's merge verdict is `UNKNOWN`, it is every 30 seconds. The same change is not pulled in again within 10 seconds.
- The agent's `sync_reviews`: once every 60 seconds for the same change, and up to 30 an hour across all repositories. It refuses when less than 20% of GitHub's quota is left ([mcp.md](mcp.md#sync_reviews)).
- Limits of one pull-in: 40 queries, 2,000 threads, 500 comments per thread, 8 MiB per response (beyond that, it reads again with half as many per page). When a limit is hit, it copies what it could read and says "large, so only part of it was synced". Bodies are cut at 65,536 bytes and marked as cut.
- When GitHub returns a rate limit (429, secondary limits), that pull-in stops, and automatic pull-ins, manual ones (`r`, `ctrl+r`) and `sync_reviews` pause, starting at 1 minute and doubling up to 15 minutes ("pausing n minutes for GitHub's rate limit"). The pause time is written in the store and shared between the TUI and MCP processes.
- When there is no connection or you are not logged in, what was pulled in before stays on screen, and the overview shows why.
- GitHub owns other people's comments, resolution state, outdated state and the PR's state; pulling in brings them in line with GitHub. Your machine owns reply drafts, local discussions, links to fix commits, and the "send" and "don't hand over" choices; pulling in does not delete them (ADR 0108).
- Reviews the viewer has not submitted yet (pending) are not copied. Only whether the viewer has a pending review (its id, number of comments, commit, and whether it has a body) is read, for what to send.
- Other people's comments visible to the agent are only those in threads the user handed over in the TUI, pulled in up to the time they were handed over.

### PR artifacts

At the end of a pull-in, yugao reads the PR's artifacts (the Markdown and HTML documents GitHub keeps beside a PR; in public preview) and copies them into the store. A pull-in only reads them (attaching is below, "Attaching an artifact"). `a` on the TUI's overview ([tui.md](tui.md#pr-artifacts-a)), `yugao artifact list` and MCP's `list_artifacts` show them ([cli.md](cli.md#artifact)).

- GraphQL does not have them, so this alone uses REST (`GET /repos/{owner}/{repo}/pulls/{number}/artifacts`). Where the token is sent, not following redirects and the limit on a response are the same as for every other query. The `repo` scope you already have is enough.
- Limits of one reading: 50 artifacts, 65,536 bytes of body each (cut beyond that), 8 requests, 10 seconds. A page that is too large is read again from the start with half as many per page.
- Failing to read them does not fail the pull-in (GitHub refused, the form changed, no connection). The result is kept beside the copies, and the copies read before stay as they were. Only a 401 and GitHub's rate limit are handled as for every other query (that pull-in reports the error, though the PR itself was pulled in).
- They are read by the pull-ins of the screen of an open change in the TUI, and by `sync_reviews`. The TUI's own pull-ins read them at most once every 5 minutes; `ctrl+r` and `sync_reviews` read them every time. Pull-ins from the list (its own and `g`) and from the cross-repository screen do not read the artifacts of a change that is not open (that would be one more request for every published change). A PR whose artifacts were never read is pulled in once when the TUI's artifacts screen opens.
- An agent sees only those you (the gh account) attached and nobody else changed, and those the user handed over with `n` on the TUI's artifacts screen.
- To stop reading them, write this in `config.toml`. The CLI and MCP do not read them either when `config.toml` cannot be read (a mistake in it, for example).

```toml
[github]
artifacts = false
```

While they are off, no artifact is attached either, and `artifact_pr` is not in `yugao approval show`, `approval list`, or MCP's `get_approval` and `list_approvals`. The dashboard's "4 approvals" does not list them either. One approved before and not sent yet is not sent: it becomes `⏸ held`.

#### Attaching an artifact

Only a proposal approved on the TUI's artifacts screen ([tui.md](tui.md#pr-artifacts-a)) is sent, with `PUT /repos/{owner}/{repo}/pulls/{number}/artifacts/{name}`, and only to your own PR (not one from a fork).

- The PR and its artifacts are read again just before sending. If, after the approval, the head moved, your artifact of that name changed (appeared, disappeared), or the account changed, or if the change was closed in yugao, nothing is sent and it is `⏸ held`.
- Only an artifact you (the gh account) made, of the very same name, is replaced. When you have one with a very similar name (upper and lower case, for example), nothing is sent.
- When a response is cut off and it is unclear whether it arrived, the next sending reads GitHub. If the same body is there on this commit it counts as done; if GitHub is as it was when you approved, it is sent again.
- If someone else changes your artifact between that last reading and the write, their version may be replaced (GitHub has no conditional write for this). The version before stays in GitHub's list of versions.

## Queries from the cross-repository screen

The [cross-repository screen](tui.md#cross-repository-screen), opened in a folder that is not a repository, also sends only read queries to GitHub.

- **Pulling in your own PRs**: the same queries as above, for changes with opened PRs (PRs that are open) in the registered repositories. On opening, on `g`, and every 5 minutes while open. Changes pulled in less than 4 minutes ago (automatically) or 60 seconds ago (`g`) are skipped; up to 30 changes at a time, one by one (a 30-second deadline each, 3 minutes overall). It writes only to stores that already exist with exactly the same version, and runs no git.
- **Other people's open PRs**: one query per 10 registered repositories (the 30 newest per repository, with their review requests), and one search per owner (`user-review-requested:@me` and `review-requested:@me`). On opening, on `g`, and every 5 minutes, at most once every 60 seconds. Each round as a whole has a 20-second deadline. What is read is kept only in memory.
- Permissions: the default token (`repo`) can read these. The search that tells team requests apart may need `read:org` to read the organization's teams (when it cannot be confirmed, they are shown under "no request" with a `team?` mark).
- Limits: on a 429 or a secondary limit, pulling in and reading other people's PRs together pause, starting at 1 minute and doubling up to 15 minutes. When less than 20% of the quota is left, the cross-repository screen stops asking until the reset time (at most an hour). A single store's `gh_backoff` is used only to skip that repository.

## Opening a PR

1. `P` on the overview. yugao asks GitHub about you (the viewer) and the repository, looks at the remote branch with `git ls-remote`, and opens what to send on the row of the pull request.
2. When you approve with `y`, the values on the screen (the push target URL, base and head oids, title, body, draft, viewer, what runs on push) become a fingerprint, and two operations, push and PR creation, are queued locally. While a thread on the title or body is not resolved, it asks once before that. The threads' text and their count are neither in the fingerprint nor in what is sent.
3. They are sent right away. Before each operation, the fingerprint is read again from git and the local DB and compared. If it differs, the operation is not sent and becomes `held` (commits after approval, a rewritten push target, changes to what runs on push, a different GitHub account, and so on). Before that, the approval's signature is checked ("Protecting against an agent inside a sandbox" below).
4. Push: `git push --porcelain --no-follow-tags -- <push target> <oid>:refs/heads/<branch>`. If the remote already has the approved oid, nothing is sent.
5. Creating the PR: first it checks that the remote branch is still at the approved oid (if not, `held`). The PR is created with the mark `<!-- yugao:op=<22 characters> -->` at the end of the body. Once created, the change becomes `published`, and the PR's number and URL are recorded.
6. The review request (only when people or teams were chosen in the request rows of what to send): `requestReviews` (`userIds`, `teamIds`; people currently requested are not removed) is sent to the PR of the signed connection. The ids and names of the people asked are part of the approval's fingerprint, and rewriting them in the DB makes it `held`. If GitHub refuses, the PR stays created and only the request becomes `failed`; approve again with `P`. It is also `failed` when GitHub silently drops the request ("Requests dropped silently" below).

### Opening stacked PRs together

When the lower layers are opened with a PR ([tui.md](tui.md#opening-stacked-prs-together-from-the-bottom)), one operation goes through them from the bottom.

- The approval's fingerprint has what every layer sends (the oids of its base and head, title, body, draft, reviewers), their order, whether they become a GitHub stack, and the stack and the PRs below they join. When any layer changes, it is held.
- Before an upper layer is pushed, the branch below on GitHub is checked to be at the approved head still. If it is not, nothing from there up is opened.
- For each layer a PR with the marker is looked for first, so a lost answer or sending again from the middle does not open the same PR twice.
- Once all are open they are made a stack (REST, `POST /repos/{owner}/{repo}/stacks`, or `…/stacks/{number}/add`). Before asking, it reads whether they are in one already and whether the top of the stack to add to is the same. If GitHub refuses, the PRs stay as they are.
- When only a review request is refused, a ⚠ is kept and the next layer goes on.
- One pull request put in a stack (the row `stack` of what to send) is the same operation. It is not approved until its push and its text were seen.
- An operation with every PR made and only the stack left (held or failed) is not discarded by approving replies or a push later. Sent again, it is the approved operation as it is.

### Requests dropped silently (requestReviews)

This behavior was confirmed on real GitHub.

- When you ask someone who is not a collaborator on the repository with `requestReviews`, GitHub succeeds without returning an error. But that person is not added to the PR's `reviewRequests`, and no request is made. The same happens with draft PRs and ordinary PRs. Asking yourself (the person who opened the PR) is dropped silently in the same way.
  - The REST `POST .../requested_reviewers` refuses the same person with 422 `Reviews may only be requested from collaborators.`
- So yugao reads the PR's `reviewRequests` (up to 100) from the `requestReviews` response, and compares by id whether all the people and teams asked are in it. If all are in, it is `✓`. If anyone is missing, the request operation becomes `failed` and the reason is shown (for example, "GitHub did not take the request for @someone, who is not a collaborator (asked: @other)"). This is the same when opening a PR and when re-requesting in the reply flow, with the same wording in the TUI, CLI and MCP. Asking the same person again is dropped the same way, so in this case it does not suggest "ask again with S".
- When a team is missing, it does not become `failed`; it stays `✓` with a note: "team @org/x is not among the requests (GitHub's auto assignment may have put a person in its place)". Team behavior has not been confirmed on real GitHub, so it is only a note (with team review auto-assignment, the team may be removed from the request and replaced with individuals).
- When the response's `reviewRequests` has more than 100 entries and cannot be read in full, it cannot compare, so it is `✓`.

### Push uses your git settings as they are

- Your repository's git settings, such as the `pre-push` hook, run as they are. yugao does not add `--no-verify`.
- It does not push with `--force`. If the remote has moved ahead (non-fast-forward), it is refused and becomes `failed`. Pull it in locally, then approve again.
- The push target is the URL from `git remote get-url --push`, and only one pointing to `github.com/<owner>/<name>`.

## Sending replies

What you approve on the TUI's [what to send](tui.md#what-to-send-s) (`S`) is sent in the following order. If an earlier operation has not completed, later ones are not sent.

1. Push (when the local head is ahead of GitHub's head, so that the fix commits the replies point to are on GitHub first). It is sent the same way as the push when opening a PR.
2. Replies to line threads (`addPullRequestReviewThreadReply`).
3. A comment on the PR (`addComment`; the reply to the "conversation thread" that gathers comments on the whole PR and review bodies; one per approval).
4. Resolving threads (`resolveReviewThread`). Only threads you (the viewer) started ("Protecting against an agent inside a sandbox" below).
5. Review requests (`requestReviews`: re-requests to people who reviewed before, plus the agent's proposals, the settings, and people and teams (`teamIds`) added on the screen; people currently requested are not removed).

- Up to 20 operations, not counting the push, are sent per approval. Writes are at least 1 second apart.
- If the viewer has a pending review, GitHub adds even replies without `pullRequestReviewId` to that pending review (the other side cannot see them until it is submitted; confirmed on real GitHub). So when sending right away with replies to line threads selected, if the viewer has a pending review at the time the confirmation screen opens, it cannot be approved ("there is a pending review on GitHub; switch to stacking with p, or submit or delete it on GitHub first"; the same as for reviews of other people's PRs). If a pending review appeared after approval, it reads `pullRequestReview.state` from the reply's response; if it is `PENDING`, the reply is recorded as added to the pending review (`on_pending`), and it says "stacked on the pending review on GitHub; submit it on GitHub". It is not sent again.
- At the end of a reply's body, after a blank line, yugao adds one line per fix commit linked to the thread (up to 10): `Fixed in [short oid](https://github.com/<owner>/<name>/pull/<number>/commits/<oid>)`. yugao builds the URL from the connection to the PR and the oid. Comments on the conversation thread do not get these. Below them comes the mark `<!-- yugao:op=<22 characters> -->`.
- The headings yugao adds (`Fixed in` in replies and `Asana:` in the PR's body) are in the display language at the time of approval; approved in Japanese they are `修正:` and `Asana のタスク:`. Changing the language after approval does not change what is sent and does not ask for approval again (approving again after held or failed makes the text in the language of that time). The marks, URLs and oids do not change with the language.
- The approval's fingerprint is made per operation. Before each send, it checks that the whole approval (PR, push target, head, GitHub's head, what runs on push, viewer) and what belongs to that operation alone (thread, the draft and the full body to send, the people re-requested) are the same as at approval; if not, it becomes `held`. Before replies and resolutions, it also checks on GitHub that the thread belongs to this PR.
- A reply that was sent marks its draft "sent" and is added to the thread as a GitHub comment. When everything has been sent, it pulls in right away.

### Adding to a pending review

When "add to pending review" is chosen on what to send (`p`, or `[review] send = "pending"` in the settings), replies are added to your (the viewer's) pending review on GitHub. The other side cannot see them until you submit on GitHub. The order is:

1. Push (as above).
2. Find or create the pending review: read the viewer's pending review (`reviews(first: 1, states: [PENDING])`) and use it if there is one (it also adds to ones created in the browser). If there is none, send `addPullRequestReview` without `event` or `threads` and leave it pending (its commit is the approved local head). If a reply to the conversation was approved, its body (with the mark at the end) is put in `body` when creating it. If GitHub refuses with "already exists", it reads again and uses that one.
3. Replies to line threads (`addPullRequestReviewThreadReply` with `pullRequestReviewId`).
4. The reply to the conversation: found by its mark in the body of the pending review created in step 2, and marked done. Nothing new is sent, and no comment on the PR is sent either.
   - GitHub does not let you put a body later on a pending review created without one (`updatePullRequestReview` is refused with `Could not edit a review with a missing body.`; confirmed on real GitHub). A body can be put only by passing `body` when creating it.
   - So when a pending review already exists (created in the browser, or by a previous approval), a reply to the conversation cannot be added, even if its body is empty. What to send makes that row unselectable and shows the reason (if the body is empty, "GitHub's pending review has no body, so a body cannot be added to it; write the body on GitHub"; if it has a body, "the pending review on GitHub has a body"). The same applies to review bodies on other people's PRs.
   - If a pending review appeared after approval, or the reply was rewritten after approval, it creates one without a body or uses the existing one, makes the reply to the conversation `held`, and shows the same reason in the state (`yugao status --json`, MCP's `get_status`).
5. Resolving threads and review requests (as above; they arrive right away).

- The pending review's id is not used even if it is written in the DB. Just before sending replies and the body, it reads the viewer's pending review from GitHub again every time, and adds to that id. If it is gone (deleted or submitted in the browser), it becomes `held`.
- The operation for the reply to the conversation looks for this operation's mark in the pending review's body and in the bodies of the viewer's submitted reviews (the newest 50). If found, it is done; if another mark or other text is there, `held` ("the pending review on GitHub has a body"); if the body is empty, `held` (the reason above). It never overwrites.
- Added replies are marked "sent" with the added mark (`on_pending`). They are not added to the thread as GitHub comments (because pulling in does not copy the viewer's pending comments). When a pull-in can read that comment (its body being that review) as submitted, the mark is removed; if a complete pull-in finds no pending review for the viewer and cannot find the comment either, it becomes "gone from the pending review on GitHub". It is not sent again.

### GitHub behaviours to keep in mind

Behaviours confirmed on real GitHub, and how yugao handles them.

- **Locked PRs**: GitHub lets the repository owner (and people with write access) reply, comment and review on a locked PR (`viewerCanReply` is `true`). But locking is meant to stop the conversation, so yugao does not send replies, PR comments or reviews to a locked PR, even for the owner; they become `failed` ("this thread can no longer be replied to on GitHub", or "the pull request is not open"). This keeps text drafted by an agent inside a sandbox out of a conversation that was meant to be stopped. To write, unlock the PR on GitHub, or write on GitHub's own page. Resolving a thread is still sent on a locked PR, when you started the thread.
- **Resolving a resolved thread**: `resolveReviewThread` succeeds even on a thread that is already resolved. So sending a resolution again without reconciling does not do it twice.
- **Where line comments go**: when a line comment is added to a pending review with `addPullRequestReviewThread`, GitHub reads its line on the diff of the PR's current head, not on the pending review's commit. yugao checks before each operation that GitHub's head is still the one approved, and holds (`held`) when it is not, so a comment never lands on a line other than the approved diff's.
- **A "comment" review with no body and no line comments**: GitHub refuses it with an error that `message` is empty. So when a review of another person's PR is of the comment kind and has no body and no line comments, yugao makes no review and sends only the replies and resolutions ([tui.md](tui.md#reviewing-other-peoples-prs)).
- **Whether the line comments sent were pulled in**: GitHub makes a thread of each line comment sent in the review of another person's PR. yugao compares the text sent with your threads pulled in that carry a mark sent from this change (leaving out the mark, the kind of line breaks and the trailing spaces), and stops showing the local draft threads once as many with the same text are there as were sent. A comment with the same text written in the browser, or sent from another clone, does not count.
- **A review comment of an earlier head**: a draft keeps, in the local store, the PR's head it was written (or written again) at. Once the author pushes, an agent's proposal still waiting is left out of what is to be sent and does not reach GitHub when you approve. Text you wrote or accepted is not left out; what to send says it was written at an earlier head. A line comment, as before, cannot be chosen once its line is out of the diff.

## When it is unclear whether it was sent (reconciling)

A response may be cut off, leaving it unclear whether the PR was created. To avoid creating the same PR twice, yugao checks GitHub to reconcile before sending again.

- Among the PRs for the head branch, a PR created by the viewer, with the same base, and whose body ends with a mark matching one of this change's creation marks is taken as the created PR and connected (the TUI shows "found PR #n and connected it").
- If none is found and a minute has passed since it was first sent, it sends again. If not, it checks again next time (the overview shows "not known whether it was sent; checking").
- Time is counted with the `Date` of GitHub's responses.

Replies and comments on the PR are **always reconciled before sending**, not only when it is unclear, because GitHub does not stop the same thing being created twice.

- It looks at the last 100 comments in the target thread (the PR, for comments on the PR) whose author is the viewer and whose body ends with a mark.
- If this operation's mark is there, it counts as sent. If the mark of another unfinished operation for the same target is there (one from before you approved again, or one you discarded), that operation is recorded as sent, and the current operation is done if its body is the same, or `held` if it differs ("a reply sent before had reached GitHub; check it, and approve again if needed"). The same reply is never sent twice.
- If none is found, it sends (if less than a minute has passed since it was last sent, it checks again next time).
- When the thread is gone or can no longer be replied to, it becomes `failed` ("this thread can no longer be replied to on GitHub"). Resolutions and re-requests are sent again without reconciling (if already resolved, it counts as done; GitHub also returns success for resolving a resolved thread).

## merge

A merge approved with `M` in the TUI is sent with `mergePullRequest` ([tui.md](tui.md#merge)).

- The approval's fingerprint contains the PR (repository, number, node id), the head branch and oid, the base branch and repository, the method, and the GitHub account.
- Before sending, it reads the PR from GitHub again, before checking the fingerprint (so that reconciling does not stop after a merge in repositories that delete branches automatically).
  - Merged at the approved head: it counts as done (yugao or someone else merged it). Merged at a different head: done, with a ⚠.
  - Open, but the head, the base branch or the base repository differs from the approval: `held`.
  - Closed: `failed`.
- Next it checks that the local head, the signature of the connection to the PR and the GitHub account are the same as at approval, and sends with the approved head as `expectedHeadOid`. GitHub does not merge if the head differs, so an unapproved head is never merged.
- If the response is cut off, it reads again the next time it sends: if merged, it counts as done; if open with the same head, it sends again. If refused because of protection rules, conflicts, CI or permissions, it becomes `failed` with GitHub's text.
- Once merged, the change is closed. If deleting GitHub's branch was chosen on the confirmation screen, it is deleted with `updateRefs` after the merge is done.
  - Right before, the PR and the branch are read again, and the deletion is sent only when the PR is merged and the branch is still at the approved head. The update carries that head too (`beforeOid`), so GitHub refuses it if something is pushed in between.
  - The default branch, the base branch, a branch with a protection rule or a ruleset that forbids deletion, a branch another open PR has as its base or head, and a fork's branch are not deleted. Anything that cannot be read keeps the branch. A branch kept still counts as done.
  - If GitHub refuses, it is `failed`. The merge stays done: `r` on the overview sends only the deletion again, and `x` discards it.
- The worktree and branch on this computer, and the base's fast-forward, are done by the TUI or `yugao web` that approved, as chosen on the confirmation screen, once the merge is confirmed on GitHub ([Cleanup after the merge](tui.md#cleanup-after-the-merge)). The choice is part of the approval's fingerprint: a rewritten store cannot remove what was not approved.
  - For the git commands that look at the working tree's files, the repository's settings are read once and checked, and git runs on a temporary git directory made from only those checked settings (ADR 0118). If `.git/config` or the like is rewritten after the check, commands written there do not run. The removal is a single `git worktree remove --force`, right after changes, untracked files and ignored files are looked for again (without `--force`, git would look at the files itself with the repository's settings as they are by then). A worktree under `git worktree lock` is not removed.
  - Residual risk: a file written to the worktree in the very short time between that last look and git's removal goes with it.
  - Residual risk: the time that limits the automatic cleanup to 10 minutes after the merge is read from the store, so rewriting the store can extend it (only what was chosen in the approval, whose signature is verified, is removed, and the conditions are checked every time).

### Merging a GitHub stack

The layers of a GitHub stack are merged together from the bottom with one request (REST, `PUT /repos/{owner}/{repo}/pulls/{number}/merge-async`; [tui.md](tui.md#merging-a-github-stack)).

- The approval's fingerprint has the stack's number, and the number, node id, branch, head and change of every layer that goes in.
- Before asking, the order of the layers, their heads, their base and that they are open are read again from GitHub. If any is not as approved, nothing is asked and the operation is held (when only the base changed, the approval is dropped). When the answer to an earlier request was lost, GitHub may be merging: the operation is then not held but `waiting`, and the PRs tell what became of it (it fails when nothing went in after 10 minutes, and is held when GitHub could not be read for 24 hours). If all went in already with the approved heads, it is done without asking.
- Once asked, the operation is `waiting` (GitHub is merging) and the result is looked at. When the answer is lost or the TUI is closed, the look goes on or the PRs are read again: it is never asked for twice.
- When another merge request is under way, it is taken over only if its head and method are the same and it does not bypass the protection rules. Otherwise the operation fails.
- Once merged, the changes of the layers that went in are closed. When GitHub refuses, none is closed, and the operation fails with why.
- The cleanup is each layer's own, and all of it is in the approval's fingerprint. It starts once GitHub confirms that every layer is merged, and a failure does not undo the merge. GitHub's branch of the topmost layer that went in is deleted once a sync, or GitHub's own answer right before, says that the base of the layer that stays changed (after 24 hours without that it is tried once, and kept when still in use).
- If another head than the approved one went in for a lower layer, the change is closed, a ⚠ says so, and that layer is not cleaned up (GitHub checks only the head of the top layer that goes in).

## States

| State | Meaning | What to do |
|---|---|---|
| `…` (pending) | Approved but not sent yet | Open the TUI or press `ctrl+r` to send |
| `… GitHub is merging` (waiting) | GitHub was asked to merge a stack, and the result is waited for | Wait (it cannot be discarded) |
| `✓` (done) | Sent | |
| `⏸ held` | After approval, the content, what runs on push or the GitHub account changed; the approval signature does not match; the branch moved after the push; the PR's head or base changed before the merge | Approve the current content again with `P` (`S` for replies, `M` for merge), or discard with `x` |
| `✗ failed` | GitHub or git refused (a PR without the mark already exists, non-fast-forward, and so on); it could not be sent in 5 tries, or could not finish reconciling | Fix it, then `r` (starts from reconciling) or `P`, or `x` |

Only one process sends at a time (`.git/yugao/send.lock`). A change with unfinished sending operations cannot be closed (except that attaching an artifact, held or failed, does not stop it). `r`, `x` and approving again are on the TUI's artifacts screen for attaching an artifact.

## Protecting against an agent inside a sandbox

When the agent runs inside Docker Sandboxes ([mcp.md](mcp.md#using-it-from-claude-code-inside-docker-sandboxes-sbx)), the token does not enter the sandbox. But the sandbox can write the whole repository (including `.git/yugao/yugao.db`, `.git/config` and `.git/hooks`), so yugao keeps from sending anything you did not approve, as follows.

- **Approval signatures**: operations queued by an approval carry an HMAC-SHA256 signature made with a key only the host has, `$XDG_CONFIG_HOME/yugao/approval.key` (32 bytes, 0600, created at the first approval). Before sending (right after approval, at TUI startup, on `ctrl+r`, on `r`), the signature is checked before anything else, including reconciling; operations with a mismatched or missing signature are not sent and become `held` ("the approval's signature does not match …"). A key that is a symbolic link, belongs to another user, is not 0600, or is inside the repository is not used.
- **What runs on push**: the confirmation screen shows the hooks that run on push (`pre-push`, `reference-transaction`, including the target of `core.hooksPath`) with path, size and SHA-256, and the git settings that run commands or change where things are sent (`core.sshCommand`, `credential.*`, `url.*.insteadOf`, `url.*.pushInsteadOf`, `http.*`, `remote.<remote>.*` and so on) with their scope and the file that sets them. Those set inside the repository are marked `⚠ in the repository` (and hooks and settings that name a command also `· runs a command`, runs a command), and are listed first. So that you do not get used to the warnings, values every repository has (the push remote's `url` when it is the same as the push target, the default `fetch`) and `include.*` and `includeIf.*` outside the repository are shown last, dimmed, as "usual settings", without marks (this affects only how they are shown; the list and the fingerprint contain everything). Values of settings that may contain secrets (`http.*.extraheader` and the like) are hidden. This list is part of the approval's fingerprint, and it is read again and compared before each send operation and just before `git push` and setting the upstream. If a hook's content or a setting changes after approval, it becomes `held`, and neither the push nor the hooks run.
- `git ls-remote` runs outside the repository, so it does not read the repository's settings. For `git push` and setting the upstream, single-valued settings (`core.sshCommand`, `core.hooksPath` and so on) are pinned to their values at approval with `-c`.
- When an approval is discarded, or the PR has been created, that approval is written to `revoked-approvals` next to the key, so it is not sent even if the DB's state is written back.
- On the confirmation screen, `user:token@` in URLs inside setting names, values and the files that set them is hidden, including a proxy written without a scheme (`http.proxy = user:password@proxy:8080`).
- **The work tree belongs to the repository**: the TUI, the CLI, the MCP server and `yugao status` check, before opening the store, that the `.git` of the work tree they were started in is the repository's own one that git found. They open it only when `.git` is a folder (without a `commondir` naming another repository) or the gitfile of a worktree made with `git worktree add` whose record in the repository (`.git/worktrees/<name>/gitdir`) names that work tree back, or the gitfile of a submodule whose `core.worktree` in the parent's `.git/modules/<name>/config` names that work tree. When `.git` is a symbolic link, a gitfile naming another repository, or a worktree not named back, or when started outside git's work tree (`core.worktree`), they refuse without opening the store, with "the .git of this work tree cannot be confirmed to be the repository's git found, so the review records (store) are not opened". This keeps a sandbox that rewrites `.git` from reading the drafts, threads and review records of another repository you have locally. Opening through a symbolic link to the folder works as before.
- **Connections to PRs**: the connection between a local change and its PR (`owner/name`, the PR's number and node id, head and base branches, the change id) carries an HMAC-SHA256 signature made with a connection key derived from the approval key. It is written only when the user connects them (when yugao has created the PR, and `B` and `N` in the TUI). It is always checked before pulling in and before approving replies or a merge, and nothing is done if it does not match. Even if the DB or `.git/config` is rewritten, it cannot make your token read or write a different PR. The MCP process is given only the connection key to verify, never the key that can sign approvals. When someone else's PR is started from MCP there is no connection yet, so the `owner/name` it reads from is checked against the cross-repo view's registration (`folders.toml`, which a sandbox cannot rewrite); without a registration, or if it differs, it is refused without reading GitHub. Changes without a signature (whose PR was opened by the stage-1 version) are not pulled in until connected again with `B`.
- **Threads are resolved by whoever started them**: so that the person who started a thread reads the reply, looks at the fix if needed, and resolves it once satisfied. yugao sends a resolution (`resolveReviewThread`) only for threads you (the viewer) started. Who started a thread is decided by the author of its first comment, read from GitHub when what to send (`S`) opens. Even if "resolve when sending" or a comment's author is rewritten in the DB, a resolution of a thread someone else started is never queued.
- Residual risk: multi-valued settings (`credential.helper`, `url.*.insteadOf`) and hook content cannot be pinned, so a rewrite in the very short time between the last re-read and git reading them cannot be prevented. When a hook calls files in the working tree (which the sandbox can write), as husky does, their content cannot be checked either. If there is a hook marked `⚠ in the repository`, check its content and what it calls before approving.
- Residual risk: approvals left held or failed can be made to send again by rewriting the DB's state (only content the user approved is sent, and creating the same PR twice is prevented by reconciling). Processes outside the sandbox running as the same OS user are not a boundary.

## Fast-forwarding commits that exist only on GitHub

`F` in the TUI ([tui.md](tui.md#fast-forward-pulling-in-commits-that-exist-only-on-github)) pulls in commits that exist only on the GitHub branch. It assumes an agent inside a sandbox can rewrite `.git/config`, `.git/hooks`, `.gitattributes`, `.git/worktrees/*/gitdir` and the working tree, and is built so that commands decided by the repository's own settings do not run on the host (ADR 0110).

- **Network access only in a temporary repository**: a bare repository is created in a temporary folder outside the repository (`yugao-ff-*`, borrowing local objects through alternates), and `git fetch` runs there. Nothing is fetched in your repository, so the repository's `remote.*`, `url.*.insteadOf`, `credential.helper`, `core.gitProxy` and `protocol.*` are not read. The received commits are streamed into your repository as a pack (`index-pack`), and the branch is moved by naming the oid shown on the screen.
- **Where it fetches from**: only `https://github.com/<owner>/<name>.git` or `git@github.com:<owner>/<name>.git`, built by yugao from the connection to the PR (with a verified signature) (which one depends on the form of the push remote's URL). If an `insteadOf` outside the repository points it elsewhere, it does not pull in. It also does not pull in when the PR's head is a branch on a fork.
- **Settings used**: single-valued network settings (`core.sshCommand`, `http.proxy`, `http.ssl*` and so on) are passed with `-c` using the values shown on the confirmation screen. Those inside the repository are shown as `⚠ in the repository` (they are needed for things like per-user key settings). Multi-valued settings inside the repository are not used and are shown as `not used`. Those outside the repository (`~/.gitconfig` and what it includes) are read once by yugao, written to a file (mode 0600) in the temporary folder, given to git and removed at the end. When `~/.gitconfig` includes a file inside the repository (in another of its worktrees too), that file's settings are not given.
- **What does not run**: hooks do not run at any step (`core.hooksPath` is set to an empty folder of yugao's). `core.fsmonitor`, automatic maintenance and gc, signature verification and external diff are also turned off. In repositories that rely on `post-merge` (husky and the like), that processing does not happen.
- **Only checked settings are used**: git commands that touch the working tree (`status`, `merge`) run not on the repository's git directory but on one made in a temporary folder outside the repository (ADR 0118). The settings (includes too) are read once, and its config is written from exactly what was checked. Of the repository's own settings, only a fixed set that names no command, such as line endings and sparse checkout, is copied. If the repository's settings or attributes are rewritten after the check, commands written there do not run. The same goes for the git that writes refs. Besides `F`, the cleanup after a merge and `@f`'s worktree work this way. The `git config --worktree` settings `@f`'s worktree inherits are likewise only those of this set written in `.git/config.worktree` itself (not those of files it includes). When `.git/config.worktree` or `.git/info/sparse-checkout` is a symbolic link, the worktree is not made.
- **Working tree**: for a working tree that has the branch checked out, it checks the location (the working tree's `.git` and the back-pointer `.git/worktrees/<id>/gitdir`, `commondir`, the owner, and that there are no symbolic links), and runs git with `--git-dir` and `--work-tree` (not relying on `core.worktree`). Only when it is clean, has no operation in progress, has no local files (including ignored ones) at paths the incoming commits add, and the repository has no `filter.*`, `lfs.*` or `hook.*` settings, does it advance with `git merge --ff-only`. When the repository has `hook.*` settings, it does not advance even branches that are not checked out. Before the files are touched, git's locks on the local branch and on the working tree's `HEAD` are taken, and the branch moves after the files. If the branch cannot be moved, the files are put back. If git fails while it writes the files (a filter in `~/.gitconfig` fails, or it takes more than 75 seconds, for example), the branch does not move and the files left are named: look at `git status`, clean them up, then press `F` again.
- If you close the TUI (`ctrl+c`) during a fast-forward, it stops with nothing changed when no file has been written yet; otherwise yugao ends after the move does (with a filter on large files, this can take about a minute).
- If yugao is killed during a fast-forward, `HEAD.lock` (or `index.lock`) may be left in the working tree's git directory. While it is there, a fast-forward stops, saying so (an operation in progress (HEAD.lock), for example), and yugao does not remove it, as it may be another git's. Make sure no git is running, then remove it by hand.
- A submodule is only checked to be at the recorded commit. Changes inside it are not looked at (so that git does not run with the submodule's own settings), and the fast-forward does not write inside submodules.
- Fast-forward runs holding the sending lock (`.git/yugao/send.lock`), so it does not overlap with a push.
- The settings given to the git commands that touch the working tree do not include the repository's own `credential.*`. Even if a filter (git-lfs) in `~/.gitconfig` calls `git credential fill`, helpers inside the repository do not run.
- A branch in the middle of a rebase or bisect (with HEAD detached) is not advanced, even if it looks checked out nowhere. If the branch was checked out (or the working tree changed) after the screen opened, it does nothing and reopens the screen.
- Residual risk: the working tree's location is checked once more just before `merge`, but if the working tree or its git directory is swapped for a symbolic link in the very short time between that check and git opening the folder, it cannot be prevented (what is written is the content of GitHub's commits).
- Residual risk: on Windows, the git that writes refs still runs on the repository's own git directory (links cannot always be made there).
- Residual risk: git before 2.32 does not know `GIT_CONFIG_GLOBAL`, which replaces the settings' place, and reads `~/.gitconfig` once more. If your `~/.gitconfig` includes a file inside the repository, use a newer git.
- Residual risk: the places of the other worktrees are read from the record in `.git/worktrees`. If the record is rewritten, a file in such a worktree that your `~/.gitconfig` includes cannot be told to be the repository's. Do not include files in a worktree from `~/.gitconfig`.
- Residual risk: where objects are stored is trusted. If the sandbox places an object with the same oid as GitHub's head first, that object is used. Paths and symbolic links in the new commits are left to git's protections, with `core.protectHFS` and `core.protectNTFS` pinned (the same as `git pull`).

### Following Update branch

When you open a change in the TUI, or press `ctrl+r`, and all that is new on GitHub is merges of the base, the branch here is moved too, the way `F` moves it (the conditions are in [tui.md](tui.md#following-update-branch-by-itself)). Nothing is written to GitHub.

- **How it tells**: by the shape and the content of the commits fetched, not by the names or messages GitHub puts on them. Every commit from GitHub's head down the first parents to the commit here (50 at most) must be a merge whose second parent is in the base's history, with the same content git gives when it merges the two again. This is checked in the temporary repository. When it cannot be checked (git older than 2.38, a shallow repository), nothing is moved.
- **No base it does not know**: the base's name and its latest commit are read from GitHub again right before the move. The `origin/HEAD` here is not looked at.
- **Narrower, as you are not asked**: with a connection setting inside the repository (`core.sshCommand` and so on) or one of where git-lfs asks, even one that would not be used, nothing is moved. Nor is a working tree where changes cannot be told for certain: one with a submodule checked out, or files marked `assume-unchanged` and the like. `F` takes the commits in for all of these.
- **The remote-tracking refs move too**: those of the base and the head under `refs/remotes/`, only when that is a fast-forward, so that the diff has none of the base's commits.
- The conditions are checked again while holding the sending lock, right before the move. What protects you when it stops halfway is the same as with `F`.

To turn it off, write this in `config.toml`. That GitHub is ahead is still said.

```toml
[github]
follow_branch = false
```

## Copies of the local store

When an upgrade of yugao changes the store format, a copy is made in `.git/yugao/backups/` before the migration (because the migration cannot be undone, and an older yugao cannot open a newer store).

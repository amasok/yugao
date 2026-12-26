# Glossary

[日本語](../../guide/glossary.md)

The words you meet on yugao's screens and in the documents.

## The basics

### Change

One thing to review. Usually it is one branch, and it becomes one pull request.

### Agent

A program that writes code for you, such as Claude Code.

### Turn

Who moves the change on now. On your turn, you read and write; on the agent's turn, the agent fixes.

### Hand over

Giving the turn to the agent, with `s` on the overview. `T` takes it back.

### Round

One trip: from handing it over until it comes back fixed.

### Thread

A talk that starts from one comment. It is on a line of the diff, or on the whole change.

### Resolve

Marking a thread as settled. You can open it again.

### Overview

The first screen of a change. It has the title, the description, the commits and the threads.

### Since last time

A range of the diff: only what changed after you last handed it over.

## Stacked PRs

More in [Work with stacked PRs](stacked-prs.md).

### Stack

All the pull requests and changes on top of each other. It may be one of GitHub's own stacked PRs (a GitHub stack), or only joined by the bases.

### Layer

One of a stack. The one nearer to `main` is the lower layer. A change with no pull request yet is a layer too.

### Stacking again

Putting the branch of an upper layer on the new lower one (a rebase), after the lower one changed. yugao only shows the way; your agent or you run it.

### Align the base

Taking GitHub's base into yugao's record when the base of a pull request changed there. Usually yugao does it by itself; with an approval not sent yet, among others, you do it with `b`. Nothing is sent to GitHub.

## Sending to GitHub

### Approve

Pressing `y` on what to send (`S`) or on the merge's screen (`M`), to say that it may be sent to GitHub. It is not the "Approve" of a GitHub review.

### What to send

The list of what goes to GitHub, opened with `S`. Only what you looked at and chose is sent, with one `y`.

### Connect a PR

Telling yugao that a pull request on GitHub is the one of your local change (`B`). Once connected, its comments and CI show here. Nothing is sent to GitHub.

### Draft reply

A reply or a comment that is not sent yet. It is not on GitHub until you approve it.

### Proposal

A reply or a way to fix something, written by the agent. It is not used until you accept it.

### Pull in

Reading the state of the pull request, its reviews and CI from GitHub. It only reads, and writes nothing.

### Held

Stopped and not sent, because something changed after you approved. Look at it and approve again, or drop it.

### Fast-forward

Adding commits that are only on GitHub's branch to the branch on your computer. When only "Update branch" was pressed on GitHub, it happens by itself as you open the change. Another person's commits and the like, look at and take in with `F`.

### Cleanup

Removing the branches and worktrees you no longer need after a merge. You choose which on the merge screen.

## Working on many things

### Dashboard

The first list `yugao` shows: PRs to review, my PRs, local changes and approvals.

### Register

Telling yugao which repositories to show when you open it outside a repository.

### Group

Approvals the agent asks you to give together. The TUI says they were "asked for together".

### Lane

A name tag on an approval. With several pieces of work going on, you can narrow the list to one.

### Request

Work you gave the agent with `@`: a review, fixes, replies and so on.

## Tools

### TUI

A screen inside the terminal. It opens when you type `yugao`.

### CLI

Commands you type in a terminal. In yugao, mostly agents use them, such as `yugao review …`.

### MCP

A standard way to give tools to an agent. `yugao mcp` shows yugao's tools to it.

### Store

The file where yugao remembers the reviews. Each repository has its own, `.git/yugao/yugao.db`, and it is not sent to GitHub.

### Head and base

The head is the tip of the branch with the change. The base is where it will be merged, usually `main`.

### Draft

A pull request marked as not ready for review.

### Worktree

A git feature that opens one repository in another folder, too, so that you can work on several branches at once.

### Sandbox

A closed-off place to run an agent in.

### Passkey

A way to check it is you with a fingerprint or a security key instead of a password.

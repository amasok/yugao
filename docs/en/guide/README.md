# How to use yugao

[日本語](../../guide/README.md)

yugao is a tool to review GitHub pull requests on your own computer first. You read what an [agent](glossary.md#agent) such as Claude Code changed, have it fixed, and only what you approve is sent to GitHub.

<!-- search -->

![yugao's screen: opening a change's overview, commenting on a line of the diff, reading only what was fixed, and handing it to the agent](../../images/en/demo.gif)

## New here

- [First run (5 minutes)](start.md)\
  Install it and go round once in a practice folder. Nothing is sent to GitHub.
- [Connect Claude Code](claude-code.md)\
  Settings that let your agent use yugao.

## What you want to do

- [Read a change before the PR](self-review.md)\
  Comment on the agent's change, and read only what was fixed.
- [Open a pull request](open-pr.md)\
  See everything that will be sent, then open it.
- [Answer reviews and merge](respond-merge.md)\
  Have the comments fixed, send the replies, and merge.
- [Work with stacked PRs](stacked-prs.md)\
  Read small PRs on top of each other from the bottom, open them together, and merge.
- [Read someone else's PR](review-others.md)\
  Read without switching branches, and send a review.
- [See many repositories at once](many-repos.md)\
  One list of what is your turn.
- [Approve in the browser](web-approve.md)\
  Approve with Touch ID or the like.
- [Ask from Chrome](chrome.md)\
  Ask your agent about a line on a GitHub pull request page (v0.25.0 or later).
- [Use it with a sandbox](sandbox.md)\
  Let an isolated agent use it without giving it your token.

## Look up

- [Key cheat sheet](keys.md)\
  Every key, screen by screen. Type to narrow it.
- [Glossary](glossary.md)\
  What thread, turn, pull in and the like mean.
- [When something goes wrong](trouble.md)\
  Common messages and what to do.

Every feature and its finer rules are in [the detailed documents](../tui.md).

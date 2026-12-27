# First run (5 minutes)

[日本語](../../guide/start.md)

You go through one review in a practice folder. You play the agent yourself, so you need neither Claude Code nor a GitHub login.

**What you get**: you see the whole round: read a change → comment → have it fixed → read only what was fixed.

**What you need**: macOS or Linux, git, and [Homebrew](https://brew.sh/) (or Go 1.27.5 or later).

## 1. Install

```sh
brew install --cask amasok/tap/yugao
yugao version
```

If a version number shows, it is installed.

- If Homebrew refuses because it does not trust the tap, run `brew trust --cask amasok/tap/yugao` and install again.
- With Go, run `go install github.com/amasok/yugao/cmd/yugao@latest`. Other ways are in [Install](../install.md).

## 2. Make a change to practise on

Paste this in your terminal as it is. It makes a repository in a temporary folder, puts one change in it, and starts a review.

```sh
cd "$(mktemp -d)"
git init -b main hello && cd hello
printf 'package main\n\nfunc main() {}\n' > main.go
git add . && git commit -m init

git switch -c feat/greet
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello") }\n' > main.go
git commit -am "Print hello"
yugao review start --title "Say hello" --body "main prints hello"
pwd
```

It says "Started a review" and "user's turn". It is now your [turn](glossary.md#turn) to read.

You need the folder `pwd` printed in step 4.

## 3. Read, comment and hand it over

Open yugao in the same folder.

```sh
yugao
```

1. Press `3` to show "3 local changes".
2. Press `enter` on the row of `feat/greet`. The change's [overview](glossary.md#overview) opens.
3. Press `d` to open the diff.
4. Go down with `j` to the line `+ func main() …` and press `c`. A field opens.

   ![The field to comment on a line of the diff](../../images/en/tui-comment.png)

   (The picture is of another repository.)
5. Write "add an exclamation mark too" and save it with `ctrl+s`.
6. Go back to the overview with `1`, then press `s` and `y`. It is now the agent's turn.

Press `?` whenever you are unsure of the keys. When the list does not fit on the screen, `j`/`k` scroll it and `q` goes back.

## 4. Play the agent

Leave yugao open and open **another terminal**. `cd` to the folder `pwd` printed in step 2, then paste this.

```sh
yugao thread list --needs-agent
```

Your comment shows with an id that starts with `th_`. Fix the code, commit it and give the turn back. Put the id you see after `TH=` (all of it).

```sh
TH=th_put_the_id_here
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello!") }\n' > main.go
git commit -am "Add an exclamation mark" -m "Yugao-Thread: $TH"
yugao thread addressed "$TH" --body "Added an exclamation mark"
yugao review request --message "Added an exclamation mark"
```

Usually Claude Code or another agent does this part.

## 5. Read only what was fixed

Go back to yugao's terminal. The overview shows the agent's summary and the commit with the fix.

1. Open the diff with `d` and press `R` until "range" at the top says `[since last time]`. Only what changed after you handed it over is left.

   ![The diff narrowed to "since last time"](../../images/en/tui-diff.png)
2. Press `2` for the comments tab, and `enter` on the thread's row.
3. If it is good, press `X` to [resolve](glossary.md#resolve) it. If not, reply with `r` and hand it over again.

That is one round. Press `q` a few times to quit. The folder is temporary, so there is nothing to clean up.

## 6. Use it in your own repository

1. Log in to GitHub, for when you open a pull request.

   ```sh
   gh auth login
   ```

   `gh` is the [GitHub CLI](https://cli.github.com/).
2. [Connect Claude Code](claude-code.md).
3. [Read](self-review.md) your agent's change, and [open a pull request](open-pr.md).

## If it does not work

- **`yugao` is not found**: open a new terminal. If you used `go install`, add `~/go/bin` to your `PATH`.
- **It is in Japanese**: `YUGAO_LANG=en yugao` makes it English. To keep it so, see [Display language](../getting-started.md#display-language).
- **`git commit` asks who you are**: set git's `user.name` and `user.email`, then start step 2 again.
- **`P` says "not a GitHub repository"**: the practice folder is not connected to GitHub. Open pull requests from your own repository.

In detail: [Getting started](../getting-started.md)

# See many repositories at once

[日本語](../../guide/many-repos.md)

**What you get**: one list of the changes, your pull requests and other people's, in every repository you register.

**What you need**: a login with `gh auth login` (to read the pull requests on GitHub). With [ghq](https://github.com/x-motemen/ghq), yugao finds the folders by itself.

## 1. Register the repositories

Name them in your terminal. It shows what it will do and asks; type `y`.

```sh
yugao repos add acme/api acme/web
```

- If a repository is not where ghq keeps them, give its folder with `--path`.

  ```sh
  yugao repos add acme/api --path ~/src/api
  ```
- If you do not know the name, look for it with `yugao repos search acme`.
- To get one that is not on your computer, run `yugao repos get acme/api` (it needs ghq).

`yugao repos list` shows what is registered.

## 2. Open it

Run `yugao` in **a folder outside any repository**.

```sh
cd ~ && yugao
```

The dashboard has four sections. Go to one with its number.

| Key | What it shows |
|---|---|
| `1` | To review (other people's PRs) |
| `2` | My PRs |
| `3` | Local changes (before the PR) |
| `4` | Approvals (what waits for you to look and send) |

`!` opens the approvals from any other screen, too.

`enter` opens a row, and `esc` goes back.

## 3. Narrow it

- `f`: pick a filter
- `/`: type one, such as `repo:api`, `author:octocat` or `is:new`
- `F`: take it off

## Only the counts, from the terminal

```sh
yugao status
```

It lists what is your turn. It only reads, and does not ask GitHub.

## If it does not work

- **A registered repository does not show**: you opened yugao inside a repository. Then only that one shows.
- **"no data"**: yugao has not been used in that repository. `enter` starts it.
- **"not here"**: its folder is not known. Get it with `yugao repos get`, or register it again with `--path`.
- **To take one off the list**: `R` on the dashboard, choose the row, and press `x`. The folder and the data stay.

In detail: [Cross-repository screen](../tui.md#cross-repository-screen), [the repos command](../cli.md#repos-the-global-registration)

# Reading and continuing talks in Chrome (the Chrome extension)

[日本語](../chrome.md)

With a GitHub pull request open, Chrome's side panel shows the talks you have with your agent in yugao on this computer, and lets you go on with them. Questions and answers go into the local store; nothing is written to GitHub.

What it does now is **reading the talks there are, and asking more in them**. A new question on a line is started from `yugao` on your terminal ([tui.md](tui.md)).

It works in Google Chrome (130 or later) on macOS and Linux, but not in incognito windows.

## Installing

On your terminal:

```sh
yugao chrome install
```

It shows the yugao and git that Chrome will run and the environment they get (`XDG_*`), and asks; type `y` to go on. It then prints the folder it made. Once, in Chrome:

1. Open `chrome://extensions` and turn on "Developer mode"
2. Press "Load unpacked" and choose the extension's folder that was printed
3. Reload the GitHub pages that are open

- **Load only the folder `yugao chrome install` printed.** yugao cannot tell apart another extension that copied the same key.
- `install` works only on a terminal (an agent cannot install it for you). It refuses a `yugao` or `git` that is where others can write, or inside a registered repository.
- Register the repository first (`yugao repos add <owner/name>`, [cli.md](cli.md#repos-the-global-registration)).

## Using it

1. Open a pull request on GitHub and press yugao's icon in the toolbar: the side panel opens
2. The talks are listed by file and line. Those on no line (lines not in the diff now, the title and description, the whole change) are together at the bottom
3. Choose a talk to read all of it. Write in the field below and send it with "Ask" (`⌘⏎` on macOS, `Ctrl+Enter` on Linux). Enter alone does not send

- The panel goes with the pull request of the tab you are looking at.
- When an answer comes, the panel changes at once, and the icon gets **the number of talks with a new answer**. A talk leaves the number when you open it.
- What you are writing is kept for each talk until Chrome is closed. Reloading the extension deletes it.
- If the connection is cut while sending, it connects again and checks whether the question arrived. If it did not, your text stays in the field; press again. It is never sent again by itself. When it says "Whether it was sent is not known", look at the talk before pressing (with the text unchanged, it does not become two).
- A message is up to 16 KiB, and there are up to 10 writes a minute and 120 an hour.
- For an agent to answer, it has to be watching the talks. When it says "No agent is found watching", ask yours to "watch the talks of this change" ([agents.md](agents.md)). Your question is kept, so there is no need to write it again.
- The talks of a closed pull request are only to read. Open a talk with a proposal (of a reply or a fix) in the TUI.

## Upgrading

1. Run `yugao chrome install` again
2. Press yugao's reload button in `chrome://extensions`
3. Reload the GitHub pages that are open
4. Restart the MCP servers (`yugao mcp`) of running agents (an older one does not know a thread that is only a question)

While the versions of the extension and yugao differ, the panel says "yugao and the extension are of different versions" and neither reads nor writes.

## Removing it

```sh
yugao chrome uninstall
```

This deletes the three things put in place (the extension's folder, the small script that starts yugao, and Chrome's setting for it). Then press "Remove" for yugao in `chrome://extensions`. The questions and answers stay on this computer.

## Protections

- The extension's Chrome permissions are three (talking to a program on this computer, temporary storage of its own, the side panel), and the pages of `github.com`. It reads only the pull request's number from the page's URL, and gives the page nothing of the talks. It sends nothing outside.
- yugao takes only eight fixed commands, from this one extension. They read, check, and keep a person's question; they cannot approve anything or send to GitHub.
- Answers are shown as plain text, not drawn as Markdown or HTML, and without links. The writer's name is the one in the local records.
- It does not protect against another program run by the same user of the OS.

## When something goes wrong

See [Troubleshooting](troubleshooting.md#the-chrome-extension).

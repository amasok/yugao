# Asking your agent from Chrome (the Chrome extension)

[日本語](../chrome.md)

With a GitHub pull request open, you can ask the agent on this computer about a line of the diff, and read the answer under that line. The side panel shows all the talks of the pull request and lets you go on with them. Questions and answers go into the local store; nothing is written to GitHub.

Bring the pull request in first (`yugao tui <owner/name>#<number>`, [tui.md](tui.md)). The extension does not bring it in. The same question only threads can be started with `@` (or `i`) on a line of the TUI's diff too, and those made in either are shown in both.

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

### Asking under a line

1. Open the screen of the pull request's whole diff ("Files changed") and point at a line: the flower button shows. **The blue `+` is a comment on GitHub; the flower is a question to your agent here**
2. Press the flower, and a field opens under the line. It checks that the line is the same as in the diff here. Write your question and send it with "Ask" (`⌘⏎` on macOS, `Ctrl+Enter` on Linux). Enter alone does not send
3. The answer comes in the same frame, and you ask more there. "Fold" makes it one line; press that to open it

- The frame says "Local only". It presses none of GitHub's buttons and sends nothing to GitHub.
- On a line with a talk that is not resolved, the flower goes on with that talk.
- When it says "This line is not the same as in the diff here", the question cannot be sent, so that it is not put on another line. The diff here is old: bring it in again in the TUI, then press "Check again". Your text is kept.
- Only lines in the diff can be asked about, not the lines you expanded around it, nor those on the screen of a single commit.
- `esc` closes a field with nothing written in it, and folds a talk or a field with a draft.
- Resolved talks, and the third and later ones on a line, are shown folded.
- A talk that does not fit the line on the screen is not put under it. The panel shows it with "Not the line on the screen".

### Showing and hiding it on GitHub's pages

Turn off "Show on GitHub's pages" at the top of the panel, and the flower and the frames go away from every open tab. The key is `Alt+Shift+Y` (`⌥⇧Y` on macOS).

- Hiding keeps the questions, the answers and what you were writing. Show it again and they are on the same lines. The panel goes on working while it is hidden.
- There is one setting for all pull requests, and it stays after Chrome is closed. While it is hidden, the toolbar icon says `off`.
- If another extension has the same key, choose another in `chrome://extensions/shortcuts`.

### The side panel

1. Open a pull request on GitHub and press yugao's icon in the toolbar: the side panel opens
2. The talks are listed by file and line. Those on no line (lines not in the diff now, the title and description, the whole change) are together at the bottom
3. Choose a talk to read all of it. Ask more in the field below

- The panel goes with the pull request of the tab you are looking at.
- When an answer comes, the panel changes at once, and the icon gets **the number of talks with a new answer**. A talk leaves the number when you open it.

#### Choosing a line in the panel

A new question on a line can be begun in the panel too. It works on a page of the pull request that is not the diff (the conversation tab, for one), and when GitHub changed its screen and no flower shows.

1. Press `Choose a line to ask about` under the list: the files of **the diff on this computer** are listed (not GitHub's screen, but the diff yugao brought in here)
2. Choose a file to see its lines. Move with `↑` `↓`, and choose a line with `⏎` or by pressing it. `esc` goes back
3. The line and the ones before and after it are shown. Write your question in the field below and send it. Once sent, the same screen is that talk

- An added or unchanged line is asked about as a line after the change, a removed one as a line before it (as with the flower).
- A line with the flower's mark has a talk that is not resolved. Choosing it opens that talk, and begins no other.
- What you are writing is the same as in the frame under the line. With the diff's screen open, the text shows under that line too.
- A file with no lines, such as a binary one, cannot be chosen. Up to 2,000 lines are shown at a time, and `Read on` reads the next. Of a line over 4 KiB, the start is shown.
- If the diff here changes while you are choosing (brought in again in the TUI, for one), it says "The diff on this computer has changed". Press `Read again` and choose the line anew. What you wrote comes back when you choose the same line.

### Sending and waiting

- What you are writing is kept for each line and talk until Chrome is closed, and is the same under the line and in the panel. Reloading the extension deletes it.
- If the connection is cut while sending, it connects again and checks whether the question arrived. If it did not, your text stays in the field; press again. It is never sent again by itself. When it says "Whether it was sent is not known", look at the talk before pressing (with the text unchanged, it does not become two).
- A message is up to 16 KiB, and there are up to 10 writes a minute and 120 an hour.
- For an agent to answer, it has to be watching the talks. When it says "No agent is found watching", ask yours to "watch the talks of this change" ([agents.md](agents.md)). Your question is kept, so there is no need to write it again.
- The talks of a closed pull request are only to read. Open a talk with a proposal (of a reply or a fix) in the TUI.

## When GitHub changes its screens

When GitHub changes how its screens are made, the extension may no longer be able to read the lines. The icon then gets a `!`, and the panel says "The lines cannot be read".

- The flower and the frames do not show, but GitHub's page works as it is.
- You can read the talks so far and go on with them in the panel. A new question on a line can be begun there too, with `Choose a line to ask about` ([Choosing a line in the panel](#choosing-a-line-in-the-panel)).
- It shows, too, when the diff is empty or every file is folded. It goes away when you open a file.
- If it stays, see whether there is a newer version of yugao.

## Upgrading

1. Run `yugao chrome install` again
2. Press yugao's reload button in `chrome://extensions`
3. Reload the GitHub pages that are open
4. Restart any running TUI and the MCP servers (`yugao mcp`) of running agents (an older one does not know a thread that is only a question)

While the versions of the extension and yugao differ, the panel says "yugao and the extension are of different versions" and neither reads nor writes.

## Removing it

```sh
yugao chrome uninstall
```

This deletes the three things put in place (the extension's folder, the small script that starts yugao, and Chrome's setting for it). Then press "Remove" for yugao in `chrome://extensions`. The questions and answers stay on this computer.

## Protections

- The extension's Chrome permissions are three (talking to a program on this computer, storage of its own, where drafts are until Chrome is closed and only the setting to show or hide stays, the side panel), and the pages of `github.com`. Of the page, it reads only the pull request's number in the URL and the lines of the diff (the file's mark, the line's number and its text). The lines are used only to compare them with the diff here. It sends nothing outside.
- The scripts of GitHub's page cannot read what is in the frames (questions, answers, drafts). All the page can tell is under which lines there are frames, and their size.
- **Beware of a false frame.** A page's script can draw a frame that looks the same and have you type in it. No page can be kept from this. It is very unlikely within GitHub, but if something looks different from usual, do not type, and look in the side panel. A page cannot draw the panel.
- yugao takes only ten fixed commands, from this one extension. They read, check, and keep a person's question; they cannot approve anything or send to GitHub.
- Pressing `Choose a line to ask about` shows what is in the diff on this computer (the names of the files and the text of the lines) in the panel, including commits not pushed yet. It goes to the panel only: not to GitHub's page, not to the frames under the lines, and it is not kept (closing the panel or choosing another file lets it go). The lines are shown as plain text, and are not put in the question. Until you press, the diff is not read for this.
- Answers are shown as plain text, not drawn as Markdown or HTML, and without links. The writer's name is the one in the local records.
- It does not protect against another program run by the same user of the OS.

## When something goes wrong

See [Troubleshooting](troubleshooting.md#the-chrome-extension).

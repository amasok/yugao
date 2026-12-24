# Ask from Chrome

[日本語](../../guide/chrome.md)

> [!NOTE]
> This comes in the next version. It is not in yugao up to v0.24.0. If `yugao chrome --help` works, you have it.

**What you get**: on a pull request page of GitHub, you ask your agent about a line of the diff, and the answer shows under it. Nothing is written to GitHub.

**What you need**: Google Chrome 130 or later on macOS or Linux, [a connected agent](claude-code.md), and [the repository registered](many-repos.md#1-register-the-repositories).

## 1. Install the extension

1. Run this in your terminal, check what it shows, and type `y`.

   ```sh
   yugao chrome install
   ```
2. In Chrome, open `chrome://extensions` and turn on "Developer mode".
3. Press "Load unpacked" and choose the folder the terminal printed.
4. Reload the GitHub pages that are open.

Load only the folder the terminal printed.

## 2. Bring the pull request here

Open the pull request in yugao first.

```sh
yugao tui <owner/name>#<number>
```

Ask your agent to "watch the talks of this change". If it does not watch, no answer comes.

## 3. Ask about a line

1. On GitHub, open the pull request's "Files changed".
2. Point at a line: a flower button shows. Press it, and a field opens under the line. The blue `+` is a comment on GitHub, so do not mix them up.
3. Write your question and send it with `⌘⏎` on macOS or `Ctrl+Enter` on Linux.
4. The answer comes in the same frame. You can go on asking there.

Press yugao's icon in the toolbar to see all the talks of the pull request in the side panel.

`Alt+Shift+Y` (`⌥⇧Y` on macOS) hides the flower and the frames. Press it again to bring them back.

## If it does not work

- **"yugao is not connected"**: run `yugao chrome install` again.
- **The flower does not show**: reload the page. It does not show on the screen of a single commit.
- **"This line is not the same as in the diff here"**: the pull request here is old. Open it in yugao, press `ctrl+r`, then press "Check again".
- **"This repository is not registered"**: register it with `yugao repos add <owner/name>`.
- **No answer comes**: the agent is not watching. Ask it as in step 2. Your question is kept.

In detail: [Asking your agent from Chrome](../chrome.md), [Troubleshooting (the Chrome extension)](../troubleshooting.md#the-chrome-extension)

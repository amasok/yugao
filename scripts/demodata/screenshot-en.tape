# The English screenshots of the TUI for the README and the docs (docs/images/en/tui-*.png):
# screenshot.tape in English. Run it through
# scripts/demodata/screenshot.sh, which makes the made-up repository and sets the variables.
#
# Each screenshot is taken while the screen is shown, with a pause before and after it:
# vhs saves the frame a little after the Screenshot line, so hiding right away would save
# the next screen instead.
Set Shell "bash"
Set FontFamily "UDEV Gothic"
Set FontSize 16
Set LineHeight 1.25
Set Width 1440
Set Height 770
Set Padding 16
Set Theme "Builtin Dark"
Set TypingSpeed 0

Hide
Type `clear; cd "$YUGAO_DEMO_REPO" && yugao`
Enter
Sleep 2s

# The dashboard's local changes (3): feat/due-date handed back by the agent (the top),
# fix/empty-title on the agent's turn, docs/usage just started.
Type "3"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-list.png"
Sleep 500ms
Hide

# The overview of feat/due-date: the agent's summary, the fix commit and the threads.
Enter
Sleep 1.5s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-overview.png"
Sleep 500ms
Hide

# The diff's tab opens on main.go: a comment on byDue(tasks), the fourth line down.
Type "d"
Sleep 1s
Type "jjjj"
Sleep 300ms
Type "c"
Sleep 500ms
Type "After sorting, does saving change the order in tasks.json too?"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-comment.png"
Sleep 500ms
Hide
Ctrl+S
Sleep 1s

# The diff since the last hand-off (R): only the agent's fix.
Type "R"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-diff.png"
Sleep 500ms
Hide

# The thread the agent fixed, with its fix commit (the comments' tab, then enter).
Type "2"
Sleep 800ms
Enter
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-thread.png"
Sleep 500ms
Hide
Escape
Sleep 500ms

# Handing the draft to the agent (s on the overview), before y.
Type "1"
Sleep 800ms
Type "s"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/en/tui-handoff.png"
Sleep 500ms
Hide
Escape
Sleep 300ms
Ctrl+C

# The GIF of the README (docs/images/demo.gif): one round of a local review on the made-up
# repository. Run it through scripts/demodata/screenshot.sh, which makes the repository and
# sets the variables. Keep it 15–25 seconds and under 2MB (screenshot.sh prints the size).
# demo-en.tape is the same in English: keep the two in step.
Output "docs/images/demo.gif"
Set Shell "bash"
Set FontFamily "UDEV Gothic"
Set FontSize 15
Set LineHeight 1.2
Set Width 1200
Set Height 680
Set Padding 12
Set Framerate 15
Set Theme "Builtin Dark"
Set TypingSpeed 60ms

Hide
Type `clear; cd "$YUGAO_DEMO_REPO" && yugao`
Enter
Sleep 2s
Type "3"
Sleep 1s
Show
Sleep 1.5s

# The overview of feat/due-date, which the agent handed back (the dashboard's local changes).
Enter
Sleep 2.5s

# The whole diff, and a comment on byDue(tasks) in main.go (the agent sees it at once: ctrl+s).
Type "d"
Sleep 1.5s
Type "j"
Sleep 300ms
Type "j"
Sleep 300ms
Type "j"
Sleep 300ms
Type "j"
Sleep 500ms
Type "c"
Sleep 500ms
Type "保存すると tasks.json の順も変わりますか"
Sleep 1s
Ctrl+S
Sleep 1.5s

# The diff since the last hand-off (R): only the agent's fix.
Type "R"
Sleep 2.5s

# Back to the overview, and hand it to the agent (s, then y).
Type "1"
Sleep 800ms
Type "s"
Sleep 1.5s
Type "y"
Sleep 1.5s
Type "q"
Sleep 2s
Hide
Ctrl+C
Sleep 500ms

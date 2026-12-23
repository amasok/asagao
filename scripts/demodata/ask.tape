# The screenshot of the window of @ (docs/images/tui-ask.png). Run it through
# scripts/demodata/screenshot.sh, which has an agent watch asagao meanwhile (demodata
# -watch), so that the window has the row of whom to ask. The other screenshots are taken
# without it (screenshot.tape).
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
Type `clear; HOME="$ASAGAO_DEMO_DIR/home" asagao --offline`
Enter
Sleep 2s

# Close the notice that the keys changed.
Escape
Sleep 400ms

# Open the favorite project, select its second task, show its subtasks and widen the detail.
# The favorite is the fifth from the end of the sidebar.
Escape
Sleep 400ms
Type "G"
Sleep 400ms
Type "kkkk"
Sleep 400ms
Enter
Sleep 400ms
Type "j"
Sleep 400ms
Type "l"
Sleep 400ms
Type "}"
Sleep 400ms

# [agent] is of the settings screenshot.sh writes; nothing is asked.
Type "@"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-ask.png"
Sleep 500ms
Hide
Escape
Sleep 400ms

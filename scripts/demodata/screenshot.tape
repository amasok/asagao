# Screenshot of the TUI for the README (docs/images/tui.png). Run it through
# scripts/demodata/screenshot.sh, which makes the made-up store and sets the variables.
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
# Open the favorite project, select its second task, show its subtasks and widen the detail.
Type "h"
Sleep 300ms
Type "j"
Sleep 300ms
Type "j"
Sleep 300ms
Type "l"
Sleep 1s
Type "j"
Sleep 300ms
Type "l"
Sleep 300ms
Type ">"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui.png"
Hide
Type "q"

# Screenshots of the TUI for the README and docs/tui.md (docs/images/*.png). Run it through
# scripts/demodata/screenshot.sh, which makes the made-up store and sets the variables.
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
Sleep 500ms
Hide

# Board, timeline and calendar (v cycles through them and back to the list).
Type "v"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-board.png"
Sleep 500ms
Hide
Type "v"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-timeline.png"
Sleep 500ms
Hide
Type "v"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-calendar.png"
Sleep 500ms
Hide
Type "v"
Sleep 1s

# The detail of the selected task, full screen.
Enter
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-detail.png"
Sleep 500ms
Hide
Escape
Sleep 500ms

# The space menu.
Space
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-space.png"
Sleep 500ms
Hide
Escape
Sleep 500ms

# Marks for acting on several tasks at once: J marks the task and the next one (a range).
Type "J"
Sleep 300ms
Type "J"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-bulk.png"
Sleep 500ms
Hide

# フィールドを編集 (space $) for the marked tasks.
Space
Sleep 300ms
Type "$"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-bulk-edit.png"
Sleep 500ms
Hide
Escape
Sleep 500ms
Escape
Sleep 500ms

# Quick add: the assignee, the due date and a tag at the end of the name.
Type "a"
Sleep 500ms
Type "公開前にリンク切れを確かめる @kenta 明日 #急ぎ"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-quickadd.png"
Sleep 500ms
Hide
Escape
Sleep 500ms

# The outbox: changes not sent yet, a conflict and a change Asana refused (seeded by demodata).
Type "!"
Sleep 1s
Show
Sleep 500ms
Screenshot "docs/images/tui-outbox.png"
Sleep 500ms
Hide
Escape
Sleep 500ms
Type "q"

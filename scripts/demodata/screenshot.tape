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
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui.png"
Sleep 500ms
Hide

# The board, the timeline and the calendar (v 1 is the list again).
Type "v"
Sleep 400ms
Type "2"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-board.png"
Sleep 500ms
Hide
Type "v"
Sleep 400ms
Type "3"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-timeline.png"
Sleep 500ms
Hide
Type "v"
Sleep 400ms
Type "4"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-calendar.png"
Sleep 500ms
Hide
Type "v"
Sleep 400ms
Type "1"
Sleep 400ms

# The detail of the selected task, full screen, and its tab of local things (⌂).
Enter
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-detail.png"
Sleep 500ms
Hide
Tab
Sleep 400ms
Tab
Sleep 400ms

# A local subtask and a message to write in it.
Type "a"
Sleep 400ms
Type "余白の数値を確かめる"
Sleep 400ms
Enter
Sleep 400ms
Escape
Sleep 400ms
Type "c"
Sleep 400ms
Type "共有する前に B 案の余白を見直す"
Sleep 400ms
Enter
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-local-tab.png"
Sleep 500ms
Hide
Escape
Sleep 400ms
Escape
Sleep 400ms

# The other actions (space), and the help of this screen (?).
Space
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-space.png"
Sleep 500ms
Hide
Escape
Sleep 400ms
Type "?"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-help.png"
Sleep 500ms
Hide
Escape
Sleep 400ms

# Asking the agent ([agent] of the settings screenshot.sh writes; nothing is asked).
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

# Marks for acting on several tasks at once, and setting a field of theirs.
Type "V"
Sleep 400ms
Type "V"
Sleep 400ms
Type "V"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-bulk.png"
Sleep 500ms
Hide
Type "s"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-bulk-edit.png"
Sleep 500ms
Hide
Escape
Sleep 400ms
Escape
Sleep 400ms

# Quick add: the assignee, the due date and a tag at the end of the name.
Type "a"
Sleep 400ms
Type "公開前にリンク切れを確かめる @kenta 明日 #急ぎ"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-quickadd.png"
Sleep 500ms
Hide
Escape
Sleep 400ms
Escape
Sleep 400ms

# What is waiting: the tab of the changes not sent yet, a conflict and a change Asana
# refused (seeded by demodata).
Type "!"
Sleep 400ms
Tab
Sleep 400ms
Tab
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-outbox.png"
Sleep 500ms
Hide
Escape
Sleep 400ms

# The local-only project 作業メモ: the agent's task with its subtasks, and the task being
# sent to Asana (⇡).
Escape
Sleep 400ms
Type "kk"
Sleep 400ms
Enter
Sleep 400ms
Type "l"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-local.png"
Sleep 500ms
Hide

# Sending it to Asana (m u): where to, then the confirmation.
Type "m"
Sleep 400ms
Type "u"
Sleep 400ms
Type "jj"
Sleep 400ms
Enter
Sleep 400ms
Sleep 1500ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-send.png"
Sleep 500ms
Hide
Escape
Sleep 400ms
Escape
Sleep 400ms

# What the agent and the user did locally (space g l).
Space
Sleep 400ms
Type "g"
Sleep 400ms
Type "l"
Sleep 400ms
Sleep 600ms
Show
Sleep 500ms
Screenshot "docs/images/tui-local-activity.png"
Sleep 500ms
Hide
Type "q"
Sleep 400ms

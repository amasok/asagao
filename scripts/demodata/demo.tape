# The GIF of the README (docs/images/demo.gif): a short walk through the TUI on the made-up
# store. Run it through scripts/demodata/screenshot.sh, which makes the store and sets the
# variables. Keep it 15–25 seconds and under 2MB (screenshot.sh prints the size).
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
Type `clear; HOME="$ASAGAO_DEMO_DIR/home" asagao --offline`
Enter
Sleep 2s
Show
Sleep 1.5s

# My Tasks: down and up, to トップページのデザインを確定する.
Type "j"
Sleep 400ms
Type "j"
Sleep 400ms
Type "j"
Sleep 400ms
Type "j"
Sleep 400ms
Type "k"
Sleep 800ms

# The detail of the task, full screen.
Enter
Sleep 2.5s
Escape
Sleep 800ms

# The board (v cycles through board, timeline and calendar, and back to the list).
Type "v"
Sleep 2.5s
Type "v"
Sleep 300ms
Type "v"
Sleep 300ms
Type "v"
Sleep 800ms

# Quick add: the assignee, the due date and a tag at the end of the name; not added (esc).
Type "a"
Sleep 500ms
Type "公開前にリンク切れを確かめる @kenta 明日 #急ぎ"
Sleep 2s
Escape
Sleep 800ms

# The space menu.
Space
Sleep 2.5s
Escape
Sleep 500ms
Type "q"
Sleep 1s

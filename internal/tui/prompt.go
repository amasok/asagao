package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/readmodel"
)

// The text inputs. What opens one says all of it (openPrompt): its words, what it starts
// with, what enter does with what is typed. Nothing else knows the inputs one by one; the
// windows that add a task or write a comment are in writewindow.go.

// promptName is the name of an input: which one is open, for what comes back from another
// screen (forhere.go) and for the tests. What an input does is in its promptState, never
// told by the name.
type promptName string

const (
	promptNone             promptName = "" // closed
	promptCreate           promptName = "create"
	promptSubtask          promptName = "subtask"
	promptAnchorSubtask    promptName = "local subtask" // of an Asana task
	promptComment          promptName = "comment"
	promptAnchorComment    promptName = "local comment" // of an Asana task's local thread
	promptRenameSection    promptName = "rename section"
	promptNewSection       promptName = "new section"
	promptDue              promptName = "due"
	promptStart            promptName = "start"
	promptBulkStart        promptName = "start of the marked"
	promptNewTag           promptName = "new tag"
	promptRenameTag        promptName = "rename tag"
	promptDuplicate        promptName = "duplicate"
	promptAttach           promptName = "attach"
	promptAddPull          promptName = "add pull"
	promptNewProject       promptName = "new project"
	promptTemplateProject  promptName = "project from template"
	promptDuplicateProject promptName = "duplicate project"
	promptField            promptName = "field"
	promptFieldAppend      promptName = "append to field"
	promptFieldOption      promptName = "new option"
	promptBulkField        promptName = "field of the marked"
	promptGitHubField      promptName = "GitHub field"
	promptDepSearch        promptName = "search dependency"
	promptTimeAdd          promptName = "add time"
	promptTimeEdit         promptName = "edit time"
	promptAsk              promptName = "ask"
	promptViewName         promptName = "view name"
)

// promptState is the text input open: how it looks and what it does. Opening one forgets
// all of the one before it, so a target left over from an earlier input is never taken for
// this one. What it changes is in submit, as it was when the input opened.
type promptState struct {
	input textinput.Model
	mode  promptName // promptNone: closed

	// title and hint are its words, before what is typed and while nothing is; value is what
	// it starts with
	title, hint, value string
	// notice is a line shown above the input: the field has a change awaiting approval, and
	// the input starts from Asana's value (approval.go)
	notice string

	// submit is what enter does with what is typed. The input is closed by then: p is what it
	// was, for what may have changed while it was open (marked, text, ask).
	submit func(m *Model, p *promptState, typed string) tea.Cmd
	// clears: nothing typed is an answer too (no date, no value); else enter only closes it
	clears bool
	// asTyped: submit gets the spaces around what is typed too
	asTyped bool
	// onTab, onShiftTab and onEsc are what these keys do (nil: nothing); esc closes it after
	onTab, onShiftTab, onEsc func(m *Model)

	// marked are the marked tasks it is for (nil: it is not for them): those that leave the
	// list leave it too, and it closes when none is left (pruneMarks)
	marked []readmodel.TaskSummary
	text   *textEdit // the text field it is for (nil: none): fieldappend.go
	ask    askTarget // promptAsk: what is asked about, as the window has it (askverbs.go)

	// writeState is the rest of the window that adds a task or writes a comment
	// (writewindow.go)
	writeState
}

// openPrompt opens the input p in the place of the one open.
func (m *Model) openPrompt(p promptState) tea.Cmd {
	p.input = m.prompt.input
	p.input.Reset()
	p.input.Prompt, p.input.Placeholder = p.title, p.hint
	p.input.SetValue(p.value)
	p.input.CursorEnd()
	m.prompt = p
	return m.prompt.input.Focus()
}

// closePrompt closes the prompt open and forgets what it was for.
func (m *Model) closePrompt() {
	m.prompt.input.Blur()
	m.prompt = promptState{input: m.prompt.input}
}

// questionTyped reports whether what is typed is the question of the window that asks the
// agent.
func (m *Model) questionTyped() bool { return m.askWin != nil && m.prompt.mode == promptAsk }

// renderPrompt draws the window that is typed in over back; the other inputs are in the
// footer, under the chooser they were opened from.
func (m *Model) renderPrompt(back string, h int) string {
	switch {
	case m.writing(): // (writewindow.go)
		return m.renderWrite(back, h)
	case m.questionTyped(): // (in its row: askverbs.go)
		return m.renderAskWindow(back, h)
	case m.picker != nil && m.act == nil && m.askWin == nil: // (the time entries)
		return m.renderChooser(back, h)
	}
	return back
}

// typeInPrompt is a key while an input is open.
func (m *Model) typeInPrompt(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	model, cmd := m.handlePromptKey(msg)
	m.afterPrompt(msg.String())
	return model, cmd
}

func (m *Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.writing() { // (the windows: writewindow.go)
		return m.handleWriteKey(msg)
	}
	p := m.prompt
	switch key := msg.String(); {
	case key == "esc":
		if p.onEsc != nil {
			p.onEsc(m)
		}
		m.closePrompt()
		return m, nil
	case key == "tab" && p.onTab != nil:
		p.onTab(m)
		return m, nil
	case key == "shift+tab" && p.onShiftTab != nil:
		p.onShiftTab(m)
		return m, nil
	case key == "enter":
		m.closePrompt()
		typed := p.input.Value()
		if !p.asTyped {
			typed = strings.TrimSpace(typed)
		}
		if strings.TrimSpace(typed) == "" && !p.clears {
			return m, nil
		}
		return m, p.submit(m, &p, typed)
	}
	var cmd tea.Cmd
	m.prompt.input, cmd = m.prompt.input.Update(msg)
	return m, cmd
}

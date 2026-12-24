package app

import (
	"context"
	"strings"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The words of [local] send_warn_words found in what a send makes others see (Issue #328,
// openspec tui-leftovers design-328.md): the previews of the sends list them, and the
// confirmations and dry runs say so. They only tell: no send is stopped by one.

// WarnWord is a word of [local] send_warn_words (as written there) in what a send sends:
// Where the first of it is, and Name the name of what holds it (a subtask, a task or a
// section of a project, a custom field; cut), "" for the very thing sent.
type WarnWord struct {
	Word  string `json:"word"`
	Where string `json:"where"`
	Name  string `json:"name,omitempty"`
}

// The values of WarnWord.Where.
const (
	WarnInName    = "name"
	WarnInNotes   = "notes"
	WarnInComment = "comment"
	WarnInSection = "section" // the name of a section of a project
	WarnInField   = "field"   // the text of a custom field
)

// warnText is a text a send sends, and where it is (as WarnWord says it).
type warnText struct{ where, name, text string }

// findWarnWords finds words in texts, compared as fold makes them: each word once, where it
// is first, in the order of the texts (then of the words).
func findWarnWords(words []string, texts []warnText, fold func(string) string) []WarnWord {
	by := fold
	fold = func(s string) string { return strings.Join(strings.Fields(by(s)), " ") } // (a line break is a space)
	type word struct{ word, folded string }
	var left []word
	seen := map[string]bool{"": true}
	for _, w := range words {
		if f := fold(w); !seen[f] {
			seen[f] = true
			left = append(left, word{w, f})
		}
	}
	var out []WarnWord
	for _, t := range texts {
		if len(left) == 0 {
			break
		}
		if t.text == "" {
			continue
		}
		text := fold(t.text)
		rest := left[:0]
		for _, w := range left {
			if strings.Contains(text, w.folded) {
				out = append(out, WarnWord{Word: w.word, Where: t.where, Name: desk.DepName(termsafe.String(t.name))})
			} else {
				rest = append(rest, w)
			}
		}
		left = rest
	}
	return out
}

// sendWarnWords reads [local] send_warn_words (none without the settings).
func (d *Desk) sendWarnWords() ([]string, error) {
	if d.SendWarnWords == nil {
		return nil, nil
	}
	return d.SendWarnWords()
}

// warnWords finds the words of [local] send_warn_words in what is sent. The comments are
// looked at last: with commentsSent a word that is only there is among sent, else in
// onlyComments (it goes only if the comments are sent too).
func (d *Desk) warnWords(words []string, texts, comments []warnText, commentsSent bool) (sent, onlyComments []WarnWord) {
	if len(words) == 0 {
		return nil, nil
	}
	fold := d.Fold
	if fold == nil {
		fold = strings.ToLower
	}
	found := findWarnWords(words, append(texts[:len(texts):len(texts)], comments...), fold)
	if commentsSent {
		return found, nil
	}
	for _, w := range found {
		if w.Where == WarnInComment {
			onlyComments = append(onlyComments, w)
		} else {
			sent = append(sent, w)
		}
	}
	return sent, onlyComments
}

// taskWarnTexts are the names and descriptions of ts; the first is the task sent itself,
// without a name, unless named says that each has one (a project's tasks).
func (d *Desk) taskWarnTexts(ts []readmodel.DeskTaskRow, named bool) []warnText {
	out := make([]warnText, 0, 2*len(ts))
	for i, t := range ts {
		name := t.Name
		if i == 0 && !named {
			name = ""
		}
		out = append(out, warnText{WarnInName, name, t.Name})
		out = append(out, d.notesWarnTexts(name, t.NotesMD)...)
	}
	return out
}

// notesWarnTexts are a description as it is written (a link's address is only there) and as
// it is read: 社**内** shows 社内, and a\_b a_b.
func (d *Desk) notesWarnTexts(name, md string) []warnText {
	out := []warnText{{WarnInNotes, name, md}}
	if d.Text != nil && md != "" {
		_, plain := d.Text.TaskNotes(md)
		out = append(out, warnText{WarnInNotes, name, plain})
	}
	return out
}

// commentWarnText are a comment's, as notesWarnTexts.
func (d *Desk) commentWarnText(name, md string) []warnText {
	out := []warnText{{WarnInComment, name, md}}
	if d.Text != nil && md != "" {
		_, plain := d.Text.Comment(md)
		out = append(out, warnText{WarnInComment, name, plain})
	}
	return out
}

// commentWarnTexts are the texts of cs, the comments of ts (named as taskWarnTexts).
func (d *Desk) commentWarnTexts(cs []readmodel.DeskCommentRow, ts []readmodel.DeskTaskRow, named bool) []warnText {
	names := map[string]string{}
	for i, t := range ts {
		if i > 0 || named {
			names[t.GID] = t.Name
		}
	}
	var out []warnText
	for _, c := range cs {
		out = append(out, d.commentWarnText(names[c.TaskGID], c.TextMD)...)
	}
	return out
}

// ProjectSendWarnWords finds the words of [local] send_warn_words in what sending local
// project g sends: its name, its sections, its tasks still on the desk (with their
// subtasks) and, with comments, their comments; without, onlyComments are the words that
// would go only with them. Its description is not sent, so it is not looked at.
func (d *Desk) ProjectSendWarnWords(ctx context.Context, g string, comments bool) (sent, onlyComments []WarnWord, err error) {
	st, err := d.sendStore()
	if err != nil {
		return nil, nil, err
	}
	plan, err := st.DeskPlanProjectSend(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	return d.projectWarnWords(plan, comments)
}

// projectWarnWords is ProjectSendWarnWords of what plan sends.
func (d *Desk) projectWarnWords(plan readmodel.DeskProjectSendPlan, comments bool) (sent, onlyComments []WarnWord, err error) {
	words, err := d.sendWarnWords()
	if err != nil || len(words) == 0 {
		return nil, nil, err
	}
	var said []warnText
	// (its name also where an earlier send made it in Asana already: told again, no harm)
	texts := []warnText{{WarnInName, "", plan.Name}}
	for _, s := range plan.Sections {
		texts = append(texts, warnText{WarnInSection, s.Name, s.Name})
	}
	for _, t := range plan.Tasks {
		texts = append(texts, d.taskWarnTexts(t.Tasks, true)...)
		said = append(said, d.commentWarnTexts(t.Comments, t.Tasks, true)...)
	}
	sent, onlyComments = d.warnWords(words, texts, said, comments)
	return sent, onlyComments, nil
}

// WarnWordsNote says ws in l, in one line ("" for none): the first word and where it is,
// and how many others there are.
func WarnWordsNote(l i18n.Lang, ws []WarnWord) string {
	if len(ws) == 0 {
		return ""
	}
	w := ws[0]
	where := map[string]i18n.Text{WarnInName: tWarnInName, WarnInNotes: tWarnInNotes, WarnInComment: tWarnInComment}[w.Where].In(l)
	switch {
	case w.Where == WarnInSection:
		where = tWarnInSection.F(l, w.Name)
	case w.Where == WarnInField:
		where = tWarnInField.F(l, w.Name)
	case w.Name != "":
		where = tWarnOf.F(l, w.Name, where)
	}
	s := tWarnWord.F(l, w.Word, where)
	if n := len(ws) - 1; n > 0 {
		s += tWarnMore.N(l, n, n)
	}
	return s
}

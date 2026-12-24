package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
)

// The lengths of what is written to Asana (Issues #383, #385, #393), with the limits of
// domain/task. A text is counted as the Markdown it is written in, which only this layer
// has: what Asana gets for it can be shorter by far (a link's text without its URL). So the
// Markdown becomes Asana's rich text only through the functions below, which check it
// first (archtest's TestAsanaTextsAreChecked). A name is checked by the store, in the
// transaction that writes it, or by Online for what goes to Asana at once.
//
// What came from Asana longer stays, and is not refused when it is given again.

// written is a text as Asana has it, in the two forms the cache keeps.
type written struct{ html, plain string }

// long reports whether w can be what a Markdown over the limit is converted to: only then
// is the conversion of so long a text worth it.
func (w written) long() bool {
	return len(w.html) > task.MaxTextLen || len(w.plain) > task.MaxTextLen
}

func (w written) is(html, plain string) bool {
	return w.html == html || w.html == "" && w.plain == plain
}

// editableText gives Asana's rich text back as the Markdown it is edited as
// (richtext.Converter has it), and a text without its rich form too.
type editableText interface {
	EditableMarkdown(html string) string
	EditablePlain(plain string) string
}

// editable is w as the Markdown it is edited as, "" when t cannot tell.
func (w written) editable(t RichText) string {
	et, ok := t.(editableText)
	switch {
	case !ok:
		return ""
	case w.html == "":
		return trimText(et.EditablePlain(w.plain))
	}
	return trimText(et.EditableMarkdown(w.html))
}

// trimText is a Markdown without what makes no difference: the space around it, and the
// line breaks of Windows.
func trimText(md string) string {
	return strings.TrimSpace(strings.ReplaceAll(md, "\r\n", "\n"))
}

// Converting can take the square of the length, so a Markdown over the limit is converted
// only when it can be the text there is now (canBe): at most maxLonger characters longer
// than what that is edited as (the same content is seldom written longer), and never over
// maxConverted. What a text is edited as has no bound of its own: a deep quote of many
// lines is a hundred times longer.
const (
	maxLonger    = 1000
	maxConverted = 100_000
)

// canBe reports whether md is short enough to be w, which is edited as was, written again.
func (w written) canBe(was, md string) bool {
	n := utf8.RuneCountInString(was)
	if w.html == "" { // (given again as it is, without the escapes)
		n = max(n, utf8.RuneCountInString(w.plain))
	}
	return utf8.RuneCountInString(md)-strings.Count(md, "\r\n") <= min(n+maxLonger, maxConverted)
}

// same reports whether md, which convert makes html and plain, says what w, edited as was,
// does. Asana writes the same content otherwise than we do (what a mention or a link holds,
// quotes, line breaks), so was is converted too, and the two compared.
func (w written) same(was, md, html, plain string, convert func(md string) (html, plain string, err error)) bool {
	if w.is(html, plain) {
		return true
	}
	trimmed := trimText(md)
	if w.html == "" {
		return was != "" && trimmed == was
	}
	if was == "" || utf8.RuneCountInString(was) > maxConverted {
		return false
	}
	wasHTML, _, err := convert(was)
	if err != nil {
		return false
	}
	if trimmed != md {
		if html, _, err = convert(trimmed); err != nil {
			return false
		}
	}
	return html == wasHTML
}

// toAsana converts md once check lets its length through. Over the limit it is converted
// only to see whether it is what is there now (now; nil: a new text, or not known; t reads
// it back), and only when it is no longer than that can be (canBe). Just what that is edited
// as is not converted at all: the text stays as Asana has it.
func toAsana(t RichText, md string, check func(string) error, now func() (written, error), convert func(md string) (html, plain string, err error)) (html, plain string, err error) {
	tooLong := check(md)
	if tooLong == nil {
		return convert(md)
	}
	if now == nil {
		return "", "", tooLong
	}
	was, err := now()
	if err != nil {
		return "", "", err
	}
	if !was.long() {
		return "", "", tooLong
	}
	edited := was.editable(t)
	if was.html != "" && edited != "" && trimText(md) == edited {
		return was.html, was.plain, nil
	}
	if !was.canBe(edited, md) {
		return "", "", tooLong
	}
	if html, plain, err = convert(md); err != nil {
		return "", "", err
	}
	if !was.same(edited, md, html, plain, convert) {
		return "", "", tooLong
	}
	return html, plain, nil
}

// notesToAsana converts a description (a task's, a project's).
func notesToAsana(t RichText, md string, now func() (written, error)) (html, plain string, err error) {
	return toAsana(t, md, task.CheckNotesLen, now, func(md string) (string, string, error) {
		h, p := t.TaskNotes(md)
		return h, p, nil
	})
}

// commentToAsana converts a comment, ending with line, the agent's footer ("": none), which
// counts in the length.
func commentToAsana(t RichText, md, line string, now func() (written, error)) (html, plain string, err error) {
	return toAsana(t, md, func(md string) error { return checkFootedLen(md, line) }, now,
		func(md string) (string, string, error) { return footedComment(t, md, line) })
}

// statusToAsana converts the body of a status update.
func statusToAsana(t RichText, md string) (html, plain string, err error) {
	return toAsana(t, md, task.CheckBodyLen, nil, func(md string) (string, string, error) {
		h, p := t.StatusUpdate(md)
		return h, p, nil
	})
}

// briefToAsana converts the body of a brief that is not what it was (original).
func briefToAsana(t BriefText, md, original string) (html, plain string, err error) {
	return toAsana(nil, md, task.CheckBodyLen, nil, func(md string) (string, string, error) {
		return t.ProjectBrief(md, original)
	})
}

// checkFootedLen reports an Asana comment too long with line, the agent's footer ("":
// none).
func checkFootedLen(md, line string) error {
	if line != "" {
		md += "\n\n" + line
	}
	return task.CheckCommentLen(md)
}

// checkCreateLens reports a task to create in Asana whose name or notes are too long, for
// a check before anything is written.
func checkCreateLens(name, notes string) error {
	if err := task.CheckNameLen(name); err != nil {
		return err
	}
	return task.CheckNotesLen(notes)
}

// taskTextStore is what the texts of a task now are read with (*store.Store has it;
// without it, a text over the limit is refused as a new one).
type taskTextStore interface {
	GetTask(ctx context.Context, gid string) (*readmodel.TaskDetail, error)
}

// notesNow reads the description task gid has (nil: gid is "", not known).
func (t *Tasks) notesNow(ctx context.Context, gid string) func() (written, error) {
	st, ok := t.Store.(taskTextStore)
	if !ok || gid == "" {
		return nil
	}
	return func() (written, error) {
		d, err := st.GetTask(ctx, gid)
		if err != nil {
			return written{}, err
		}
		return written{d.HTMLNotes, d.Notes}, nil
	}
}

// checkUpdateLens reports a new name or notes too long for the Asana task gid ("": not
// known, they are taken as changed), before anything else of the same edit is written.
func (t *Tasks) checkUpdateLens(ctx context.Context, gid string, u TaskUpdate) error {
	if u.Name != nil {
		if err := task.CheckNameLen(*u.Name); err != nil {
			st, ok := t.Store.(taskTextStore)
			if !ok || gid == "" {
				return err
			}
			now, rerr := st.GetTask(ctx, gid)
			if rerr != nil {
				return rerr
			}
			if now.Name != *u.Name {
				return err
			}
		}
	}
	if u.Notes != nil && task.CheckNotesLen(*u.Notes) != nil {
		_, _, err := notesToAsana(t.Text, *u.Notes, t.notesNow(ctx, gid))
		return err
	}
	return nil
}

// projectTextStore is taskTextStore for the projects.
type projectTextStore interface {
	ProjectOverview(ctx context.Context, gid string) (*readmodel.ProjectOverview, error)
}

// notesNow reads the description project gid has.
func (p *Projects) notesNow(ctx context.Context, gid string) func() (written, error) {
	st, ok := p.Store.(projectTextStore)
	if !ok {
		return nil
	}
	return func() (written, error) {
		o, err := st.ProjectOverview(ctx, gid)
		if err != nil {
			return written{}, err
		}
		return written{o.HTMLNotes, o.Notes}, nil
	}
}

// textNow reads the user's comment storyGID.
func (c *Comments) textNow(ctx context.Context, storyGID string) func() (written, error) {
	st, err := c.confirmStore()
	if err != nil {
		return nil
	}
	return func() (written, error) {
		now, err := st.OwnComment(ctx, storyGID)
		if err != nil {
			return written{}, err
		}
		return written{now.HTMLText, now.Text}, nil
	}
}

// checkNewName reports the name of what is made in Asana at once from a template: too long,
// unless it is the template's own.
func checkNewName(name, template string) error {
	if name == template {
		return nil
	}
	return task.CheckNameLen(name)
}

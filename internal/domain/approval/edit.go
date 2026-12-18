package approval

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// A person changes an approval before approving it (Issue #294, openspec/changes/
// approval-edit-batch design-edit.md): the values of an entry's fields (Edit), or entries
// taken out (Exclude), each with the fingerprint shown. These are the rules both the store
// and the application keep.

var (
	tMaybeSent = i18n.New("[%d] は Asana に届いたかもしれないので、書き換え・外すことはできません",
		"[%d] may have reached Asana: it cannot be changed or taken out")
	tNotEditable = i18n.New("[%d] (%s) は書き換えられません。外す (x) ことはできます",
		"[%d] (%s) cannot be changed; it can be taken out (x)")
	tFieldNotEditable = i18n.New("[%d] の「%s」は書き換えられません", "the %[2]s of [%[1]d] cannot be changed")
	tNoEntry          = i18n.New("[%d] はこの承認待ちにありません", "[%d] is not an entry of this approval")
	tStackedOther     = i18n.New("後の承認待ち %s が同じ欄 (%s) を変えます。先にそちらを捨てるか送ってください",
		"approval %s, queued later, changes the same field (%s); discard or send it first")
	tStackedUser = i18n.New("あなたの未送信の変更が同じ欄 (%s) を変えます。先にそちらを捨てるか送ってください",
		"your unsent change changes the same field (%s); discard or send it first")
	tExcludeAll = i18n.New("全部の変更を外すことになります。外さずに、この承認待ちを捨ててください",
		"that takes every change out; discard this approval instead")
	tExcludeOutside = i18n.New("外すと、承認の外のもの (%s) も消えます。先にそれを動かすか消してください",
		"taking it out would remove what is not this approval's too (%s); move or delete that first")
	tNotEditor = i18n.New("承認待ちの書き換えと外すのは、TUI だけでできます",
		"only the TUI changes approvals or takes their entries out")
)

// ErrNotEditor: a change of an approval (Edit, Exclude) by someone else than a human entry
// point (the TUI; asagao web once it checked the passkey, stage 5).
var ErrNotEditor = i18n.Errorf(tNotEditor)

// ErrExcludeAll: taking out would leave the approval with no entry to send (discard it).
var ErrExcludeAll = i18n.Errorf(tExcludeAll)

// MaybeSent reports whether entry op may have reached its place: sent, or stopped while it
// was sent (verify, sent_at, attempts). It is never changed nor taken out (it could be
// made twice).
func MaybeSent(op outbox.Op) bool {
	return op.State == outbox.StateSent || op.Verify || op.SentAt != "" || op.Attempts > 0
}

// MaybeSentError is an entry (Seq) that may have reached its place (MaybeSent).
type MaybeSentError struct{ Seq int }

func (e *MaybeSentError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *MaybeSentError) Localize(l i18n.Lang) string { return tMaybeSent.F(l, e.Seq) }

// NotEditableError is an entry (Seq, of Kind) whose values cannot be changed (only taken
// out), or a field of it (Field) that cannot.
type NotEditableError struct {
	Seq         int
	Kind, Field string
}

func (e *NotEditableError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NotEditableError) Localize(l i18n.Lang) string {
	if e.Field != "" {
		return tFieldNotEditable.F(l, e.Seq, e.Field)
	}
	return tNotEditable.F(l, e.Seq, e.Kind)
}

// NoEntryError is an entry number (Seq) the approval does not have.
type NoEntryError struct{ Seq int }

func (e *NoEntryError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *NoEntryError) Localize(l i18n.Lang) string { return tNoEntry.F(l, e.Seq) }

// StackedError is a field (Field) that an entry queued later and not sent changes too: of
// approval ID, or the user's ("" ID). Changing it, or taking its entry out, would leave
// that one's before wrong (design-edit.md 3.3).
type StackedError struct{ ID, Field string }

func (e *StackedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *StackedError) Localize(l i18n.Lang) string {
	if e.ID == "" {
		return tStackedUser.F(l, e.Field)
	}
	return tStackedOther.F(l, e.ID, e.Field)
}

// OutsideError is taking out entries that would take with it what is not the approval's
// (Names: a line for each, as the store names them).
type OutsideError struct{ Names []string }

func (e *OutsideError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *OutsideError) Localize(l i18n.Lang) string {
	return tExcludeOutside.F(l, strings.Join(e.Names, ", "))
}

// IsOutside reports whether err is an OutsideError.
func IsOutside(err error) bool {
	var o *OutsideError
	return errors.As(err, &o)
}

// The fields a person changes of each kind of entry in stage 3 (design-edit.md 2 章):
// the plain ones of a task and the text of a comment. The others are stage 4's.
var editableFields = map[outbox.Kind][]string{
	outbox.KindCreateTask:  {"name", "notes", "html_notes", "due_on", "start_on", "completed"},
	outbox.KindUpdateTask:  {"name", "notes", "html_notes", "due_on", "start_on", "completed"},
	outbox.KindAddComment:  {"text", "html_text"},
	outbox.KindUpdateStory: {"text", "html_text"},
}

// EditableFields are the fields of entry op a person may change (those of its kind that
// its payload holds, in a fixed order; none when its kind is not changed).
func EditableFields(op outbox.Op) []string {
	var out []string
	for _, k := range editableFields[op.Kind] {
		if _, ok := op.Payload[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// Editable reports whether entry op may be changed: of a kind whose fields are, holding
// one of them, and not maybe sent.
func Editable(op outbox.Op) bool { return len(EditableFields(op)) > 0 && !MaybeSent(op) }

// CheckEdit checks that set (field → new value) changes only fields of entry op a person
// may change (EditableFields): the first error found, else nil.
func CheckEdit(op outbox.Op, set map[string]any) error {
	if MaybeSent(op) {
		return &MaybeSentError{Seq: op.ApprovalSeq}
	}
	fields := EditableFields(op)
	if len(fields) == 0 {
		return &NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind)}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !slices.Contains(fields, k) {
			return &NotEditableError{Seq: op.ApprovalSeq, Kind: string(op.Kind), Field: k}
		}
	}
	return nil
}

// FieldKey is the field a stacked entry is compared on: notes and html_notes are one (the
// description), text and html_text one (a comment's).
func FieldKey(k string) string {
	switch k {
	case "html_notes":
		return "notes"
	case "html_text":
		return "text"
	}
	return k
}

// DocFields are the fields of entry op a person writes (EditableFields by FieldKey: name,
// notes, due_on, start_on, completed, text), each once, in order.
func DocFields(op outbox.Op) []string {
	var out []string
	for _, k := range EditableFields(op) {
		if f := FieldKey(k); !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// SeqList is seqs as "[1] [2]".
func SeqList(seqs []int) string {
	parts := make([]string, len(seqs))
	for i, s := range seqs {
		parts[i] = "[" + strconv.Itoa(s) + "]"
	}
	return strings.Join(parts, " ")
}

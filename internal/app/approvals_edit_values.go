package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/dates"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/domain/oneline"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/domain/timetrack"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// The values a person writes in the fields of an approval's entry, read as the type of the
// field takes them (approval.TypeOf) and checked as the writes check them (openspec/
// changes/archive/2026-12-25-outbox-core design-edit.md 4 章). A type added to approval.FieldType needs its
// reader in valueReaders.

// editInput is what a person wrote (value) in doc field field of entry op.
type editInput struct {
	op           outbox.Op
	field, value string
}

// has reports whether the entry's payload holds key k.
func (in editInput) has(k string) bool { _, ok := in.op.Payload[k]; return ok }

// payload is the text the entry's payload holds as k ("": none).
func (in editInput) payload(k string) string { s, _ := in.op.Payload[k].(string); return s }

// one is v as the one value the field is written to.
func (in editInput) one(v any) map[string]any { return map[string]any{in.field: v} }

// unknown is the error of a field a reader has no reading for.
func (in editInput) unknown() error {
	return &approval.NotEditableError{Seq: in.op.ApprovalSeq, Kind: string(in.op.Kind), Field: in.field}
}

// valueReader gives the payload's values, by key, of what a person wrote.
type valueReader func(ctx context.Context, a *Approvals, es ApprovalEditStore, in editInput) (map[string]any, error)

var valueReaders = map[approval.FieldType]valueReader{
	approval.TypeText:         readText,
	approval.TypeLong:         readLong,
	approval.TypeDate:         readDate,
	approval.TypeBool:         readBool,
	approval.TypePerson:       readPerson,
	approval.TypeProject:      readChosen,
	approval.TypeSection:      readChosen,
	approval.TypeTask:         readChosen,
	approval.TypeTag:          readChosen,
	approval.TypeCustomType:   readChosen,
	approval.TypeCustomStatus: readChosen,
	approval.TypeMySection:    readChosen,
	approval.TypeSubtype:      readSubtype,
	approval.TypeApproval:     readApprovalStatus,
	approval.TypeFieldValue:   readFieldValue,
	approval.TypeColor:        readColor,
	approval.TypeStatusType:   readStatusType,
	approval.TypeNumber:       readMinutes,
	approval.TypeGitHubValue:  readGitHubValue,
	approval.TypeRepo:         readRepo,
}

// editField puts in set the payload's values of doc field f of entry op written as v. A
// field its kind does not have is an approval.NotEditableError.
func (a *Approvals) editField(ctx context.Context, es ApprovalEditStore, op outbox.Op, f, v string, set map[string]any) error {
	in := editInput{op: op, field: f, value: v}
	read := valueReaders[approval.TypeOf(op.Kind, f)]
	if !approval.HasField(op.Kind, f) || read == nil {
		return in.unknown()
	}
	vals, err := read(ctx, a, es, in)
	if err != nil {
		return err
	}
	maps.Copy(set, vals)
	return nil
}

// readText reads a name or a title.
func readText(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	v := strings.TrimSpace(in.value)
	switch in.field {
	case "name":
		if err := desk.CheckSectionName(v); err != nil { // (a name's rule: not empty, 1,024 characters)
			return nil, err
		}
		return in.one(v), nil
	case "title":
		if in.op.Kind == outbox.KindGitHubCreateDraft || in.op.Kind == outbox.KindGitHubCreateIssue {
			// the markers taken out, one line (design-fields.md 3 章)
			v = outbox.GitHubTitle(outbox.StripGitHubMarkers(in.value))
			if err := outbox.CheckGitHubTitle(v); err != nil {
				return nil, err
			}
			return in.one(v), nil
		}
		if err := task.CheckTitleLen(v); err != nil {
			return nil, err
		}
		return in.one(v), nil
	}
	return nil, in.unknown()
}

// readLong reads a text in Markdown.
func readLong(_ context.Context, a *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	switch in.field {
	case "notes":
		return a.readNotes(in)
	case "text":
		return a.readBodyText(in)
	case "body":
		return readGitHubBody(in)
	}
	return nil, in.unknown()
}

// readNotes reads a description, in the form the entry holds: rich text (with its plain
// text, if held) or plain.
func (a *Approvals) readNotes(in editInput) (map[string]any, error) {
	v := strings.TrimSpace(in.value)
	if err := task.CheckNotesLen(v); err != nil { // (also what stays as it is written)
		return nil, err
	}
	adding := !in.has("html_notes") && !in.has("notes") // (written as Markdown, as a task's description is)
	if !in.has("html_notes") && !(adding && a.Text != nil) {
		return in.one(v), nil
	}
	if a.Text == nil {
		return nil, i18n.Errorf(tEditNoText)
	}
	html, plain, err := notesToAsana(a.Text, v, nil)
	if err != nil {
		return nil, err
	}
	set := map[string]any{"html_notes": html}
	if in.has("notes") {
		set["notes"] = plain
	}
	return set, nil
}

// readBodyText reads a comment, or the body of a status update or of a brief, each
// converted its own way, in the form the entry holds.
func (a *Approvals) readBodyText(in editInput) (map[string]any, error) {
	v := strings.TrimSpace(in.value)
	if v == "" {
		return nil, i18n.Errorf(tEditTextEmpty)
	}
	check := task.CheckCommentLen
	if in.op.Kind == outbox.KindCreateStatus || in.op.Kind == outbox.KindUpdateProjectBrief {
		check = task.CheckBodyLen
	}
	if err := check(v); err != nil { // (also what stays as it is written)
		return nil, err
	}
	if !in.has("html_text") {
		return in.one(v), nil
	}
	if a.Text == nil {
		return nil, i18n.Errorf(tEditNoText)
	}
	var html, plain string
	var err error
	switch in.op.Kind {
	case outbox.KindCreateStatus:
		html, plain, err = statusToAsana(a.Text, v)
	case outbox.KindUpdateProjectBrief: // (its tables and embeds as the agent's kept)
		bt, ok := a.Text.(BriefText)
		if !ok {
			return nil, i18n.Errorf(tEditNoText)
		}
		html, plain, err = briefToAsana(bt, v, in.payload("html_text"))
	default:
		html, plain, err = commentToAsana(a.Text, v, "", nil)
	}
	if err != nil {
		return nil, err
	}
	set := map[string]any{"html_text": html}
	if in.has("text") {
		set["text"] = plain
	}
	return set, nil
}

// readGitHubBody reads the body of a GitHub send, without its marker: the store puts it
// back last.
func readGitHubBody(in editInput) (map[string]any, error) {
	if in.op.Kind == outbox.KindGitHubAddComment {
		marker := in.payload("marker")
		body, err := outbox.GitHubCommentEdited(in.value, marker) // (empty, control characters, too long)
		if err != nil {
			return nil, err
		}
		return in.one(outbox.GitHubEditableBody(body, marker)), nil
	}
	v := strings.TrimSpace(outbox.StripGitHubMarkers(in.value))
	if utf8.RuneCountInString(v) > outbox.MaxGitHubBody {
		return nil, outbox.ErrGitHubBody
	}
	return in.one(v), nil
}

func readDate(_ context.Context, a *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	d, err := dates.Parse(strings.TrimSpace(in.value), a.now())
	if err != nil || in.field == "entered_on" && d == "" {
		return nil, i18n.Errorf(tEditBadDate, in.field, in.value)
	}
	return in.one(d), nil
}

func readBool(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	switch strings.ToLower(strings.TrimSpace(in.value)) {
	case "true", "yes", "x", "完了":
		return in.one(true), nil
	case "false", "no", "", "未完了":
		return in.one(false), nil
	}
	return nil, i18n.Errorf(tEditBadBool, in.value)
}

// readPerson reads a member of the workspace; none only where the field may be cleared.
func readPerson(ctx context.Context, _ *Approvals, es ApprovalEditStore, in editInput) (map[string]any, error) {
	g, err := es.ResolveUser(ctx, strings.TrimSpace(in.value))
	if err != nil {
		return nil, err
	}
	if g == "" && in.field != "assignee" && in.field != "owner" {
		return nil, i18n.Errorf(tEditNeedValue, in.field)
	}
	return in.one(g), nil
}

// readChosen reads the gid of what is chosen in a list, which the store checks; none only
// for a parent and for a place (before or after what).
func readChosen(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	v := strings.TrimSpace(in.value)
	if v == "" && !slices.Contains([]string{"parent", "insert_before", "insert_after", "before", "after"}, in.field) {
		return nil, i18n.Errorf(tEditNeedValue, in.field)
	}
	return in.one(v), nil
}

func readSubtype(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	s, err := task.ParseSubtype(strings.TrimSpace(in.value))
	if err != nil {
		return nil, err
	}
	return in.one(s), nil
}

func readApprovalStatus(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	s, err := task.ParseApprovalStatus(strings.TrimSpace(in.value))
	if err != nil {
		return nil, err
	}
	return in.one(s), nil
}

// readFieldValue reads the value of a set_custom_field, as the type of its field takes it.
// (A custom field of a create goes in its map: entryRequest reads it.)
func readFieldValue(ctx context.Context, a *Approvals, es ApprovalEditStore, in editInput) (map[string]any, error) {
	if in.field != "value" {
		return nil, in.unknown()
	}
	val, err := a.fieldValue(ctx, es, in.payload("field"), in.value)
	if err != nil {
		return nil, err
	}
	return in.one(val), nil
}

func readColor(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	normalize := project.NormalizeColor
	if in.op.Kind == outbox.KindUpdateTag {
		normalize = tag.NormalizeColor
	}
	c, err := normalize(strings.TrimSpace(in.value))
	if err != nil {
		return nil, err
	}
	return in.one(c), nil
}

func readStatusType(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	v := strings.TrimSpace(in.value)
	if !project.IsStatusType(v) {
		return nil, i18n.Errorf(tEditBadChoice, in.field, v)
	}
	return in.one(v), nil
}

// readMinutes reads the time of a time entry.
func readMinutes(_ context.Context, _ *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	n, err := timetrack.ParseDuration(strings.TrimSpace(in.value))
	if err != nil {
		return nil, err
	}
	return in.one(n), nil
}

// readGitHubValue reads the value of a field of GitHub's project, as its type takes it.
func readGitHubValue(ctx context.Context, a *Approvals, es ApprovalEditStore, in editInput) (map[string]any, error) {
	def, err := es.GitHubFieldDef(ctx, in.payload("project"), in.payload("field"))
	if err != nil {
		return nil, err
	}
	v := oneline.Seen(in.value)
	if strings.TrimSpace(v) == "" { // none: the field is cleared
		return in.one(nil), nil
	}
	val, _, err := fieldValue(def, v, a.now)
	if err != nil {
		return nil, err
	}
	return in.one(val), nil
}

func readRepo(_ context.Context, a *Approvals, _ ApprovalEditStore, in editInput) (map[string]any, error) {
	v := strings.ToLower(strings.TrimSpace(in.value))
	if !outbox.ValidGitHubRepo(v) {
		return nil, i18n.Errorf(tEditBadChoice, in.field, v)
	}
	// (as a send is queued: only a repository the settings watch)
	if !settings.ValidGitHubRepo(v) || !slices.Contains(a.GitHub.Repos(), v) {
		return nil, fmt.Errorf("%w: %s", ErrGitHubRepoNotWatched, v)
	}
	return in.one(v), nil
}

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
)

// valuesStore reads the values that need the store, saying in each what it was asked.
type valuesStore struct{ ApprovalEditStore }

func (valuesStore) ResolveUser(_ context.Context, arg string) (string, error) {
	switch arg {
	case "", "none":
		return "", nil
	case "nobody":
		return "", errors.New("no user nobody")
	}
	return "user:" + arg, nil
}

func (valuesStore) ParseCustomFieldValue(_ context.Context, g string, in any, now time.Time) (any, error) {
	if g != "cf1" {
		return nil, fmt.Errorf("no custom field %q", g)
	}
	if in == "" {
		return nil, nil
	}
	return fmt.Sprintf("%s=%v (%s)", g, in, now.Format(time.DateOnly)), nil
}

func (valuesStore) GitHubFieldDef(_ context.Context, project, field string) (ghmodel.ProjectField, error) {
	if project != "PVT_1" || field != "F_1" {
		return ghmodel.ProjectField{}, fmt.Errorf("no field %q of %q", field, project)
	}
	return ghmodel.ProjectField{ID: field, Type: ghmodel.FieldSingleSelect,
		Options: []ghmodel.FieldOption{{ID: "o1", Name: "Todo"}, {ID: "o2", Name: "Done"}}}, nil
}

const valuesGolden = "testdata/approval_edit_values.golden"

var valuesMarker = strings.Repeat("a", 22)

// valuesOp is an entry of kind k that holds every field any kind has.
func valuesOp(k outbox.Kind) outbox.Op {
	p := map[string]any{"marker": valuesMarker, "body": "前\n\n" + outbox.GitHubMarker(valuesMarker), "field": "cf1", "project": "p1",
		"notes": "前", "html_notes": "<body>前</body>", "text": "前", "html_text": "<body>前</body>",
		"custom_fields": map[string]any{"cf1": "o1"}, "completed": false, "liked": false, "duration_minutes": float64(30)}
	for _, f := range []string{"name", "title", "due_on", "start_on", "entered_on", "assignee", "user", "owner", "color", "status_type",
		"repo", "section", "parent", "dependency", "insert_before", "insert_after", "before", "after", "tag", "resource_subtype",
		"approval_status", "custom_type", "custom_type_status_option", "value"} {
		p[f] = "前"
	}
	if k == outbox.KindGitHubSetField {
		p["project"], p["field"] = "PVT_1", "F_1"
	}
	return outbox.Op{Kind: k, ApprovalSeq: 1, Payload: p}
}

type valueInput struct{ label, v string }

func long(n int) valueInput { return valueInput{fmt.Sprintf("あ×%d", n), strings.Repeat("あ", n)} }

// valueInputs are what a person writes in field f, right and wrong.
func valueInputs(k outbox.Kind, f string) []valueInput {
	var vs []string
	var longs []valueInput
	switch approval.TypeOf(k, f) {
	case approval.TypeText:
		vs = []string{" 名前 ", "一\n二", "a " + outbox.GitHubMarker(valuesMarker) + " b", " "}
		longs = []valueInput{long(task.MaxNameLen), long(task.MaxNameLen + 1)}
	case approval.TypeLong:
		vs = []string{" # 題\n**太字** ", "a " + outbox.GitHubMarker(valuesMarker) + " b", " "}
		longs = []valueInput{long(task.MaxTextLen), long(task.MaxTextLen + 1), long(outbox.MaxGitHubBody), long(outbox.MaxGitHubBody + 1)}
	case approval.TypeDate:
		vs = []string{" 2026-12-30 ", "tomorrow", "none", "", "2026-13-45"}
	case approval.TypeBool:
		vs = []string{"true", " Yes ", "x", "完了", "false", "no", "", "未完了", "たぶん"}
	case approval.TypePerson:
		vs = []string{" me ", "none", " ", "nobody"}
	case approval.TypeColor:
		vs = []string{" Dark-Red ", "none", "", "rainbow"}
	case approval.TypeStatusType:
		vs = []string{" at_risk ", "", "fine"}
	case approval.TypeNumber:
		vs = []string{" 1h30m ", "90", "0", "", "x"}
	case approval.TypeRepo:
		vs = []string{" AMASOK/asagao ", "someone/else", "../x", ""}
	case approval.TypeGitHubValue:
		vs = []string{" Done ", "o1", " ", "Later"}
	case approval.TypeSubtype:
		vs = []string{" milestone ", "task", "", "x"}
	case approval.TypeApproval:
		vs = []string{" approved ", "却下する", "", "x"}
	default: // what the store checks
		vs = []string{" x1 ", " "}
	}
	var out []valueInput
	for _, v := range vs {
		out = append(out, valueInput{fmt.Sprintf("%q", v), v})
	}
	return append(out, longs...)
}

// shownValues writes what reading a value gave: the error, or the payload's values.
func shownValues(t *testing.T, set map[string]any, err error) string {
	t.Helper()
	if err != nil {
		return "error: " + i18n.Message(i18n.Ja, err)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	short := map[string]any{}
	for k, v := range set {
		if s, ok := v.(string); ok && utf8.RuneCountInString(s) > 200 {
			r := []rune(s)
			v = fmt.Sprintf("%s…%s (%d characters)", string(r[:10]), string(r[len(r)-10:]), len(r))
		}
		short[k] = v
	}
	if err := enc.Encode(short); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(b.String())
}

// Every type a field can have is read: those of the kinds' fields, and none is left over.
func TestEveryFieldTypeHasAReader(t *testing.T) {
	used := map[approval.FieldType]bool{}
	for _, k := range outbox.AllKinds() {
		for _, f := range approval.DocFields(valuesOp(k)) {
			typ := approval.TypeOf(k, f)
			used[typ] = true
			if valueReaders[typ] == nil {
				t.Errorf("%s %s: no reader of %q", k, f, typ)
			}
		}
	}
	for typ := range valueReaders {
		if !used[typ] {
			t.Errorf("%q: no field has it", typ)
		}
	}
}

// An entry a person adds takes the fields of its kind only: another one, even left empty,
// is refused (it was dropped without a word), and nothing is asked of the store for it.
func TestRowRequestsUnknownField(t *testing.T) {
	ctx := context.Background()
	a := &Approvals{Text: richtext.Converter{}}
	needs := map[outbox.Kind]EditDoc{
		outbox.KindAddTag: {"tag": "g1"}, outbox.KindRemoveTag: {"tag": "g1"},
		outbox.KindAddFollower: {"user": "me"}, outbox.KindRemoveFollower: {"user": "me"},
		outbox.KindAddProject: {"project": "p1"}, outbox.KindRemoveProject: {"project": "p1"},
		outbox.KindAddDependency: {"dependency": "t2"}, outbox.KindRemoveDependency: {"dependency": "t2"},
		outbox.KindSetCustomField: {"field": "cf1", "value": "x"}, outbox.KindSetParent: {"parent": ""},
		outbox.KindMoveTask: {"project": "p1", "section": "s1"},
	}
	unknown := []string{"zzz", "", "Tag", "tag ", "name", "notes", "title", "text", "body", "due_on", "html_notes", "task_gid",
		"custom_fields", approval.CustomFieldPrefix + "cf1", "field", "value", "user", "tag", "parent", "section"}
	for _, k := range approval.RowKinds {
		doc, ok := needs[k]
		if !ok {
			t.Errorf("%s: not in the test", k)
			continue
		}
		rows, err := a.rowRequests(ctx, valuesStore{}, []RowInput{{Kind: k, Target: "t1", Doc: doc}})
		if err != nil || len(rows) != 1 || len(rows[0].Fields) != len(doc) {
			t.Errorf("%s: its own fields = %+v, %v", k, rows, err)
		}
		for _, f := range unknown {
			if approval.HasField(k, f) || k == outbox.KindSetCustomField && f == "field" {
				continue
			}
			for _, v := range []string{"x", ""} {
				bad := maps.Clone(doc)
				bad[f] = v
				var ne *approval.NotEditableError
				if _, err := a.rowRequests(ctx, valuesStore{}, []RowInput{{Kind: k, Target: "t1", Doc: bad}}); !errors.As(err, &ne) {
					t.Errorf("%s: field %q = %q: %v", k, f, v, err)
				} else if ne.Field != f || ne.Kind != string(k) || f != "" && strings.Contains(i18n.Message(i18n.Ja, err), "[0]") {
					t.Errorf("%s: field %q: %v", k, f, err)
				}
			}
		}
	}
}

// A field its kind does not have, and a custom field of a create (which goes in its map),
// is refused by editField itself, with nothing put in the payload.
func TestEditFieldUnknown(t *testing.T) {
	a := &Approvals{Text: richtext.Converter{}}
	for _, k := range outbox.AllKinds() {
		op := valuesOp(k)
		for _, f := range []string{"zzz", "", "gid", "marker", "html_text", "custom_fields", approval.CustomFieldPrefix + "cf1"} {
			set := map[string]any{}
			var ne *approval.NotEditableError
			if err := a.editField(context.Background(), valuesStore{}, op, f, "x", set); !errors.As(err, &ne) || len(set) != 0 {
				t.Errorf("%s %q = %v, %v", k, f, set, err)
			}
		}
	}
}

// The value of every field a person changes, of every kind, as it is written to the entry
// (Issue #387, openspec/changes/archive/2026-12-25-outbox-core/design-edit.md 4 章): what a value a person
// wrote becomes, in an entry that holds every field (held), its texts plain only (plain) or
// none of what may be added (absent), without the conversion of texts (held-noconv,
// absent-noconv), and in an entry added (row). The golden file was made from the code
// before the values were read by type.
//
// APPROVAL_UPDATE_GOLDEN=1 go test -run TestApprovalEditValues ./internal/app writes it from
// the code as it is now, to check by eye.
func TestApprovalEditValues(t *testing.T) {
	ctx := context.Background()
	a := &Approvals{Text: richtext.Converter{}, GitHub: NewGitHubScope(nil, []string{"amasok/asagao"}, nil),
		Clock: func() time.Time { return time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC) }}
	noConv := *a
	noConv.Text = nil
	without := func(op outbox.Op, keys ...string) outbox.Op {
		p := map[string]any{}
		for k, v := range op.Payload {
			if !slices.Contains(keys, k) {
				p[k] = v
			}
		}
		op.Payload = p
		return op
	}
	var got strings.Builder
	for _, k := range outbox.AllKinds() {
		held := valuesOp(k)
		for _, f := range approval.DocFields(held) {
			absent := without(held, append(approval.PayloadKeys(f), "custom_fields")...)
			for _, in := range valueInputs(k, f) {
				var results []string // in the order first seen
				forms := map[string][]string{}
				add := func(form string, set map[string]any, err error) {
					r := shownValues(t, set, err)
					if forms[r] == nil {
						results = append(results, r)
					}
					forms[r] = append(forms[r], form)
				}
				entry := func(form string, a *Approvals, op outbox.Op) {
					req, err := a.entryRequest(ctx, valuesStore{}, op, approval.Edits{}, EntryChange{Seq: 1, After: EditDoc{f: in.v}})
					if err != nil {
						add(form, nil, err)
						return
					}
					add(form, req.Set, nil)
				}
				entry("held", a, held)
				if f == "notes" || f == "text" {
					entry("plain", a, without(held, "html_notes", "html_text"))
					entry("held-noconv", &noConv, held)
				}
				if slices.Contains(approval.AddableFields(absent), f) {
					entry("absent", a, absent)
					if f == "notes" {
						entry("absent-noconv", &noConv, absent)
					}
				}
				if slices.Contains(approval.RowKinds, k) {
					doc := EditDoc{f: in.v}
					if k == outbox.KindSetCustomField {
						doc["field"] = " cf1 "
					}
					rows, err := a.rowRequests(ctx, valuesStore{}, []RowInput{{Kind: k, Target: "t1", Doc: doc}})
					if err != nil {
						add("row", nil, err)
					} else {
						add("row", rows[0].Fields, nil)
					}
				}
				for _, r := range results {
					fmt.Fprintf(&got, "%s %s %s [%s] %s\n", k, f, in.label, strings.Join(forms[r], " "), r)
				}
			}
		}
	}
	if os.Getenv("APPROVAL_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(valuesGolden, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(valuesGolden)
	if err != nil {
		t.Fatal(err)
	}
	gotLines, want := strings.Split(got.String(), "\n"), strings.Split(string(b), "\n")
	for _, l := range want {
		if !slices.Contains(gotLines, l) {
			t.Errorf("no more: %s", l)
		}
	}
	for _, l := range gotLines {
		if !slices.Contains(want, l) {
			t.Errorf("new: %s", l)
		}
	}
	if !t.Failed() && got.String() != string(b) {
		t.Error("the same lines in another order")
	}
}

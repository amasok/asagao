package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// Attack tests of the file a change is written in (Issue #294 段 3): opening it and
// closing it unchanged must change nothing, whatever the agent's values were.

func taskEdit(draft app.EditDoc) *apvEdit {
	return &apvEdit{seq: 1, kind: outbox.KindUpdateTask, fields: []string{"name", "notes", "due_on", "completed"},
		shown: copyDoc(draft), draft: copyDoc(draft)}
}

// A value the agent wrote (padding, a trailing line, CRLF) must come back as it was when
// the person changed nothing: else "close it unchanged to change nothing" is false and
// the agent's text is rewritten.
func TestAttackDocRoundTripUnchanged(t *testing.T) {
	for name, d := range map[string]app.EditDoc{
		"trailing newline": {"name": "n", "notes": "説明\n", "due_on": "2026-12-24", "completed": "false"},
		"leading spaces":   {"name": "n", "notes": "  インデント\n本文", "due_on": "2026-12-24", "completed": "false"},
		"padded name":      {"name": " n ", "notes": "x", "due_on": "2026-12-24", "completed": "false"},
		"crlf":             {"name": "n", "notes": "a\r\nb", "due_on": "2026-12-24", "completed": "false"},
		"empty notes":      {"name": "n", "notes": "", "due_on": "", "completed": "false"},
		"dashes in notes":  {"name": "n", "notes": "a\n---\nb", "due_on": "", "completed": "false"},
		"colon in name":    {"name": "a: b", "notes": "x", "due_on": "", "completed": "true"},
	} {
		t.Run(name, func(t *testing.T) {
			e := taskEdit(d)
			got, err := parseApvDoc(apvDocText(i18n.En, editApvID, e), e)
			if err != nil {
				t.Fatal(err)
			}
			if n := changedFields(&apvEdit{fields: e.fields, shown: e.shown, draft: got}); n != 0 {
				t.Errorf("%d fields changed by opening and closing the file: %q -> %q", n, d, got)
			}
		})
	}
}

// The same through docOf, with the rich text an agent writes (code blocks, lists, spaces,
// a bare newline): opening the editor and closing it unchanged changes no field.
func TestAttackDocRoundTripRichNotes(t *testing.T) {
	for name, h := range map[string]string{
		"code":    "<body><pre>a\n  b\n</pre></body>",
		"list":    "<body><ul><li>a</li><li>b</li></ul></body>",
		"newline": "<body>a\n</body>",
		"lead":    "<body> a</body>",
		"empty":   "<body></body>",
		"br":      "<body>a<br>b<br></body>",
		"nbsp":    "<body>a&nbsp;</body>",
	} {
		t.Run(name, func(t *testing.T) {
			op := outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"name": "n", "html_notes": h, "notes": "p", "due_on": "2026-12-24", "completed": false}}
			doc := docOf(op)
			e := &apvEdit{seq: 1, kind: op.Kind, fields: []string{"name", "notes", "due_on", "completed"}, shown: doc, draft: copyDoc(doc)}
			got, err := parseApvDoc(apvDocText(i18n.En, editApvID, e), e)
			if err != nil {
				t.Fatal(err)
			}
			if got["notes"] != doc["notes"] {
				t.Errorf("notes %q -> %q", doc["notes"], got["notes"])
			}
		})
	}
}

// A control character a rich text writes as a reference is shown as its code and is not in
// the editor's file, and opening and closing the file keeps it, also in a draft changed
// elsewhere.
func TestAttackDocControlReferences(t *testing.T) {
	op := outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"name": "n", "html_notes": "<body>a&#x202e;b&#27;[8mc&#13;\nd</body>", "notes": "p"}}
	doc := docOf(op)
	if s := visible(doc["notes"]); !strings.Contains(s, "⟨U+202E⟩") || !strings.Contains(s, "⟨U+001B⟩") {
		t.Errorf("the screens show %q", s)
	}
	e := &apvEdit{seq: 1, kind: op.Kind, fields: []string{"name", "notes"}, shown: doc, draft: copyDoc(doc)}
	file := apvDocText(i18n.En, editApvID, e)
	if !termsafe.Safe(file) || !strings.Contains(file, "a\ufffdb") {
		t.Errorf("the file is %q", file)
	}
	if got, err := parseApvDoc(file, e); err != nil || got["notes"] != doc["notes"] {
		t.Errorf("closed unchanged: %q (%v), was %q", got["notes"], err, doc["notes"])
	}
	e.draft["notes"] = "draft " + doc["notes"]
	if got, err := parseApvDoc(apvDocText(i18n.En, editApvID, e), e); err != nil || got["notes"] != e.draft["notes"] {
		t.Errorf("a draft closed unchanged: %q (%v), was %q", got["notes"], err, e.draft["notes"])
	}
	if got, err := parseApvDoc(strings.Replace(file, "a\ufffdb", "a b", 1), e); err != nil || !termsafe.Safe(got["notes"]) || !strings.Contains(got["notes"], "a b") {
		t.Errorf("changed: %q (%v)", got["notes"], err)
	}
}

// A value with a line break (an agent's name) cannot make the file say something else:
// it is an error or kept whole, never a field the person did not see change.
func TestAttackDocFieldInjection(t *testing.T) {
	d := app.EditDoc{"name": "件名\ncompleted: true\ndue_on: 2099-01-01", "notes": "x", "due_on": "2026-12-24", "completed": "false"}
	e := taskEdit(d)
	got, err := parseApvDoc(apvDocText(i18n.En, editApvID, e), e)
	if err != nil {
		return // refused: fine
	}
	if got["completed"] != "false" || got["due_on"] != "2026-12-24" {
		t.Errorf("a name with line breaks wrote other fields: completed=%q due_on=%q", got["completed"], got["due_on"])
	}
}

// A key written twice, or the front matter closed early by a value, is not read as one
// field of two values.
func TestAttackDocDuplicateKey(t *testing.T) {
	e := taskEdit(app.EditDoc{"name": "n", "notes": "x", "due_on": "2026-12-24", "completed": "false"})
	text := apvDocText(i18n.En, editApvID, e)
	bad := strings.Replace(text, "due_on: 2026-12-24\n", "due_on: 2026-12-24\ndue_on: 2099-01-01\n", 1)
	if got, err := parseApvDoc(bad, e); err == nil && got["due_on"] == "2099-01-01" {
		t.Errorf("a duplicated key was taken (last wins silently)")
	}
}

// What the agent wrote, shown beside the person's value or as what was taken out, never
// drives the terminal: no escape, no bidi, no line break out of its line.
func TestAttackAgentValuesAreVisible(t *testing.T) {
	st := fixtureStore(t)
	h := storeHarness(t, st, 140, 50)
	evil := "\x1b]52;c;ZXZpbA==\x07a‮b c\x9b2J\nfake line"
	v := &approvalView{id: editApvID}
	v.sc.Approval.EditedBy = "tui\x1b[2J‮"
	v.sc.Approval.EditedAt = "2026-12-18T09:00:00Z\x1b[2J"
	v.sc.Approval.Edits.Entries = map[string]approval.EntryEdit{"1": {AgentAfter: map[string]any{
		"name": evil, "due_on": evil, "notes": evil, "html_notes": "<body>" + evil + "</body>", "text": evil, "weird\x1b[2J": evil}}}
	v.sc.Approval.Edits.Excluded = []approval.ExcludedEntry{{Seq: 2, Kind: "update_task" + evil, Target: "t" + evil}}
	e := readmodel.ApprovalEntry{Op: outbox.Op{Kind: outbox.KindUpdateTask, ApprovalSeq: 1, Payload: map[string]any{"notes": "x", "html_notes": "<body>x</body>"}}}
	var all []string
	for _, showAgent := range []bool{false, true} {
		v.showAgent = showAgent
		all = append(all, h.m.agentLines(v, e, 80)...)
	}
	all = append(all, h.m.excludedLines(v)...)
	all = append(all, h.m.editedBanner(v))
	ed := &apvEdit{seq: 1, kind: outbox.KindUpdateTask, target: "t" + evil, fields: []string{"name", "notes", "due_on", "completed"},
		shown: app.EditDoc{"name": evil, "notes": evil, "due_on": evil, "completed": "false"}, draft: app.EditDoc{"name": evil + "2", "notes": evil, "due_on": evil, "completed": "true"}}
	e.Op.TaskGID, e.Op.TaskName = "t1", evil
	e.Before = map[string]any{"name": evil, "notes": evil, "due_on": evil}
	v.sc.Entries, v.names, v.edit = []readmodel.ApprovalEntry{e}, map[string]taskName{"t1": {name: evil}}, ed
	all = append(all, tableDrawn(h, v)...)
	for _, line := range all {
		for _, r := range line {
			bad := r == '\n' || r == 0x1b || r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r == 0x2028 || r == 0x7
			if bad && r != '\x1b' { // (the styles' own escapes are the app's)
				t.Errorf("line carries %U: %q", r, line)
			}
		}
		if strings.Contains(line, "\x1b]") {
			t.Errorf("an escape sequence of the agent's came through: %q", line)
		}
	}
}

// A comment's text starting like the head is kept whole.
func TestAttackDocCommentLookingLikeHead(t *testing.T) {
	c := &apvEdit{seq: 1, kind: outbox.KindAddComment, fields: []string{"text"}, shown: app.EditDoc{"text": "# asagao: x\n本文"}, draft: app.EditDoc{"text": "# asagao: x\n本文"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		got, err := parseApvDoc(apvDocText(l, editApvID, c), c)
		if err != nil || got["text"] != "# asagao: x\n本文" {
			t.Errorf("%v: %q %v", l, got["text"], err)
		}
	}
}

// The size limit is exactly 256 KiB: that is read, one more byte is not.
func TestAttackDocSizeBoundary(t *testing.T) {
	e := &apvEdit{seq: 1, kind: outbox.KindAddComment, fields: []string{"text"}, shown: app.EditDoc{"text": ""}, draft: app.EditDoc{"text": ""}}
	for n, ok := range map[int]bool{maxApvDoc: true, maxApvDoc + 1: false} {
		path, err := writeTemp("asagao-approval-*.md", strings.Repeat("a", n))
		if err != nil {
			t.Fatal(err)
		}
		_, err = readApvDoc(path, e)
		if (err == nil) != ok {
			t.Errorf("%d bytes: err = %v", n, err)
		}
	}
}

// A file that lost a field, or whose body is added to a task without a description.
func TestAttackDocShapeBroken(t *testing.T) {
	e := taskEdit(app.EditDoc{"name": "n", "notes": "x", "due_on": "2026-12-24", "completed": "false"})
	text := apvDocText(i18n.En, editApvID, e)
	for name, bad := range map[string]string{
		"empty":         "",
		"only head":     "# asagao: x\n",
		"missing field": strings.Replace(text, "completed: false\n", "", 1),
		"added field":   strings.Replace(text, "---\nx", "assignee: me\n---\nx", 1),
		"notes key":     strings.Replace(text, "completed: false\n", "completed: false\nnotes: y\n", 1),
		"no colon":      strings.Replace(text, "completed: false\n", "completed false\n", 1),
	} {
		if _, err := parseApvDoc(bad, e); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

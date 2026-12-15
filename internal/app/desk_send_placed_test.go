package app_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #151 段 4 (design 3 章「Asana に上げる」, 4 章「上げるとき」): a local-only task placed
// on Asana goes where it is placed, with the local values Asana takes there.

// fieldEnv is newSendEnv with 新居's fields (deskFieldsEnv's).
func fieldSendEnv(t *testing.T) *sendEnv {
	e := newSendEnv(t)
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", fieldSettings(true)))
	return e
}

// created is the data of each create of a task Asana got, by name.
func (e *sendEnv) created() map[string]map[string]any {
	e.t.Helper()
	out := map[string]map[string]any{}
	for _, r := range e.srv.Requests() {
		if r.Method != "POST" || !(r.Path == "/tasks" || strings.HasSuffix(r.Path, "/subtasks")) {
			continue
		}
		var body struct{ Data map[string]any }
		e.must(json.Unmarshal(r.Body, &body))
		body.Data["_path"] = r.Path
		out[body.Data["name"].(string)] = body.Data
	}
	return out
}

func (e *sendEnv) memoNotes(name string) string {
	e.t.Helper()
	ts, err := e.st.DeskTasks(e.ctx, readmodel.TaskFilter{})
	e.must(err)
	for _, x := range ts {
		if x.Name == desk.MemoName(i18n.Ja, name) {
			d, err := e.st.DeskTask(e.ctx, x.GID)
			e.must(err)
			return d.Notes
		}
	}
	return ""
}

func TestSendPlacedTaskWithFields(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "見積もり": 2.0, "メモ欄": "壁際"}, false))
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "寸法を測る", ParentGID: g})
	e.must(err)
	e.must(e.setFields(sub, map[string]any{"優先度": "低"}, false))

	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, nil)
	e.must(err)
	if p := pv.DryRun; p == nil || len(p.Tasks) != 2 || p.SubtaskFieldsKept != 1 || len(p.DroppedFields) != 1 ||
		p.DroppedFields[0].Reason != desk.DroppedSubtask || p.DroppedFields[0].TaskGID != sub {
		t.Fatalf("dry run %+v", pv.DryRun)
	}
	if e.opsOf("create_task") != 0 {
		t.Fatal("the dry run queued")
	}

	res, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	e.must(err)
	if len(res.Moved) != 2 || len(res.DroppedFields) != 1 {
		t.Fatalf("send %+v", res)
	}
	e.push(true)
	c := e.created()
	root := c["棚"]
	if root == nil || !slices.Equal(anyStrings(root["projects"]), []string{"p1"}) {
		t.Fatalf("Asana got %+v", c)
	}
	cf, _ := root["custom_fields"].(map[string]any)
	if cf["cf1"] != "o1" || cf["cf2"] != 2.0 || cf["cf3"] != "壁際" || len(cf) != 3 {
		t.Errorf("custom_fields %+v", cf)
	}
	if s := c["寸法を測る"]; s == nil || s["custom_fields"] != nil || s["projects"] != nil {
		t.Errorf("the subtask went with its value: %+v", s)
	}
	if r := e.record(g); r.SentTo == "" || !strings.HasPrefix(r.SentTo, "9") {
		t.Errorf("the placed task is not a mark of the Asana one: %+v", r)
	}
	if n := e.memoNotes("寸法を測る"); !strings.Contains(n, "ローカルの値 (Asana には送っていません):") || !strings.Contains(n, "優先度: 低 (サブタスクの値)") {
		t.Errorf("the subtask's memo: %q", n)
	}
}

// with_subtask_fields: the subtask is put in the project of its values, and they go.
func TestSendAnchoredSubtaskWithFields(t *testing.T) {
	e := fieldSendEnv(t)
	sub, err := e.desk().CreateTask(e.ctx, desk.NewTask{Name: "再現する", ParentGID: "t1"})
	e.must(err)
	e.must(e.setFields(sub, map[string]any{"優先度": "高"}, false))

	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: sub, DryRun: true, WithSubtaskFields: true}, nil)
	e.must(err)
	if p := pv.DryRun; len(p.SubtaskProjects) != 1 || p.SubtaskProjects[0].ProjectName != "新居" || len(p.DroppedFields) != 0 {
		t.Fatalf("dry run %+v", p)
	}
	_, err = e.desk().Send(e.ctx, app.DeskSendInput{GID: sub, WithSubtaskFields: true}, e.syncer)
	e.must(err)
	e.push(true)
	s := e.created()["再現する"]
	if s == nil || s["_path"] != "/tasks/t1/subtasks" || !slices.Equal(anyStrings(s["projects"]), []string{"p1"}) {
		t.Fatalf("Asana got %+v", s)
	}
	if cf, _ := s["custom_fields"].(map[string]any); cf["cf1"] != "o1" {
		t.Errorf("custom_fields %+v", s["custom_fields"])
	}
	if n := e.memoNotes("再現する"); n != "" && strings.Contains(n, "ローカルの値") {
		t.Errorf("a sent value kept in the memo: %q", n)
	}
}

// Values Asana would not take are not sent: a disabled option, a field the destination
// lacks (sent to another project).
func TestSendPlacedDropsValues(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("椅子")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "見積もり": 1.0}, false))
	settings := fieldSettings(true)
	off := false
	settings[0].CustomField.EnumOptions[0].Enabled = &off // 高 disabled
	e.must(e.st.ReplaceProjectCustomFields(e.ctx, "p1", settings))
	pv, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, nil)
	e.must(err)
	if fs := pv.DryRun.DroppedFields; len(fs) != 1 || fs[0].Field != "優先度" || fs[0].Reason != desk.DroppedOptionGone {
		t.Fatalf("dropped %+v", fs)
	}
	// To 作業メモ 2024 (p2), which has no fields: nothing goes.
	pv, err = e.desk().Send(e.ctx, app.DeskSendInput{GID: g, Project: "p2", DryRun: true}, nil)
	e.must(err)
	if fs := pv.DryRun.DroppedFields; len(fs) != 2 || fs[0].Reason == desk.DroppedSubtask {
		t.Fatalf("to p2: %+v", fs)
	}
}

// Asana refuses the create for a value: it comes back, saying which.
func TestSendPlacedRefusedForValue(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("机")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	e.fake.refuse["机"] = 400
	e.fake.refuseMsg["机"] = "enum_value: o1 is not a valid enum option for custom field cf1"
	_, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	e.must(err)
	rep := e.push(true)
	if r := e.record(g); r.SentTo != "" {
		t.Fatalf("not back on the desk: %+v", r)
	}
	var said string
	if rep.Result != nil {
		for _, d := range rep.Result.Discarded {
			said += d.Summary
		}
	}
	ds, err := e.st.PendingDiscards(e.ctx)
	e.must(err)
	for _, d := range ds {
		said += d.Summary
	}
	if !strings.Contains(said, "Asana がローカルの値 (優先度) を受け付けませんでした") {
		t.Errorf("the discard says %q", said)
	}
}

// A refusal not for a value (403: not allowed in the project) does not blame the values.
func TestSendPlacedRefusedNotForValue(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("机")
	e.must(e.setFields(g, map[string]any{"優先度": "高"}, false))
	e.fake.refuse["机"] = 403
	e.fake.refuseMsg["机"] = "Forbidden: cf1 o1"
	_, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g}, e.syncer)
	e.must(err)
	e.push(true)
	if r := e.record(g); r.SentTo != "" {
		t.Fatalf("not back on the desk: %+v", r)
	}
	ds, err := e.st.PendingDiscards(e.ctx)
	e.must(err)
	for _, d := range ds {
		if strings.Contains(d.Summary, "ローカルの値") {
			t.Errorf("a 403 blamed the values: %q", d.Summary)
		}
	}
}

// Sent offline; a value changed in the cache while it waits is written back to the desk
// when the create is discarded.
func TestSendPlacedDiscardWritesFieldsBack(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"メモ欄": "壁際", "見積もり": 2.0}, false))
	out := e.send(app.DeskSendInput{GID: g})
	_, err := e.relations().SetFieldHere(e.ctx, out.TaskGID, "cf3", "窓際")
	e.must(err)
	_, err = e.relations().SetFieldHere(e.ctx, out.TaskGID, "cf2", nil)
	e.must(err)
	ops, _ := e.st.ListOps(e.ctx)
	var create int64
	for _, op := range ops {
		if op.Kind == "create_task" && op.TaskGID == out.TaskGID {
			create = op.ID
		}
	}
	if create == 0 {
		t.Fatalf("no create: %+v", ops)
	}
	e.must(e.st.DiscardOp(e.ctx, create))
	d := e.detail(g)
	if f, _ := fieldShown(d.CustomFields, "メモ欄"); f.Display != "窓際" {
		t.Errorf("the value changed meanwhile is not back: %+v", d.CustomFields)
	}
	if f, _ := fieldShown(d.CustomFields, "見積もり"); f.Value != nil {
		t.Errorf("the value cleared meanwhile is back: %+v", d.CustomFields)
	}
}

// Sent, not known to be in Asana, then found there: the values Asana does not have (one
// not sent, one changed on the desk since) are kept in the memo.
func TestSendPlacedSettleKeepsFields(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	e.must(e.setFields(g, map[string]any{"優先度": "高", "メモ欄": "壁際", "見積もり": 2.0}, false))
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	e.setSent(g, sentLink{state: "maybe", since: since, target: `{"project":"p1","section":"s1"}`,
		values: `{"name":"棚","fields":{"cf3":"窓際","cf2":2},"kept_fields":["優先度: 高 (使えない選択肢)"]}`})
	_, err := e.desk().Settle(e.ctx, &fakeChecker{real: "777"})
	e.must(err)
	if r := e.record(g); r.SentTo != "777" {
		t.Fatalf("not found: %+v", r)
	}
	n := e.memoNotes("棚")
	for _, want := range []string{"優先度: 高 (使えない選択肢)", "メモ欄: 壁際 (送ったあとにローカルで変えた値)"} {
		if !strings.Contains(n, want) {
			t.Errorf("the memo lacks %q: %q", want, n)
		}
	}
	if strings.Contains(n, "見積もり") {
		t.Errorf("a value sent as it is kept: %q", n)
	}
}

// Without a destination, a task whose section is gone is refused.
func TestSendPlacedSectionGone(t *testing.T) {
	e := fieldSendEnv(t)
	g := e.placedTask("棚")
	sec := e.record(g).SectionGID
	var keep []asana.Section
	for _, s := range []asana.Section{{GID: "s1", Name: "家具"}, {GID: "s2", Name: "手続き"}} {
		if s.GID != sec {
			keep = append(keep, s)
		}
	}
	e.must(e.st.ReplaceSections(e.ctx, "p1", keep))
	if _, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, DryRun: true}, nil); !errors.Is(err, app.ErrSendPlaceGone) {
		t.Errorf("section gone: %v", err)
	}
	// A section alone is refused (as for any task), not taken over by where it is placed.
	if _, err := e.desk().Send(e.ctx, app.DeskSendInput{GID: g, Section: "s2", DryRun: true}, nil); err == nil {
		t.Error("a section with no project was taken")
	}
}

func anyStrings(v any) []string {
	var out []string
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

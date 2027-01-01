package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
)

// What the list of the approvals says each changes (Issue #338, openspec agent-info
// design.md 3 章).

// listStore gives ListView the entries ops of one approval, and names.
type listStore struct {
	app.ApprovalDecisionStore
	ops   []outbox.Op
	names readmodel.ApprovalListNames
	asked readmodel.ApprovalListGIDs
}

func (s *listStore) ListApprovals(context.Context, bool) ([]readmodel.ApprovalItem, error) {
	return []readmodel.ApprovalItem{{ID: apvID, State: approval.StateAwaiting, Ops: len(s.ops)}}, nil
}

func (s *listStore) ApprovalListOps(_ context.Context, ids []string) (map[string][]outbox.Op, error) {
	return map[string][]outbox.Op{ids[0]: s.ops}, nil
}

func (s *listStore) ApprovalListNames(_ context.Context, g readmodel.ApprovalListGIDs) (readmodel.ApprovalListNames, error) {
	s.asked = g
	return s.names, nil
}

// list is the only approval ListView gives of s.
func (s *listStore) list(t *testing.T) readmodel.ApprovalListItem {
	t.Helper()
	a := &app.Approvals{Store: s, Clock: func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC) }}
	v, err := a.ListView(context.Background(), true, "")
	if err != nil || len(v.Approvals) != 1 {
		t.Fatalf("list = %+v, %v", v, err)
	}
	return v.Approvals[0]
}

func fieldsJSON(t *testing.T, c readmodel.ApprovalChange) string {
	t.Helper()
	b, err := json.Marshal(c.Fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type obj = map[string]any

// Each kind gives the fields chosen for it: before is absent when it is not known, null
// when it was empty.
func TestListChangesOfEachKind(t *testing.T) {
	names := readmodel.ApprovalListNames{Fields: map[string]string{"71": "PR", "73": "状態"}, Options: map[string]string{"o1": "進行中", "o2": "済み"},
		Sections: map[string]string{"s1": "進行中"}, Tasks: map[string]string{"p": "親"}}
	for name, c := range map[string]struct {
		kind          outbox.Kind
		payload, base obj
		want          string
	}{
		"update_task": {outbox.KindUpdateTask, obj{"due_on": "", "completed": true, "notes": "a\nb", "html_notes": "<body>a</body>"},
			obj{"due_on": "2026-12-20", "completed": false, "notes": ""},
			`[{"name":"completed","before":false,"after":true},{"name":"due_on","before":"2026-12-20","after":null},{"name":"notes","before":null,"after":"a b"}]`},
		"update_task, before not known": {outbox.KindUpdateTask, obj{"name": "x"}, nil, `[{"name":"name","after":"x"}]`},
		"update_project":                {outbox.KindUpdateProject, obj{"color": "red"}, obj{"color": nil}, `[{"name":"color","before":null,"after":"red"}]`},
		"set_custom_field, an option": {outbox.KindSetCustomField, obj{"field": "73", "field_name": "状態", "type": "enum", "value": "o2", "display": "済み"},
			obj{"value": "o1", "display": "進行中"}, `[{"name":"状態","before":"進行中 (o1)","after":"済み (o2)"}]`},
		"set_custom_field, a number shown rounded": {outbox.KindSetCustomField, obj{"field": "73", "field_name": "率", "type": "number", "value": 0.49, "display": "0"},
			obj{"value": 2.0, "display": "2"}, `[{"name":"率","before":"2","after":"0.49 (≈ 0)"}]`},
		"set_custom_field, people of one name": {outbox.KindSetCustomField, obj{"field": "73", "field_name": "担当", "type": "people", "value": []any{"u2"}, "display": "佐藤"},
			obj{"value": []any{"u1"}, "display": "佐藤"}, `[{"name":"担当","before":"佐藤 (u1)","after":"佐藤 (u2)"}]`},
		"set_custom_field, cleared": {outbox.KindSetCustomField, obj{"field": "73", "field_name": "", "type": "number", "value": nil, "display": ""},
			obj{"value": 3.0, "display": ""}, `[{"name":"73","before":"3","after":null}]`},
		"set_custom_field, an append": {outbox.KindSetCustomField, obj{"field": "71", "field_name": "PR", "type": "text", "value": "a b\nc", "display": "a b\nc",
			"append": []any{"b", "c"}, "append_seps": []any{" ", "\n"}}, obj{"value": "a", "display": "a"},
			`[{"name":"PR","before":"a","after":"a b c","append":["b","c"]}]`},
		"github.set_field": {outbox.KindGitHubSetField, obj{"project": "gh:P", "field": "F", "field_name": "Status", "type": "single_select", "value": "id2", "display": "Done",
			"item_name": "", "by": "", "viewer": ""}, obj{"value": "id1"}, `[{"name":"Status","after":"Done (id2)"}]`},
		"github.set_field, was empty": {outbox.KindGitHubSetField, obj{"field": "F", "field_name": "Status", "value": nil}, obj{"value": nil},
			`[{"name":"Status","before":null,"after":null}]`},
		"add_comment":             {outbox.KindAddComment, obj{"text": "了解", "html_text": "<body>x</body>"}, nil, `[{"name":"text","before":null,"after":"了解"}]`},
		"create_status":           {outbox.KindCreateStatus, obj{"status": "local:1", "title": "週報", "text": "順調"}, nil, `[{"name":"title","before":null,"after":"週報"},{"name":"text","before":null,"after":"順調"}]`},
		"create_status, untitled": {outbox.KindCreateStatus, obj{"text": "順調"}, nil, `[{"name":"text","before":null,"after":"順調"}]`},
		"update_story":            {outbox.KindUpdateStory, obj{"story": "9", "text": "後"}, obj{"text": "前", "html_text": ""}, `[{"name":"text","before":"前","after":"後"}]`},
		"brief, only the title":   {outbox.KindUpdateProjectBrief, obj{"title": "後"}, obj{"title": "前", "text": "本文"}, `[{"name":"title","before":"前","after":"後"}]`},
		"brief, deleted":          {outbox.KindUpdateProjectBrief, obj{"delete": true}, obj{"title": "前", "text": "本文"}, `[{"name":"delete","before":false,"after":true}]`},
		"create_task": {outbox.KindCreateTask, obj{"workspace": "w1", "name": "新", "project": "p1", "section": "s1", "notes": "", "html_notes": "<body/>", "due_on": "2026-12-20",
			"custom_fields": obj{"71": "url", "73": "o1", "74": []any{"o1", "o2"}, "75": obj{"date": "2026-12-21"}, "76": 5.0}}, nil,
			`[{"name":"name","before":null,"after":"新"},{"name":"project","before":null,"after":"p1"},{"name":"section","before":null,"after":"s1"},` +
				`{"name":"due_on","before":null,"after":"2026-12-20"},{"name":"PR","before":null,"after":"url"},{"name":"状態","before":null,"after":"進行中 (o1)"},` +
				`{"name":"74","before":null,"after":"進行中 (o1), 済み (o2)"},{"name":"75","before":null,"after":"2026-12-21"},{"name":"76","before":null,"after":5}]`},
		"move_task": {outbox.KindMoveTask, obj{"project": "p1", "section": "s2", "section_name": "完了"}, obj{"section": "s1"},
			`[{"name":"section","before":"進行中","after":"完了"}]`},
		"move_task, not cached":        {outbox.KindMoveTask, obj{"section": "s2"}, obj{"section": "s9"}, `[{"name":"section","before":"s9","after":"s2"}]`},
		"move_task, before not known":  {outbox.KindMoveTask, obj{"section": "s2"}, obj{}, `[{"name":"section","after":"s2"}]`},
		"set_parent":                   {outbox.KindSetParent, obj{"parent": "", "parent_name": ""}, obj{"parent": "p"}, `[{"name":"parent","before":"親","after":null}]`},
		"set_parent, was at the top":   {outbox.KindSetParent, obj{"parent": "p", "parent_name": "親"}, obj{"parent": ""}, `[{"name":"parent","before":null,"after":"親"}]`},
		"add_tag":                      {outbox.KindAddTag, obj{"tag": "1", "tag_name": "急ぎ"}, nil, `[{"name":"tag","before":null,"after":"急ぎ"}]`},
		"remove_tag":                   {outbox.KindRemoveTag, obj{"tag": "1", "tag_name": "急ぎ"}, nil, `[{"name":"tag","before":"急ぎ","after":null}]`},
		"add_follower":                 {outbox.KindAddFollower, obj{"user": "u1", "user_name": ""}, nil, `[{"name":"follower","before":null,"after":"u1"}]`},
		"remove_project":               {outbox.KindRemoveProject, obj{"project": "p1", "project_name": "P"}, nil, `[{"name":"project","before":"P","after":null}]`},
		"add_dependency":               {outbox.KindAddDependency, obj{"dependency": "t2", "dependency_name": "先"}, nil, `[{"name":"dependency","before":null,"after":"先"}]`},
		"rename_section":               {outbox.KindRenameSection, obj{"name": "後"}, obj{"name": "前"}, `[{"name":"name","before":"前","after":"後"}]`},
		"create_section":               {outbox.KindCreateSection, obj{"project": "p1", "name": "新"}, nil, `[{"name":"name","before":null,"after":"新"}]`},
		"insert_section":               {outbox.KindInsertSection, obj{"project": "p1", "name": "新"}, nil, `[{"name":"name","before":null,"after":"新"}]`},
		"duplicate_task":               {outbox.KindDuplicateTask, obj{"source": "t2", "name": "写し"}, nil, `[{"name":"name","before":null,"after":"写し"}]`},
		"upload_attachment":            {outbox.KindUploadAttachment, obj{"attachment": "local:1", "name": "a.png", "path": "/secret/copy", "source": "/secret/a.png"}, nil, `[{"name":"name","before":null,"after":"a.png"}]`},
		"delete_task":                  {outbox.KindDeleteTask, obj{"name": "x"}, nil, `null`},
		"delete_attachment":            {outbox.KindDeleteAttachment, obj{"attachment": "1", "name": "x", "path": "/secret/x"}, nil, `null`},
		"a kind of a newer version":    {"made_later", obj{"path": "/secret"}, nil, `null`},
		"a payload that does not read": {outbox.KindUpdateTask, obj{"name": 3.0, "due_on": "2026-12-20"}, nil, `null`},
	} {
		s := &listStore{names: names, ops: []outbox.Op{{Kind: c.kind, TaskGID: "t1", ApprovalSeq: 1, Payload: c.payload, Base: c.base}}}
		it := s.list(t)
		if len(it.Changes) != 1 || it.Changes[0].Op != string(c.kind) || it.Changes[0].TargetGID != "t1" || it.ChangesOmitted != 0 {
			t.Errorf("%s: %+v", name, it)
			continue
		}
		if got := fieldsJSON(t, it.Changes[0]); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
		if b, _ := json.Marshal(it); strings.Contains(string(b), "/secret") {
			t.Errorf("%s: a local path shows: %s", name, b)
		}
	}
}

// Texts are cut after 80 characters (200 for what an append adds), with what was cut
// named, and hold no control nor bidirectional characters.
func TestListChangesCut(t *testing.T) {
	long := func(n int) string { return strings.Repeat("長", n) }
	field := func(name, before, after string, add ...any) readmodel.ApprovalChangeField {
		s := &listStore{ops: []outbox.Op{{Kind: outbox.KindSetCustomField, TaskGID: "t1", ApprovalSeq: 1,
			Payload: obj{"field": "1", "field_name": name, "type": "text", "value": after, "display": after, "append": add},
			Base:    obj{"value": before, "display": before}}}}
		return s.list(t).Changes[0].Fields[0]
	}
	f := field(long(80), long(80), long(80), long(200))
	if f.Cut != nil || f.Name != long(80) || *f.Before != long(80) || f.After != long(80) || f.Append[0] != long(200) {
		t.Errorf("at the limits: %+v", f)
	}
	f = field(long(81), long(81), long(81), "短い", long(201), long(201))
	if !slices.Equal(f.Cut, []string{"name", "before", "after", "append"}) || f.Name != long(80) || *f.Before != long(80) || f.After != long(80) ||
		!slices.Equal(f.Append, []string{"短い", long(200), long(200)}) {
		t.Errorf("over the limits: %+v", f)
	}
	f = field("P\x1bR\u202e", "a\r\nb\u2066", "x\ty\x07\u200f", "p\nq\x9b\u202e")
	if f.Name != "PR" || *f.Before != "a b" || f.After != "x y" || strings.ContainsAny(f.Append[0], "\n\u202e") || f.Cut != nil {
		t.Errorf("control characters: %+v", f)
	}
}

// All of the targets are given, once each, and the first 20 entries.
func TestListChangesOmitted(t *testing.T) {
	for _, n := range []int{0, 20, 21} {
		s := &listStore{}
		for i := range n {
			for range 1 + i/19 { // (the last ones twice)
				s.ops = append(s.ops, outbox.Op{Kind: outbox.KindAddComment, TaskGID: fmt.Sprint("t", i), Payload: obj{"text": "x"}, ApprovalSeq: len(s.ops) + 1})
			}
		}
		it := s.list(t)
		if len(it.TargetGIDs) != n || len(it.Changes) != min(20, n) || it.ChangesOmitted != len(s.ops)-len(it.Changes) || it.TargetGIDs == nil || it.Changes == nil {
			t.Errorf("%d targets: %d, %d changes, %d omitted", n, len(it.TargetGIDs), len(it.Changes), it.ChangesOmitted)
		}
	}
}

// The approved entry's before is what it was approved with.
func TestListChangesApprovedBefore(t *testing.T) {
	copyJSON, err := approval.Approved{TaskGID: "t1", Payload: obj{"name": "c"}, Base: obj{"name": "b"}}.JSON()
	if err != nil {
		t.Fatal(err)
	}
	s := &listStore{ops: []outbox.Op{{Kind: outbox.KindUpdateTask, TaskGID: "t1", ApprovalSeq: 1, Payload: obj{"name": "c"}, Base: obj{"name": "a"}, Approved: copyJSON}}}
	if got := fieldsJSON(t, s.list(t).Changes[0]); got != `[{"name":"name","before":"b","after":"c"}]` {
		t.Error(got)
	}
}

// countingStore counts what ListView asks the store.
type countingStore struct {
	*store.Store
	calls *int
}

func (s countingStore) ApprovalListOps(ctx context.Context, ids []string) (map[string][]outbox.Op, error) {
	*s.calls++
	return s.Store.ApprovalListOps(ctx, ids)
}

func (s countingStore) ApprovalListNames(ctx context.Context, g readmodel.ApprovalListGIDs) (readmodel.ApprovalListNames, error) {
	*s.calls++
	return s.Store.ApprovalListNames(ctx, g)
}

func (s countingStore) ApprovalNames(ctx context.Context, g []string) (map[string]string, error) {
	*s.calls += 100
	return s.Store.ApprovalNames(ctx, g)
}

func (s countingStore) GetApproval(ctx context.Context, id string) (readmodel.ApprovalSource, error) {
	*s.calls += 100
	return s.Store.GetApproval(ctx, id)
}

// The entries of many approvals are read at once; List (the TUI's, asagao web's) does not
// read them.
func TestListViewReadsOnce(t *testing.T) {
	e := newApvEnv(t)
	calls := 0
	a := &app.Approvals{Store: countingStore{e.st, &calls}, Clock: e.apv.Clock}
	ctx := context.Background()
	if v, err := a.ListView(ctx, true, ""); err != nil || v.Approvals == nil || len(v.Approvals) != 0 || calls != 0 {
		t.Fatalf("none = %+v, %v, %d reads", v, err, calls)
	}
	const letters = "abcdefghij"
	for i := range 100 {
		id := approval.IDPrefix + strings.Repeat("a", 18) + string(letters[i/10]) + string(letters[i%10])
		gid := fmt.Sprint("m", i)
		if err := e.st.UpsertTasks(ctx, []asana.Task{{GID: gid, Name: gid, Workspace: &asana.Ref{GID: "w1"}}}); err != nil {
			t.Fatal(err)
		}
		q := approval.WithDecision(agent(false), approval.Queue(id, "mcp:x", "update_task"))
		if err := e.st.UpdateTaskLocal(q, gid, obj{"due_on": "2026-12-24"}, e.now); err != nil {
			t.Fatal(err)
		}
		if err := e.st.SealApproval(ctx, id, e.now); err != nil {
			t.Fatal(err)
		}
	}
	if items, err := a.List(ctx, false); err != nil || len(items) != 100 || calls != 0 {
		t.Fatalf("List: %d, %v, %d reads", len(items), err, calls)
	}
	v, err := a.ListView(ctx, false, "")
	if err != nil || len(v.Approvals) != 100 || calls != 2 {
		t.Fatalf("ListView: %d, %v, %d reads", len(v.Approvals), err, calls)
	}
	for _, it := range v.Approvals {
		if len(it.TargetGIDs) != 1 || it.Summary != "due_on: "+it.TargetGIDs[0] || len(it.Changes) != 1 {
			t.Errorf("%+v", it)
		}
	}
}

func (e *apvEnv) listed() readmodel.ApprovalListItem {
	e.t.Helper()
	v, err := e.apv.ListView(context.Background(), true, "")
	if err != nil || len(v.Approvals) != 1 {
		e.t.Fatalf("list = %+v, %v", v, err)
	}
	return v.Approvals[0]
}

// What a person changes or takes out shows as it is sent; once sent it is read from what
// was kept, and nothing is left of one discarded.
func TestListChangesFollowTheApproval(t *testing.T) {
	queue := func() *apvEnv {
		e := newApvEnv(t)
		e.queue(func(ctx context.Context) error {
			if err := e.st.UpdateTaskLocal(ctx, "t1", obj{"due_on": "2026-12-24"}, e.now); err != nil {
				return err
			}
			_, err := e.st.AddCommentLocal(ctx, "t1", "確認しました", store.UserRef{GID: "me"}, e.now)
			return err
		})
		return e
	}
	e := queue()
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	fp := e.listed().Fingerprint
	if _, err := e.apv.Edit(e.ctx, app.ShownOf(sc), 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"}); err != nil {
		t.Fatal(err)
	}
	it := e.listed()
	if got := fieldsJSON(t, it.Changes[0]); got != `[{"name":"due_on","before":"2026-12-20","after":"2026-12-26"}]` || !it.Edited || it.Fingerprint == fp {
		t.Errorf("edited: %s, %+v", got, it)
	}
	if sc, err = e.apv.Prepare(e.ctx, apvID); err != nil {
		t.Fatal(err)
	}
	rng, err := e.apv.ExcludeClosure(e.ctx, apvID, []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Exclude(e.ctx, app.ShownOf(sc), rng); err != nil {
		t.Fatal(err)
	}
	if it = e.listed(); len(it.Changes) != 1 || it.ChangesOmitted != 0 || it.Changes[0].Seq != 1 {
		t.Errorf("taken out: %+v", it)
	}
	e.approve()
	sending := e.listed()
	e.push()
	done := e.listed()
	if done.State != approval.StateDone || len(done.Changes) != 1 || fieldsJSON(t, done.Changes[0]) != fieldsJSON(t, sending.Changes[0]) ||
		!slices.Equal(done.TargetGIDs, []string{"t1"}) {
		t.Errorf("done: %+v\nsending: %+v", done, sending)
	}

	e = queue()
	if err := e.apv.Discard(e.ctx, []string{apvID}); err != nil {
		t.Fatal(err)
	}
	if it = e.listed(); it.TargetGIDs == nil || len(it.TargetGIDs) != 0 || it.Changes == nil || len(it.Changes) != 0 || it.ChangesOmitted != 2 {
		t.Errorf("discarded: %+v", it)
	}
}

// A new task is its local gid until it is sent, then the one Asana gave it.
func TestListTargetOfACreateSent(t *testing.T) {
	e := newApvEnv(t)
	made := map[string]any{"gid": "t9", "name": "新しい", "resource_subtype": "default_task",
		"created_at": time.Now().UTC().Format(time.RFC3339), "workspace": map[string]any{"gid": "w1"}}
	e.srv.Handle("POST /tasks", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteValue(w, http.StatusCreated, made) })
	e.srv.Handle("GET /tasks/t9", func(w http.ResponseWriter, _ *http.Request) { fakeasana.WriteValue(w, http.StatusOK, made) })
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, task.NewTask{WorkspaceGID: "w1", Name: "新しい"}, e.now)
		return err
	})
	if g := e.listed().TargetGIDs; len(g) != 1 || !strings.HasPrefix(g[0], "local:") {
		t.Fatalf("targets = %q", g)
	}
	e.approve()
	e.push()
	it := e.listed()
	if it.State != approval.StateDone || !slices.Equal(it.TargetGIDs, []string{"t9"}) || len(it.Changes) != 1 || it.Changes[0].TargetGID != "t9" {
		t.Fatalf("sent: %+v", it)
	}
}

// The names of a move's and a new parent's before, and of a create's fields, come from the
// cache.
func TestListChangesNamesFromTheCache(t *testing.T) {
	e := newBatchFieldsEnv(t, prURL1)
	ctx := context.Background()
	if err := e.st.ReplaceSections(ctx, "p1", []asana.Section{{GID: "s1", Name: "進行中"}, {GID: "s2", Name: "完了"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run(agent(true), app.BatchInput{Reason: "そろえます", Writes: []app.BatchWrite{
		w("move_task", "", obj{"gid": "t1", "project": "p1", "section": "s2"}),
		w("set_parent", "", obj{"gid": "t3", "parent": "t2"}),
		w("create_task", "", obj{"name": "新", "project": "p1", "custom_fields": obj{"作業ステータス": "レビュー中"}}),
		appendPR(prURL2),
	}}); err != nil {
		t.Fatal(err)
	}
	v, err := e.uc.ApprovalReads(func() time.Time { return e.now }).ListView(ctx, false, "")
	if err != nil || len(v.Approvals) != 1 {
		t.Fatalf("%+v, %v", v, err)
	}
	b, _ := json.Marshal(v.Approvals[0].Changes)
	for _, want := range []string{`{"name":"section","before":"進行中","after":"完了"}`, `{"name":"parent","before":"ログイン","after":"画面"}`,
		`{"name":"作業ステータス","before":null,"after":"レビュー中 (o2)"}`,
		`{"name":"PR","before":"` + prURL1 + `","after":"` + prURL1 + ` ` + prURL2 + `","append":["` + prURL2 + `"]}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("lacks %s:\n%s", want, b)
		}
	}
	if g := v.Approvals[0].TargetGIDs; len(g) != 3 || g[0] != "t1" || g[1] != "t3" || !strings.HasPrefix(g[2], "local:") {
		t.Errorf("targets = %q", g)
	}
	if s := v.Approvals[0].Summary; !strings.HasPrefix(s, "move_task, set_parent, create_task") {
		t.Errorf("summary = %q", s)
	}
}

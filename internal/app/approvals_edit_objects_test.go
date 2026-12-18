package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/store"
)

// Stage 4b of Issue #294 (design-fields.md 2・3 章): the values of the entries that are not
// a task's, read as their type takes them; and the read path of a create's field removed.

// A status update's text is written as a status update's rich text; its kind and title
// are checked; an unknown status is refused before anything is written.
func TestApprovalEditStatusUpdate(t *testing.T) {
	e := newApvEnv(t)
	e.apv.Text = richtext.Converter{}
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P1", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateStatusLocal(ctx, "p1", "on_track", "週報", "順調", "<body>順調</body>", readmodel.UserRef{}, e.now)
		return err
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, After: app.EditDoc{"status_type": "fine"}}); err == nil {
		t.Error("an unknown status taken")
	}
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1,
		Before: app.EditDoc{"status_type": "on_track", "title": "週報", "text": "順調"},
		After:  app.EditDoc{"status_type": "at_risk", "title": " 週報 2 ", "text": "**遅れ**ています"}}); err != nil {
		t.Fatal(err)
	}
	rec, _ := e.st.GetApprovalRecord(ctx, apvID)
	p := rec.Ops[0].Payload
	if p["status_type"] != "at_risk" || p["title"] != "週報 2" || !strings.Contains(p["html_text"].(string), "<strong>遅れ</strong>") {
		t.Errorf("payload = %v", p)
	}
}

// low 3: a field of a create a person removed is shown removed, with the agent's value.
func TestApprovalShowCreateFieldRemoved(t *testing.T) {
	e := newApvEnv(t)
	e.queue(func(ctx context.Context) error {
		_, err := e.st.CreateTaskLocal(ctx, store.NewTask{Name: "新しい", WorkspaceGID: "w1", DueOn: "2026-12-24"}, e.now)
		return err
	})
	sc, err := e.apv.Prepare(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, Remove: []string{"due_on"}}); err != nil {
		t.Fatal(err)
	}
	d, err := e.apv.Show(e.ctx, apvID)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := fieldOf(t, d, 1, "due_on"); !ok || !f.RemovedByHuman || f.AgentAfter != "2026-12-24" {
		t.Errorf("due_on = %+v %v", f, ok)
	}
}

// A project's color and owner, and a time entry's minutes, read as written: a color not
// Asana's is refused, "1h30m" is 90 minutes.
func TestApprovalEditProjectAndTime(t *testing.T) {
	e := newApvEnv(t)
	ctx := context.Background()
	if err := e.st.UpsertProjects(ctx, "w1", []asana.Project{{GID: "p1", Name: "P1", Members: []asana.Ref{{GID: "me"}}}}, "me"); err != nil {
		t.Fatal(err)
	}
	e.queue(func(ctx context.Context) error {
		if err := e.st.UpdateProjectLocal(ctx, "p1", map[string]any{"due_on": "2026-12-31"}, e.now); err != nil {
			return err
		}
		_, err := e.st.AddTimeEntryLocal(ctx, "t1", 30, "2026-12-18", readmodel.UserRef{GID: "me"}, e.now)
		return err
	})
	sc, _ := e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, After: app.EditDoc{"color": "rainbow"}}); err == nil {
		t.Error("a color not Asana's taken")
	}
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 1, After: app.EditDoc{"color": "dark-red", "owner": "me"}}); err != nil {
		t.Fatal(err)
	}
	sc, _ = e.apv.Prepare(e.ctx, apvID)
	if _, err := e.apv.EditEntry(e.ctx, app.ShownOf(sc), app.EntryChange{Seq: 2,
		Before: app.EditDoc{"duration_minutes": "30"}, After: app.EditDoc{"duration_minutes": "1h30m"}}); err != nil {
		t.Fatal(err)
	}
	rec, _ := e.st.GetApprovalRecord(ctx, apvID)
	for _, op := range rec.Ops {
		switch op.ApprovalSeq {
		case 1:
			if op.Payload["color"] != "dark-red" || op.Payload["owner"] != "me" {
				t.Errorf("[1] = %v", op.Payload)
			}
		case 2:
			if op.Payload["duration_minutes"] != float64(90) {
				t.Errorf("[2] = %v", op.Payload)
			}
		}
	}
}

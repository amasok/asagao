package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/testsupport/fakeasana"
	"github.com/amasok/asagao/internal/testsupport/fakehttp"
	"github.com/amasok/asagao/internal/testsupport/storefile"
)

// What TestSendFaults (send_faults_test.go) sends changes in: a store, the Asana it is
// synced with, and what has to be true of both whatever went wrong between them.

// The users' tasks Asana starts with, in project p1 (sections s1, s2):
//
//	t1 元, t2 二, t3 三 (with the subtask t4 四), t5 無関係 (with the subtask t6 無関係の子)
//
// No scenario touches t5 and t6.
func seedAsana(w *fakeasana.World) {
	made := faultBase.Add(-48 * time.Hour)
	w.AddProject("p1", "家", fakeasana.Section{GID: "s1", Name: "未着手"}, fakeasana.Section{GID: "s2", Name: "進行中"})
	for _, t := range []fakeasana.Task{
		{GID: "t1", Name: "元", Project: "p1", Section: "s1"},
		{GID: "t2", Name: "二", Project: "p1", Section: "s1"},
		{GID: "t3", Name: "三", Project: "p1", Section: "s1"},
		{GID: "t4", Name: "四", Parent: "t3"},
		{GID: "t5", Name: "無関係", Project: "p1", Section: "s1"},
		{GID: "t6", Name: "無関係の子", Parent: "t5"},
	} {
		t.Created = made
		w.AddTask(t)
	}
}

var seeded = []string{"t1", "t2", "t3", "t4", "t5", "t6"}

// faultBase is when the changes are made, by both clocks.
var faultBase = time.Now().Truncate(time.Second)

// sendWorld is one run: some changes queued, sent with a fault, and settled.
type sendWorld struct {
	t      *testing.T
	asana  *fakeasana.World
	faults *fakehttp.Faults
	st     *store.Store
	s      *Syncer
	dir    string
	stores int          // store files so far
	secs   atomic.Int64 // seconds since faultBase
	ctx    context.Context

	wants  []*want
	tasks  []madeTask
	items  []madeItem
	copies map[string]string // local gid of a task queued to be made → its name
	hidden []string          // what must not reach Asana
	others []fakeasana.Task  // a colleague's
	// may is what each field of each of the user's tasks may be in Asana, by the task's
	// name: as it was, and as a change asks.
	may map[string]map[string][]string
}

// look is the fields of a task, its parent by name.
func (w *sendWorld) look(t fakeasana.Task) map[string]string {
	return map[string]string{"notes": t.Notes, "due_on": t.DueOn, "assignee": t.Assignee, "completed": fmt.Sprint(t.Completed),
		"parent": w.nameOf(t.Parent), "project": t.Project, "section": t.Section}
}

// allow lets each of fields be what it says on the user's task named name.
func (w *sendWorld) allow(name string, fields map[string]string) {
	if w.may[name] == nil {
		w.may[name] = map[string][]string{}
	}
	for k, v := range fields {
		w.may[name][k] = append(w.may[name][k], v)
	}
}

// want is a change the user made.
type want struct {
	what    string
	arrived func() bool // Asana has it, as asked
	ids     []int64     // its entries
	kinds   []outbox.Kind
	mark    string // in its payload, or its task's name: to know it in what was dropped
}

// isOf reports whether the dropped change d is c (or the move a create goes on as).
func (c *want) isOf(d readmodel.Discard) bool {
	return strings.Contains(jsonOf(d), c.mark) && (slices.Contains(c.kinds, d.Kind) ||
		d.Kind == outbox.KindMoveTask && slices.Contains(c.kinds, outbox.KindCreateTask))
}

// madeTask is a task the changes make (where it is to be: sendWorld.may).
type madeTask struct{ name, parent, project string }

// madeItem is a comment, a file, ... the changes make on the task named on (on a project:
// its gid). n of them are made.
type madeItem struct {
	kind     fakeasana.ItemKind
	on, text string
	n        int
}

func newSendWorld(t *testing.T) *sendWorld {
	t.Helper()
	w := &sendWorld{t: t, dir: t.TempDir(), ctx: context.Background(), copies: map[string]string{}, may: map[string]map[string][]string{}}
	w.asana = fakeasana.NewWorld(t)
	w.asana.Now = w.now
	w.faults = fakehttp.NewFaults(w.asana.Server.Server)
	seedAsana(w.asana)
	for _, t := range w.asana.Tasks() {
		w.allow(t.Name, w.look(t))
	}
	path := filepath.Join(w.dir, "store.db")
	storefile.Copy(t, "send faults", path, func(path string) error { // the store after the first sync
		if err := buildStore(path); err != nil {
			return err
		}
		w.open(path)
		_, err := w.s.Run(context.Background(), true)
		return errors.Join(err, w.st.Close())
	})
	w.open(path)
	return w
}

// open opens the store at path, as asagao does when it starts.
func (w *sendWorld) open(path string) {
	w.t.Helper()
	st, err := store.Open(context.Background(), path)
	if err != nil {
		w.t.Fatal(err)
	}
	api := asana.NewClient(w.faults.Client())
	api.BaseURL = w.asana.URL
	api.MaxRetries = 0
	w.st = st
	w.s = &Syncer{API: api, Store: st, Cfg: Config{CompletedDays: 14}, ApprovalKey: trustingKey{}, now: w.now}
}

// close ends the run.
func (w *sendWorld) close() {
	w.st.Close()
	w.asana.Close()
}

func (w *sendWorld) now() time.Time { return faultBase.Add(time.Duration(w.secs.Load()) * time.Second) }

// at sets both clocks to d after the changes were made.
func (w *sendWorld) at(d time.Duration) { w.secs.Store(int64(d / time.Second)) }

func (w *sendWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// crash is asagao dying while the request it sent is not answered: the store is left as it
// is at this moment, for reopen.
func (w *sendWorld) crash() {
	w.stores++
	for _, side := range []string{"", "-wal"} {
		b, err := os.ReadFile(w.st.Path() + side)
		if err == nil {
			err = os.WriteFile(w.crashed()+side, b, 0o600)
		}
		if err != nil {
			w.t.Errorf("copy the store: %v", err)
		}
	}
	w.faults.Down(true) // nothing the dead process would still do reaches Asana
}

func (w *sendWorld) crashed() string {
	return filepath.Join(w.dir, fmt.Sprintf("store%d.db", w.stores))
}

// reopen starts asagao again on what crash left.
func (w *sendWorld) reopen() {
	w.t.Helper()
	w.st.Close()
	w.faults.Down(false)
	w.open(w.crashed())
}

// --- the changes ---

// change queues what write writes. arrived says that Asana has it.
func (w *sendWorld) change(what, mark string, arrived func() bool, write func(ctx context.Context) error) {
	w.t.Helper()
	before := map[int64]string{}
	ops, err := w.st.UnsentOps(w.ctx)
	w.must(err)
	for _, op := range ops {
		before[op.ID] = jsonOf(op)
	}
	w.must(write(w.ctx))
	c := &want{what: what, arrived: arrived, mark: mark}
	ops, err = w.st.UnsentOps(w.ctx)
	w.must(err)
	for _, op := range ops {
		if before[op.ID] != jsonOf(op) { // new, or this was joined to it
			c.ids, c.kinds = append(c.ids, op.ID), append(c.kinds, op.Kind)
		}
	}
	if len(c.ids) == 0 {
		w.t.Fatalf("%s queued nothing", what)
	}
	w.wants = append(w.wants, c)
}

// create queues a new task; parent is the name of nt.ParentGID's.
func (w *sendWorld) create(nt store.NewTask, parent string) (local string) {
	w.t.Helper()
	w.tasks = append(w.tasks, madeTask{name: nt.Name, parent: parent, project: nt.ProjectGID})
	made := map[string]string{"notes": nt.Notes, "due_on": nt.DueOn, "assignee": nt.AssigneeGID, "completed": "false",
		"parent": parent, "project": nt.ProjectGID, "section": nt.SectionGID}
	w.allow(nt.Name, made)
	if nt.ProjectGID != "" {
		w.allow(nt.Name, map[string]string{"section": "s1"}) // where Asana puts it, before it is moved
	}
	w.change("create "+nt.Name, nt.Name, func() bool {
		t := w.mine(nt.Name)
		return t != nil && t.Notes == nt.Notes && t.DueOn == nt.DueOn && (nt.SectionGID == "" || t.Section == nt.SectionGID)
	}, func(ctx context.Context) (err error) {
		local, err = w.st.CreateTaskLocal(ctx, nt, w.now())
		return err
	})
	w.copies[local] = nt.Name
	return local
}

// duplicate queues a copy of the task src.
func (w *sendWorld) duplicate(src, name string) (local string) {
	w.t.Helper()
	w.tasks = append(w.tasks, madeTask{name: name, project: "p1"})
	w.allow(name, w.look(*w.byGID(src)))
	w.change("duplicate "+name, name, func() bool { return w.mine(name) != nil }, func(ctx context.Context) (err error) {
		local, err = w.st.DuplicateTaskLocal(ctx, src, name, w.now())
		return err
	})
	w.copies[local] = name
	return local
}

// item queues the making of an item on the task named on.
func (w *sendWorld) item(kind fakeasana.ItemKind, on, text string, write func(ctx context.Context) error) {
	w.t.Helper()
	i := slices.IndexFunc(w.items, func(m madeItem) bool { return m.kind == kind && m.on == on && m.text == text })
	if i < 0 {
		i = len(w.items)
		w.items = append(w.items, madeItem{kind: kind, on: on, text: text})
	}
	w.items[i].n++
	n := w.items[i].n
	w.change(fmt.Sprintf("%s %s", kind, text), text, func() bool { return w.itemsOf(kind, on, text) >= n }, write)
}

func (w *sendWorld) comment(gid, on, text string) {
	w.t.Helper()
	w.item(fakeasana.Comment, on, text, func(ctx context.Context) error {
		_, err := w.st.AddCommentLocal(ctx, gid, text, store.UserRef{GID: fakeasana.Me, Name: "Me"}, w.now())
		return err
	})
}

// fileText is what the file named name holds.
func fileText(name string) []byte { return []byte("the text of " + name) }

func (w *sendWorld) attach(gid, on, name string) {
	w.t.Helper()
	path := filepath.Join(w.dir, name)
	w.must(os.WriteFile(path, fileText(name), 0o600))
	w.item(fakeasana.Attachment, on, name, func(ctx context.Context) error {
		_, err := w.st.UploadAttachmentLocal(ctx, gid, path, filepath.Join(w.dir, "cache"), w.now())
		return err
	})
}

// edit queues a change of field key of the task gid to v; arrived is Asana's task having it.
func (w *sendWorld) edit(gid, mark, key string, v any, arrived func(t *fakeasana.Task) bool) {
	w.t.Helper()
	w.allow(mark, map[string]string{key: fmt.Sprint(v)})
	w.onTask(fmt.Sprintf("edit %s %s", mark, key), gid, mark, arrived, func(ctx context.Context) error {
		return w.st.UpdateTaskLocal(ctx, gid, map[string]any{key: v}, w.now())
	})
}

// onTask queues a change of the task gid, named name (in Asana when it arrives, or before).
func (w *sendWorld) onTask(what, gid, name string, arrived func(t *fakeasana.Task) bool, write func(ctx context.Context) error) {
	w.t.Helper()
	w.change(what, name, func() bool {
		t := w.byGID(gid)
		if t == nil {
			t = w.mine(name)
		}
		return t != nil && arrived(t)
	}, write)
}

func (w *sendWorld) move(gid, name, section string) {
	w.t.Helper()
	w.allow(name, map[string]string{"section": section})
	w.onTask("move "+name, gid, name, func(t *fakeasana.Task) bool { return t.Section == section },
		func(ctx context.Context) error { return w.st.MoveTaskLocal(ctx, gid, "p1", section, w.now()) })
}

// setParent queues moving the task gid under parent, named parentName.
func (w *sendWorld) setParent(gid, name, parent, parentName string) {
	w.t.Helper()
	w.allow(name, map[string]string{"parent": parentName})
	w.onTask("put "+name+" under "+parentName, gid, name, func(t *fakeasana.Task) bool {
		p := w.byGID(t.Parent)
		return p != nil && p.Name == parentName
	}, func(ctx context.Context) error {
		return w.st.SetParentLocal(ctx, gid, parent, store.Position{}, w.now())
	})
}

func (w *sendWorld) delete(gid, name string) {
	w.t.Helper()
	w.change("delete "+name, name, func() bool { return w.byGID(gid) == nil }, func(ctx context.Context) error {
		_, err := w.st.DeleteTaskLocal(ctx, gid, w.now())
		return err
	})
}

// approved has what write queues written by an agent, and approved by the user.
func (w *sendWorld) approved(write func()) {
	w.t.Helper()
	w.agent(outcomeApproval, write)
	ctx := context.Background()
	rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
	w.must(err)
	changed, err := w.st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: outcomeApproval, Fingerprint: rec.Fingerprint,
		By: string(approval.ByTUI), At: w.now(), Sign: func([]byte) (string, error) { return "sig", nil }})
	w.must(err)
	if changed {
		w.t.Fatal("not approved")
	}
}

// agent has what write queues written by an agent, to wait as approval id.
func (w *sendWorld) agent(id string, write func()) {
	w.t.Helper()
	w.ctx = approval.WithDecision(audit.WithWho(context.Background(), audit.Who{By: "mcp:x", Tool: "x"}), approval.Queue(id, "mcp:x", "x"))
	write()
	w.ctx = context.Background()
	w.must(w.st.SealApproval(w.ctx, id, w.now()))
}

// notApproved queues a comment and a task of an agent's that nobody approved.
func (w *sendWorld) notApproved() {
	w.t.Helper()
	const secret = "承認していない"
	w.agent("apv_bbbbbbbbbbbbbbbbbbbb", func() {
		_, err := w.st.AddCommentLocal(w.ctx, "t1", secret, store.UserRef{GID: fakeasana.Me}, w.now())
		w.must(err)
		_, err = w.st.CreateTaskLocal(w.ctx, store.NewTask{ProjectGID: "p1", Name: secret}, w.now())
		w.must(err)
	})
	w.hidden = append(w.hidden, secret)
}

// colleague has a colleague make, now, what looks like each thing the changes make, where
// they make it: a task of the same name in the project (or under the same parent), a comment
// of the same text, a file of the same name. The file is of another size: Asana does not say
// whose a file is, so one of the name and the size of the user's is taken for it.
func (w *sendWorld) colleague() {
	const who = "u2"
	for _, m := range w.tasks {
		t := fakeasana.Task{Name: m.name, Project: m.project, By: who}
		if m.parent != "" {
			p := w.mine(m.parent)
			if p == nil {
				continue // its parent is not in Asana yet
			}
			t.Parent = p.GID
		}
		g := w.asana.AddTask(t)
		w.others = append(w.others, *w.byGID(g))
	}
	for _, m := range w.items {
		if t := w.mine(m.on); t != nil || m.kind == fakeasana.Status {
			on := m.on
			if t != nil {
				on = t.GID
			}
			w.asana.AddItem(fakeasana.Item{Kind: m.kind, On: on, Text: m.text, StatusType: "on_track", Minutes: entryMinutes, Data: []byte("a colleague's"), By: who})
		}
	}
}

// --- what Asana has ---

func (w *sendWorld) byGID(gid string) *fakeasana.Task {
	for _, t := range w.asana.Tasks() {
		if t.GID == gid {
			return &t
		}
	}
	return nil
}

// mine is the user's task named name (the first one).
func (w *sendWorld) mine(name string) *fakeasana.Task {
	for _, t := range w.asana.Tasks() {
		if t.Name == name && t.By == fakeasana.Me {
			return &t
		}
	}
	return nil
}

// nameOf is the name of the user's task gid (a project: its gid).
func (w *sendWorld) nameOf(gid string) string {
	t := w.byGID(gid)
	switch {
	case t == nil:
		return gid
	case t.By != fakeasana.Me:
		return "a colleague's " + t.Name
	}
	return t.Name
}

// itemsOf counts the user's items of that kind and text on the task named on.
func (w *sendWorld) itemsOf(kind fakeasana.ItemKind, on, text string) int {
	n := 0
	for _, i := range w.asana.Items() {
		if i.Kind == kind && i.By == fakeasana.Me && i.Text == text && w.nameOf(i.On) == on {
			n++
		}
	}
	return n
}

// --- what has to be true ---

// entryMinutes is how long every time entry is.
const entryMinutes = 30

// unsent counts the entries not in Asana.
func (w *sendWorld) unsent() int {
	w.t.Helper()
	ops, err := w.st.UnsentOps(context.Background())
	w.must(err)
	return len(ops)
}

// state is what may still change: what Asana has, and the outbox.
func (w *sendWorld) state() string {
	w.t.Helper()
	tasks := w.asana.Tasks()
	for i := range tasks {
		tasks[i].Modified = time.Time{}
	}
	ops, err := w.st.UnsentOps(context.Background())
	w.must(err)
	var left []string
	for _, op := range ops {
		left = append(left, fmt.Sprint(op.ID, op.Kind, op.State, op.Verify, op.Attempts))
	}
	return jsonOf([]any{tasks, w.asana.Items(), left})
}

// problems lists what is not as it has to be now that all is settled. all: nothing is left
// to the user either, every change arrived.
func (w *sendWorld) problems(all bool) []string {
	w.t.Helper()
	ctx := context.Background()
	var out []string
	bad := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	// Nothing is there twice, nor where it does not belong.
	count := map[string]int{}
	for _, t := range w.asana.Tasks() {
		if t.By != fakeasana.Me {
			continue
		}
		for field, is := range w.look(t) {
			if may := w.may[t.Name][field]; !slices.Contains(may, is) {
				bad("%s of %s is %q, want one of %q", field, t.Name, is, may)
			}
		}
		if slices.Contains(seeded, t.GID) {
			continue
		}
		i := slices.IndexFunc(w.tasks, func(m madeTask) bool { return m.name == t.Name })
		if i < 0 {
			bad("a task nobody asked for: %s", t.Name)
		}
		if count[t.Name]++; count[t.Name] == 2 {
			bad("task %s made twice", t.Name)
		}
	}
	for _, i := range w.asana.Items() {
		if i.By != fakeasana.Me {
			continue
		}
		on := w.nameOf(i.On)
		if !slices.ContainsFunc(w.items, func(m madeItem) bool { return m.kind == i.Kind && m.on == on && m.text == i.Text }) {
			bad("%s %q on %q: nobody asked for it", i.Kind, i.Text, on)
		}
		if i.Kind == fakeasana.Attachment && !bytes.Equal(i.Data, fileText(i.Text)) {
			bad("file %s arrived as %q", i.Text, i.Data)
		}
	}
	for _, m := range w.items {
		if n := w.itemsOf(m.kind, m.on, m.text); n > m.n {
			bad("%s %q is on %s %d times, want %d", m.kind, m.text, m.on, n, m.n)
		}
	}
	for _, o := range append(w.others, fakeasana.Task{GID: "t5", Name: "無関係", Project: "p1", Section: "s1", By: fakeasana.Me},
		fakeasana.Task{GID: "t6", Name: "無関係の子", Parent: "t5", By: fakeasana.Me}) {
		t := w.byGID(o.GID)
		if t == nil {
			bad("%s's task %s is gone", o.By, o.Name)
		} else if t.Name != o.Name || t.Parent != o.Parent || t.Section != o.Section || t.Completed != o.Completed || t.DueOn != o.DueOn {
			bad("%s's task %s was changed: %+v", o.By, o.Name, *t)
		}
	}
	if len(w.hidden) > 0 {
		for _, r := range w.asana.Requests() {
			for _, h := range w.hidden {
				if quoted, _ := json.Marshal(h); bytes.Contains(r.Body, []byte(h)) || bytes.Contains(r.Body, quoted) {
					bad("not approved, and sent: %s %s", r, r.Body)
				}
			}
		}
	}

	// Every change is in Asana, or the user sees that it is not.
	ops, err := w.st.UnsentOps(ctx)
	w.must(err)
	discards, err := w.st.RecentDiscards(ctx, 100)
	w.must(err)
	var apv approval.State
	if rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval); err == nil {
		apv = rec.State
	} else if !errors.Is(err, readmodel.ErrNotFound) {
		w.t.Fatal(err)
	}
	isLeft := func(c *want) bool {
		return slices.ContainsFunc(ops, func(op outbox.Op) bool {
			return slices.Contains(c.ids, op.ID) || op.Kind == outbox.KindMoveTask && op.TaskName == c.mark // (an approved create's move)
		})
	}
	for _, c := range w.wants {
		if c.arrived() {
			continue
		}
		missing := 0 // of those the same (a comment written twice): which one arrived is not told
		for _, o := range w.wants {
			if o.what == c.what && !o.arrived() {
				missing++
			}
			if o.what == c.what && isLeft(o) {
				missing--
			}
		}
		for _, d := range discards {
			if c.isOf(d) {
				missing--
			}
		}
		switch {
		case missing > 0:
			bad("lost without a word: %s", c.what)
		case all:
			bad("did not arrive: %s", c.what)
		}
	}
	for _, op := range ops {
		if op.State == outbox.StateSending {
			bad("still being sent: %s", op.Kind)
		}
		if all && op.ApprovalID != "apv_bbbbbbbbbbbbbbbbbbbb" {
			bad("left in the outbox: %s %s (%s)", op.Kind, op.State, op.LastError)
		}
	}
	if all && len(discards) > 0 {
		bad("dropped: %s", jsonOf(discards))
	}
	if all && apv != "" && apv != approval.StateDone {
		bad("the approval is %s", apv)
	}
	return out
}

// unlinked lists the tasks the store takes for a task in Asana that is not the one made for
// them.
func (w *sendWorld) unlinked() []string {
	w.t.Helper()
	var out []string
	for local, name := range w.copies {
		real, err := w.st.RealGID(context.Background(), local)
		w.must(err)
		if real == local {
			continue // not in Asana, as far as the store knows
		}
		if t := w.byGID(real); t == nil || t.By != fakeasana.Me || t.Name != name && !slices.ContainsFunc(w.tasks, func(m madeTask) bool { return m.name == t.Name }) {
			out = append(out, fmt.Sprintf("the store takes %s for %s (%s)", name, real, w.nameOf(real)))
		}
	}
	return out
}

// errorBody is the body of an error's answer.
func errorBody(status int) string {
	return `{"errors":[{"message":` + fakeasana.Quote(http.StatusText(status)) + `}]}`
}

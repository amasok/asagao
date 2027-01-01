package fakeasana

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// World is a fake Asana that keeps what it is told: tasks with their places, comments,
// files, status updates, time entries, projects and sections. A test of what a send leaves
// in Asana reads it back from here (Tasks, Items). Everything asked through the API is
// done by Me; a test adds what someone else does with AddTask and AddItem.
//
// What it does not have is answered 404 to a GET (a sync may ask for more than a test is
// about); a write it does not know fails the test.
type World struct {
	*Server
	// Now is Asana's clock (created_at, modified_at). Set it before the first request.
	Now func() time.Time

	t   testing.TB
	mux *http.ServeMux

	mu       sync.Mutex
	next     int
	lag      time.Duration
	tasks    []*Task // in the order their lists show them
	items    []*Item
	projects []*Project
	sections []*Section
}

// Me is the user the API acts as in a World, in its one workspace.
const (
	Me        = "me"
	Workspace = "w1"
)

// Task is a task of a World.
type Task struct {
	GID, Name, Notes, HTMLNotes, DueOn, Assignee string
	Parent, Project, Section                     string // gids
	Completed                                    bool
	By                                           string // who created it
	Created, Modified                            time.Time
	// shown is from when on the lists have it.
	shown time.Time
}

// ItemKind is what an Item is.
type ItemKind string

const (
	Comment    ItemKind = "comment"
	Attachment ItemKind = "attachment"
	Status     ItemKind = "status"
	TimeEntry  ItemKind = "time entry"
)

// Item is something on a task (Status: on a project) of a World.
type Item struct {
	Kind    ItemKind
	GID, On string
	// Text is a comment's text, a file's name, a status update's title, a time entry's day.
	Text, HTML string
	StatusType string
	Data       []byte // a file's
	Minutes    int
	By         string
	Created    time.Time
	shown      time.Time
}

// Project and Section are those of a World.
type Project struct {
	GID, Name string
	By        string
	Created   time.Time
	shown     time.Time
}

type Section struct{ GID, Name, Project string }

// NewWorld starts a World with nothing in it but the workspace.
func NewWorld(t testing.TB) *World {
	t.Helper()
	w := &World{Server: New(t), Now: time.Now, t: t, mux: http.NewServeMux(), next: 9000}
	w.routes()
	w.Handle("/", w.mux.ServeHTTP)
	return w
}

// gid is a new gid. The caller holds mu (or has the World to itself).
func (w *World) gid() string {
	w.next++
	return fmt.Sprint(w.next)
}

// AddProject adds a project with sections named names, for the test to start with.
func (w *World) AddProject(gid, name string, sections ...Section) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.projects = append(w.projects, &Project{GID: gid, Name: name, By: Me, Created: w.Now()})
	for _, s := range sections {
		s.Project = gid
		w.sections = append(w.sections, &s)
	}
}

// AddTask adds t as it is (GID, By and the times filled in when empty) and returns its gid.
func (w *World) AddTask(t Task) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.addTask(t).GID
}

func (w *World) addTask(t Task) *Task {
	t.GID = cmp.Or(t.GID, w.gid())
	t.By = cmp.Or(t.By, Me)
	now := w.Now().UTC().Truncate(time.Second)
	if t.Created.IsZero() {
		t.Created, t.shown = now, now.Add(w.lag)
	}
	t.Modified = now
	if t.Project != "" && t.Section == "" {
		for _, s := range w.sections {
			if s.Project == t.Project {
				t.Section = s.GID
				break
			}
		}
	}
	w.tasks = append(w.tasks, &t)
	return &t
}

// AddItem adds i as it is (GID, By and Created filled in when empty).
func (w *World) AddItem(i Item) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.addItem(i)
}

func (w *World) addItem(i Item) *Item {
	i.GID = cmp.Or(i.GID, w.gid())
	i.By = cmp.Or(i.By, Me)
	if i.Created.IsZero() {
		i.Created = w.Now().UTC().Truncate(time.Second)
		i.shown = i.Created.Add(w.lag)
	}
	w.items = append(w.items, &i)
	return &i
}

// Lag has what is made from now on show in the lists only d later, as Asana may right after
// a write (and while it copies a task). Asked for by its gid it is there at once.
func (w *World) Lag(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lag = d
}

// Tasks, Items, Projects and Sections are what the World has now, in order.
func (w *World) Tasks() []Task       { return copies(w, func() []*Task { return w.tasks }) }
func (w *World) Items() []Item       { return copies(w, func() []*Item { return w.items }) }
func (w *World) Projects() []Project { return copies(w, func() []*Project { return w.projects }) }
func (w *World) Sections() []Section { return copies(w, func() []*Section { return w.sections }) }

func copies[T any](w *World, of func() []*T) []T {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []T
	for _, v := range of() {
		out = append(out, *v)
	}
	return out
}

func (w *World) task(gid string) *Task {
	for _, t := range w.tasks {
		if t.GID == gid {
			return t
		}
	}
	return nil
}

func (w *World) section(gid string) *Section {
	for _, s := range w.sections {
		if s.GID == gid {
			return s
		}
	}
	return nil
}

type object = map[string]any

func refTo(gid string) any {
	if gid == "" {
		return nil
	}
	return object{"gid": gid, "name": gid}
}

func orNull(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (w *World) taskJSON(t *Task) object {
	o := object{"gid": t.GID, "name": t.Name, "notes": t.Notes, "html_notes": cmp.Or(t.HTMLNotes, "<body>"+t.Notes+"</body>"),
		"completed": t.Completed, "due_on": orNull(t.DueOn), "start_on": nil, "assignee": refTo(t.Assignee), "parent": refTo(t.Parent),
		"created_by": refTo(t.By), "created_at": t.Created, "modified_at": t.Modified, "workspace": refTo(Workspace),
		"resource_subtype": "default_task", "memberships": []any{}}
	if t.Completed {
		o["completed_at"] = t.Modified
	}
	if t.Project != "" {
		o["memberships"] = []any{object{"project": refTo(t.Project), "section": refTo(t.Section)}}
	}
	n := 0
	for _, c := range w.tasks {
		if c.Parent == t.GID {
			n++
		}
	}
	o["num_subtasks"] = n
	return o
}

func itemJSON(i *Item) object {
	o := object{"gid": i.GID, "created_at": i.Created}
	switch i.Kind {
	case Comment:
		o["type"], o["resource_subtype"], o["text"], o["created_by"] = "comment", "comment_added", i.Text, refTo(i.By)
		if i.HTML != "" {
			o["html_text"] = i.HTML
		}
	case Attachment: // (Asana does not say who added it)
		o["name"], o["view_url"], o["size"], o["parent"] = i.Text, "https://example.com/"+i.GID, len(i.Data), refTo(i.On)
	case Status:
		o["title"], o["status_type"], o["author"] = i.Text, i.StatusType, refTo(i.By)
	case TimeEntry:
		o["entered_on"], o["duration_minutes"], o["created_by"] = i.Text, i.Minutes, refTo(i.By)
	}
	return o
}

// place moves t beside another task of its list as body asks (insert_before, insert_after),
// to the end without either.
func (w *World) place(t *Task, body object) {
	w.tasks = slices.DeleteFunc(w.tasks, func(o *Task) bool { return o == t })
	at := len(w.tasks)
	for key, after := range map[string]int{"insert_before": 0, "insert_after": 1} {
		if g, _ := body[key].(string); g != "" {
			if i := slices.IndexFunc(w.tasks, func(o *Task) bool { return o.GID == g }); i >= 0 {
				at = i + after
			}
		}
	}
	w.tasks = slices.Insert(w.tasks, at, t)
	t.Modified = w.Now().UTC().Truncate(time.Second)
}

var markup = regexp.MustCompile(`<[^>]*>`)

// set changes t as a write's body asks.
func (t *Task) set(body object) {
	text := func(key string, to *string) {
		if v, ok := body[key]; ok {
			*to, _ = v.(string)
		}
	}
	text("name", &t.Name)
	text("due_on", &t.DueOn)
	text("assignee", &t.Assignee)
	text("notes", &t.Notes)
	if h, ok := body["html_notes"].(string); ok {
		t.HTMLNotes, t.Notes = h, markup.ReplaceAllString(h, "")
	}
	if v, ok := body["completed"].(bool); ok {
		t.Completed = v
	}
}

// routes sets what a World answers.
func (w *World) routes() {
	// handle answers pattern with what f returns, called with the lock held: nil is a 404.
	handle := func(pattern string, f func(r *http.Request, body object) any) {
		w.mux.HandleFunc(pattern, func(rw http.ResponseWriter, r *http.Request) {
			var body object
			if r.Method != http.MethodGet && r.Method != http.MethodDelete && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
				body = Body(r)
			}
			w.mu.Lock()
			defer w.mu.Unlock()
			if v := f(r, body); v != nil {
				WriteValue(rw, http.StatusOK, v)
				return
			}
			WriteError(rw, http.StatusNotFound, "not here")
		})
	}
	text := func(body object, key string) string { s, _ := body[key].(string); return s }
	since := func(r *http.Request, key string) time.Time {
		at, _ := time.Parse(time.RFC3339, r.URL.Query().Get(key))
		return at
	}
	list := func(keep func(t *Task) bool) any {
		out := []any{}
		for _, t := range w.tasks {
			if keep(t) && !t.shown.After(w.Now()) {
				out = append(out, w.taskJSON(t))
			}
		}
		return out
	}
	itemsOn := func(kind ItemKind, on string) any {
		out := []any{}
		for _, i := range w.items {
			if i.Kind == kind && i.On == on && !i.shown.After(w.Now()) {
				out = append(out, itemJSON(i))
			}
		}
		return out
	}

	w.mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.t.Errorf("fakeasana: a write World does not know: %s %s", r.Method, r.URL)
		}
		WriteError(rw, http.StatusNotFound, "not here")
	})
	handle("GET /users/me", func(*http.Request, object) any { return object{"gid": Me, "name": "Me"} })
	handle("GET /workspaces", func(*http.Request, object) any { return []any{refTo(Workspace)} })
	w.mux.HandleFunc("GET /events", func(rw http.ResponseWriter, _ *http.Request) { // (each sync reads the projects instead)
		rw.WriteHeader(http.StatusPreconditionFailed)
		_, _ = io.WriteString(rw, `{"errors":[{"message":"Sync token invalid"}],"sync":"T"}`)
	})

	// projects and sections
	projectJSON := func(p *Project) object {
		return object{"gid": p.GID, "name": p.Name, "owner": refTo(p.By), "members": []any{refTo(Me)}, "created_at": p.Created, "workspace": refTo(Workspace)}
	}
	handle("GET /projects", func(*http.Request, object) any {
		out := []any{}
		for _, p := range w.projects {
			if !p.shown.After(w.Now()) {
				out = append(out, projectJSON(p))
			}
		}
		return out
	})
	handle("POST /projects", func(_ *http.Request, body object) any {
		p := &Project{GID: w.gid(), Name: text(body, "name"), By: Me, Created: w.Now().UTC().Truncate(time.Second)}
		p.shown = p.Created.Add(w.lag)
		w.projects = append(w.projects, p)
		w.sections = append(w.sections, &Section{GID: w.gid(), Name: "Untitled section", Project: p.GID})
		return projectJSON(p)
	})
	handle("GET /projects/{gid}/sections", func(r *http.Request, _ object) any {
		out := []any{}
		for _, s := range w.sections {
			if s.Project == r.PathValue("gid") {
				out = append(out, object{"gid": s.GID, "name": s.Name})
			}
		}
		return out
	})
	handle("POST /projects/{gid}/sections", func(r *http.Request, body object) any {
		s := &Section{GID: w.gid(), Name: text(body, "name"), Project: r.PathValue("gid")}
		w.sections = append(w.sections, s)
		return object{"gid": s.GID, "name": s.Name}
	})
	handle("PUT /sections/{gid}", func(r *http.Request, body object) any {
		s := w.section(r.PathValue("gid"))
		if s == nil {
			return nil
		}
		s.Name = text(body, "name")
		return object{"gid": s.GID, "name": s.Name}
	})
	handle("GET /sections/{gid}/tasks", func(r *http.Request, _ object) any {
		return list(func(t *Task) bool { return t.Section == r.PathValue("gid") })
	})
	handle("POST /sections/{gid}/addTask", func(r *http.Request, body object) any {
		s, t := w.section(r.PathValue("gid")), w.task(text(body, "task"))
		if s == nil || t == nil {
			return nil
		}
		t.Project, t.Section = s.Project, s.GID
		w.place(t, body)
		return object{}
	})

	// tasks
	handle("GET /tasks", func(r *http.Request, _ object) any {
		q := r.URL.Query()
		modified := since(r, "modified_since")
		return list(func(t *Task) bool {
			if p := q.Get("project"); p != "" && t.Project != p {
				return false
			}
			if a := q.Get("assignee"); a != "" && t.Assignee != a {
				return false
			}
			return !t.Modified.Before(modified)
		})
	})
	create := func(parent string, body object) any {
		t := Task{Parent: parent}
		t.set(body)
		if ps, _ := body["projects"].([]any); len(ps) > 0 {
			t.Project, _ = ps[0].(string)
		}
		return w.taskJSON(w.addTask(t))
	}
	handle("POST /tasks", func(_ *http.Request, body object) any { return create("", body) })
	handle("GET /tasks/{gid}", func(r *http.Request, _ object) any {
		if t := w.task(r.PathValue("gid")); t != nil {
			return w.taskJSON(t)
		}
		return nil
	})
	handle("PUT /tasks/{gid}", func(r *http.Request, body object) any {
		t := w.task(r.PathValue("gid"))
		if t == nil {
			return nil
		}
		t.set(body)
		t.Modified = w.Now().UTC().Truncate(time.Second)
		return w.taskJSON(t)
	})
	handle("DELETE /tasks/{gid}", func(r *http.Request, _ object) any {
		if w.task(r.PathValue("gid")) == nil {
			return nil
		}
		w.deleteTask(r.PathValue("gid"))
		return object{}
	})
	handle("GET /tasks/{gid}/subtasks", func(r *http.Request, _ object) any {
		if w.task(r.PathValue("gid")) == nil {
			return nil
		}
		return list(func(t *Task) bool { return t.Parent == r.PathValue("gid") })
	})
	handle("POST /tasks/{gid}/subtasks", func(r *http.Request, body object) any {
		if w.task(r.PathValue("gid")) == nil {
			return nil
		}
		return create(r.PathValue("gid"), body)
	})
	handle("POST /tasks/{gid}/setParent", func(r *http.Request, body object) any {
		t, parent := w.task(r.PathValue("gid")), text(body, "parent")
		if t == nil || parent != "" && w.task(parent) == nil {
			return nil
		}
		t.Parent = parent
		w.place(t, body)
		return w.taskJSON(t)
	})
	handle("POST /tasks/{gid}/duplicate", func(r *http.Request, body object) any {
		src := w.task(r.PathValue("gid"))
		if src == nil {
			return nil
		}
		t := w.addTask(Task{Name: text(body, "name"), Notes: src.Notes, HTMLNotes: src.HTMLNotes, DueOn: src.DueOn,
			Assignee: src.Assignee, Parent: src.Parent, Project: src.Project, Section: src.Section})
		return object{"gid": w.gid(), "new_task": object{"gid": t.GID, "name": t.Name}}
	})

	// what is on a task or a project
	add := func(kind ItemKind, on string, i Item) any {
		if kind != Status && w.task(on) == nil {
			return nil
		}
		i.Kind, i.On = kind, on
		return itemJSON(w.addItem(i))
	}
	on := func(kind ItemKind, gid string) any {
		if kind != Status && w.task(gid) == nil {
			return nil
		}
		return itemsOn(kind, gid)
	}
	handle("GET /tasks/{gid}/stories", func(r *http.Request, _ object) any { return on(Comment, r.PathValue("gid")) })
	handle("POST /tasks/{gid}/stories", func(r *http.Request, body object) any {
		i := Item{Text: text(body, "text"), HTML: text(body, "html_text")}
		if i.HTML != "" {
			i.Text = markup.ReplaceAllString(i.HTML, "")
		}
		return add(Comment, r.PathValue("gid"), i)
	})
	handle("GET /attachments", func(r *http.Request, _ object) any { return on(Attachment, r.URL.Query().Get("parent")) })
	handle("POST /attachments", func(r *http.Request, _ object) any {
		parent, name, data, err := upload(r)
		if err != nil {
			w.t.Errorf("fakeasana: an upload that cannot be read: %v", err)
			return nil
		}
		return add(Attachment, parent, Item{Text: name, Data: data})
	})
	handle("GET /status_updates", func(r *http.Request, _ object) any { return on(Status, r.URL.Query().Get("parent")) })
	handle("POST /status_updates", func(_ *http.Request, body object) any {
		return add(Status, text(body, "parent"), Item{Text: text(body, "title"), StatusType: text(body, "status_type")})
	})
	handle("GET /tasks/{gid}/time_tracking_entries", func(r *http.Request, _ object) any { return on(TimeEntry, r.PathValue("gid")) })
	handle("POST /tasks/{gid}/time_tracking_entries", func(r *http.Request, body object) any {
		minutes, _ := body["duration_minutes"].(float64)
		return add(TimeEntry, r.PathValue("gid"), Item{Text: text(body, "entered_on"), Minutes: int(minutes)})
	})

	w.mux.HandleFunc("POST /batch", w.batch)
}

// deleteTask deletes a task with its subtasks and what is on them, as Asana does.
func (w *World) deleteTask(gid string) {
	w.tasks = slices.DeleteFunc(w.tasks, func(t *Task) bool { return t.GID == gid })
	w.items = slices.DeleteFunc(w.items, func(i *Item) bool { return i.On == gid })
	for {
		i := slices.IndexFunc(w.tasks, func(t *Task) bool { return t.Parent == gid })
		if i < 0 {
			return
		}
		w.deleteTask(w.tasks[i].GID)
	}
}

// batch answers POST /batch: each action as a request of its own.
func (w *World) batch(rw http.ResponseWriter, r *http.Request) {
	actions, _ := Body(r)["actions"].([]any)
	results := []any{}
	for _, a := range actions {
		act, _ := a.(map[string]any)
		b, _ := json.Marshal(object{"data": act["data"]})
		req := httptest.NewRequest(strings.ToUpper(fmt.Sprint(act["method"])), fmt.Sprint(act["relative_path"]), strings.NewReader(string(b)))
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, req)
		results = append(results, object{"status_code": rec.Code, "body": json.RawMessage(rec.Body.Bytes())})
	}
	WriteValue(rw, http.StatusOK, results)
}

// upload reads the form of POST /attachments.
func upload(r *http.Request) (parent, name string, data []byte, err error) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return "", "", nil, err
	}
	for form := multipart.NewReader(r.Body, params["boundary"]); ; {
		part, err := form.NextPart()
		if err == io.EOF {
			return parent, name, data, nil
		}
		if err != nil {
			return "", "", nil, err
		}
		b, err := io.ReadAll(part)
		if err != nil {
			return "", "", nil, err
		}
		switch part.FormName() {
		case "parent":
			parent = string(b)
		case "file":
			name, data = part.FileName(), b
		}
	}
}

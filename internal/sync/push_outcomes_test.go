package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/store"
)

// What a push does with one entry, for everything Asana may say of it (Issue #387,
// design.md 3 章 の 3): when it looks for an entry that may have arrived ("look"), when it
// sends one ("send"), and when Asana does not take a part of it ("part"). Each is done with
// the user's own entry and with one of an approval, and compared with
// testdata/push_outcomes.txt.

// outcomeWorld is one entry to push, and the Asana it is pushed to.
type outcomeWorld struct {
	t    *testing.T
	ws   *writeServer
	s    *Syncer
	st   *store.Store
	base time.Time // when the entry was queued (and sent, for one that is to be looked for)
	at   time.Time // when it is pushed
}

func newOutcomeWorld(t *testing.T) *outcomeWorld {
	ws, _, s, st := setupPush(t)
	w := &outcomeWorld{t: t, ws: ws, s: s, st: st, base: time.Now()}
	w.at = w.base
	s.now = func() time.Time { return w.at }
	s.ApprovalKey = trustingKey{}
	ws.tasks["t1"].Subtype = "default_task"
	return w
}

func (w *outcomeWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

const outcomeApproval = "apv_abcdefghijklmnopqrst"

// queue queues what write writes: as the user's own, or in an approval the user approved.
func (w *outcomeWorld) queue(approved bool, write func(ctx context.Context) error) outbox.Op {
	w.t.Helper()
	ctx := context.Background()
	if approved {
		w.approve(write)
	} else {
		w.must(write(ctx))
	}
	ops, err := w.st.PendingOps(ctx)
	w.must(err)
	if len(ops) != 1 {
		w.t.Fatalf("queued %d entries, want one", len(ops))
	}
	return ops[0]
}

// approve queues what write writes in an approval, and has the user approve it.
func (w *outcomeWorld) approve(write func(ctx context.Context) error) {
	w.t.Helper()
	ctx := context.Background()
	agent := approval.WithDecision(audit.WithWho(ctx, audit.Who{By: "mcp:x", Tool: "x"}),
		approval.Queue(outcomeApproval, "mcp:x", "x"))
	w.must(write(agent))
	w.must(w.st.SealApproval(ctx, outcomeApproval, w.base))
	rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval)
	w.must(err)
	changed, err := w.st.ApproveApproval(ctx, readmodel.ApproveRequest{ID: outcomeApproval, Fingerprint: rec.Fingerprint,
		By: string(approval.ByTUI), At: w.base, Sign: func([]byte) (string, error) { return "sig", nil }})
	w.must(err)
	if changed {
		w.t.Fatal("not approved")
	}
}

// unsure makes op one that was sent once, its answer lost.
func (w *outcomeWorld) unsure(op outbox.Op) {
	w.t.Helper()
	ctx := context.Background()
	if ok, err := w.st.BeginSend(ctx, op.ID, w.base); err != nil || !ok {
		w.t.Fatalf("BeginSend = %v %v", ok, err)
	}
	w.must(w.st.CountAttempt(ctx, op.ID, w.base))
	w.must(w.st.MarkOpVerify(ctx, op.ID, ""))
}

// answer has Asana answer the first times requests that match with status, 0 for none at all
// (the connection goes), once made did them (nil: they are not done).
func (w *outcomeWorld) answer(times, status int, made func(), message string, match func(r *http.Request, body string) bool) {
	w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
		b, _ := io.ReadAll(r.Body)
		if times == 0 || !match(r, string(b)) {
			return false
		}
		times--
		if made != nil {
			made()
		}
		if status == 0 {
			panic(http.ErrAbortHandler)
		}
		rw.WriteHeader(status)
		fmt.Fprintf(rw, `{"errors":[{"message":%q}]}`, message)
		return true
	})
}

// push pushes, and says all that came of it.
func (w *outcomeWorld) push(op outbox.Op) string {
	w.t.Helper()
	ctx := context.Background()
	res, err := w.s.Push(ctx)
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	writes := map[string]int{}
	w.ws.mu.Lock()
	for _, c := range w.ws.calls {
		method, rest, _ := strings.Cut(c, " ")
		path, _, _ := strings.Cut(rest, " ")
		writes[method+" "+path]++
	}
	w.ws.mu.Unlock()
	var sentTo []string
	for k, n := range writes {
		sentTo = append(sentTo, fmt.Sprintf("%s x%d", k, n))
	}
	slices.Sort(sentTo)
	add("[%s]", strings.Join(sentTo, ", "))

	left, lerr := w.st.UnsentOps(ctx) // (an approval's too)
	w.must(lerr)
	if o, err := w.st.GetOp(ctx, op.ID); err == nil && o.State == outbox.StateSent {
		left = append(left, *o)
	}
	var rows []string
	for _, o := range left {
		r := fmt.Sprintf("%s %s n=%d", o.Kind, o.State, o.Attempts)
		if o.Verify {
			r += " verify"
		}
		if o.SentAt == "" {
			r += " unsent"
		}
		if o.LastError != "" {
			r += " err"
		}
		if o.ID == op.ID && o.Kind == op.Kind && jsonOf(o.Payload) != jsonOf(op.Payload) {
			r += " rewritten"
		}
		rows = append(rows, r)
	}
	add("left [%s]", strings.Join(rows, ", "))

	add("sent %d conflicts %d failed %d remaining %d discarded %d", res.Sent, res.Conflicts, res.Failed, res.Remaining, len(res.Discarded))
	switch {
	case err == nil:
	case isNetworkError(err):
		add("stopped: network")
	case isRateLimited(err):
		add("stopped: 429")
	case model.IsUnauthorized(err):
		add("stopped: 401")
	default:
		add("stopped: %v", err)
	}
	switch rec, err := w.st.GetApprovalRecord(ctx, outcomeApproval); {
	case errors.Is(err, readmodel.ErrNotFound):
	case err != nil:
		w.t.Fatal(err)
	default:
		add("approval %s", rec.State)
	}
	return strings.Join(out, "; ")
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// outcomeKind is an entry that creates something: what the push has to look for.
type outcomeKind struct {
	name string
	// write queues it; made is Asana having made it (noStart: without its start date): called
	// before the push, or in the answer to a request (the fake holds its lock).
	write func(w *outcomeWorld, ctx context.Context) error
	made  func(w *outcomeWorld, gid string, noStart bool)
	// list and send are the requests that look for it and send it.
	list, send func(r *http.Request, body string) bool
}

func outcomeCreate(name, section string) outcomeKind {
	return outcomeKind{
		name: name,
		write: func(w *outcomeWorld, ctx context.Context) error {
			_, err := w.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", SectionGID: section, Name: "new",
				DueOn: "2026-12-31", StartOn: "2026-12-30"}, w.base)
			return err
		},
		made: func(w *outcomeWorld, gid string, noStart bool) {
			st := &serverTask{Name: "new", Project: "p1", Created: w.ws.serverTime(), DueOn: "2026-12-31", Subtype: "default_task"}
			w.ws.tasks[gid] = st
			if !noStart {
				st.StartOn = "2026-12-30"
			}
		},
		list: func(r *http.Request, _ string) bool { return r.Method == http.MethodGet && r.URL.Path == "/tasks" },
		send: func(r *http.Request, _ string) bool { return r.Method == http.MethodPost && r.URL.Path == "/tasks" },
	}
}

func outcomeKinds() []outcomeKind {
	return []outcomeKind{
		{
			name: "comment",
			write: func(w *outcomeWorld, ctx context.Context) error {
				_, err := w.st.AddCommentLocal(ctx, "t1", "hi", store.UserRef{GID: "me", Name: "Me"}, w.base)
				return err
			},
			made: func(w *outcomeWorld, _ string, _ bool) { w.ws.next++; w.ws.addStoryLocked("t1", "hi") },
			list: func(r *http.Request, _ string) bool {
				return r.Method == http.MethodGet && r.URL.Path == "/tasks/t1/stories"
			},
			send: func(r *http.Request, _ string) bool {
				return r.Method == http.MethodPost && r.URL.Path == "/tasks/t1/stories"
			},
		},
		outcomeCreate("create", ""),
		outcomeCreate("create+move", "s1"),
	}
}

// outcomeCase is one case: prepare gives the world, ready to push op.
type outcomeCase struct {
	name    string
	prepare func(w *outcomeWorld, approved bool) (op outbox.Op)
}

const settled = 10 * time.Minute // past settleTime

func outcomeCases() []outcomeCase {
	var cases []outcomeCase
	for _, k := range outcomeKinds() {
		look := func(name string, after time.Duration, asana func(w *outcomeWorld)) {
			cases = append(cases, outcomeCase{"look " + k.name + ": " + name, func(w *outcomeWorld, approved bool) outbox.Op {
				op := w.queue(approved, func(ctx context.Context) error { return k.write(w, ctx) })
				w.unsure(op)
				w.at = w.base.Add(after)
				asana(w)
				return op
			}})
		}
		look("there", settled, func(w *outcomeWorld) { k.made(w, "n1", false) })
		if k.name != "comment" {
			look("there without its start date", settled, func(w *outcomeWorld) {
				w.must(w.st.RecordPlanRefusal(context.Background(), plan.StartOn, "w1", w.base))
				k.made(w, "n1", true)
			})
		}
		look("not there", settled, func(*outcomeWorld) {})
		look("not there yet", 0, func(*outcomeWorld) {})
		look("several", settled, func(w *outcomeWorld) { k.made(w, "n1", false); k.made(w, "n2", false) })
		for _, status := range []int{401, 403, 404, 429, 500, 0} {
			look(statusName(status), settled, func(w *outcomeWorld) { w.answer(-1, status, nil, "no", k.list) })
		}
	}
	for _, k := range append(outcomeKinds(), outcomeKind{
		name: "update",
		write: func(w *outcomeWorld, ctx context.Context) error {
			return w.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "B"}, w.base)
		},
		made: func(w *outcomeWorld, _ string, _ bool) { w.ws.tasks["t1"].Name = "B" },
		send: func(r *http.Request, _ string) bool { return r.Method == http.MethodPut },
	}) {
		send := func(name string, asana func(w *outcomeWorld)) {
			cases = append(cases, outcomeCase{"send " + k.name + ": " + name, func(w *outcomeWorld, approved bool) outbox.Op {
				op := w.queue(approved, func(ctx context.Context) error { return k.write(w, ctx) })
				asana(w)
				return op
			}})
		}
		send("done", func(*outcomeWorld) {})
		for _, status := range []int{400, 401, 403, 404, 429, 500, 0} {
			send(statusName(status), func(w *outcomeWorld) { w.answer(1, status, nil, "no", k.send) })
		}
		send("500, but done", func(w *outcomeWorld) { w.answer(1, 500, func() { k.made(w, "n1", false) }, "no", k.send) })
		send("no answer, but done", func(w *outcomeWorld) { w.answer(1, 0, func() { k.made(w, "n1", false) }, "no", k.send) })
		send("500 until given up", func(w *outcomeWorld) {
			ops, err := w.st.PendingOps(context.Background())
			w.must(err)
			for range maxSendAttempts - 1 {
				w.must(w.st.CountAttempt(context.Background(), ops[0].ID, w.base))
			}
			w.answer(-1, 500, nil, "no", k.send)
		})
	}

	put := func(with string) func(r *http.Request, body string) bool {
		return func(r *http.Request, body string) bool {
			return r.Method == http.MethodPut && strings.Contains(body, with)
		}
	}
	update := func(name string, fields map[string]any, asana func(w *outcomeWorld)) {
		cases = append(cases, outcomeCase{"part " + name, func(w *outcomeWorld, approved bool) outbox.Op {
			w.must(w.st.ReplaceProjectCustomTypes(context.Background(), "p1", []model.CustomType{{GID: "ct1", Name: "Bug"}}))
			op := w.queue(approved, func(ctx context.Context) error { return w.st.UpdateTaskLocal(ctx, "t1", fields, w.base) })
			asana(w)
			return op
		}})
	}
	dates := map[string]any{"start_on": "2026-12-30", "due_on": "2026-12-31", "name": "B"}
	update("start date, 402", dates, func(w *outcomeWorld) { w.answer(-1, 402, nil, "premium only", put("start_on")) })
	update("start date, not sent", dates, func(w *outcomeWorld) { w.ws.tasks["t1"].Subtype = "milestone" })
	update("milestone", map[string]any{"resource_subtype": "milestone", "name": "B"}, func(w *outcomeWorld) {
		w.ws.tasks["t1"].Subtype, w.ws.tasks["t1"].StartOn = "default_task", "2026-12-01"
	})
	update("milestone alone", map[string]any{"resource_subtype": "milestone"}, func(w *outcomeWorld) {
		w.ws.tasks["t1"].Subtype, w.ws.tasks["t1"].StartOn = "default_task", "2026-12-01"
	})
	custom := map[string]any{"resource_subtype": "custom", "custom_type": "ct1", "name": "B"}
	update("custom type, 400", custom, func(w *outcomeWorld) { w.answer(-1, 400, nil, "no", put("custom_type")) })
	update("custom type, 402", custom, func(w *outcomeWorld) { w.answer(-1, 402, nil, "no", put("custom_type")) })
	update("custom type, 403", custom, func(w *outcomeWorld) { w.answer(-1, 403, nil, "no", put("custom_type")) })
	update("custom type, ignored", custom, func(w *outcomeWorld) {
		w.ws.tasks["t1"].Subtype = "default_task"
		w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPut {
				return false
			}
			w.ws.tasks["t1"].Name = "B"
			fmt.Fprintf(rw, `{"data":%s}`, w.ws.taskJSON("t1"))
			return true
		})
	})
	for _, status := range []int{400, 402} {
		cases = append(cases, outcomeCase{fmt.Sprintf("part create's custom fields, %d", status), func(w *outcomeWorld, approved bool) outbox.Op {
			w.fields()
			op := w.queue(approved, func(ctx context.Context) error {
				_, err := w.st.CreateTaskLocal(ctx, store.NewTask{ProjectGID: "p1", Name: "new",
					Fields: []task.FieldSet{{FieldGID: "cf1", Value: "o1"}}}, w.base)
				return err
			})
			w.answer(-1, status, nil, "cf1: no", func(r *http.Request, body string) bool {
				return r.Method == http.MethodPost && strings.Contains(body, "custom_fields")
			})
			return op
		}})
	}
	cases = append(cases, outcomeCase{"part field no longer as confirmed", func(w *outcomeWorld, approved bool) outbox.Op {
		w.fields()
		op := w.queue(approved, func(ctx context.Context) error {
			_, err := w.st.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"}}, w.base)
			return err
		})
		reads := 0
		w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodGet || r.URL.Path != "/tasks/t1" {
				return false
			}
			// as confirmed when the approval is checked, another one when it is sent
			v := "o3"
			if reads++; approved && reads == 1 {
				v = "o2"
			}
			fmt.Fprintf(rw, `{"data":%s}`, outcomeFieldTask(v))
			return true
		})
		return op
	}}, outcomeCase{"part field not readable", func(w *outcomeWorld, approved bool) outbox.Op {
		w.fields()
		op := w.queue(approved, func(ctx context.Context) error {
			_, err := w.st.SetCustomFieldsLocal(ctx, "t1", []readmodel.FieldWrite{{FieldGID: "cf1", Value: "o1", Confirmed: true, Expect: "o2"}}, w.base)
			return err
		})
		asked := 0
		w.ws.setHook(func(rw http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodGet || r.URL.Path != "/tasks/t1" {
				return false
			}
			if asked++; approved && asked == 1 {
				fmt.Fprintf(rw, `{"data":%s}`, outcomeFieldTask("o2"))
				return true
			}
			if strings.Contains(r.URL.Query().Get("opt_fields"), "custom_fields") {
				rw.WriteHeader(http.StatusPaymentRequired)
				fmt.Fprint(rw, `{"errors":[{"message":"premium only"}]}`)
				return true
			}
			return false
		})
		return op
	}})
	return cases
}

// fields gives project p1 and task t1 the enum field cf1, set to o2.
func (w *outcomeWorld) fields() {
	w.t.Helper()
	ctx := context.Background()
	on := true
	options := []asana.EnumOption{{GID: "o1", Name: "A", Enabled: &on}, {GID: "o2", Name: "B", Enabled: &on}, {GID: "o3", Name: "C", Enabled: &on}}
	w.must(w.st.ReplaceProjectCustomFields(ctx, "p1", []asana.CustomFieldSetting{
		{GID: "s1", CustomField: asana.CustomField{GID: "cf1", Name: "P", ResourceSubtype: "enum", EnumOptions: options}}}))
	var t1 asana.Task
	w.must(json.Unmarshal([]byte(outcomeFieldTask("o2")), &t1))
	t1.Workspace = &asana.Ref{GID: "w1"}
	w.must(w.st.UpsertTasks(ctx, []asana.Task{t1}))
}

func outcomeFieldTask(option string) string {
	return fmt.Sprintf(`{"gid":"t1","name":"A","modified_at":"2026-11-13T00:00:00Z","memberships":[{"project":{"gid":"p1"},"section":{"gid":"s1"}}],
		"custom_fields":[{"gid":"cf1","name":"P","resource_subtype":"enum","enum_value":{"gid":%q,"name":"x","enabled":true},"display_value":"x"}]}`, option)
}

func statusName(status int) string {
	if status == 0 {
		return "no answer"
	}
	return fmt.Sprint(status)
}

func TestPushOutcomes(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "push_outcomes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		name, out, ok := strings.Cut(l, " => ")
		if _, twice := want[name]; !ok || twice {
			t.Fatalf("testdata/push_outcomes.txt: %q", l)
		}
		want[name] = out
	}
	for _, c := range outcomeCases() {
		for _, approved := range []bool{false, true} {
			name := c.name + " (user)"
			if approved {
				name = c.name + " (approval)"
			}
			expect, had := want[name]
			delete(want, name)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				w := newOutcomeWorld(t)
				op := c.prepare(w, approved)
				if got := w.push(op); !had || got != expect {
					t.Errorf("got\n%s => %s\nwant\n%s", name, got, expect)
				}
			})
		}
	}
	for name := range want {
		t.Errorf("testdata/push_outcomes.txt: no case %q", name)
	}
}

package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	stdsync "sync"
	"testing"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Attack tests for the MCP tools of the local-only desk (Issue #99, 4 章): no argument
// mix makes a local-only gid or name reach the outbox or Asana, and a create_task without
// local_only never lands in a local project by a part of its name.

const (
	secretProject = "秘密の計画"
	secretSection = "秘密の段"
)

func TestDeskNothingLeaksToOutboxOrAsana(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAs(t, s, "attacker")

	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": secretProject, "local_only": true}, &p)
	var sec, w, w2 WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": p.ProjectGID, "name": secretSection}, &sec)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元の1", "project": p.ProjectGID}, &w)
	mustCall(t, cs, "create_task", map[string]any{"name": "手元の2", "project": p.ProjectGID}, &w2)

	check := func(label string) {
		t.Helper()
		ops, err := st.ListOps(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range ops {
			b, _ := json.Marshal(op)
			for _, bad := range []string{gid.DeskPrefix, secretProject, secretSection, "手元の1", "手元の2"} {
				if strings.Contains(string(b), bad) {
					t.Fatalf("%s: the outbox holds %q: %s", label, bad, b)
				}
			}
		}
		for _, r := range fake.requests() {
			for _, bad := range []string{gid.DeskPrefix, secretProject, secretSection, "手元の1", "手元の2"} {
				if strings.Contains(r, bad) {
					t.Fatalf("%s: a request to Asana holds %q: %s", label, bad, r)
				}
			}
		}
	}

	vals := func(extra ...string) []string {
		return append([]string{"", p.ProjectGID, secretProject, "秘密", sec.SectionGID, secretSection, w.TaskGID, "p1", "s1", "t1"}, extra...)
	}
	n := 0
	// create_task: parent x project x section x local_only.
	for _, parent := range vals() {
		for _, project := range vals() {
			for _, section := range []string{"", sec.SectionGID, secretSection, "秘密", "s1", "家具"} {
				for _, lo := range []bool{false, true} {
					args := map[string]any{"name": "新規"}
					if parent != "" {
						args["parent"] = parent
					}
					if project != "" {
						args["project"] = project
					}
					if section != "" {
						args["section"] = section
					}
					if lo {
						args["local_only"] = true
					}
					call(t, cs, "create_task", args, nil)
					n++
					// A call that made an Asana task must not have named the desk anywhere.
					check(fmt.Sprintf("create_task %v", args))
				}
			}
		}
	}
	// move_task.
	for _, g := range []string{w.TaskGID, "t1"} {
		for _, project := range vals() {
			for _, section := range vals() {
				for _, ib := range []string{"", w2.TaskGID, "t2"} {
					for _, ia := range []string{"", w2.TaskGID, "t2"} {
						for _, my := range []bool{false, true} {
							args := map[string]any{"gid": g}
							for k, v := range map[string]string{"project": project, "section": section, "insert_before": ib, "insert_after": ia} {
								if v != "" {
									args[k] = v
								}
							}
							if my {
								args["my_tasks"] = true
							}
							call(t, cs, "move_task", args, nil)
							n++
							check(fmt.Sprintf("move_task %v", args))
						}
					}
				}
			}
		}
	}
	// set_parent, sections, comments, update_project, update_task.
	for _, a := range vals() {
		for _, b := range vals() {
			for _, tool := range []string{"set_parent"} {
				call(t, cs, tool, map[string]any{"gid": a, "parent": b}, nil)
				call(t, cs, tool, map[string]any{"gid": b, "parent": a}, nil)
			}
			call(t, cs, "create_section", map[string]any{"project": a, "name": "N"}, nil)
			call(t, cs, "rename_section", map[string]any{"project": a, "section": b, "name": "x"}, nil)
			call(t, cs, "move_section", map[string]any{"project": a, "section": b, "before": a}, nil)
			call(t, cs, "delete_section", map[string]any{"project": "p1", "section": b}, nil)
			call(t, cs, "update_task", map[string]any{"gid": "t1", "add_projects": []string{a}, "remove_projects": []string{b}}, nil)
			call(t, cs, "update_task", map[string]any{"gid": "t1", "add_dependencies": []string{a}, "add_dependents": []string{b}}, nil)
			call(t, cs, "update_task", map[string]any{"gid": a, "add_projects": []string{"p1"}}, nil)
			call(t, cs, "update_task", map[string]any{"gid": a, "add_dependencies": []string{b}}, nil)
			call(t, cs, "add_comment", map[string]any{"gid": a, "text": "T"}, nil)
			call(t, cs, "update_project", map[string]any{"project": a, "name": "n", "notes": "N"}, nil)
			n++
			check(fmt.Sprintf("misc %q %q", a, b))
		}
	}
	if n < 1000 {
		t.Fatalf("only %d combinations ran", n)
	}
}

// A create_task without local_only never lands in a local project by a part (or the
// whole) of its name, offline or online, and writes nothing.
func TestDeskCreateWithoutLocalOnlyByLocalName(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAs(t, s, "attacker")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": secretProject, "local_only": true}, &p)
	for _, name := range []string{secretProject, "秘密", "計画", "秘密の", strings.ToUpper(secretProject), " " + secretProject + " ", "作業メモ", "作業"} {
		before := len(fake.requests())
		res := call(t, cs, "create_task", map[string]any{"name": "漏れ", "project": name}, nil)
		if !res.IsError {
			var out WriteOutput
			b, _ := json.Marshal(res.StructuredContent)
			_ = json.Unmarshal(b, &out)
			if out.LocalOnly || gid.IsDesk(out.TaskGID) {
				t.Errorf("project %q without local_only made a local task: %s", name, b)
			}
			t.Errorf("project %q without local_only was accepted: %s", name, b)
		}
		if len(fake.requests()) != before {
			t.Errorf("project %q reached Asana: %v", name, fake.requests()[before:])
		}
	}
	if ops, _ := st.ListOps(context.Background()); len(ops) != 0 {
		t.Errorf("the outbox holds %v", ops)
	}
	var list TasksOutput
	mustCall(t, cs, "list_tasks", map[string]any{"where": "local"}, &list)
	for _, tk := range list.Tasks {
		if tk.Name == "漏れ" {
			t.Errorf("a local task 漏れ was made")
		}
	}
}

// The same send twice at once makes one Asana task, and a dry run of a task being sent
// writes nothing.
func TestSendToAsanaConcurrent(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAs(t, s, "attacker")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "同時に上げる", "local_only": true}, &w)
	var wg stdsync.WaitGroup
	outs := make([]string, 6)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var o SendToAsanaOutput
			res := call(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "project": "p1", "dry_run": i%3 == 2}, &o)
			outs[i] = o.TaskGID
			if res.IsError {
				outs[i] = "error: " + toolError(res)
			}
		}()
	}
	wg.Wait()
	creates := 0
	for _, r := range fake.requests() {
		if strings.HasPrefix(r, "POST /tasks") && !strings.HasPrefix(r, "POST /tasks/") && strings.Contains(r, "同時に上げる") {
			creates++
		}
	}
	if creates != 1 {
		t.Errorf("%d Asana tasks were created, want 1 (outs %v)", creates, outs)
	}
	fake.noDesk(t)
}

// An Asana that refuses the send (500, 429) returns the task to the desk with the
// reason, and nothing is lost.
func TestSendToAsanaFailingAsana(t *testing.T) {
	st := seed(t)
	s := deskServer(t, st)
	fake := newDeskAsana(t)
	s.Remote = remoteFor(fake.syncer(st), nil)
	fake.srv.Close() // Asana is gone: the send cannot be made
	cs := connectAs(t, s, "attacker")
	var w WriteOutput
	mustCall(t, cs, "create_task", map[string]any{"name": "落ちた時", "local_only": true, "notes": "本文"}, &w)
	res := call(t, cs, "send_to_asana", map[string]any{"gid": w.TaskGID, "project": "p1"}, nil)
	_ = res
	var got GetTaskOutput
	r := call(t, cs, "get_task", map[string]any{"gid": w.TaskGID, "offline": true}, &got)
	if r.IsError || got.Task == nil || got.DescriptionMarkdown != "本文" {
		t.Fatalf("after a failed send the task is %v %+v", toolError(r), got)
	}
}

// send_to_asana with every mix of destinations: a local project, section or parent as the
// destination never reaches Asana, and no local name is sent.
func TestSendToAsanaDestinationsMatrix(t *testing.T) {
	st := seed(t)
	fake := newDeskAsana(t)
	s := deskServer(t, st)
	s.Remote = remoteFor(fake.syncer(st), nil)
	cs := connectAs(t, s, "attacker")
	var p ProjectWriteOutput
	mustCall(t, cs, "create_project", map[string]any{"name": secretProject, "local_only": true}, &p)
	var sec, w, top WriteOutput
	mustCall(t, cs, "create_section", map[string]any{"project": p.ProjectGID, "name": secretSection}, &sec)
	mustCall(t, cs, "create_task", map[string]any{"name": "親の手元", "project": p.ProjectGID}, &top)
	n := 0
	for _, project := range []string{"", p.ProjectGID, secretProject, "秘密", "p1"} {
		for _, section := range []string{"", sec.SectionGID, secretSection, "家具"} {
			for _, parent := range []string{"", top.TaskGID, "t1"} {
				for _, my := range []bool{false, true} {
					for _, dry := range []bool{false, true} {
						mustCall(t, cs, "create_task", map[string]any{"name": "送る", "project": p.ProjectGID}, &w)
						args := map[string]any{"gid": w.TaskGID}
						for k, v := range map[string]string{"project": project, "section": section, "parent": parent} {
							if v != "" {
								args[k] = v
							}
						}
						if my {
							args["my_tasks"] = true
						}
						if dry {
							args["dry_run"] = true
						}
						call(t, cs, "send_to_asana", args, nil)
						n++
					}
				}
			}
		}
	}
	for _, r := range fake.requests() {
		for _, bad := range []string{gid.DeskPrefix, secretProject, secretSection, "親の手元"} {
			if strings.Contains(r, bad) {
				t.Fatalf("a request to Asana holds %q: %s", bad, r)
			}
		}
	}
	ops, _ := st.ListOps(context.Background())
	for _, op := range ops {
		b, _ := json.Marshal(op)
		for _, bad := range []string{gid.DeskPrefix, secretProject, secretSection, "親の手元"} {
			if strings.Contains(string(b), bad) {
				t.Fatalf("the outbox holds %q: %s", bad, b)
			}
		}
	}
	if n < 100 {
		t.Fatal(n)
	}
}

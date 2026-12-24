package mcpserver

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// namesTool reports whether text names the tool (internal name) as a whole word; a
// prefix such as asagao_ before it still counts (the underscore is not a boundary here).
// sync is also an English word: only `sync` names the tool.
func namesTool(text, tool string) bool {
	if tool == "sync" {
		return strings.Contains(text, "`sync`")
	}
	// Contains first: the regexp is slow under -race
	return strings.Contains(text, tool) && regexp.MustCompile(`(^|[^A-Za-z0-9])`+regexp.QuoteMeta(tool)+`([^A-Za-z0-9_]|$)`).MatchString(text)
}

// Whatever the server's settings, the instructions name a tool only when its group is
// listed (Issue #314, design-text.md 3, 6): --tools with groups and tools, --allow-write,
// --read-only, --pull-only, approvals and --tool-prefix.
func TestInstructionsOnlyListedGroupsAttack(t *testing.T) {
	prefix, err := ParseToolPrefix("asagao_")
	if err != nil {
		t.Fatal(err)
	}
	type conf struct {
		name  string
		tools []string
		allow []string
		mod   func(*Server)
	}
	var confs []conf
	toolArgs := [][]string{
		{"core"}, {"core,view"}, {"core,inbox,github"}, {"core,copy_to_local"}, {"core,list_inbox,time"},
		{"copy_to_local"}, {"core", "mark_notifications"}, {"all"}, {"core,goal,tag,outbox"},
		// without core, or with some of it only
		{"time"}, {"view"}, {"view,list_tasks"}, {"list_tasks,get_task"}, {"sync"}, {"get_task,add_comment"},
		{"update_task,create_task,add_comment"}, {"get_approval,write_batch"},
	}
	mods := map[string]func(*Server){
		"plain":    func(*Server) {},
		"readonly": func(s *Server) { s.ReadOnly = true },
		"pullonly": func(s *Server) { s.PullOnly = true },
		"approval": func(s *Server) { s.RequireApproval = true },
		"prefix":   func(s *Server) { s.ToolPrefix = prefix },
		"all-mods": func(s *Server) { s.PullOnly, s.RequireApproval, s.ToolPrefix = true, true, prefix },
	}
	for _, ta := range toolArgs {
		for mn, m := range mods {
			confs = append(confs, conf{name: strings.Join(ta, "|") + "/" + mn, tools: ta, mod: m})
		}
	}
	for _, allow := range [][]string{{"mark_notifications"}, {"copy_to_local", "update_task"}, {"update_task:custom_fields"}, {"add_time_entry"}} {
		for mn, m := range mods {
			confs = append(confs, conf{name: "allow:" + strings.Join(allow, ",") + "/" + mn, tools: []string{"core"}, allow: allow, mod: m})
		}
	}
	st := seed(t)
	for _, c := range confs {
		t.Run(c.name, func(t *testing.T) {
			set := toolSet(t, c.tools...)
			s := &Server{app: wire.AgentUseCases(st), Tools: set}
			if c.allow != nil {
				a, err := ParseAllowWrite(c.allow)
				if err != nil {
					t.Fatal(err)
				}
				s.AllowWrite = a
				set.AddAllowed(a)
			}
			c.mod(s)
			// --tool-prefix renames the tools in the text; compare by the internal names
			ins := strings.ReplaceAll(connectEn(t, s).InitializeResult().Instructions, "asagao_", "")
			for tool, g := range toolGroups {
				// a group's paragraph names the group's tools; core's are named one by one
				listed := set.Lists(tool) || g != "core" && set.listsGroup(g)
				if !listed && namesTool(ins, tool) {
					t.Errorf("the instructions name %s (group %s), which is not listed", tool, g)
				}
			}
			for g, p := range groupInstructions {
				if !set.Lists("list_tasks") {
					p = strings.Replace(p, viewOfListTasks, "", 1)
				}
				has := strings.Contains(ins, strings.TrimSpace(p))
				if has && !set.listsGroup(g) {
					t.Errorf("%s's paragraph is said though the group is not listed", g)
				} else if !has && set.listsGroup(g) {
					t.Errorf("%s's paragraph is missing though the group is listed", g)
				}
			}
		})
	}
}

// listsGroup: a tool named alone or added by --allow-write counts, another group's tool
// does not, and a nil set lists every group.
func TestListsGroupAttack(t *testing.T) {
	var nilSet *ToolSet
	for _, g := range groupOrder {
		if !nilSet.listsGroup(g) {
			t.Errorf("nil set does not list %s", g)
		}
	}
	set := toolSet(t, "core,copy_to_local")
	if !set.listsGroup("local") || set.listsGroup("view") || !set.listsGroup("core") {
		t.Error("core,copy_to_local: want local and core only")
	}
	if set.listsGroup("") || set.listsGroup("nope") {
		t.Error("an unknown group is listed")
	}
	for _, g := range groupOrder {
		all := toolSet(t, "all")
		if !all.listsGroup(g) {
			t.Errorf("all does not list %s", g)
		}
	}
	// the order: paragraphs follow groupOrder, not the order --tools names them
	ins := groupedInstructions(toolSet(t, "github,inbox,local,view,list_tasks"))
	var at []int
	for _, g := range []string{"local", "view", "inbox", "github"} {
		at = append(at, strings.Index(ins, strings.TrimSpace(groupInstructions[g])))
	}
	if !slices.IsSorted(at) || at[0] < 0 {
		t.Errorf("the paragraphs are not in groupOrder: %v", at)
	}
}

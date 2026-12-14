package mcpserver

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/app"
)

// The arguments that name an Asana task or project, where an Asana URL is read as its gid
// (Issue #239, app.TaskArg and app.ProjectArg). Only these: a text (a name, a description,
// a comment) that is a URL is kept as it is. A string or a list of strings.
var (
	taskURLArgs = map[string]bool{"gid": true, "task": true, "task_gid": true, "parent": true, "insert_before": true, "insert_after": true,
		"add_dependencies": true, "remove_dependencies": true, "add_dependents": true, "remove_dependents": true}
	projectURLArgs = map[string]bool{"project": true, "add_projects": true, "remove_projects": true}
)

// asanaURLArgs rewrites the Asana URLs of p's task and project arguments as their gids,
// before the tool (and what checks its arguments: --allow-write, the local-only rules)
// sees them. Arguments it cannot read are left to the tool to report.
func asanaURLArgs(p *mcp.CallToolParamsRaw) {
	if p == nil || len(p.Arguments) == 0 {
		return
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(p.Arguments, &args) != nil {
		return
	}
	changed := false
	for k, raw := range args {
		conv := app.TaskArg
		if projectURLArgs[k] {
			conv = app.ProjectArg
		} else if !taskURLArgs[k] {
			continue
		}
		var one string
		if json.Unmarshal(raw, &one) == nil {
			if g := conv(one); g != one {
				args[k], _ = json.Marshal(g)
				changed = true
			}
			continue
		}
		var list []string
		if json.Unmarshal(raw, &list) == nil {
			c := false
			for i, v := range list {
				if g := conv(v); g != v {
					list[i], c = g, true
				}
			}
			if c {
				args[k], _ = json.Marshal(list)
				changed = true
			}
		}
	}
	if changed {
		if b, err := json.Marshal(args); err == nil {
			p.Arguments = b
		}
	}
}

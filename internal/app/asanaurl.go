package app

import "github.com/amasok/asagao/internal/domain/commitref"

// The entry points take an Asana URL where a task or a project is asked for (Issue #239):
// the CLI's arguments and flags, the MCP tools' arguments. Each turns it into the gid here,
// before anything looks it up, so that every lookup (the cache, Asana, the local-only
// tasks) sees a gid. Only a whole URL of app.asana.com is read (commitref.TaskGIDFromURL):
// anything else is returned as it is.

// TaskArg is arg, or the gid of the task when arg is an Asana task URL.
func TaskArg(arg string) string {
	if g, ok := commitref.TaskGIDFromURL(arg); ok {
		return g
	}
	return arg
}

// ProjectArg is arg, or the gid of the project when arg is an Asana project URL.
func ProjectArg(arg string) string {
	if g, ok := commitref.ProjectGIDFromURL(arg); ok {
		return g
	}
	return arg
}

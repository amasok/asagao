package commitref

import (
	"regexp"
	"strings"
)

// An Asana URL given where a task or a project is asked for (Issue #239): an agent or a
// person copies the URL from the browser. It is read only when the whole argument is one
// URL of app.asana.com over https, in the forms Asana uses, with digits for the gids: an
// argument that is anything else (a gid, a name, a URL of another host, a text holding a
// URL) is left as it is.

// MaxURLBytes is the longest argument read as an Asana URL.
const MaxURLBytes = 2048

// urlTail is what may follow the path: a "/", then a query and a fragment of printable
// ASCII (no spaces, no control characters).
const urlTail = `/?(?:[?#][\x21-\x7e]*)?$`

// taskURLFullRE is a whole task URL: taskURLRE (the old form optionally ending in "/f").
var taskURLFullRE = regexp.MustCompile(`^(?:` + taskURLRE.String() + `)(?:/f)?` + urlTail)

// projectURLFullRE is a whole project URL: the old form ".../0/<project>" (optionally
// followed by a view, e.g. "/list", "/board", or another gid and "/f") and the new
// ".../1/<workspace>/project/<project>" (optionally followed by a view: group 3, which is
// not "task", and the view's gid, ".../list/<view>"). The project is group 1 or group 2.
var projectURLFullRE = regexp.MustCompile(`^https://app\.asana\.com/(?:0/([0-9]{1,32})(?:/(?:[a-z_]{1,32}|[0-9]{1,32})(?:/f)?)?|1/[0-9]{1,32}/project/([0-9]{1,32})(?:/([a-z_]{1,32})(?:/[0-9]{1,32})?)?)` + urlTail)

// TaskGIDFromURL returns the gid of the task the Asana URL s names (surrounding spaces
// aside), or false when s is not wholly such a URL.
func TaskGIDFromURL(s string) (string, bool) {
	m := matchURL(taskURLFullRE, s)
	if m == nil {
		return "", false
	}
	if m[1] != "" {
		return m[1], true
	}
	return m[2], true
}

// ProjectGIDFromURL returns the gid of the project the Asana URL s names (surrounding
// spaces aside), or false when s is not wholly such a URL. An old-form task URL
// (".../0/<project>/<task>") names its project too.
func ProjectGIDFromURL(s string) (string, bool) {
	m := matchURL(projectURLFullRE, s)
	if m == nil || m[3] == "task" {
		return "", false
	}
	g := m[1]
	if g == "" {
		g = m[2]
	}
	if strings.Trim(g, "0") == "" { // ".../0/0/<task>": My Tasks, no project
		return "", false
	}
	return g, true
}

func matchURL(re *regexp.Regexp, s string) []string {
	if len(s) > MaxURLBytes {
		return nil
	}
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "https://app.asana.com/") {
		return nil
	}
	return re.FindStringSubmatch(s)
}

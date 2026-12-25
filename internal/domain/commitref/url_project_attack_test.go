package commitref

import (
	"strings"
	"testing"
)

// Attacks on ProjectOfURL (Issue #436): addresses that look like a task in a project and are
// none, or name their project somewhere else than in the path.
func TestAttackProjectOfURL(t *testing.T) {
	const app = "https://app.asana.com"
	long := strings.Repeat("1", 32)
	for url, want := range map[string]string{
		// the path says which project, whatever the query and the fragment say
		app + "/1/1/project/5/task/6?x=/1/1/project/999/task/1":  "5",
		app + "/1/1/project/5/task/6#/1/1/project/999/task/1":    "5",
		app + "/0/5/6?project=999":                               "5",
		app + "/1/1/project/" + long + "/task/6/":                long,
		app + "/1/1/project/5/task/6/comment/7/f?focus=true#top": "5",
		"  " + app + "/1/1/project/5/task/6\n":                   "5",

		app + "/1/1/project/0/task/6":                      "",
		app + "/0/00000/6":                                 "",
		app + "/1/1/project/1" + long + "/task/6":          "",
		app + "/0/1" + long + "/6":                         "",
		app + "/1/1/project/５/task/6":                      "",
		app + "/1/1/project/-5/task/6":                     "",
		app + "/1/1/project/5/task/6/task/7":               "",
		app + "/1/1/project/5/task/6/project/8/task/9":     "",
		app + "/1/1/project/5/project/8/task/9":            "",
		app + "/1/1/project/5%2Ftask%2F6":                  "",
		app + "/1/1/project/5/task/6/subtask/7":            "",
		app + "/1/1/project/5/list":                        "", // no task
		app + "/0/5":                                       "",
		app + "/1/1/project/5/task/":                       "",
		app + ":443/1/1/project/5/task/6":                  "",
		app + "./1/1/project/5/task/6":                     "",
		"https://user@app.asana.com/0/5/6":                 "",
		"https://app.asana.com.evil.example/0/5/6":         "",
		"https://evil.example/https://app.asana.com/0/5/6": "",
		"HTTPS://app.asana.com/0/5/6":                      "",
		"javascript:" + app + "/0/5/6":                     "",
		app + "/0/5/6 " + app + "/0/7/8":                   "",
		app + "/0/5/6?\x00":                                "",
		app + "/0/5/6?" + strings.Repeat("a", MaxURLBytes): "",
	} {
		got, ok := ProjectOfURL(url)
		if got != want || ok != (want != "") {
			t.Errorf("%.80q: %q %v, want %q", url, got, ok, want)
		}
		if _, task := TaskGIDFromURL(url); ok && !task {
			t.Errorf("%.80q: a project of what is no task URL", url)
		}
	}
}

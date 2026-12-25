package commitref

import (
	"strings"
	"testing"
)

// Issue #239: the URLs of tasks and projects copied from the browser name their gids;
// anything else is not read.
func TestGIDFromURL(t *testing.T) {
	tasks := map[string]string{
		"https://app.asana.com/0/1111/2222":                           "2222",
		"https://app.asana.com/0/0/2222/f":                            "2222",
		"https://app.asana.com/0/1111/2222?focus=true":                "2222",
		"  https://app.asana.com/0/1111/2222/  ":                      "2222",
		"https://app.asana.com/1/9999/task/2222":                      "2222",
		"https://app.asana.com/1/9999/project/1111/task/2222":         "2222",
		"https://app.asana.com/1/9999/project/1111/task/2222?focus=1": "2222",
		"https://app.asana.com/1/9999/task/2222#comment":              "2222",
		// Issue #436: a comment of the task, and the task opened in the inbox
		"https://app.asana.com/1/9999/task/2222/comment/7777":              "2222",
		"https://app.asana.com/1/9999/project/1111/task/2222/comment/7777": "2222",
		"https://app.asana.com/1/9999/inbox/3333/item/2222":                "2222",
		"https://app.asana.com/1/9999/inbox/3333/item/2222/story/7777":     "2222",
		"https://app.asana.com/1/9999/inbox/3333/item/2222/story/7777?a=1": "2222",
	}
	// Issue #436: forms that only look like those
	for _, in := range []string{
		"https://app.asana.com/1/9999/inbox/3333",
		"https://app.asana.com/1/9999/inbox/3333/item/",
		"https://app.asana.com/1/9999/inbox/3333/item/2222/story/",
		"https://app.asana.com/1/9999/inbox/3333/item/2222/story/7777/8888",
		"https://app.asana.com/1/9999/inbox/3333/item/2222/comment/7777",
		"https://app.asana.com/1/9999/inbox/3333/task/2222",
		"https://app.asana.com/1/9999/inbox/item/2222",
		"https://app.asana.com/0/9999/inbox/3333/item/2222",
		"https://app.asana.com/1/9999/task/2222/comment/",
		"https://app.asana.com/1/9999/task/2222/comment/77x",
		"https://app.asana.com/1/9999/task/2222/comment/7777/8888",
		"https://app.asana.com/1/9999/task/2222/story/7777",
	} {
		if got, ok := TaskGIDFromURL(in); ok {
			t.Errorf("TaskGIDFromURL(%q) = %q", in, got)
		}
		if got, ok := ProjectGIDFromURL(in); ok {
			t.Errorf("ProjectGIDFromURL(%q) = %q", in, got)
		}
	}
	// the inbox form is not picked up from a text (only its owner can open it)
	if refs := ParseText("see https://app.asana.com/1/9999/inbox/3333/item/2222/story/7777"); len(refs) != 0 {
		t.Errorf("ParseText reads the inbox form: %v", refs)
	}
	for in, want := range tasks {
		if got, ok := TaskGIDFromURL(in); !ok || got != want {
			t.Errorf("TaskGIDFromURL(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	projects := map[string]string{
		"https://app.asana.com/0/1111":                                       "1111",
		"https://app.asana.com/0/1111/list":                                  "1111",
		"https://app.asana.com/0/1111/board":                                 "1111",
		"https://app.asana.com/0/1111/1111":                                  "1111",
		"https://app.asana.com/0/1111/2222/f":                                "1111",
		"https://app.asana.com/1/9999/project/1111":                          "1111",
		"https://app.asana.com/1/9999/project/1111/list":                     "1111",
		"https://app.asana.com/1/9999/project/1111/board?x=1":                "1111",
		"https://app.asana.com/1/9999/project/1111/list/5555":                "1111", // the view's gid, as the browser shows it
		"https://app.asana.com/1/9999/project/1111/overview/5555?focus=true": "1111",
	}
	for in, want := range projects {
		if got, ok := ProjectGIDFromURL(in); !ok || got != want {
			t.Errorf("ProjectGIDFromURL(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	neither := []string{
		"", "2222", "ソファ", "新居",
		"http://app.asana.com/0/1111/2222",                    // not https
		"https://app.asana.com.evil.example/0/1111/2222",      // another host
		"https://evil.example/https://app.asana.com/0/1/2222", // another host
		"https://user@app.asana.com/0/1111/2222",              // userinfo
		"https://APP.asana.com/0/1111/2222",                   // as Asana never writes it
		"https://app.asana.com:8443/0/1111/2222",              // a port
		"https://app.asana.com/0/1111/2222x",                  // runs on
		"https://app.asana.com/0/1111/2222/f/x",               // more path
		"https://app.asana.com/0/1111/2222 and more",          // a text holding a URL
		"see https://app.asana.com/0/1111/2222",               // a text holding a URL
		"https://app.asana.com/0/1111/2222?a=\x1b[31m",        // control characters
		"https://app.asana.com/0/1111/2222?a=" + "‮",          // non-ASCII (a bidi control)
		"https://app.asana.com/0/" + strings.Repeat("1", 33) + "/2222",
		"https://app.asana.com/1/9999/project/1111/task/",
		"https://app.asana.com/1/9999/portfolio/1111",
		"https://app.asana.com/0/1111/2222?" + strings.Repeat("a", MaxURLBytes),
		"https://github.com/o/r/pull/1",
	}
	for _, in := range neither {
		if got, ok := TaskGIDFromURL(in); ok {
			t.Errorf("TaskGIDFromURL(%q) = %q", in, got)
		}
		if got, ok := ProjectGIDFromURL(in); ok {
			t.Errorf("ProjectGIDFromURL(%q) = %q", in, got)
		}
	}
	// My Tasks' task URL names no project
	for _, in := range []string{"https://app.asana.com/0/0/2222", "https://app.asana.com/0/0/2222/f", "https://app.asana.com/0/0"} {
		if got, ok := ProjectGIDFromURL(in); ok {
			t.Errorf("ProjectGIDFromURL(%q) = %q", in, got)
		}
	}
	if got, ok := ProjectGIDFromURL("https://app.asana.com/1/9999/project/1111/list/5555/6666"); ok {
		t.Errorf("more path after the view: %q", got)
	}
	// a task URL of the new form is not a project's
	if got, ok := ProjectGIDFromURL("https://app.asana.com/1/9999/project/1111/task/2222"); ok {
		t.Errorf("a new-form task URL as a project: %q", got)
	}
}

// ProjectOfURL reads the project a task was opened in, off the URLs TaskGIDFromURL reads
// and no other.
func TestProjectOfURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://app.asana.com/0/1111/2222":                                     "1111",
		"https://app.asana.com/0/1111/2222/f":                                   "1111",
		"https://app.asana.com/0/1111/2222/comment/3333":                        "1111",
		"https://app.asana.com/1/9999/project/1111/task/2222":                   "1111",
		"https://app.asana.com/1/9999/project/1111/task/2222/":                  "1111",
		"https://app.asana.com/1/9999/project/1111/task/2222?focus=true#x":      "1111",
		"https://app.asana.com/1/9999/project/1111/task/2222/comment/3333":      "1111",
		" https://app.asana.com/1/9999/project/1111/task/2222/f\n":              "1111",
		"https://app.asana.com/0/0/2222":                                        "", // My Tasks
		"https://app.asana.com/0/000/2222/f":                                    "",
		"https://app.asana.com/1/9999/project/0/task/2222":                      "",
		"https://app.asana.com/1/9999/task/2222":                                "",
		"https://app.asana.com/1/9999/inbox/1111/item/2222":                     "",
		"https://app.asana.com/1/9999/inbox/1111/item/2222/story/3333":          "",
		"https://app.asana.com/0/1111":                                          "", // a project's own URL is no task's
		"https://app.asana.com/0/1111/list":                                     "",
		"https://app.asana.com/1/9999/project/1111":                             "",
		"https://app.asana.com/1/9999/project/1111/list/5555":                   "",
		"https://app.asana.com/1/9999/project/1111/task/":                       "",
		"https://app.asana.com/1/9999/project/1111/task/2222/x":                 "",
		"https://app.asana.com/1/9999/project/1111x/task/2222":                  "",
		"https://app.asana.com/1/9999/project/desk:00000000000000a1/task/2":     "",
		"https://app.asana.com.evil.example/1/9999/project/1111/task/2222":      "",
		"https://evil.example/https://app.asana.com/0/1111/2222":                "",
		"http://app.asana.com/0/1111/2222":                                      "",
		"see https://app.asana.com/0/1111/2222":                                 "",
		"https://app.asana.com/0/1111/2222?a=\x1b[31m":                          "",
		"https://app.asana.com/0/" + strings.Repeat("1", 33) + "/2222":          "",
		"https://app.asana.com/0/1111/2222?" + strings.Repeat("a", MaxURLBytes): "",
		"": "",
	} {
		got, ok := ProjectOfURL(in)
		if got != want || ok != (want != "") {
			t.Errorf("ProjectOfURL(%q) = %q, %v; want %q", in, got, ok, want)
		}
		if _, task := TaskGIDFromURL(in); ok && !task {
			t.Errorf("ProjectOfURL(%q) reads what TaskGIDFromURL does not", in)
		}
	}
}

package chromehost

import (
	"encoding/json"
	"strings"
	"testing"
)

// Attacks on the versions of the messages and on the argument "of" of page (Issue #436).

func TestAttackVersions(t *testing.T) {
	ask := func(v string) []string {
		return serve(t, sampleStore().options(), frame(`{`+v+`"id":7,"lang":"ja","cmd":"poll"}`))
	}
	for v, code := range map[string]string{
		`"v":0,`: "protocol", `"v":4,`: "protocol", `"v":10,`: "protocol", `"v":12,`: "protocol",
		`"v":9223372036854775808,`: "protocol", `"v":` + strings.Repeat("9", 1000) + `,`: "protocol",
		// (what is no whole number is no version at all)
		`"v":-1,`: "bad_request", `"v":2.0,`: "bad_request", `"v":1.5,`: "bad_request", `"v":1e0,`: "bad_request",
		`"v":"2",`: "bad_request", `"v":null,`: "bad_request", `"v":true,`: "bad_request", `"v":[2],`: "bad_request",
		``: "bad_request", `"V":2,`: "bad_request",
	} {
		got := ask(v)
		want := unread(7, code)
		if code == "protocol" {
			want = strings.Replace(want, `"}}`, `","supported":3}}`, 1)
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%.40s: %s, want %s", v, got, want)
		}
	}
	// a message refused for something else is answered in the version it asked in
	for in, want := range map[string]string{
		`{"v":1,"id":7,"lang":"fr","cmd":"poll"}`:       fails(7, "bad_request"),
		`{"v":1,"id":7,"lang":"ja","cmd":"poll","x":1}`: fails(7, "bad_request"),
		`{"v":2,"id":7,"lang":"fr","cmd":"poll"}`:       fails2(7, "bad_request"),
		`{"v":1,"id":-1,"lang":"ja","cmd":"poll"}`:      fails(0, "bad_request"),
	} {
		if got := serve(t, sampleStore().options(), frame(in)); len(got) != 1 || got[0] != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestAttackPageOf(t *testing.T) {
	task := "https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask
	u, _ := json.Marshal(task)
	ask := func(v, cmd, args string) []string {
		return serve(t, sampleStore().options(), frame(`{"v":`+v+`,"id":7,"lang":"ja","cmd":"`+cmd+`","args":`+args+`}`))
	}
	for _, of := range []string{`1`, `true`, `{}`, `[]`, `""`, `"task"`, `"side"`, `"none"`, `"project "`, `"project\u0000"`,
		`"` + strings.Repeat("p", 1000) + `"`} {
		for v, want := range map[string]string{"1": fails(7, "bad_request"), "2": fails2(7, "bad_request"), "3": unread(7, "bad_request")} {
			if got := ask(v, "page", `{"url":`+string(u)+`,"of":`+of+`}`); len(got) != 1 || got[0] != want {
				t.Errorf("of %.30s, version %s: %.200s", of, v, got)
			}
		}
	}
	// of came with version 2: version 1 may not ask with it
	if got := ask("1", "page", `{"url":`+string(u)+`,"of":"project"}`); len(got) != 1 || got[0] != fails(7, "bad_request") {
		t.Errorf("of on version 1: %.200s", got)
	}
	// another command does not take of
	if got := ask("2", "local", `{"of":"project"}`); len(got) != 1 || got[0] != fails2(7, "bad_request") {
		t.Errorf("local: %.200s", got)
	}
	// version 1 is answered for a task URL as before: the task
	got := ask("1", "page", `{"url":`+string(u)+`}`)
	if len(got) != 1 || !strings.HasPrefix(got[0], `{"v":1,"id":7,"ok":true,"data":{"kind":"task","task":{"gid":"`+sampleTask+`"`) {
		t.Errorf("version 1: %.200s", got)
	}
	// no project in the address: nothing of a project, and nothing of the task either
	for _, url := range []string{
		"https://app.asana.com/0/0/" + sampleTask,
		"https://app.asana.com/1/1/project/000/task/" + sampleTask,
		"https://app.asana.com/1/1/project/" + sampleProject + "/task/" + sampleTask + "/task/" + sampleTask,
		"https://app.asana.com/1/1/project/０/list",
		"javascript:alert(1)",
		"https://app.asana.com/1/1/project/" + sampleProject + "?" + strings.Repeat("a", 4096),
	} {
		b, _ := json.Marshal(url)
		want := `{"v":2,"id":7,"ok":true,"data":{"kind":"none"}}`
		if got := ask("2", "page", `{"url":`+string(b)+`,"of":"project"}`); len(got) != 1 || got[0] != want {
			t.Errorf("%.80s: %.200s", url, got)
		}
	}
}

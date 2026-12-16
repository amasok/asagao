package mcpserver

import (
	"os"
	"testing"
)

// save_view with a name with an invisible format character (Unicode Cf) is an error and
// writes nothing; delete_view and list_tasks with view by a look-alike name find nothing
// (#276).
func TestSaveViewNameCfAttack(t *testing.T) {
	s, path := viewsServer(t)
	cs := connectEn(t, s)
	names := map[string]string{
		"zwsp": "a" + string(rune(0x200b)) + "b",
		"zwj":  "ab" + string(rune(0x200d)),
		"bom":  string(rune(0xfeff)) + "ab",
		"shy":  "a" + string(rune(0x00ad)) + "b",
		"rlo":  "a" + string(rune(0x202e)) + "b",
	}
	for label, n := range names {
		for _, overwrite := range []bool{false, true} {
			args := map[string]any{"project": "新居", "name": n}
			if overwrite {
				args["overwrite"] = true
			}
			if res := call(t, cs, "save_view", args, nil); !res.IsError {
				t.Errorf("%s overwrite=%v: saved", label, overwrite)
			}
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused view wrote the file: %v", err)
	}
	mustCall(t, cs, "save_view", map[string]any{"project": "新居", "name": "ab"}, nil)
	for label, n := range names {
		if res := call(t, cs, "delete_view", map[string]any{"project": "新居", "name": n}, nil); !res.IsError {
			t.Errorf("%s: delete_view removed with a look-alike name", label)
		}
		if res := call(t, cs, "list_tasks", map[string]any{"project": "新居", "view": n}, nil); !res.IsError {
			t.Errorf("%s: list_tasks picked a view", label)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		t.Fatalf("the view is gone: %v", err)
	}
}

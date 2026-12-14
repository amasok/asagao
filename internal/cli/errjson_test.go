package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/config"
)

// runSplit runs the command line through run's path (runApp) with private folders, and
// returns the standard output, the error output and the exit code.
func runSplit(t *testing.T, w Wiring, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = runApp(&app{wiring: w, baseURL: unreachableAsana(t)}, args, &out, &errOut)
	return out.String(), errOut.String(), code
}

func errorEnv(t *testing.T, lang string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("ASAGAO_LANG", lang)
}

// lastJSONLine decodes the last line of stderr as the error's JSON, checking it is one line.
func lastJSONLine(t *testing.T, stderr string) errorJSON {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	last := lines[len(lines)-1]
	var got errorJSON
	dec := json.NewDecoder(strings.NewReader(last))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("last line of stderr is not the error's JSON: %v\n%q", err, stderr)
	}
	if got.Error == "" {
		t.Fatalf("no error in %q", last)
	}
	return got
}

// With --json an error is one line of JSON, the last of stderr, the standard output is
// empty and the exit code 1 (#216, design 4).
func TestJSONErrors(t *testing.T) {
	for _, c := range []struct {
		name      string
		lang      string
		args      []string
		wantError string // the whole error
		wantHint  string
	}{
		{"unknown subcommand", "en", []string{"task", "lst", "--json"},
			`unknown command "lst" for "asagao task"` + "\n\nDid you mean this?\n\task\n\tlist",
			"Run 'asagao task --help' for usage."},
		{"unknown subcommand in Japanese", "ja", []string{"--json", "task", "lst"},
			`unknown command "lst" for "asagao task"` + "\n\nDid you mean this?\n\task\n\tlist",
			"使い方は asagao task --help で確かめられます。"},
		{"unknown command of the root", "en", []string{"frobnicate", "--json"},
			`unknown command "frobnicate" for "asagao"`,
			"Run 'asagao --help' for usage."},
		{"unknown command of the root, like another", "en", []string{"projct", "--json"},
			`unknown command "projct" for "asagao"` + "\n\nDid you mean this?\n\tproject",
			"Run 'asagao --help' for usage."},
		{"wrong flag", "en", []string{"task", "list", "--jsn", "--json"},
			"unknown flag: --jsn",
			"Run 'asagao task list --help' for usage."},
		{"wrong flag with --json=true", "en", []string{"task", "list", "--json=true", "--jsn"},
			"unknown flag: --jsn",
			"Run 'asagao task list --help' for usage."},
		{"wrong count of arguments: no hint", "en", []string{"task", "list", "extra", "--json"},
			`asagao task list takes no arguments (got "extra"; see asagao task list --help)`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			errorEnv(t, c.lang)
			stdout, stderr, code := runSplit(t, testWiring(), c.args...)
			if code != 1 || stdout != "" {
				t.Fatalf("code %d, stdout %q", code, stdout)
			}
			got := lastJSONLine(t, stderr)
			if got.Error != c.wantError || got.Hint != c.wantHint {
				t.Errorf("got %+v\nwant error %q, hint %q", got, c.wantError, c.wantHint)
			}
		})
	}
}

// Without --json (or with --json=false) the error is the text it was, without the hint
// a wrong flag has in the JSON.
func TestTextErrorsUnchanged(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"task", "list", "--jsn"}, "error: unknown flag: --jsn\n"},
		{[]string{"task", "list", "--jsn", "--json=false"}, "error: unknown flag: --jsn\n"},
		{[]string{"task", "list", "--json", "--json=0", "--jsn"}, "error: unknown flag: --jsn\n"},
		// The root's unknown command is like a group's (#230): the names like it, the help.
		{[]string{"frobnicate"}, "error: unknown command \"frobnicate\" for \"asagao\"\n\nRun 'asagao --help' for usage.\n"},
		{[]string{"projct"}, "error: unknown command \"projct\" for \"asagao\"\n\nDid you mean this?\n\tproject\n\nRun 'asagao --help' for usage.\n"},
		{[]string{"serach", "foo"}, "error: unknown command \"serach\" for \"asagao\"\n\nDid you mean this?\n\tsearch\n\nRun 'asagao --help' for usage.\n"},
		{[]string{"task", "lst"}, "error: unknown command \"lst\" for \"asagao task\"\n\nDid you mean this?\n\task\n\tlist\n\nRun 'asagao task --help' for usage.\n"},
		{[]string{"task", "lst", "--", "--json"}, "error: unknown command \"lst\" for \"asagao task\"\n\nDid you mean this?\n\task\n\tlist\n\nRun 'asagao task --help' for usage.\n"},
	} {
		errorEnv(t, "en")
		stdout, stderr, code := runSplit(t, testWiring(), c.args...)
		if code != 1 || stdout != "" || stderr != c.want {
			t.Errorf("%v: code %d, stdout %q, stderr\n%q\nwant\n%q", c.args, code, stdout, stderr, c.want)
		}
	}
}

// An error that needs --yes gives what would happen as the error and how to go ahead as the
// hint; a note written before it stays above, the JSON is the last line.
func TestJSONErrorNeedsYes(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			errorEnv(t, lang)
			if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			st := createStoreAt(t, filepath.Join(config.DataDir(), "store.db"))
			if _, err := createTaskGID(context.Background(), localFor(st), createOpts{name: "牛乳を買う"}, time.Now()); err != nil {
				t.Fatal(err)
			}
			_ = st.Close()
			w := testWiring()
			w.MigrateLegacyDirs = func() error { return errors.New("could not move the old folder") }

			// The text is the one sentence it was.
			_, text, code := runSplit(t, w, "reset")
			wantText := map[string]string{
				"en": "See them now with `asagao outbox list`. Run it with --yes to go ahead\n",
				"ja": "今の内容は `asagao outbox list` で見られます。よろしければ --yes を付けて実行してください\n",
			}[lang]
			if code != 1 || !strings.HasSuffix(text, wantText) {
				t.Fatalf("text: code %d\n%s", code, text)
			}

			stdout, stderr, code := runSplit(t, w, "reset", "--json")
			if code != 1 || stdout != "" {
				t.Fatalf("code %d, stdout %q", code, stdout)
			}
			if !strings.HasPrefix(stderr, "Note: could not move the old folder\n") {
				t.Errorf("the note should come first:\n%s", stderr)
			}
			got := lastJSONLine(t, stderr)
			want := map[string]errorJSON{
				"en": {Error: "See them now with `asagao outbox list`", Hint: "Run it with --yes to go ahead"},
				"ja": {Error: "今の内容は `asagao outbox list` で見られます", Hint: "よろしければ --yes を付けて実行してください"},
			}[lang]
			if !strings.HasSuffix(got.Error, want.Error) || strings.Contains(got.Error, "--yes") || got.Hint != want.Hint {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// The --yes errors read as before when joined, and apart in the JSON.
func TestYesErrorsSplit(t *testing.T) {
	for _, c := range []struct {
		err        error
		text, what string
	}{
		{yesError(tDeleteAsk, hDeleteAsk, `task "x"`),
			`this deletes task "x"; run it with --yes to go ahead (--dry-run shows the changes that would be queued)`,
			`this deletes task "x"`},
		{yesErrorN(tTagAsk, 1, hYesFirst, "t", 1),
			`this deletes the tag "t" (it comes off 1 task in this cache), and Asana cannot undo it either; run it with --yes to go ahead (--dry-run shows it first)`,
			`this deletes the tag "t" (it comes off 1 task in this cache), and Asana cannot undo it either`},
		{yesErrorN(tTagAsk, 2, hYesFirst, "t", 2),
			`this deletes the tag "t" (it comes off 2 tasks in this cache), and Asana cannot undo it either; run it with --yes to go ahead (--dry-run shows it first)`,
			`this deletes the tag "t" (it comes off 2 tasks in this cache), and Asana cannot undo it either`},
	} {
		var h *hintError
		if !errors.As(c.err, &h) {
			t.Fatalf("%v is not a hintError", c.err)
		}
		if got := h.Localize(1); got != c.text {
			t.Errorf("text %q, want %q", got, c.text)
		}
		if got := h.what(1); got != c.what {
			t.Errorf("what %q, want %q", got, c.what)
		}
	}
	ja := yesError(tDeleteAsk, hDeleteAsk, "タスク「x」")
	if got, want := ja.(*hintError).Localize(0), "タスク「x」を削除します。よろしければ --yes を付けて実行してください（--dry-run で、積まれる変更を確かめられます）"; got != want {
		t.Errorf("ja: %q, want %q", got, want)
	}
}

// Terminal control characters in an error (a name from Asana) are escaped in the JSON, which
// decodes back to the same text.
func TestErrorJSONEscapesControls(t *testing.T) {
	msg := "task \"\x1b]0;evil\x07‮\x7f\u0085\" not found\nnext"
	var b bytes.Buffer
	writeErrorJSON(&b, msg, "hint\x1b[2J")
	line := b.String()
	if strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") {
		t.Fatalf("not one line: %q", line)
	}
	for _, r := range []string{"\x1b", "\x07", "‮", "\x7f", "\u0085"} {
		if strings.Contains(line, r) {
			t.Errorf("raw %q in %q", r, line)
		}
	}
	var got errorJSON
	if err := json.Unmarshal(b.Bytes(), &got); err != nil || got.Error != msg || got.Hint != "hint\x1b[2J" {
		t.Errorf("decoded %+v (%v)", got, err)
	}
}

func TestJSONInArgs(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"task", "--json"}, true},
		{[]string{"--json=true"}, true},
		{[]string{"--json=1"}, true},
		{[]string{"--json=false"}, false},
		{[]string{"--json=yes"}, false},
		{[]string{"--json", "--json=false"}, false},
		{[]string{"--json=false", "--json"}, true},
		{[]string{"--", "--json"}, false},
		{[]string{"--jsonx"}, false},
	} {
		if got := jsonInArgs(c.args); got != c.want {
			t.Errorf("%v: %v", c.args, got)
		}
	}
}

// A --json that is the value of another flag is not --json: the flags were parsed, and the
// error is the text.
func TestJSONAsAFlagValueIsNotJSON(t *testing.T) {
	errorEnv(t, "en")
	stdout, stderr, code := runSplit(t, testWiring(), "task", "list", "--project", "--json")
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "error: ") || strings.Contains(stderr, `{"error"`) {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// A task that is not there: the error alone, with no hint.
func TestJSONErrorNotFound(t *testing.T) {
	errorEnv(t, "en")
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = createStoreAt(t, filepath.Join(config.DataDir(), "store.db")).Close()
	_, text, _ := runSplit(t, testWiring(), "task", "rm", "999")
	stdout, stderr, code := runSplit(t, testWiring(), "task", "rm", "999", "--json")
	if code != 1 || stdout != "" {
		t.Fatalf("code %d, stdout %q", code, stdout)
	}
	got := lastJSONLine(t, stderr)
	if got.Hint != "" || !strings.Contains(got.Error, "999") || "error: "+got.Error+"\n" != text {
		t.Errorf("got %+v, text %q", got, text)
	}
}

// task rm that needs --yes, through run: the error and the hint apart.
func TestJSONErrorTaskRmNeedsYes(t *testing.T) {
	errorEnv(t, "en")
	if err := os.MkdirAll(config.DataDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	st := createStoreAt(t, filepath.Join(config.DataDir(), "store.db"))
	gid, err := createTaskGID(context.Background(), localFor(st), createOpts{name: "buy milk"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	stdout, stderr, code := runSplit(t, testWiring(), "task", "rm", gid, "--json")
	if code != 1 || stdout != "" {
		t.Fatalf("code %d, stdout %q", code, stdout)
	}
	got := lastJSONLine(t, stderr)
	if !strings.HasPrefix(got.Error, "this deletes ") || strings.Contains(got.Error, "--yes") ||
		got.Hint != hDeleteAsk.In(1) && got.Hint != hDeleteDeskAsk.In(1) {
		t.Errorf("got %+v", got)
	}
}

// An error after the result's JSON (errBeforeChanged): the standard output keeps the one
// JSON of the result, the error's JSON is the last line of stderr.
func TestJSONErrorAfterResult(t *testing.T) {
	confirmCLIEnv(t)
	a := &cliFieldAsana{priority: "o2", pr: "A"}
	url := cliFieldServer(t, a)
	out, _, err := runLazyCLI(t, url, "task", "field", "t1", "優先度", "高", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	m := tokenRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no token: %s", out)
	}
	t.Setenv(auth.EnvToken, "test-pat")
	a.mu.Lock()
	a.priority = "" // changed in Asana after the dry run
	a.mu.Unlock()
	var stdout, stderr bytes.Buffer
	code := runApp(&app{wiring: testWiring(), baseURL: url}, []string{"task", "field", "t1", "優先度", "高", "--confirm", m[1], "--json"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("code %d\n%s\n%s", code, stdout.String(), stderr.String())
	}
	dec := json.NewDecoder(&stdout)
	var result map[string]any
	if err := dec.Decode(&result); err != nil {
		t.Fatalf("stdout: %v", err)
	}
	if dec.More() {
		t.Errorf("more than one JSON on stdout")
	}
	got := lastJSONLine(t, stderr.String())
	if got.Error != errBeforeChanged.Error() || got.Hint != "" {
		t.Errorf("got %+v", got)
	}
}

package outbox

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

const commentMark = "abcdefghijklmnopqrstuv"

// A comment is sent as written, its signature a line of it and its marker last.
func TestGitHubCommentBody(t *testing.T) {
	marker := GitHubMarker(commentMark)
	for in, want := range map[string]string{
		"直しました":                    "直しました\n\n" + marker,
		"a\r\nb\rc\n\n":            "a\nb\nc\n\n" + marker,
		"\n\n    code\n\tb":        "    code\n\tb\n\n" + marker,
		"a <!-- asagao:send:x -->": "",
	} {
		got, err := GitHubCommentBody(in, "", commentMark)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if want != "" && got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
		if strings.Count(got, "asagao:send") != 1 || !HasGitHubMarker(got, commentMark) {
			t.Errorf("%q: markers of %q", in, got)
		}
	}
	signed, err := GitHubCommentBody("a", "— by x", commentMark)
	if err != nil || signed != "a\n\n— by x\n\n"+marker {
		t.Fatalf("signed %q, %v", signed, err)
	}
	// Changed by a person: its signature stays one line, its marker is put back.
	edited, err := GitHubCommentEdited(strings.Replace(GitHubEditableBody(signed, commentMark), "a", "b", 1), commentMark)
	if err != nil || edited != "b\n\n— by x\n\n"+marker {
		t.Errorf("edited %q, %v", edited, err)
	}
}

func TestGitHubCommentRefused(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want error
	}{
		"empty":          {"", ErrGitHubCommentEmpty},
		"spaces":         {" \n\t\n ", ErrGitHubCommentEmpty},
		"an escape":      {"a\x1b[31m", ErrGitHubCommentControl},
		"a bidi mark":    {"a\u202eb", ErrGitHubCommentControl},
		"a line sep":     {"a\u2028b", ErrGitHubCommentControl},
		"not UTF-8":      {"a\xff", ErrGitHubCommentControl},
		"60,001 letters": {strings.Repeat("あ", MaxGitHubNotes+1), ErrGitHubCommentLong},
	} {
		if _, err := GitHubCommentBody(c.in, "", commentMark); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	body, err := GitHubCommentBody(strings.Repeat("あ", MaxGitHubNotes), "", commentMark)
	if err != nil || utf8.RuneCountInString(body) > MaxGitHubBody {
		t.Errorf("60,000 letters: %v", err)
	}
	if _, err := GitHubCommentEdited(strings.Repeat("a", MaxGitHubBody), commentMark); !errors.Is(err, ErrGitHubBody) {
		t.Errorf("65,536 letters and a marker: %v", err)
	}
}

// What is shown of a comment's payload has no marker, nor what only the push uses; the
// payload itself is as it was.
func TestGitHubCommentShown(t *testing.T) {
	p := stored(t, storedPayloads[KindGitHubAddComment][0])
	got := GitHubCommentShown(KindGitHubAddComment, p)
	if got["body"] != "直しました" || got["repo"] != "acme/web" {
		t.Errorf("shown %v", got)
	}
	for _, k := range []string{"marker", "server_at", "cursor", "seen"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s is shown", k)
		}
	}
	if p["marker"] != commentMark {
		t.Error("the payload was changed")
	}
}

// The push sends only an entry of its form: on an item GitHub has, its marker its own.
func TestGitHubCommentChecked(t *testing.T) {
	entry := func(change func(op *Op)) Op {
		op := Op{ID: 1, Kind: KindGitHubAddComment, TaskGID: "gh:PVTI_1", Place: PlaceGitHub, State: StatePending,
			Payload: stored(t, storedPayloads[KindGitHubAddComment][0])}
		change(&op)
		return op
	}
	if err := CheckGitHubOnly(entry(func(*Op) {})); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(op *Op){
		"an item being made": func(op *Op) { op.TaskGID = "gh:new:" + commentMark },
		"an Asana task":      func(op *Op) { op.TaskGID = "12" },
		"no issue":           func(op *Op) { op.Payload["content"] = "" },
		"no number":          func(op *Op) { op.Payload["number"] = 0.0 },
		"a bad repo":         func(op *Op) { op.Payload["repo"] = "acme" },
		"no marker":          func(op *Op) { op.Payload["body"] = "a" },
		"another marker":     func(op *Op) { op.Payload["marker"] = strings.Repeat("b", 22) },
		"nothing but it":     func(op *Op) { op.Payload["body"] = GitHubMarker(commentMark) },
		"a control":          func(op *Op) { op.Payload["body"] = "a\x1b\n\n" + GitHubMarker(commentMark) },
	} {
		if err := CheckGitHubOnly(entry(change)); err == nil {
			t.Errorf("%s is let through", name)
		}
	}
}

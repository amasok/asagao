package outbox_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/domain/outbox"
)

const attackMark = "abcdefghijklmnopqrstuv"

func TestGitHubCommentAttackText(t *testing.T) {
	for _, r := range []rune{0, 0x1b, 0x07, 0x08, 0x7f, 0x85, 0x9b, 0x061c, 0x200e, 0x200f, 0x202a, 0x202e, 0x2066, 0x2069, 0x2028, 0x2029, 0xe0041} {
		in := "a" + string(r) + "b"
		if _, err := outbox.GitHubCommentBody(in, "", attackMark); !errors.Is(err, outbox.ErrGitHubCommentControl) {
			t.Errorf("%U: %v", r, err)
		}
		if _, err := outbox.GitHubCommentEdited(in, attackMark); !errors.Is(err, outbox.ErrGitHubCommentControl) {
			t.Errorf("%U edited: %v", r, err)
		}
	}
	// what people do write: tabs, line breaks of any kind, joined emoji
	body, err := outbox.GitHubCommentBody("a\tb\r\nc\rd 👨‍💻 ❤️", "", attackMark)
	if err != nil || !strings.HasPrefix(body, "a\tb\nc\nd 👨‍💻 ❤️\n\n") {
		t.Errorf("%q %v", body, err)
	}
	for _, in := range []string{"", " ", "\n\n\t", "　"} {
		if _, err := outbox.GitHubCommentBody(in, "sig", attackMark); !errors.Is(err, outbox.ErrGitHubCommentEmpty) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

// A marker written in the text, however it is written, is not one in what is sent nor in
// what is shown; the body ends with asagao's alone.
func TestGitHubCommentAttackFakeMarker(t *testing.T) {
	fake := outbox.GitHubMarker("zzzzzzzzzzzzzzzzzzzzzz")
	for _, in := range []string{
		"x " + fake, "x " + strings.ToUpper(fake), "x " + outbox.GitHubMarker(attackMark),
		"x <!-- asagao:<!-- asagao:send:send:q -->", "x <!-- asa<!-- asagao:send:gao:send:q -->",
		"x " + fake + "\n\n" + fake,
	} {
		body, err := outbox.GitHubCommentBody(in, "", attackMark)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.ToLower(body), "<!-- asagao:send:"); n != 1 || !outbox.HasGitHubMarker(body, attackMark) {
			t.Errorf("%q: %q", in, body)
		}
		shown := outbox.GitHubCommentShown(outbox.KindGitHubAddComment, map[string]any{"body": body, "marker": attackMark})
		if s := shown["body"].(string); strings.Contains(strings.ToLower(s), "<!-- asagao:send:") {
			t.Errorf("%q shown: %q", in, s)
		}
		if _, ok := shown["marker"]; ok {
			t.Error("the marker's field is shown")
		}
	}
}

// The bounds, in characters: 60,000 of the writer's, 65,536 of the whole.
func TestGitHubCommentAttackBounds(t *testing.T) {
	sig := strings.Repeat("s", 100)
	for _, unit := range []string{"a", "長", "𠮷"} {
		if _, err := outbox.GitHubCommentBody(strings.Repeat(unit, outbox.MaxGitHubNotes), sig, attackMark); err != nil {
			t.Errorf("%s at the bound: %v", unit, err)
		}
		if _, err := outbox.GitHubCommentBody(strings.Repeat(unit, outbox.MaxGitHubNotes+1), sig, attackMark); !errors.Is(err, outbox.ErrGitHubCommentLong) {
			t.Errorf("%s over it: %v", unit, err)
		}
	}
	room := outbox.MaxGitHubBody - utf8.RuneCountInString("\n\n"+outbox.GitHubMarker(attackMark))
	body, err := outbox.GitHubCommentEdited(strings.Repeat("長", room), attackMark)
	if err != nil || utf8.RuneCountInString(body) != outbox.MaxGitHubBody {
		t.Errorf("edited at the bound: %v", err)
	}
	if _, err := outbox.GitHubCommentEdited(strings.Repeat("長", room+1), attackMark); !errors.Is(err, outbox.ErrGitHubBody) {
		t.Errorf("edited over it: %v", err)
	}
}

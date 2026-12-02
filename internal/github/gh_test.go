package github

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func fakeGH(t *testing.T, r runner) *[]string {
	t.Helper()
	var calls []string
	old := runGH
	runGH = func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if _, ok := ctx.Deadline(); !ok {
			t.Error("gh is run without a time limit")
		}
		return r(ctx, name, args...)
	}
	t.Cleanup(func() { runGH = old })
	return &calls
}

func TestGHToken(t *testing.T) {
	calls := fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
		return []byte("gho_abc123\n"), nil, nil
	})
	tok, err := GHToken(context.Background())
	if err != nil || tok != "gho_abc123" {
		t.Fatalf("GHToken = %q, %v", tok, err)
	}
	if len(*calls) != 1 || (*calls)[0] != "gh auth token --hostname github.com" {
		t.Errorf("ran %v", *calls)
	}
}

// gh missing, failing, or printing something that is not one token. Its output is never
// in the error; its error output is cut and made terminal-safe.
func TestGHTokenFailures(t *testing.T) {
	for _, tc := range []struct {
		name          string
		out, errOut   string
		err           error
		want          error
		wantInMessage string
	}{
		{name: "not installed", err: exec.ErrNotFound, want: ErrGHNotFound},
		{name: "empty", out: "\n", want: ErrGHOutput},
		{name: "two words", out: "gho_a gho_b\n", want: ErrGHOutput},
		{name: "two lines", out: "gho_a\ngho_b\n", want: ErrGHOutput},
		{name: "too long", err: errOutputTooLong, want: ErrGHOutput},
		{name: "control characters", out: "gho_\x1b[2Ja", want: ErrGHOutput},
		{name: "not logged in", errOut: "no oauth token found for github.com\x1b]0;evil\x07\n", err: errors.New("exit status 1"), wantInMessage: "no oauth token found for github.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
				return []byte(tc.out), []byte(tc.errOut), tc.err
			})
			tok, err := GHToken(context.Background())
			if tok != "" || err == nil {
				t.Fatalf("GHToken = %q, %v", tok, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if strings.TrimSpace(tc.out) != "" && strings.Contains(err.Error(), strings.TrimSpace(tc.out)) {
				t.Errorf("gh's output is in the error: %v", err)
			}
			if tc.wantInMessage != "" {
				var ge *GHError
				if !errors.As(err, &ge) || !strings.Contains(ge.Message, tc.wantInMessage) || strings.ContainsAny(ge.Message, "\x1b\x07\n") {
					t.Errorf("err = %#v", err)
				}
			}
		})
	}
}

// A long error output is cut to 200 characters.
func TestGHTokenLongError(t *testing.T) {
	fakeGH(t, func(context.Context, string, ...string) ([]byte, []byte, error) {
		return nil, []byte(strings.Repeat("e", 3000)), errors.New("exit status 1")
	})
	_, err := GHToken(context.Background())
	var ge *GHError
	if !errors.As(err, &ge) || len([]rune(ge.Message)) != 200 {
		t.Fatalf("err = %v", err)
	}
}

// The writer of gh's output: stdout past its cap fails, stderr past it is cut.
func TestCapped(t *testing.T) {
	strict := &capped{max: 4, strict: true}
	if _, err := strict.Write([]byte("abcde")); !errors.Is(err, errOutputTooLong) || !strict.over {
		t.Errorf("strict: %v", err)
	}
	loose := &capped{max: 4}
	if n, err := loose.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := loose.Write([]byte("defg")); n != 4 || err != nil || loose.buf.String() != "abcd" {
		t.Errorf("loose: %d %v %q", n, err, loose.buf.String())
	}
}

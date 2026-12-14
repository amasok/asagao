package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/auth"
	"github.com/amasok/asagao/internal/i18n"
)

func TestFormatDayAttack(t *testing.T) {
	y := time.Now().Year()
	if got := formatDay(i18n.Ja, ""); got != "" {
		t.Errorf("empty: %q", got)
	}
	if got := formatDay(i18n.Ja, "2026-13-99"); got != "2026-13-99" {
		t.Errorf("broken: %q", got)
	}
	if got := formatDay(i18n.En, "nonsense"); got != "nonsense" {
		t.Errorf("garbage: %q", got)
	}
	other := y + 3
	got := formatDay(i18n.En, time.Date(other, 2, 3, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
	if !strings.Contains(got, "02/03") || !strings.Contains(got, "Tue") && !strings.Contains(got, "Wed") && !strings.Contains(got, "Thu") && !strings.Contains(got, "Fri") && !strings.Contains(got, "Sat") && !strings.Contains(got, "Sun") && !strings.Contains(got, "Mon") || !strings.Contains(got, fmt.Sprint(other)) {
		t.Errorf("other year lacks the year: %q", got)
	}
	same := formatDay(i18n.En, time.Date(y, 2, 3, 0, 0, 0, 0, time.UTC).Format(time.DateOnly))
	if strings.Contains(same, fmt.Sprint(y)) {
		t.Errorf("same year shows the year: %q", same)
	}
	if formatDay(i18n.Ja, "2031-01-02") == "2031-01-02" {
		t.Error("start date not formatted")
	}
}

// #230: an unknown root command in --json gives error and hint on one line; Japanese keeps
// cobra's words with the hint in Japanese; a name with no neighbour has no suggestion.
func TestRootTypoAttack(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		errorEnv(t, lang)
		stdout, stderr, code := runSplit(t, testWiring(), "projct", "--json")
		if code != 1 || stdout != "" {
			t.Fatalf("%s: code %d stdout %q", lang, code, stdout)
		}
		got := lastJSONLine(t, stderr)
		if !strings.Contains(got.Error, "Did you mean this?\n\tproject") || got.Hint == "" || strings.Contains(got.Error, "Run 'asagao") {
			t.Errorf("%s: %+v", lang, got)
		}
		if lang == "ja" && !i18n.HasJapanese(got.Hint) {
			t.Errorf("hint not in Japanese: %q", got.Hint)
		}
		if lang == "en" && i18n.HasJapanese(got.Hint) {
			t.Errorf("hint in Japanese: %q", got.Hint)
		}

		// no candidate: no "Did you mean", but the hint stays
		_, stderr, code = runSplit(t, testWiring(), "qqqqqqqq", "--json")
		got = lastJSONLine(t, stderr)
		if code != 1 || strings.Contains(got.Error, "Did you mean") || got.Hint == "" {
			t.Errorf("%s no candidate: %+v", lang, got)
		}
		_, stderr, _ = runSplit(t, testWiring(), "qqqqqqqq")
		if strings.Contains(stderr, "Did you mean") || !strings.Contains(stderr, "asagao --help") {
			t.Errorf("%s no candidate text: %q", lang, stderr)
		}
	}
}

// Odd arguments to the root: an empty word, a flag-like word, an uppercase near-miss, a
// long word; none panics, all say the hint.
func TestRootTypoOddWords(t *testing.T) {
	errorEnv(t, "en")
	for _, w := range []string{"", " ", "TASK", "tAsk", strings.Repeat("a", 5000), "task\x1b[31m", "-"} {
		_, stderr, code := runSplit(t, testWiring(), w)
		if code != 1 || !strings.Contains(stderr, "asagao --help") {
			t.Errorf("%q: code %d stderr %q", w, code, stderr)
		}
	}
}

// With a login whose Asana cannot be reached, sync, search --remote and task show say the
// short words, not the URL.
func TestUnreachableShortInCLI(t *testing.T) {
	goalsCLIEnv(t)
	t.Setenv(auth.EnvToken, "test-pat")
	t.Setenv("ASAGAO_LANG", "en")
	base := unreachableAsana(t)
	for _, args := range [][]string{{"sync"}, {"search", "--remote", "x"}, {"task", "show", "t1"}, {"sync", "--json"}} {
		done := make(chan struct{})
		var out, errOut string
		go func() {
			defer close(done)
			var e error
			out, errOut, e = pinRunAt(t, base, args...)
			if e != nil {
				errOut += "ERR: " + e.Error()
			}
		}()
		select {
		case <-done:
		case <-time.After(60 * time.Second):
			t.Fatalf("%v hangs", args)
		}
		all := out + errOut
		if strings.Contains(all, "dial tcp") || strings.Contains(all, "127.0.0.1") {
			t.Errorf("%v: long connection error:\nstdout %q\nstderr %q", args, out, errOut)
		}
		if !strings.Contains(all, "Cannot reach Asana (connection refused)") {
			t.Errorf("%v: not the short words:\nstdout %q\nstderr %q", args, out, errOut)
		}
	}
}

//go:build unix

package agentask

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/privfile"
)

// onQuestion runs fn(answerPath, questionPath) once the question is in dir.
func onQuestion(dir string, fn func(answer, question string)) {
	go func() {
		for range 1000 {
			qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
			if len(qs) == 1 {
				fn(strings.TrimSuffix(qs[0], ".question.md")+".answer.md", qs[0])
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
}

func asks(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "ask-*"))
	return m
}

func askWithin(t *testing.T, f *folder, ctx context.Context) (Answer, error) {
	t.Helper()
	type r struct {
		a   Answer
		err error
	}
	ch := make(chan r, 1)
	go func() { a, err := f.Ask(ctx, "q"); ch <- r{a, err} }()
	select {
	case x := <-ch:
		return x.a, x.err
	case <-time.After(10 * time.Second):
		t.Fatal("Ask blocked")
		return Answer{}, nil
	}
}

func TestFolderAttackSymlinkAnswers(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(secret, []byte("TOP-SECRET"), 0o600)
	for name, mk := range map[string]func(answer, dir string){
		"outside": func(a, _ string) { _ = os.Symlink(secret, a) },
		"inside": func(a, dir string) {
			_ = os.WriteFile(filepath.Join(dir, "real.txt"), []byte("inside"), 0o600)
			_ = os.Symlink("real.txt", a)
		},
		"dangling": func(a, _ string) { _ = os.Symlink("/nonexistent/x", a) },
	} {
		t.Run(name, func(t *testing.T) {
			f, dir := fastFolder(t, 5*time.Second)
			onQuestion(dir, func(a, _ string) { mk(a, dir) })
			ans, err := askWithin(t, f, context.Background())
			if err == nil || strings.Contains(ans.Text, "SECRET") || strings.Contains(ans.Text, "inside") {
				t.Errorf("%q %v", ans.Text, err)
			}
			if left := asks(dir); len(left) != 0 {
				t.Errorf("left %v", left)
			}
			if b, _ := os.ReadFile(secret); string(b) != "TOP-SECRET" {
				t.Error("target changed")
			}
			if _, err := os.Stat(filepath.Join(dir, "real.txt")); name == "inside" && err != nil {
				t.Error("target removed")
			}
		})
	}
}

func TestFolderAttackFifoAndDirAnswers(t *testing.T) {
	for name, mk := range map[string]func(a string){
		"fifo": func(a string) { _ = syscall.Mkfifo(a, 0o600) },
		"dir":  func(a string) { _ = os.Mkdir(a, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			f, dir := fastFolder(t, 5*time.Second)
			onQuestion(dir, func(a, _ string) { mk(a) })
			start := time.Now()
			_, err := askWithin(t, f, context.Background())
			if err == nil || time.Since(start) > 3*time.Second {
				t.Errorf("%v after %v", err, time.Since(start))
			}
			if qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md")); len(qs) != 0 {
				t.Errorf("question left %v", qs)
			}
		})
	}
}

func TestFolderAttackGrowingAnswerNotReadEarly(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	// The writer pauses 15 ms between writes. With the fast folder's 50 ms settle, a
	// loaded CI machine that holds the writer back for over 50 ms makes the half-written
	// answer look settled, so give this test a settle well above any such pause.
	f.settle = time.Second
	const n = 30
	onQuestion(dir, func(a, _ string) {
		w, err := os.OpenFile(a, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return
		}
		defer w.Close()
		for range n {
			_, _ = w.WriteString("x")
			time.Sleep(15 * time.Millisecond) // much shorter than settle
		}
	})
	ans, err := askWithin(t, f, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Text) != n {
		t.Errorf("read a half-written answer: %d bytes, want %d", len(ans.Text), n)
	}
}

func TestFolderAttackEmptyAnswer(t *testing.T) {
	f, dir := fastFolder(t, 400*time.Millisecond)
	onQuestion(dir, func(a, _ string) { _ = os.WriteFile(a, nil, 0o600) })
	_, err := askWithin(t, f, context.Background())
	if err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Errorf("empty file: %v", err)
	}
	for _, a := range asks(dir) {
		if strings.HasSuffix(a, ".question.md") {
			t.Errorf("question left: %s", a)
		}
	}
}

func TestFolderAttackBlankAnswerRemoved(t *testing.T) {
	f, dir := fastFolder(t, 5*time.Second)
	onQuestion(dir, func(a, _ string) { _ = os.WriteFile(a, []byte(" \n\t \n"), 0o600) })
	if _, err := askWithin(t, f, context.Background()); err == nil {
		t.Error("blank accepted")
	}
	if left := asks(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestFolderAttackOtherFilesUntouched(t *testing.T) {
	f, dir := fastFolder(t, 300*time.Millisecond)
	id := strings.Repeat("a", 32)
	old := time.Now().Add(-3 * time.Hour)
	untouched := []string{
		"ask-" + strings.ToUpper(id) + ".answer.md",
		"ask-" + id[:31] + ".answer.md",
		"ask-" + id + "0.answer.md",
		"ask-" + id + ".answer.md.tmp",
		".ask-" + id + ".answer.md",
		"ask-" + id + ".other.md",
		"x-ask-" + id + ".answer.md",
	}
	for _, n := range untouched {
		p := filepath.Join(dir, n)
		_ = os.WriteFile(p, []byte("mine"), 0o600)
		_ = os.Chtimes(p, old, old)
	}
	// another id's fresh answer is never read as ours and stays
	other := filepath.Join(dir, "ask-"+strings.Repeat("b", 32)+".answer.md")
	_ = os.WriteFile(other, []byte("not yours"), 0o600)
	// an old file of the rule is swept
	oldRule := filepath.Join(dir, "ask-"+strings.Repeat("c", 32)+".question.md")
	_ = os.WriteFile(oldRule, []byte("old"), 0o600)
	_ = os.Chtimes(oldRule, old, old)

	ans, err := askWithin(t, f, context.Background())
	if err == nil {
		t.Errorf("took another's answer: %q", ans.Text)
	}
	for _, n := range untouched {
		if _, err := os.Lstat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s removed", n)
		}
	}
	if _, err := os.Lstat(other); err != nil {
		t.Error("another id's fresh answer removed")
	}
	if _, err := os.Lstat(oldRule); err == nil {
		t.Error("old file of the rule not swept")
	}
}

func TestFolderAttackTruncationAndControls(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	// 3-byte characters: 65536 is not a character boundary
	body := strings.Repeat("あ", 30000)
	onQuestion(dir, func(a, _ string) { _ = os.WriteFile(a, []byte(body), 0o600) })
	ans, err := askWithin(t, f, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Truncated || !utf8.ValidString(ans.Text) || strings.ContainsRune(ans.Text, utf8.RuneError) || len(ans.Text) > MaxAnswer {
		t.Errorf("trunc %v valid %v len %d", ans.Truncated, utf8.ValidString(ans.Text), len(ans.Text))
	}
	if !strings.HasSuffix(ans.Text, "あ") || len(ans.Text) < MaxAnswer-3 {
		t.Errorf("cut too early: %d", len(ans.Text))
	}

	f, dir = fastFolder(t, 10*time.Second)
	onQuestion(dir, func(a, _ string) {
		_ = os.WriteFile(a, []byte("a\x1b[31mred\x1b]0;title\x07\x00\x7f\r\nline\ttab\n"), 0o600)
	})
	ans, err = askWithin(t, f, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"\x1b", "\x07", "\x00", "\x7f"} {
		if strings.Contains(ans.Text, bad) {
			t.Errorf("control %q kept: %q", bad, ans.Text)
		}
	}
	if !strings.Contains(ans.Text, "line\ttab\n") || ans.Truncated {
		t.Errorf("%q", ans.Text)
	}

	// exactly MaxAnswer is not truncated
	f, dir = fastFolder(t, 10*time.Second)
	onQuestion(dir, func(a, _ string) { _ = os.WriteFile(a, []byte(strings.Repeat("a", MaxAnswer)), 0o600) })
	ans, err = askWithin(t, f, context.Background())
	if err != nil || ans.Truncated || len(ans.Text) != MaxAnswer {
		t.Errorf("exact: %v %v %d", err, ans.Truncated, len(ans.Text))
	}
	f, dir = fastFolder(t, 10*time.Second)
	onQuestion(dir, func(a, _ string) { _ = os.WriteFile(a, []byte(strings.Repeat("a", MaxAnswer+1)), 0o600) })
	ans, err = askWithin(t, f, context.Background())
	if err != nil || !ans.Truncated || len(ans.Text) != MaxAnswer {
		t.Errorf("+1: %v %v %d", err, ans.Truncated, len(ans.Text))
	}
}

func fill(t *testing.T, dir string, n int) {
	t.Helper()
	for i := range n {
		id := fmt.Sprintf("%032x", i+1)
		kind := "answer"
		if i%2 == 0 {
			kind = "question"
		}
		if err := os.WriteFile(filepath.Join(dir, "ask-"+id+"."+kind+".md"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFolderAttackFileLimit(t *testing.T) {
	f, dir := fastFolder(t, 300*time.Millisecond)
	fill(t, dir, 100)
	_, err := askWithin(t, f, context.Background())
	if err == nil || !strings.Contains(err.Error(), "100") {
		t.Errorf("100: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "ask-*")); len(m) != 100 {
		t.Errorf("a question was written or a file removed: %d", len(m))
	}

	f, dir = fastFolder(t, 5*time.Second)
	fill(t, dir, 99)
	onQuestionFor(dir, func(a string) { _ = os.WriteFile(a, []byte("ok"), 0o600) })
	ans, err := askWithin(t, f, context.Background())
	if err != nil || ans.Text != "ok" {
		t.Errorf("99: %q %v", ans.Text, err)
	}

	// names not of the rule do not count
	f, dir = fastFolder(t, 5*time.Second)
	for i := range 150 {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("ask-%032X.answer.md", i)), []byte("x"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("other%d.md", i)), []byte("x"), 0o600)
	}
	onQuestionFor(dir, func(a string) { _ = os.WriteFile(a, []byte("ok"), 0o600) })
	if ans, err := askWithin(t, f, context.Background()); err != nil || ans.Text != "ok" {
		t.Errorf("lookalikes counted: %q %v", ans.Text, err)
	}
}

// onQuestionFor finds the newest question (other questions may be there) by its mtime.
func onQuestionFor(dir string, fn func(answer string)) {
	go func() {
		start := time.Now().Add(-time.Second)
		for range 1000 {
			qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
			for _, q := range qs {
				if fi, err := os.Lstat(q); err == nil && fi.ModTime().After(start) && fi.Mode().Perm() == 0o600 {
					b, _ := os.ReadFile(q)
					if string(b) == "q" {
						fn(strings.TrimSuffix(q, ".question.md") + ".answer.md")
						return
					}
				}
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
}

func TestFolderAttackQuestionRemovedOnTimeoutAndCancel(t *testing.T) {
	f, dir := fastFolder(t, 150*time.Millisecond)
	if _, err := askWithin(t, f, context.Background()); err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Errorf("timeout: %v", err)
	}
	if left := asks(dir); len(left) != 0 {
		t.Errorf("after timeout: %v", left)
	}

	f, dir = fastFolder(t, 10*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	onQuestion(dir, func(_, _ string) { cancel() })
	if _, err := askWithin(t, f, ctx); err == nil || !strings.Contains(err.Error(), "止めました") {
		t.Errorf("cancel: %v", err)
	}
	if left := asks(dir); len(left) != 0 {
		t.Errorf("after cancel: %v", left)
	}

	// already cancelled: nothing is written
	f, dir = fastFolder(t, 10*time.Second)
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := f.Ask(ctx, "q"); err == nil {
		t.Error("cancelled ctx accepted")
	}
	if left := asks(dir); len(left) != 0 {
		t.Errorf("%v", left)
	}
}

func TestFolderAttackQuestionIs0600AndAnswerConsumed(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	var mode os.FileMode
	onQuestion(dir, func(a, q string) {
		fi, _ := os.Lstat(q)
		mode = fi.Mode().Perm()
		_ = os.WriteFile(a, []byte("done"), 0o600)
	})
	ans, err := askWithin(t, f, context.Background())
	if err != nil || ans.Text != "done" {
		t.Fatalf("%q %v", ans.Text, err)
	}
	if mode != 0o600 {
		t.Errorf("question mode %v", mode)
	}
	if left := asks(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestFolderAttackFolderReplacedBeforeWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	_ = os.Mkdir(dir, 0o700)
	f, _ := fastFolder(t, 200*time.Millisecond)
	f.open = func() (*privfile.Dir, error) {
		d, err := privfile.OpenDir(dir, nil)
		if err != nil {
			return nil, err
		}
		// swapped after the check
		_ = os.Rename(dir, dir+"-moved")
		_ = os.Mkdir(dir, 0o700)
		return d, nil
	}
	if _, err := askWithin(t, f, context.Background()); err == nil || !errors.Is(err, privfile.ErrMoved) {
		t.Errorf("asked in a replaced folder: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "ask-*")); len(m) != 0 {
		t.Errorf("written into the new folder: %v", m)
	}
}

package agentask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/asagao/internal/privfile"
)

// fastFolder is a folder Asker on a new temporary folder, looking every 10 ms and taking
// an answer unchanged for 50 ms.
func fastFolder(t *testing.T, timeout time.Duration) (*folder, string) {
	t.Helper()
	dir := t.TempDir()
	open := func() (*privfile.Dir, error) { return privfile.OpenDir(dir, nil) }
	return &folder{open: open, timeout: timeout, poll: 10 * time.Millisecond, settle: 50 * time.Millisecond}, dir
}

// ask asks f, whose folder is dir, text in a synctest bubble: its waits take no time. Once
// the question is there, onQuestion is called with the paths of the answer and of the
// question (nil: nobody answers).
func ask(t *testing.T, f *folder, dir, text string, onQuestion func(answer, question string)) (ans Answer, err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ans, err = askIn(t, context.Background(), f, dir, text, onQuestion)
	})
	return ans, err
}

// askIn is ask within a bubble.
func askIn(t *testing.T, ctx context.Context, f *folder, dir, text string, onQuestion func(answer, question string)) (ans Answer, err error) {
	t.Helper()
	before := questions(dir)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ans, err = f.Ask(ctx, text)
	}()
	synctest.Wait() // it wrote the question, and waits for the time to look
	if onQuestion != nil {
		asked := slices.DeleteFunc(questions(dir), func(q string) bool { return slices.Contains(before, q) })
		if len(asked) == 1 {
			onQuestion(strings.TrimSuffix(asked[0], ".question.md")+".answer.md", asked[0])
		} else {
			t.Errorf("the questions written: %v", asked)
		}
	}
	<-done
	return ans, err
}

func questions(dir string) []string {
	qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
	return qs
}

func TestFolderAnswerRenamedIn(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	got := ""
	ans, err := ask(t, f, dir, "まとめた文章", func(answer, question string) {
		b, _ := os.ReadFile(question)
		got = string(b)
		tmp := filepath.Join(dir, ".answer.tmp") // (as the receiver is told to)
		_ = os.WriteFile(tmp, []byte("答え\x1b[31m です"), 0o600)
		_ = os.Rename(tmp, answer)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "まとめた文章" {
		t.Errorf("question %q", got)
	}
	if strings.Contains(ans.Text, "\x1b") || !strings.Contains(ans.Text, "答え") {
		t.Errorf("answer %q", ans.Text)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "ask-*"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestFolderQuestionIs0600(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	var mode os.FileMode
	if _, err := ask(t, f, dir, "q", func(answer, question string) {
		if fi, err := os.Lstat(question); err == nil {
			mode = fi.Mode()
		}
		_ = os.WriteFile(answer, []byte("ok"), 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	if mode != 0o600 {
		t.Errorf("question mode %v", mode)
	}
}

func TestFolderTimeoutRemovesQuestion(t *testing.T) {
	f, dir := fastFolder(t, 200*time.Millisecond)
	_, err := ask(t, f, dir, "q", nil)
	if err == nil || !strings.Contains(err.Error(), "答えが返りませんでした") {
		t.Fatalf("err %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "ask-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestFolderAnswerSymlinkRefused(t *testing.T) {
	f, dir := fastFolder(t, 5*time.Second)
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("secret"), 0o600)
	_, err := ask(t, f, dir, "q", func(answer, _ string) { _ = os.Symlink(outside, answer) })
	if !errors.Is(err, errNotRegular) {
		t.Fatalf("err %v", err)
	}
}

func TestFolderTooManyFiles(t *testing.T) {
	f, dir := fastFolder(t, time.Second)
	for i := range maxFiles {
		name := filepath.Join(dir, "ask-"+hex32(i)+".question.md")
		_ = os.WriteFile(name, []byte("x"), 0o600)
	}
	_, err := ask(t, f, dir, "q", nil)
	if err == nil || !strings.Contains(err.Error(), "100 個") {
		t.Fatalf("err %v", err)
	}
}

func hex32(i int) string {
	const digits = "0123456789abcdef"
	b := []byte(strings.Repeat("0", 32))
	for p := 31; i > 0; p-- {
		b[p] = digits[i%16]
		i /= 16
	}
	return string(b)
}

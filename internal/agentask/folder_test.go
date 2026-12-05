package agentask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

// answerWith waits for the question in dir and answers it by a rename, as the receiver
// is told to; it sends the question it read.
func answerWith(t *testing.T, dir, answer string) <-chan string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		for range 500 {
			qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
			if len(qs) == 1 {
				b, _ := os.ReadFile(qs[0])
				tmp := filepath.Join(dir, ".answer.tmp")
				_ = os.WriteFile(tmp, []byte(answer), 0o600)
				_ = os.Rename(tmp, strings.TrimSuffix(qs[0], ".question.md")+".answer.md")
				got <- string(b)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		got <- ""
	}()
	return got
}

func TestFolderAnswerRenamedIn(t *testing.T) {
	f, dir := fastFolder(t, 10*time.Second)
	got := answerWith(t, dir, "答え\x1b[31m です")
	ans, err := f.Ask(context.Background(), "まとめた文章")
	if err != nil {
		t.Fatal(err)
	}
	if q := <-got; q != "まとめた文章" {
		t.Errorf("question %q", q)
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
	mode := make(chan os.FileMode, 1)
	go func() {
		for range 500 {
			qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
			if len(qs) == 1 {
				fi, _ := os.Lstat(qs[0])
				mode <- fi.Mode()
				_ = os.WriteFile(strings.TrimSuffix(qs[0], ".question.md")+".answer.md", []byte("ok"), 0o600)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		mode <- 0
	}()
	if _, err := f.Ask(context.Background(), "q"); err != nil {
		t.Fatal(err)
	}
	if m := <-mode; m != 0o600 {
		t.Errorf("question mode %v", m)
	}
}

func TestFolderTimeoutRemovesQuestion(t *testing.T) {
	f, dir := fastFolder(t, 200*time.Millisecond)
	_, err := f.Ask(context.Background(), "q")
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
	go func() {
		for range 500 {
			qs, _ := filepath.Glob(filepath.Join(dir, "ask-*.question.md"))
			if len(qs) == 1 {
				_ = os.Symlink(outside, strings.TrimSuffix(qs[0], ".question.md")+".answer.md")
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	_, err := f.Ask(context.Background(), "q")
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
	_, err := f.Ask(context.Background(), "q")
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

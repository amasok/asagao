package agentask

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/privfile"
)

// The shared folder ([agent] exchange_dir, design-folder.md): for an agent in a sandbox
// that asagao cannot run a command in. asagao writes ask-<id>.question.md (the text) and
// waits for ask-<id>.answer.md, which a script in the sandbox writes. Whatever can write
// in the folder is not trusted: only names of the rule are read or removed, the answer is
// read from inside the folder only, never through a symbolic link nor from what is not a
// regular file, and not while it is still being written.

// fileName is the rule of the names asagao reads and removes; nothing else is touched.
var fileName = regexp.MustCompile(`^ask-[0-9a-f]{32}\.(question|answer)\.md$`)

const (
	// maxFiles is how many files of the rule the folder may hold before a question is
	// refused (the folder is not filled when no one answers).
	maxFiles = 100
	// staleFile is how old a file of the rule is before it is swept (a question waits
	// 30 minutes at most).
	staleFile = time.Hour
	// pollEvery is how often the answer is looked for.
	pollEvery = 500 * time.Millisecond
	// settled is how long an answer written in place (not renamed into its name) must stay
	// the same size and time before it is read.
	settled = 2 * time.Second
)

// errNotRegular is an answer that is not a regular file.
var errNotRegular = errors.New("答えのファイルがふつうのファイルではありません (シンボリックリンクなどは読みません)")

// errEmpty is an answer of nothing but spaces.
var errEmpty = errors.New("答えが空でした")

// NewFolder is the Asker of a shared folder: open checks the folder ([agent] exchange_dir)
// and is called for each question, and the answer is waited for timeout at most.
func NewFolder(open func() (*privfile.Dir, error), timeout time.Duration) Asker {
	return &folder{open: open, timeout: timeout, poll: pollEvery, settle: settled}
}

type folder struct {
	open         func() (*privfile.Dir, error)
	timeout      time.Duration
	poll, settle time.Duration
}

func (f *folder) Ask(ctx context.Context, text string) (Answer, error) {
	if err := ctx.Err(); err != nil {
		return Answer{}, fmt.Errorf("質問を止めました: %w", err)
	}
	start := time.Now()
	d, err := f.open()
	if err != nil {
		return Answer{}, err
	}
	left, err := d.Sweep(fileName.MatchString, start.Add(-staleFile))
	if err != nil {
		return Answer{}, fmt.Errorf("共有フォルダを読めません: %w", err)
	}
	if left >= maxFiles {
		return Answer{}, fmt.Errorf("共有フォルダに質問と答えのファイルが %d 個あるため、質問を書きません。受け手が動いているか確かめてください (1 時間より古いものは、次に質問するときに消えます)", left)
	}
	id, err := newID()
	if err != nil {
		return Answer{}, err
	}
	question, answer := "ask-"+id+".question.md", "ask-"+id+".answer.md"
	if err := d.Create(question, []byte(text)); err != nil {
		return Answer{}, fmt.Errorf("共有フォルダに質問を書けません: %w", err)
	}
	ans, err := f.wait(ctx, d, answer)
	// The question goes in any case: once stopped, a receiver that has not read it yet
	// does not answer it. An answer that came late is swept later.
	_ = d.Remove(question)
	if err == nil || errors.Is(err, errNotRegular) || errors.Is(err, errEmpty) {
		_ = d.Remove(answer)
	}
	if err != nil {
		return Answer{}, err
	}
	ans.Took = time.Since(start)
	return ans, nil
}

// wait looks for the answer every f.poll until it is there and settled, and reads it.
func (f *folder) wait(ctx context.Context, d *privfile.Dir, name string) (Answer, error) {
	timer := time.NewTimer(f.timeout)
	defer timer.Stop()
	tick := time.NewTicker(f.poll)
	defer tick.Stop()
	var last os.FileInfo // the answer as it was last seen, unchanged since since
	var since time.Time
	for {
		select {
		case <-ctx.Done():
			return Answer{}, fmt.Errorf("質問を止めました: %w", ctx.Err())
		case <-timer.C:
			return Answer{}, fmt.Errorf("%s で答えが返りませんでした (共有フォルダの受け手が動いているか確かめてください)", minutes(f.timeout))
		case <-tick.C:
		}
		fi, err := d.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			last = nil
			continue
		case err != nil:
			return Answer{}, fmt.Errorf("共有フォルダを読めません: %w", err)
		case !fi.Mode().IsRegular():
			return Answer{}, errNotRegular
		case fi.Size() == 0:
			last = nil
			continue
		}
		now := time.Now()
		if !unchanged(last, fi) {
			last, since = fi, now
			continue
		}
		if now.Sub(since) < f.settle {
			continue
		}
		b, opened, err := d.ReadFile(name, MaxAnswer)
		switch {
		case errors.Is(err, privfile.ErrNotRegular):
			return Answer{}, errNotRegular
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, privfile.ErrChanged):
			// gone, replaced or still written to: wait for it to settle again
			last = nil
			continue
		case err != nil:
			return Answer{}, fmt.Errorf("答えのファイルを読めません: %w", err)
		case !unchanged(last, opened):
			// changed between the look and the read: wait for it to settle again
			last, since = opened, now
			continue
		}
		text, truncated := clean(b)
		if strings.TrimSpace(text) == "" {
			return Answer{}, errEmpty
		}
		return Answer{Text: text, Truncated: truncated}, nil
	}
}

// unchanged reports whether fi is the file last was: the same file, size and time.
func unchanged(last, fi os.FileInfo) bool {
	return last != nil && os.SameFile(last, fi) && last.Size() == fi.Size() && last.ModTime().Equal(fi.ModTime())
}

// newID is 128 random bits in 32 hex digits: a name no one can put there beforehand.
func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

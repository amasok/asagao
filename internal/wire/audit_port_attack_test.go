package wire

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
)

// How a direct write's error is classified (Issue #190, design-record.md 2.2): a
// cancelled or timed out request may have reached Asana (other), 429 is not a refusal
// (other), the other 4xx is (rejected), a network error is offline, and the wrapping
// of the error does not change it.
func TestAuditedPortClassifiesErrorsAttack(t *testing.T) {
	canceledURL := &url.Error{Op: "Post", URL: "https://app.asana.com/api/1.0/projects", Err: context.Canceled}
	deadlineURL := &url.Error{Op: "Post", URL: "https://app.asana.com/api/1.0/projects", Err: context.DeadlineExceeded}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"canceled", context.Canceled, "other"},
		{"deadline", context.DeadlineExceeded, "other"},
		{"canceled in url.Error", canceledURL, "other"},
		{"deadline in url.Error", deadlineURL, "other"},
		{"wrapped canceled", fmt.Errorf("send: %w", context.Canceled), "other"},
		{"429", &model.Error{Status: 429}, "other"},
		{"wrapped 429", fmt.Errorf("x: %w", &model.Error{Status: 429}), "other"},
		{"400", &model.Error{Status: 400}, "rejected"},
		{"401", &model.Error{Status: 401}, "rejected"},
		{"404", &model.Error{Status: 404}, "rejected"},
		{"499", &model.Error{Status: 499}, "rejected"},
		{"wrapped 403", fmt.Errorf("x: %w", &model.Error{Status: 403}), "rejected"},
		{"500", &model.Error{Status: 500}, "other"},
		{"503", &model.Error{Status: 503}, "other"},
		{"3xx", &model.Error{Status: 302}, "other"},
		{"status 0", &model.Error{Status: 0}, "other"},
		{"plain error", errors.New("boom"), "other"},
		{"url.Error dial", &url.Error{Op: "Post", URL: "https://x", Err: &net.OpError{Op: "dial", Err: errors.New("refused")}}, "offline"},
		{"url.Error DNS", &url.Error{Op: "Post", URL: "https://x", Err: &net.DNSError{Err: "no such host", Name: "x"}}, "offline"},
		{"url.Error reset after sending", &url.Error{Op: "Post", URL: "https://x", Err: &net.OpError{Op: "read", Err: errors.New("connection reset")}}, "other"},
		{"url.Error EOF", &url.Error{Op: "Post", URL: "https://x", Err: errors.New("EOF")}, "other"},
		{"offline mode", app.ErrNeverConnects, "offline"},
		{"wrapped offline mode", fmt.Errorf("Asana: %w", app.ErrNeverConnects), "offline"},
		{"readmodel offline", readmodel.ErrOffline, "offline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := app.SendFailCode(tc.err); got != tc.want {
				t.Errorf("SendFailCode = %q, want %q", got, tc.want)
			}
			src, path := newLogSource(t)
			p := audited(&directPort{err: tc.err}, src)
			if err := p.SetProjectArchived(context.Background(), "p1", true); !errors.Is(err, tc.err) {
				t.Fatalf("the error changed: %v", err)
			}
			lines := readLines(t, path)
			if len(lines) != 1 {
				t.Fatalf("lines = %v", lines)
			}
			if reason, _ := lines[0]["reason"].(map[string]any); reason == nil || reason["code"] != tc.want {
				t.Errorf("reason = %v, want %q", lines[0]["reason"], tc.want)
			}
		})
	}
}

// The text of an error that holds a token (a url.Error with the URL, an Asana message)
// is not written as it is, whatever the write.
func TestAuditedPortRedactsErrorTextAttack(t *testing.T) {
	// Built at run time: written out whole, a token of Asana's shape stops the push
	// (GitHub's push protection).
	secret := strings.Repeat("0123456789abcdef", 2)
	pat := "1/" + "1200000000000001" + ":" + secret
	for _, tc := range []struct {
		name string
		err  error
		leak []string
	}{
		{"url.Error with a token in the query", &url.Error{Op: "Post", URL: "https://app.asana.com/api/1.0/projects?access_token=SECRETTOKEN123&x=1", Err: errors.New("EOF")}, []string{"SECRETTOKEN123"}},
		{"bearer in the text", errors.New("401 Authorization: Bearer SECRETBEARER456"), []string{"SECRETBEARER456"}},
		{"asana pat in the text", errors.New("bad token " + pat), []string{pat, secret}},
		{"client_secret in the text", fmt.Errorf("refresh: client_secret=SECRETCLIENT789&x=y: %w", &model.Error{Status: 400}), []string{"SECRETCLIENT789"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, path := newLogSource(t)
			inner := &directPort{err: tc.err}
			p := audited(inner, src)
			ctx := context.Background()
			for name, call := range directWrites(ctx, p) {
				if err := call(); err == nil {
					t.Fatalf("%s: no error", name)
				}
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range tc.leak {
				if strings.Contains(string(raw), s) {
					t.Errorf("the record has %q:\n%s", s, raw)
				}
			}
			if n := strings.Count(string(raw), "\n"); n != len(directWrites(ctx, p)) {
				t.Errorf("%d lines", n)
			}
		})
	}
}

// A record that cannot be written does not fail the write: the error of the write, and
// the result (made, gid) are what the caller gets, as if there were no record; the
// failure is told through the context.
func TestAuditedPortUnwritableRecordKeepsWriteAttack(t *testing.T) {
	dir := t.TempDir()
	// the record's file is a directory: appending fails
	bad := filepath.Join(dir, "audit.jsonl")
	if err := os.Mkdir(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	src := logSource{audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: bad}, nil
	})}
	var told []error
	ctx := audit.WithNotify(context.Background(), func(err error) { told = append(told, err) })

	inner := &directPort{}
	p := audited(inner, src)
	got, err := p.CreateProject(ctx, "新しい", "t")
	if err != nil || got == nil || got.GID != "p9" {
		t.Fatalf("CreateProject = %v, %v", got, err)
	}
	made, err := p.DuplicateProject(ctx, "p1", "写し", "")
	if err != nil || made == nil || made.GID != "m1" {
		t.Fatalf("DuplicateProject = %v, %v", made, err)
	}
	m, err := p.EnsureSections(ctx, "p9", []string{"A"})
	if err != nil || m["A"] != "s1" {
		t.Fatalf("EnsureSections = %v, %v", m, err)
	}
	if len(told) != 3 {
		t.Errorf("told %d times, want 3: %v", len(told), told)
	}

	// and a write that failed still fails with its own error
	boom := &model.Error{Status: 403}
	p = audited(&directPort{err: boom}, src)
	if err := p.SetProjectMembers(ctx, "p1", []string{"u"}, nil); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

// A line is written for a write whose settings cannot be read, too, without a panic: a
// store whose record is nil (not set) writes nothing and the write goes through.
func TestAuditedPortNilRecordAttack(t *testing.T) {
	p := audited(&directPort{}, logSource{log: nil})
	ctx := audit.WithCall(context.Background())
	for name, call := range directWrites(ctx, p) {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := audit.CallLines(ctx); got != len(directWrites(ctx, p)) {
		t.Errorf("call lines = %d", got)
	}
}

// A Made that is nil with no error (or a project nil with no error) does not panic.
type nilMadePort struct{ directPort }

func (nilMadePort) CreateProject(context.Context, string, string) (*model.Project, error) {
	return nil, nil
}
func (nilMadePort) InstantiateTask(context.Context, model.TaskTemplate, string) (*readmodel.Made, error) {
	return nil, nil
}
func (nilMadePort) CreateProjectUnchecked(context.Context, string, string) (*model.Project, bool, error) {
	return nil, false, nil
}

func TestAuditedPortNilResultsAttack(t *testing.T) {
	src, path := newLogSource(t)
	p := audited(&nilMadePort{}, src)
	ctx := context.Background()
	if _, err := p.CreateProject(ctx, "a", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.InstantiateTask(ctx, model.TaskTemplate{}, "t"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreateProjectUnchecked(ctx, "a", ""); err != nil {
		t.Fatal(err)
	}
	if n := len(readLines(t, path)); n != 3 {
		t.Errorf("lines = %d", n)
	}
}

// Empty values are not written as changes (some): a write with no team or members has
// no such field, and nothing sent as an empty string.
func TestAuditedPortSomeDropsEmptyAttack(t *testing.T) {
	src, path := newLogSource(t)
	p := audited(&directPort{}, src)
	ctx := context.Background()
	if _, err := p.CreateProject(ctx, "n", ""); err != nil {
		t.Fatal(err)
	}
	if err := p.SetProjectMembers(ctx, "p1", nil, []string{}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.EnsureSections(ctx, "p9", nil); err != nil {
		t.Fatal(err)
	}
	lines := readLines(t, path)
	if len(lines) != 3 {
		t.Fatalf("lines = %v", lines)
	}
	if c, _ := lines[0]["changes"].(map[string]any); c["team"] != nil || c["name"] == nil {
		t.Errorf("create changes = %v", lines[0]["changes"])
	}
	for _, l := range lines[1:] {
		if l["changes"] != nil {
			if c, _ := l["changes"].(map[string]any); len(c) != 0 {
				t.Errorf("changes = %v", l["changes"])
			}
		}
	}
}

// racePort is a port with no counter, for parallel calls.
type racePort struct {
	app.AsanaPort
	err error
}

func (p *racePort) CreateProject(context.Context, string, string) (*model.Project, error) {
	return nil, p.err
}

func (p *racePort) SetProjectArchived(context.Context, string, bool) error { return p.err }

// Parallel direct writes (the TUI and a sync at once) write whole lines, one each.
func TestAuditedPortConcurrentAttack(t *testing.T) {
	src, path := newLogSource(t)
	p := audited(&racePort{err: &model.Error{Status: 500}}, src)
	const n = 40
	var wg gosync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = p.CreateProject(context.Background(), strings.Repeat("あ", 50), "t")
			_ = p.SetProjectArchived(context.Background(), "p1", true)
		}()
	}
	wg.Wait()
	if lines := readLines(t, path); len(lines) != 2*n {
		t.Errorf("lines = %d, want %d", len(lines), 2*n)
	}
}

// A huge name or an error text of megabytes does not make a huge line, nor stall.
func TestAuditedPortHugeInputAttack(t *testing.T) {
	src, path := newLogSource(t)
	huge := strings.Repeat("x", 4<<20)
	p := audited(&directPort{err: errors.New(huge)}, src)
	start := time.Now()
	_, _ = p.CreateProject(context.Background(), huge, huge)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 64<<10 {
		t.Errorf("the line is %d bytes", fi.Size())
	}
}

// A cancelled context still writes the line of what was sent (the write was tried).
func TestAuditedPortCanceledContextWritesAttack(t *testing.T) {
	src, path := newLogSource(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := audited(&directPort{err: ctx.Err()}, src)
	if err := p.SetProjectArchived(ctx, "p1", true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	lines := readLines(t, path)
	if len(lines) != 1 || lines[0]["result"] != "failed" {
		t.Fatalf("lines = %v", lines)
	}
	if r, _ := lines[0]["reason"].(map[string]any); r["code"] != "other" {
		t.Errorf("reason = %v", r)
	}
}

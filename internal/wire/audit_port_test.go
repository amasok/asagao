package wire

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana/model"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/store"
	"github.com/amasok/asagao/internal/sync"
)

// directPort is the Asana service whose direct writes all end with err.
type directPort struct {
	app.AsanaPort
	err     error
	unknown bool
	calls   int
}

func (p *directPort) made() *readmodel.Made {
	if p.err != nil {
		return nil
	}
	return &readmodel.Made{GID: "m1", Name: "made"}
}

func (p *directPort) CreateProject(context.Context, string, string) (*model.Project, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	return &model.Project{GID: "p9"}, nil
}

func (p *directPort) SetProjectArchived(context.Context, string, bool) error {
	p.calls++
	return p.err
}

func (p *directPort) SetProjectMembers(context.Context, string, []string, []string) error {
	p.calls++
	return p.err
}

func (p *directPort) InstantiateTask(context.Context, model.TaskTemplate, string) (*readmodel.Made, error) {
	p.calls++
	return p.made(), p.err
}

func (p *directPort) InstantiateProject(context.Context, model.ProjectTemplate, readmodel.ProjectInput) (*readmodel.Made, error) {
	p.calls++
	return p.made(), p.err
}

func (p *directPort) DuplicateProject(context.Context, string, string, string) (*readmodel.Made, error) {
	p.calls++
	return p.made(), p.err
}

func (p *directPort) CreateProjectUnchecked(context.Context, string, string) (*model.Project, bool, error) {
	p.calls++
	if p.err != nil {
		return nil, p.unknown, p.err
	}
	return &model.Project{GID: "p9"}, false, nil
}

func (p *directPort) EnsureSections(context.Context, string, []string) (map[string]string, error) {
	p.calls++
	if p.err != nil {
		return nil, p.err
	}
	return map[string]string{"A": "s1"}, nil
}

// logSource is a store that gives a record writing to path.
type logSource struct{ log *audit.Log }

func (s logSource) AuditLog() *audit.Log { return s.log }

func newLogSource(t *testing.T) (logSource, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	return logSource{audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path}, nil
	})}, path
}

func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// directWrites calls each direct write of p once.
func directWrites(ctx context.Context, p app.AsanaPort) map[string]func() error {
	return map[string]func() error{
		ToolCreateProject: func() error { _, err := p.CreateProject(ctx, "新しい", "team1"); return err },
		ToolSetProjectArchived: func() error {
			return p.SetProjectArchived(ctx, "p1", true)
		},
		ToolSetProjectMembers: func() error {
			return p.SetProjectMembers(ctx, "p1", []string{"u1"}, []string{"u2"})
		},
		ToolInstantiateTask: func() error {
			_, err := p.InstantiateTask(ctx, model.TaskTemplate{GID: "tt1"}, "作業")
			return err
		},
		ToolInstantiateProject: func() error {
			_, err := p.InstantiateProject(ctx, model.ProjectTemplate{GID: "pt1"}, readmodel.ProjectInput{Name: "型から"})
			return err
		},
		ToolDuplicateProject: func() error { _, err := p.DuplicateProject(ctx, "p1", "写し", ""); return err },
		"create_project (unchecked)": func() error {
			_, _, err := p.CreateProjectUnchecked(ctx, "手元から", "")
			return err
		},
		ToolEnsureSections: func() error { _, err := p.EnsureSections(ctx, "p9", []string{"A"}); return err },
	}
}

// Each write sent to Asana at once writes one result line (Issue #190, design.md 9):
// sent, failed (rejected for Asana's 4xx), or failed and offline; never refused, never
// an op, the tool the method's and who the context's.
func TestAuditedPortWritesAResultLineEach(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantResult string
		wantCode   string
	}{
		{"sent", nil, "sent", ""},
		{"rejected", &model.Error{Status: 403}, "failed", "rejected"},
		{"server", &model.Error{Status: 500}, "failed", "other"},
		{"offline", sync.ErrOffline, "failed", "offline"},
		{"unreachable", &net.OpError{Op: "dial", Err: errors.New("refused")}, "failed", "offline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, path := newLogSource(t)
			inner := &directPort{err: tc.err}
			p := audited(inner, src)
			ctx := audit.WithCall(audit.WithWho(context.Background(), audit.Who{By: "mcp:claude-code", Tool: "create_project_mcp"}))
			writes := directWrites(ctx, p)
			n := 0
			for name, call := range writes {
				if err := call(); !errors.Is(err, tc.err) {
					t.Fatalf("%s: err = %v, want %v", name, err, tc.err)
				}
				n++
				lines := readLines(t, path)
				if len(lines) != n {
					t.Fatalf("%s: %d lines, want %d", name, len(lines), n)
				}
				l := lines[n-1]
				wantTool := strings.TrimSuffix(name, " (unchecked)")
				if l["event"] != "result" || l["result"] != tc.wantResult || l["tool"] != wantTool ||
					l["by"] != "mcp:claude-code" || l["place"] != "asana" || l["op"] != nil {
					t.Errorf("%s: line = %v", name, l)
				}
				reason, _ := l["reason"].(map[string]any)
				if tc.wantCode == "" && reason != nil || tc.wantCode != "" && (reason == nil || reason["code"] != tc.wantCode) {
					t.Errorf("%s: reason = %v, want %q", name, reason, tc.wantCode)
				}
				if target, _ := l["target"].(map[string]any); target == nil || target["kind"] == nil {
					t.Errorf("%s: target = %v", name, l["target"])
				}
			}
			if inner.calls != len(writes) {
				t.Errorf("calls = %d", inner.calls)
			}
			if got := audit.CallLines(ctx); got != len(writes) {
				t.Errorf("the call counts %d lines, want %d (a refused line would follow none)", got, len(writes))
			}
		})
	}
}

// What a write made is the line's target; a project creation that may have made it says
// so.
func TestAuditedPortTargetAndMaybeMade(t *testing.T) {
	src, path := newLogSource(t)
	ctx := context.Background()
	if _, err := audited(&directPort{}, src).CreateProject(ctx, "新しい", "team1"); err != nil {
		t.Fatal(err)
	}
	p := audited(&directPort{err: &net.OpError{Op: "read", Err: errors.New("reset")}, unknown: true}, src)
	if _, _, err := p.CreateProjectUnchecked(ctx, "手元から", ""); err == nil {
		t.Fatal("no error")
	}
	lines := readLines(t, path)
	if len(lines) != 2 {
		t.Fatalf("lines = %v", lines)
	}
	target, _ := lines[0]["target"].(map[string]any)
	changes, _ := lines[0]["changes"].(map[string]any)
	if target["gid"] != "p9" || target["name"] != "新しい" || target["kind"] != "project" || changes["team"] == nil {
		t.Errorf("line = %v", lines[0])
	}
	// a connection lost after sending may have made it: never offline
	if r, _ := lines[1]["reason"].(map[string]any); lines[1]["note"] != NoteMaybeMade || lines[1]["result"] != "failed" || r["code"] != "other" {
		t.Errorf("line = %v", lines[1])
	}
}

// madePort makes what it is asked to and then fails (fetching what it made, a part of
// a template's job): it returns both.
type madePort struct {
	directPort
}

func (p *madePort) InstantiateTask(context.Context, model.TaskTemplate, string) (*readmodel.Made, error) {
	return &readmodel.Made{GID: "t5"}, p.err
}

func (p *madePort) InstantiateProject(context.Context, model.ProjectTemplate, readmodel.ProjectInput) (*readmodel.Made, error) {
	return &readmodel.Made{GID: "p5"}, p.err
}

func (p *madePort) DuplicateProject(context.Context, string, string, string) (*readmodel.Made, error) {
	return &readmodel.Made{GID: "p6"}, p.err
}

func (p *madePort) CreateProjectUnchecked(context.Context, string, string) (*model.Project, bool, error) {
	return &model.Project{GID: "p7"}, false, p.err
}

// What Asana made is sent, even when the write failed after making it (with a note).
func TestAuditedPortMadeThenFailed(t *testing.T) {
	src, path := newLogSource(t)
	fail := errors.New("fetching what was made failed")
	p := audited(&madePort{directPort{err: fail}}, src)
	ctx := context.Background()
	_, _ = p.InstantiateTask(ctx, model.TaskTemplate{GID: "tt"}, "x")
	_, _ = p.InstantiateProject(ctx, model.ProjectTemplate{GID: "pt"}, readmodel.ProjectInput{Name: "y"})
	_, _ = p.DuplicateProject(ctx, "p1", "z", "")
	_, _, _ = p.CreateProjectUnchecked(ctx, "w", "")
	lines := readLines(t, path)
	if len(lines) != 4 {
		t.Fatalf("lines = %v", lines)
	}
	for i, want := range []string{"t5", "p5", "p6", "p7"} {
		l := lines[i]
		target, _ := l["target"].(map[string]any)
		if l["result"] != "sent" || l["note"] != NoteMadeWithError || target["gid"] != want || l["reason"] != nil {
			t.Errorf("line %d = %v", i, l)
		}
	}
}

// The port the entry points get records through the store's record (none for a store
// without one, a dry run's copy writes nothing); Port itself is the Syncer.
func TestAuditedPortWrapsTheStore(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p, err := AuditedPort(nil, st, config.Default(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(*auditedPort); !ok {
		t.Errorf("AuditedPort over the store = %T", p)
	}
	if p, _ := AuditedPort[sync.LocalStore](nil, nil, config.Default(), ""); p == nil {
		t.Error("no port without a store")
	} else if _, ok := p.(*sync.Syncer); !ok {
		t.Errorf("without a record = %T, want the Syncer", p)
	}
	// no record set: the write goes on and nothing is written
	if err := p.(*auditedPort).SetProjectArchived(context.Background(), "p1", true); !errors.Is(err, sync.ErrOffline) {
		t.Errorf("err = %v", err)
	}
}

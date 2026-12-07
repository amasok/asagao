package cli

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Issue #189: [write] require_confirm refuses `task field` and `comment add/edit/delete`
// on Asana without --confirm, for a person (cli) and an agent (cli:agent) alike.

// requiredCLIEnv is confirmCLIEnv with my comments c-me and c-me2 on t1, and config.toml's
// [write] require_confirm = on.
func requiredCLIEnv(t *testing.T, on string) string {
	t.Helper()
	path := confirmCLIEnv(t)
	st, err := openStore(t, context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceStories(context.Background(), "t1", []asana.Story{
		{GID: "c-me", Type: "comment", Text: "元の文", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}},
		{GID: "c-me2", Type: "comment", Text: "消す", CreatedBy: &asana.Ref{GID: "me", Name: "Me"}},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	writeRequired(t, on)
	return path
}

func writeRequired(t *testing.T, on string) {
	t.Helper()
	cfg := "[auth]\ntoken_store = \"file\"\n[write]\nrequire_confirm = " + on + "\n"
	if err := os.WriteFile(config.FilePath(), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
}

var requiredWrites = [][]string{
	{"task", "field", "t1", "優先度", "高"},
	{"task", "field", "t1", "優先度", "--clear"},
	{"task", "field", "t1", "優先度", "特急", "--add-option"},
	{"task", "field", "t1", "PR", "--append", "B"},
	{"task", "field", "t1", "PR", "--append", "B", "--separator", "newline"},
	{"comment", "add", "t1", "進みました"},
	{"comment", "edit", "c-me", "直した"},
	{"comment", "delete", "c-me2", "--yes"},
}

func TestRequireConfirmCLIRefuses(t *testing.T) {
	for _, actor := range []string{"cli", "agent"} {
		t.Run(actor, func(t *testing.T) {
			path := requiredCLIEnv(t, "true")
			t.Setenv(desk.ActorEnv, actor)
			before := storeState(t, path)
			for _, args := range requiredWrites {
				_, _, err := runCLISplit(t, args...)
				if !errors.Is(err, usecase.ErrConfirmRequired) {
					t.Errorf("%v: %v, want ErrConfirmRequired", args, err)
					continue
				}
				if msg := cliMessage(err); !strings.Contains(msg, "[write] require_confirm") || !strings.Contains(msg, "--dry-run") {
					t.Errorf("%v: %q", args, msg)
				}
			}
			if storeState(t, path) != before {
				t.Fatal("a refusal changed the store")
			}
			// --dry-run goes through (it writes to a copy), and its token writes
			for _, args := range requiredWrites {
				if _, _, err := runCLISplit(t, append(args, "--dry-run")...); err != nil {
					t.Errorf("%v --dry-run: %v", args, err)
				}
			}
			if storeState(t, path) != before {
				t.Fatal("a dry run changed the store")
			}
			for _, args := range [][]string{{"comment", "add", "t1", "札付き"}, {"task", "field", "t1", "PR", "--append", "B"}} {
				out, _, err := runCLISplit(t, append(args, "--dry-run")...)
				m := tokenRE.FindStringSubmatch(out)
				if err != nil || m == nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
				if _, _, err := runCLISplit(t, append(args, "--confirm", m[1])...); err != nil {
					t.Errorf("%v --confirm: %v", args, err)
				}
			}
			if len(cliOps(t, path)) != 2 {
				t.Errorf("ops %d, want 2", len(cliOps(t, path)))
			}
		})
	}
}

// Not required, written as before; a settings file that cannot be read refuses; a
// local-only task's fields and comments are not covered.
func TestRequireConfirmCLISetting(t *testing.T) {
	path := requiredCLIEnv(t, "false")
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "設定なし"); err != nil {
		t.Fatal(err)
	}
	writeRequired(t, "true\n[write") // broken toml
	before := storeState(t, path)
	// (the CLI stops at the settings before the write; the write itself would refuse too)
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "壊れた設定"); err == nil {
		t.Error("broken settings: written")
	}
	if storeState(t, path) != before {
		t.Fatal("refused, but the store changed")
	}
}

func TestRequireConfirmCLILocalOnly(t *testing.T) {
	requiredCLIEnv(t, "true")
	out, _ := mustRun(t, "--json", "task", "create", "手元", "--local-only")
	g := decode[writeResult](t, out).TaskGID
	if _, _, err := runCLISplit(t, "comment", "add", g, "手元のコメント"); err != nil {
		t.Errorf("local-only comment: %v", err)
	}
}

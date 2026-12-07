package cli

import (
	"errors"
	"os"
	"testing"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
)

// Attacks on Issue #189 for the CLI: every flag combination of `task field` and every
// writer name still refuses without a token, and a refusal writes nothing.

func TestAttackRequiredCLIFlagCombinations(t *testing.T) {
	path := requiredCLIEnv(t, "true")
	before := storeState(t, path)
	for _, args := range [][]string{
		{"task", "field", "t1", "優先度", "高", "--clear"},
		{"task", "field", "t1", "優先度", "特急", "--add-option", "--clear"},
		{"task", "field", "t1", "優先度", "特急", "--add-option", "--confirm", "0123456789abcdef0123"},
		{"task", "field", "t1", "優先度", "高", "--confirm", "0123456789abcdef0123"},
		{"task", "field", "t1", "優先度", "高", "--confirm", ""},
		{"task", "field", "t1", "優先度", "高", "--confirm", "  "},
		{"task", "field", "t1", "PR", "--append", "B", "--confirm", "0123456789abcdef0123"},
		{"task", "field", "t1", "PR", "--append", "B", "--separator", "space"},
		{"task", "field", "t1", "PR", "--append", "B", "--separator", "newline", "--confirm", "x"},
		{"task", "field", "t1", "PR", "--append", ""},
		{"task", "field", "t1", "PR", "x", "--append", "B"},
		{"task", "field", "t1", "PR", "--clear", "--append", "B"},
		{"task", "field", "t1", "PR", "--dry-run=false", "--append", "B"},
		{"task", "field", "t1", "PR", "--clear", "--dry-run=false"},
		{"task", "field", " t1", "PR", "--clear"},
		{"task", "field", "t1 ", "PR", "x"},
		{"task", "field", "DESK:x", "PR", "x"},
		{"comment", "add", "t1", "x", "--confirm", "0123456789abcdef0123"},
		{"comment", "add", "t1", "x", "--confirm", ""},
		{"comment", "edit", "c-me", "x", "--confirm", "0123456789abcdef0123"},
		{"comment", "delete", "c-me2", "--yes", "--confirm", "0123456789abcdef0123"},
		{"comment", "delete", "c-me2", "--yes", "--dry-run=false"},
		{"comment", "add", " t1", "x"},
		{"comment", "add", "t1 ", "x"},
		{"comment", "edit", " c-me", "x"},
		{"comment", "delete", "c-me2 ", "--yes"},
	} {
		if _, _, err := runCLISplit(t, args...); err == nil {
			t.Errorf("%v: written", args)
		}
	}
	if storeState(t, path) != before {
		t.Fatal("a refused command changed the store")
	}
}

// The writer name (ASAGAO_ACTOR) and the settings' spelling do not turn the requirement off.
func TestAttackRequiredCLIActorsAndEnv(t *testing.T) {
	path := requiredCLIEnv(t, "true")
	before := storeState(t, path)
	for _, actor := range []string{"tui", "TUI", "", "cli", "agent", "cli:agent", "mcp:x", "mcp:", " agent", "none", "../x"} {
		t.Setenv(desk.ActorEnv, actor)
		for _, args := range [][]string{
			{"comment", "add", "t1", "x"},
			{"task", "field", "t1", "優先度", "高"},
		} {
			_, _, err := runCLISplit(t, args...)
			if err == nil {
				t.Errorf("actor %q %v: written", actor, args)
			} else if !errors.Is(err, usecase.ErrConfirmRequired) {
				// a refused actor name is fine too; only a write is not
				t.Logf("actor %q %v: %v", actor, args, err)
			}
		}
	}
	if storeState(t, path) != before {
		t.Fatal("a refused command changed the store")
	}
	// an environment variable that looks like a switch
	t.Setenv("ASAGAO_REQUIRE_CONFIRM", "false")
	t.Setenv("ASAGAO_WRITE_REQUIRE_CONFIRM", "0")
	t.Setenv("REQUIRE_CONFIRM", "0")
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "x"); !errors.Is(err, usecase.ErrConfirmRequired) {
		t.Errorf("an environment variable turned it off: %v", err)
	}
	if storeState(t, path) != before {
		t.Fatal("changed")
	}
}

// A settings file of another shape counts as required (cannot be read) and writes nothing.
func TestAttackRequiredCLIBadSettings(t *testing.T) {
	path := requiredCLIEnv(t, "true")
	before := storeState(t, path)
	for _, toml := range []string{
		"[write]\nrequire_confirm = \"true\"\n",
		"[write]\nrequire_confirm = 1\n",
		"[write]\nrequire_confirm = true\nrequire_confirm = false\n",
		"[write]\nrequire_confirm = true\n[write]\n",
		"[auth]\ntoken_store = \"file\"\n[write]\nrequire_confirm = false\n[agent]\ncommand = 5\n",
	} {
		if err := os.WriteFile(config.FilePath(), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runCLISplit(t, "comment", "add", "t1", "x"); err == nil {
			t.Errorf("%q: written", toml)
		}
		if _, _, err := runCLISplit(t, "task", "field", "t1", "PR", "--append", "B"); err == nil {
			t.Errorf("%q: field written", toml)
		}
	}
	// the settings as a folder, and an unreadable file
	_ = os.Remove(config.FilePath())
	if err := os.Mkdir(config.FilePath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLISplit(t, "comment", "add", "t1", "x"); err == nil {
		t.Error("a folder as the settings: written")
	}
	if storeState(t, path) != before {
		t.Fatal("changed")
	}
}

// A local-only task placed in an Asana project: its fields are not covered, and nothing is
// queued for Asana, while the Asana task's own are refused.
func TestAttackRequiredCLILocalOnlyPlacedField(t *testing.T) {
	path := requiredCLIEnv(t, "true")
	out, _ := mustRun(t, "--json", "task", "create", "棚", "--local-only", "--project", "p1")
	g := decode[writeResult](t, out).TaskGID
	before := len(cliOps(t, path))
	if _, _, err := runCLISplit(t, "task", "field", g, "PR", "--append", "B"); err != nil {
		t.Logf("a placed local-only task's field: %v", err) // not asserted: only that nothing is queued
	}
	if _, _, err := runCLISplit(t, "task", "field", g, "優先度", "高"); err != nil {
		t.Logf("a placed local-only task's field: %v", err)
	}
	if got := len(cliOps(t, path)); got != before {
		t.Fatalf("a local-only task's field queued %d for Asana", got-before)
	}
	if _, _, err := runCLISplit(t, "task", "field", "t1", "優先度", "高"); !errors.Is(err, usecase.ErrConfirmRequired) {
		t.Errorf("the Asana task: %v", err)
	}
}

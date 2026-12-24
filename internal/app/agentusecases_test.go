package app

import (
	"errors"
	"testing"
	"time"
)

// refusals are what each use case that needs a confirm token says of a write without one.
func refusals(u *UseCases) map[string]error {
	b := u.Batch(time.Now, nil)
	return map[string]error{
		"Relations":        u.Relations(time.Now).Required(),
		"Comments":         requireConfirm(u.Comments(time.Now).required),
		"FieldOptions":     requireConfirm(u.FieldOptions(time.Now).required),
		"Batch":            requireConfirm(b.Required),
		"Batch's fields":   b.Relations.Required(),
		"Batch's comments": requireConfirm(b.Comments.required),
	}
}

// The use cases ask for the confirm token by themselves (Issue #385): an entry point that
// says nothing is guarded as the settings say, an agent's always, and only ForTUI and
// ForDryRun are not. A batch asks for its own token, not for its writes'.
func TestUseCasesGuardedByDefault(t *testing.T) {
	settings := func(on bool) *UseCases {
		return NewUseCases(Ports{RequireConfirm: func() (bool, error) { return on, nil }}, nil)
	}
	on, off := settings(true), settings(false)
	for _, c := range []struct {
		name          string
		u             *UseCases
		single, batch bool // refused without a token
	}{
		{"nothing said, on", on, true, true},
		{"nothing said, off", off, false, false},
		{"the CLI's, on", on.WithDesk("cli:agent", ""), true, true},
		{"an agent's, on", on.ForAgents().For(AgentCall{By: "mcp:x"}), true, true},
		{"an agent's, off", off.ForAgents().For(AgentCall{By: "mcp:x"}), false, false},
		{"--require-confirm", off.ForAgents().For(AgentCall{By: "mcp:x", RequireConfirm: true}), true, true},
		{"an agent's made of the TUI's", on.ForTUI("").ForAgents().For(AgentCall{By: "mcp:x"}), true, true},
		{"an agent's made of a dry run's", on.ForDryRun().ForAgents().For(AgentCall{By: "mcp:x"}), true, true},
		{"the TUI's", on.ForTUI(""), false, true},
		{"a dry run's copy", on.ForDryRun(), false, true},
		{"a dry run's copy, as the CLI", on.ForDryRun().WithDesk("cli:agent", "").WithPRField("PR"), false, true},
	} {
		for name, err := range refusals(c.u) {
			want := c.single
			switch name {
			case "Batch":
				want = c.batch
			case "Batch's fields", "Batch's comments":
				want = false
			}
			if errors.Is(err, ErrConfirmRequired) != want {
				t.Errorf("%s: %s: %v, want refused %v", c.name, name, err, want)
			}
		}
	}
}

// Settings that cannot be read ask for the token, for an agent too.
func TestAgentUseCasesUnreadableSettings(t *testing.T) {
	bad := errors.New("bad toml")
	a := NewUseCases(Ports{RequireConfirm: func() (bool, error) { return false, bad }}, nil).ForAgents()
	if err := a.For(AgentCall{By: "mcp:x"}).Relations(time.Now).Required(); !errors.Is(err, ErrConfirmRequired) {
		t.Errorf("fields: %v", err)
	}
	if _, err := a.ConfirmRequired(); !errors.Is(err, bad) {
		t.Errorf("ConfirmRequired: %v", err)
	}
	if on, err := NewUseCases(Ports{}, nil).ForAgents().ConfirmRequired(); on || err != nil {
		t.Errorf("without settings: %v, %v", on, err)
	}
}

// An agent's use cases never write as a person: a writer that is not an agent's is MCP's.
func TestAgentUseCasesWriter(t *testing.T) {
	a := NewUseCases(Ports{}, nil).ForTUI("").ForAgents()
	for by, want := range map[string]string{
		"mcp:claude-code": "mcp:claude-code", "mcp": "mcp", "cli:agent": "cli:agent",
		"": "mcp", "tui": "mcp", "web": "mcp", "cli": "mcp", "system": "mcp", "tui ": "mcp", "mcpx": "mcp",
	} {
		if got := a.For(AgentCall{By: by, BackupDir: "b"}); got.deskBy != want || got.backupDir != "b" {
			t.Errorf("%q writes as %q (backups %q), want %q", by, got.deskBy, got.backupDir, want)
		}
	}
}

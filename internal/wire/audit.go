package wire

import (
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/settings"
)

// processAudit is the record of the writes of this process (Issue #190): the store, the
// sync and the entry points write to it. It reads [audit] at every line, so a running TUI
// or MCP server follows a change of config.toml. Its entry point is the CLI's until the
// process says it is the TUI or an MCP server (Log.SetEntry).
var processAudit = audit.New(CLIActor(), loadAudit)

// Audit is the record of the writes of this process (the entry points tell what it could
// not write: design.md 5).
func Audit() *audit.Log { return processAudit }

// loadAudit is [audit] of config.toml as it is now; a config.toml that cannot be read is
// the error (the Log then uses the [audit] it last read).
func loadAudit() (settings.AuditConfig, error) {
	c, err := config.Load()
	if err != nil {
		return settings.AuditConfig{}, err
	}
	return c.Audit, nil
}

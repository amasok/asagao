// Package archtest checks the direction of the dependencies between the packages of this
// module, as docs/design/architecture.md ("依存の決まり") lays it out. It has only test
// files, so nothing imports it.
//
// This file holds the tables: which layer each package is in, which adapters and entry
// points may import each other, where each external module may be used, and the
// violations let through for now (allowed: none since the end of Issue #69's migration).
// deps_test.go reads the module with `go list` and checks it against these tables.
//
// When a check fails:
//   - A new package: add it to layers (architecture.md, "パッケージごとの置き場所").
//   - A new external module: add it to external with the packages that may use it
//     (ADR 0004). Only adapters and entry points may use one.
//   - A new import that breaks a rule: move the code instead of adding to allowed.
//   - An unused external entry: the package no longer uses the module, so delete it.
//   - A stale allowance: the violation is gone, so delete its line from allowed and mark
//     the row in architecture.md ("今の import と、それぞれの扱い") as done. (allowed is
//     empty now; keep it so.)
package archtest

// layer is one of the layers of docs/design/architecture.md ("層").
type layer string

const (
	layerDomain  layer = "domain"  // rule 1: the standard library and other domain packages
	layerApp     layer = "app"     // rule 2: domain, shared types, termsafe
	layerAdapter layer = "adapter" // rule 3: domain, shared types, termsafe, its own external modules
	layerEntry   layer = "entry"   // rules 4 and 5: app, domain, shared types, termsafe, entryAdapters
	layerWire    layer = "wire"    // rule 6: anything
	layerShared  layer = "shared"  // types only (asana/model, readmodel): the standard library
	layerCommon  layer = "common"  // termsafe, xdg: the standard library only
	layerTest    layer = "test"    // packages with only tests: nothing may import them
	// testguard and testsupport/... (the fake services, Issue #111): the standard library
	// and other test support packages only, imported by tests (testguard by the tests of
	// every package, guard_test.go) and by nothing else.
	layerTestSupport layer = "testsupport"
)

// layers assigns every package of the module to a layer. A key ending in "/..." covers the
// directory and everything below it. Packages that do not exist yet (asana/model,
// readmodel, wire) are listed so that they land in the right layer when they are made.
var layers = map[string]layer{
	"internal/domain/...": layerDomain,
	"internal/dates":      layerDomain,
	// The two display languages and their pairs of text (#184): standard library only, so
	// every layer can use them.
	"internal/i18n": layerDomain,

	"internal/app":  layerApp,
	"internal/sync": layerApp,
	// GitHub's provider (#104): like the sync, through its own ports.
	"internal/ghsync": layerApp,

	"internal/store":           layerAdapter,
	"internal/asana":           layerAdapter,
	"internal/auth":            layerAdapter,
	"internal/auth/tokenstore": layerAdapter,
	"internal/richtext":        layerAdapter,
	"internal/config":          layerAdapter,
	"internal/imageview":       layerAdapter,
	"internal/browser":         layerAdapter,
	"internal/gitrepo":         layerAdapter,
	// The agent's command of [agent] (#173): the entry points ask through it, not os/exec.
	"internal/agentask": layerAdapter,
	// The user's own command of [explain] (#445): the TUI and the cli run it through it, not
	// os/exec; the other entry points do not import it (TestOnlyTheTUIAndCLIRunExplain).
	"internal/explain": layerAdapter,
	// The clipboard's commands (pbcopy, wl-copy, xclip, xsel; #287): the TUI copies through
	// it, not os/exec.
	"internal/clipboard": layerAdapter,
	// GitHub's GraphQL client and `gh auth token` (#104): left to the wiring, not imported
	// by the entry points (it is not in entryAdapters).
	"internal/github": layerAdapter,
	// The key that signs the user's approvals of the agents' writes, and the list of the
	// revoked ones (#246): left to the wiring, which gives it to app and sync as ports.
	"internal/approvalkey": layerAdapter,
	// asagao web's lock, its socket for `web open` and starting it in the background
	// (#247): the only one that starts asagao itself with os/exec for asagao web.
	"internal/webctl": layerAdapter,
	// The TUIs' sockets (#297): asagao open and MCP hand a running TUI a place to open. The
	// cli joins it to the TUI; the TUI does not import it (tuiForbidden).
	"internal/tuictl": layerAdapter,
	// The Chrome extension's files, and what lets Chrome call asagao (#367): written, removed
	// and looked at by asagao chrome.
	"internal/chromesetup": layerAdapter,
	// Character and line differences for the approval view (#290): pure, but splits text
	// into graphemes with uax29, so it is an adapter the entry points may use.
	"internal/textdiff": layerAdapter,
	// Whether a process that ran before still runs (#372): agent wait --parent.
	"internal/procid": layerAdapter,

	"internal/asana/model":  layerShared,
	"internal/github/model": layerShared,
	"internal/readmodel":    layerShared,
	"internal/ui/format":    layerShared,
	"internal/settings":     layerShared,
	"internal/repoctx":      layerShared,
	// The record of the writes (#190): who writes is carried in the context from the entry
	// points to the store and the push, so every layer that writes imports it; it appends
	// through privfile and reads [audit] through a function the wiring gives.
	"internal/audit": layerShared,

	"internal/termsafe": layerCommon,
	"internal/xdg":      layerCommon,
	"internal/privfile": layerCommon,
	// Giving up on a request that stopped making progress: the standard library only.
	"internal/netlimit": layerCommon,
	// The environment of the commands asagao runs, without its secrets (childenv_test.go).
	"internal/childenv": layerCommon,
	// The passkeys' checks (Issue #247): the standard library only, no file nor network.
	"internal/webauthn": layerCommon,

	// The real-Asana check drives the asagao binary from outside: standard library only.
	"scripts/realcheck": layerCommon,

	"internal/tui":       layerEntry,
	"internal/cli":       layerEntry,
	"internal/mcpserver": layerEntry,
	// The browser's entry point (Issue #247): the TUI's registration of a passkey, then
	// asagao web (openspec/changes/web-passkey-approval design.md 1 章).
	"internal/webui": layerEntry,
	// The Chrome extension's host (Issue #367): answers the extension from the store, and
	// only reads it (chromehost_test.go, ADR 0013).
	"internal/chromehost": layerEntry,

	"internal/wire": layerWire,
	"cmd/asagao":    layerWire,
	// The made-up data for the screenshots of the documentation writes a new store directly.
	"scripts/demodata": layerWire,

	"internal/archtest": layerTest,

	"internal/testguard":       layerTestSupport,
	"internal/testsupport/...": layerTestSupport,
}

// adapterExceptions are the adapters that may import other adapters (rule 3): the parts of
// authentication, and their settings.
var adapterExceptions = map[string][]string{
	"internal/auth":            {"internal/auth/tokenstore", "internal/config", "internal/browser"},
	"internal/auth/tokenstore": {"internal/config"},
	// The TUIs' sockets use asagao web's private folder, stale socket and peer checks (#297).
	"internal/tuictl": {"internal/webctl"},
}

// tuiForbidden are the adapters the TUI does not import, though other entry points may
// (#297, design-socket.md 2.2): the cli joins the TUI's socket to the TUI by a function, so
// the TUI's model holds no socket nor its folder.
var tuiForbidden = []string{"internal/tuictl", "internal/webctl"}

// displayOnly are the shared packages that hold only how the front ends word things. The
// adapters do not import them (Issue #82): the store keeps values (readmodel's, domain's),
// not display text, so rewording the display does not change what it reads back.
var displayOnly = []string{"internal/ui/format"}

// entryAdapters are the adapters that entry points may import (rule 4). store, asana,
// config and tokenstore are left to the wiring.
var entryAdapters = []string{"internal/auth", "internal/richtext", "internal/imageview", "internal/browser", "internal/gitrepo", "internal/agentask", "internal/clipboard", "internal/webctl", "internal/textdiff", "internal/tuictl", "internal/chromesetup", "internal/procid", "internal/explain"}

// entryExecFiles are the files of the entry points that may import os/exec: the cli starts
// the TUI, an editor and asagao itself with it. Git is run by internal/gitrepo (#112), and
// any other command goes to an adapter too.
var entryExecFiles = []string{"internal/cli/tui.go", "internal/cli/brief.go"}

// entryToEntry are the entry points that may import other entry points (rule 5): cli starts
// the TUI, the MCP server and the Chrome extension's host.
var entryToEntry = map[string][]string{
	"internal/cli": {"internal/tui", "internal/mcpserver", "internal/chromehost"},
}

// external lists, for each external module, the packages that may import it directly
// (rule 7, ADR 0004, and the "使ってよい外部ライブラリ" column of architecture.md). Only
// adapters and entry points may appear here; domain, app, shared and common packages may
// not use an external module even indirectly. Each entry must be in use: when a package stops
// using a module, delete it here, so that the permission does not stay behind.
var external = map[string][]string{
	"modernc.org/sqlite":              {"internal/store"},
	"golang.org/x/sys":                {"internal/auth/tokenstore", "internal/store", "internal/imageview", "internal/mcpserver", "internal/webctl", "internal/tuictl", "internal/procid"},
	"golang.org/x/term":               {"internal/imageview", "internal/cli"},
	"golang.org/x/text":               {"internal/mcpserver", "internal/richtext"}, // file names compared as macOS does (#126); words found whatever their width and case (#328)
	"github.com/zalando/go-keyring":   {"internal/auth/tokenstore"},
	"github.com/pelletier/go-toml/v2": {"internal/config"},
	"github.com/yuin/goldmark":        {"internal/richtext", "internal/tui"}, // tui: only what glamour draws from, to mark where a line of Japanese may end (markdownwrap.go)
	"golang.org/x/net":                {"internal/richtext"},
	"golang.org/x/oauth2":             {"internal/auth"},

	"charm.land/bubbletea/v2":               {"internal/tui", "internal/cli"},
	"charm.land/bubbles/v2":                 {"internal/tui"},
	"charm.land/lipgloss/v2":                {"internal/tui"},
	"charm.land/glamour/v2":                 {"internal/tui"},
	"github.com/charmbracelet/x/ansi":       {"internal/tui"},
	"github.com/charmbracelet/colorprofile": {"internal/tui"},      // the terminal's color profile for card colors (#268)
	"github.com/clipperhouse/uax29/v2":      {"internal/textdiff"}, // graphemes for the approval diff (#290)
	"github.com/mattn/go-runewidth":         {"internal/cli"},
	"github.com/spf13/cobra":                {"internal/cli"},

	"github.com/modelcontextprotocol/go-sdk": {"internal/mcpserver", "internal/cli"},
	"github.com/google/jsonschema-go":        {"internal/mcpserver"}, // search_tasks' input schema (#236)
}

// violation is an import that breaks a rule. To is a package of this module, or the path
// of an external module.
type violation struct {
	From, To string
	Why      string // the rule it breaks; in allowed, the stage that removes it and how
}

// allowed are the violations that are let through for now, each with the stage that
// removes it. The migration of Issue #69 removed them all (the last one, sync → store, in
// e1), so the list is empty, as ADR 0007 makes it the condition for the end of the
// migration. Keep it so: move the code rather than add a line here. The check fails on a
// violation that is not listed here, and on a line here that no longer happens, so that a
// fixed violation cannot come back.
//
// The imports that the rules allow (the rows of architecture.md, "今の import と、それぞれの
// 扱い", marked "許す") are not here: layers, adapterExceptions, entryAdapters and
// entryToEntry let them through.
var allowed = []violation{}

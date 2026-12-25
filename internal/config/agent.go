package config

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// validateAgent checks [agent] (Issue #173, design.md 2 章): one of command and exchange_dir,
// a command that is argv (no empty one, no NUL, the first word a bare name or an absolute
// path), a timeout within the bounds, and sbx exec with -i and without -t.
func validateAgent(a settings.AgentConfig) error {
	if a.Command != nil && a.ExchangeDir != "" {
		return i18n.Errorf(tAgentBoth)
	}
	if a.Command != nil {
		if err := validateAgentCommand(a.Command); err != nil {
			return err
		}
	}
	if d := a.ExchangeDir; d != "" {
		if strings.ContainsRune(d, 0) {
			return i18n.Errorf(tExchangeNUL)
		}
		if !strings.HasPrefix(d, "~/") && !filepath.IsAbs(d) {
			return i18n.Errorf(tExchangeNotAbs, d)
		}
	}
	if a.Timeout != "" {
		d, err := time.ParseDuration(a.Timeout)
		if err != nil {
			return i18n.Errorf(tTimeoutNotDuration, a.Timeout)
		}
		if d < settings.MinAgentTimeout || d > settings.MaxAgentTimeout {
			return i18n.Errorf(tTimeoutRange, a.Timeout, settings.MinAgentTimeout, settings.MaxAgentTimeout)
		}
	}
	return nil
}

func validateAgentCommand(argv []string) error {
	if err := validateArgv("agent.command", argv); err != nil {
		return err
	}
	if filepath.Base(argv[0]) == "sbx" {
		return checkSbx(argv[1:])
	}
	return nil
}

// validateArgv checks a command written as argv in the settings (key says which, at the
// start of the error: "agent.command", "explain.command"): not empty, no NUL in a word,
// and the first word a bare name (looked up in PATH), an absolute path or ~/….
func validateArgv(key string, argv []string) error {
	if len(argv) == 0 {
		return i18n.Errorf(tCommandEmpty, key)
	}
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return i18n.Errorf(tCommandNUL, key)
		}
	}
	name := argv[0]
	switch {
	case strings.TrimSpace(name) == "":
		return i18n.Errorf(tCommandNameEmpty, key)
	case strings.HasPrefix(name, "~/") && len(name) > 2, filepath.IsAbs(name):
	case strings.ContainsRune(name, '/'):
		return i18n.Errorf(tCommandNamePath, key, name)
	}
	return nil
}

// sbxValueFlags are the flags of sbx exec that take a value (skipped with it).
var sbxValueFlags = map[string]bool{"env": true, "env-file": true, "user": true, "workdir": true, "detach-keys": true}

// checkSbx checks the flags of `sbx exec` between "exec" and SANDBOX (its first positional
// argument): -i must be there (the question goes in by the standard input) and -t must
// not (the answer would have the terminal's control in it). The global flags before exec
// and the command run inside (after SANDBOX) are not looked at.
func checkSbx(args []string) error {
	// The global flags before exec (--no-input, -D, --cloud) take no value. A global flag
	// with a value would have it read as the subcommand: then exec is not found and nothing
	// is checked (sbx itself still refuses what it does not know).
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		i++
	}
	if i >= len(args) || args[i] != "exec" {
		return nil // not exec: nothing of this is known
	}
	interactive, tty := false, false
	for i++; i < len(args); i++ {
		a := args[i]
		if a == "--" || a == "-" || !strings.HasPrefix(a, "-") {
			break // SANDBOX
		}
		if long, ok := strings.CutPrefix(a, "--"); ok {
			name, val, hasVal := strings.Cut(long, "=")
			on := !hasVal
			if hasVal {
				on, _ = strconv.ParseBool(val)
			}
			switch {
			case name == "interactive":
				interactive = on
			case name == "tty":
				tty = on
			case sbxValueFlags[name] && !hasVal:
				i++
			}
			continue
		}
		short := a[1:]
		for j := 0; j < len(short); j++ {
			switch short[j] {
			case 'i':
				interactive = true
			case 't':
				tty = true
			case 'e', 'u', 'w': // the rest of the word, or the next one, is the value
				if j == len(short)-1 {
					i++
				}
				j = len(short)
			}
		}
	}
	if tty {
		return i18n.Errorf(tSbxTTY)
	}
	if !interactive {
		return i18n.Errorf(tSbxNoInteractive)
	}
	return nil
}

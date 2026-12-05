package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/settings"
)

// validateAgent checks [agent] (Issue #173, design.md 2 章): one of command and exchange_dir,
// a command that is argv (no empty one, no NUL, the first word a bare name or an absolute
// path), a timeout within the bounds, and sbx exec with -i and without -t.
func validateAgent(a settings.AgentConfig) error {
	if a.Command != nil && a.ExchangeDir != "" {
		return errors.New("agent: command と exchange_dir は、どちらか 1 つにしてください")
	}
	if a.Command != nil {
		if err := validateAgentCommand(a.Command); err != nil {
			return err
		}
	}
	if d := a.ExchangeDir; d != "" {
		if strings.ContainsRune(d, 0) {
			return errors.New("agent.exchange_dir: NUL を含められません")
		}
		if !strings.HasPrefix(d, "~/") && !filepath.IsAbs(d) {
			return fmt.Errorf("agent.exchange_dir: %q は絶対パスか ~/ で始まるパスにしてください", d)
		}
	}
	if a.Timeout != "" {
		d, err := time.ParseDuration(a.Timeout)
		if err != nil {
			return fmt.Errorf("agent.timeout: %q は時間ではありません (例: \"5m\")", a.Timeout)
		}
		if d < settings.MinAgentTimeout || d > settings.MaxAgentTimeout {
			return fmt.Errorf("agent.timeout: %s は %s〜%s にしてください", a.Timeout, settings.MinAgentTimeout, settings.MaxAgentTimeout)
		}
	}
	return nil
}

func validateAgentCommand(argv []string) error {
	if len(argv) == 0 {
		return errors.New("agent.command: 空です (コマンドと引数を配列で書いてください)")
	}
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return errors.New("agent.command: 引数に NUL を含められません")
		}
	}
	name := argv[0]
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("agent.command: 先頭 (動かすコマンド) が空です")
	case strings.HasPrefix(name, "~/") && len(name) > 2, filepath.IsAbs(name):
	case strings.ContainsRune(name, '/'):
		return fmt.Errorf("agent.command: 先頭の %q は、名前だけ (PATH から探す) か絶対パスにしてください", name)
	}
	if filepath.Base(name) == "sbx" {
		return checkSbx(argv[1:])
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
		return errors.New("agent.command: sbx exec に -t は使えません (答えに端末の制御が混ざるため)")
	}
	if !interactive {
		return errors.New("agent.command: sbx exec には -i が要ります (標準入力を中に渡すため)")
	}
	return nil
}

// agentRefusedText is why [agent] command is not used when config.toml can be written by
// someone else.
const agentRefusedText = "設定ファイルをほかの人が書けるので [agent] command を使いません"

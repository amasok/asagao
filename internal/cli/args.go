package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// annParent marks a command that only groups others (task, comment, ...): with no
// arguments it prints its help, with one it says the subcommand is unknown (Issue #212).
const annParent = "asagao/parent"

// maxArgsProbe is how many more arguments argsError tries before it calls the arguments too many.
const maxArgsProbe = 16

var (
	// (cobra's own words for an unknown command stay as they are, as the root's do.)
	tUnknownCommand = i18n.New("%s\n\n使い方は %s --help で確かめられます。",
		"%s\n\nRun '%s --help' for usage.")
	tArgsMissing = i18n.New("%s には %s が要ります（%s --help）",
		"%s needs %s (see %s --help)")
	tArgsTooMany = i18n.NewN("%s が受けつける引数は %s です（%d 個渡されました。%s --help）",
		"%s takes %s (got %d argument; see %s --help)",
		"%s takes %s (got %d arguments; see %s --help)")
	tArgsNone = i18n.New("%s は引数を受けつけません（%q が渡されました。%s --help）",
		"%s takes no arguments (got %q; see %s --help)")
)

// guardCommands walks the commands under root (not root itself, whose own check already
// says a command is unknown) and makes their errors about arguments plain (Issue #212):
//   - a command that only groups others ends with an error naming the unknown subcommand
//     (with cobra's suggestions) instead of printing its help with success;
//   - a wrong count of arguments says what the command needs (its Use) and points to --help,
//     in the display language.
func (a *app) guardCommands(root *cobra.Command) {
	for _, c := range root.Commands() {
		a.guardCommand(c)
	}
}

func (a *app) guardCommand(cmd *cobra.Command) {
	switch {
	case cmd.HasSubCommands() && !cmd.Runnable():
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}
		cmd.Annotations[annParent] = "1"
		// It runs now (to refuse arguments), but takes no flags of its own: the usage keeps
		// to "asagao task" and "asagao task [command]".
		cmd.DisableFlagsInUseLine = true
		cmd.Args = a.unknownSubcommand
		cmd.RunE = func(c *cobra.Command, _ []string) error { return c.Help() }
	case cmd.HasSubCommands() && cmd.Args == nil:
		// A command that runs and has subcommands too (sync) took any word as an argument:
		// `asagao sync extra` synced. A word that is not a subcommand is unknown.
		cmd.Args = a.unknownSubcommand
	case cmd.Args != nil:
		check := cmd.Args
		cmd.Args = func(c *cobra.Command, args []string) error {
			if err := check(c, args); err != nil {
				a.decideErrorLang()
				return argsError(c, check, args)
			}
			return nil
		}
	}
	for _, c := range cmd.Commands() {
		a.guardCommand(c)
	}
}

// unknownSubcommand refuses any argument of a command that only groups others, as cobra's
// root does: `unknown command "lst" for "asagao task"` and the names like it.
func (a *app) unknownSubcommand(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	a.decideErrorLang()
	msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2 // (cobra's own default, set where it suggests)
	}
	if s := cmd.SuggestionsFor(args[0]); len(s) > 0 {
		msg += "\n\nDid you mean this?\n\t" + strings.Join(s, "\n\t")
	}
	return i18n.Errorf(tUnknownCommand, msg, cmd.CommandPath())
}

// argsError is the error for args that check refused: what cmd needs (the words after its
// name in Use) and where its help is.
func argsError(cmd *cobra.Command, check cobra.PositionalArgs, args []string) error {
	path := cmd.CommandPath()
	if check(cmd, nil) == nil && check(cmd, []string{"x"}) != nil {
		return i18n.Errorf(tArgsNone, path, args[0], path)
	}
	want := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cmd.Use), cmd.Name()))
	// Too few when some more arguments would do (the checks only count them).
	more := append([]string{}, args...)
	for range maxArgsProbe {
		more = append(more, "x")
		if check(cmd, more) == nil {
			return i18n.Errorf(tArgsMissing, path, want, path)
		}
	}
	return i18n.ErrorfN(tArgsTooMany, len(args), path, want, len(args), path)
}

// decideErrorLang decides the display language for an error about the arguments, which
// cobra checks before the root's PersistentPreRunE decides it. A setting it cannot read
// is left to the environment.
func (a *app) decideErrorLang() {
	cfg := settings.Config{}
	if a.wiring.LoadSettings != nil {
		if c, err := a.wiring.LoadSettings(); err == nil {
			cfg = c
		}
	}
	a.decideLang(cfg)
}

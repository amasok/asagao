package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
)

// tUsageHint is the hint of an unknown command and of a wrong flag: where the help is.
var tUsageHint = i18n.New("使い方は %s --help で確かめられます。", "Run '%s --help' for usage.")

// run runs the command line args and returns the exit code (#216, design 4.2): 0 on
// success, 1 on an error, written to stderr as `error: …`, or with --json as one line of
// JSON ({"error", "hint"}), the last line of stderr.
func run(w Wiring, args []string, stdout, stderr io.Writer) int {
	return runApp(&app{wiring: w}, args, stdout, stderr)
}

func runApp(a *app, args []string, stdout, stderr io.Writer) int {
	if args == nil {
		args = []string{} // (nil makes cobra read os.Args)
	}
	root := newRoot(a)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.ExecuteContext(context.Background())
	if err == nil {
		return 0
	}
	if a.json || (a.flagErr && jsonInArgs(args)) {
		msg, hint := errorFields(err)
		writeErrorJSON(stderr, msg, hint)
	} else {
		fmt.Fprintln(stderr, "error:", termsafe.String(cliMessage(err)))
	}
	return exitCode(err) // (1, or a command's own: asagao web's 2)
}

// jsonInArgs reports whether a true --json is among the arguments before "--", for an error
// of the flags, which stops before --json is set (design 4.4). The last of them counts, as
// it does for the flag. (Only then: with the flags parsed, a --json that is the value of
// another flag is not one.)
func jsonInArgs(args []string) bool {
	on := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" {
			on = true
		} else if v, ok := strings.CutPrefix(arg, "--json="); ok {
			b, err := strconv.ParseBool(v)
			on = err == nil && b
		}
	}
	return on
}

// errorFields are the error and the hint of err's JSON: the error as the text says it
// (cliMessage) without the hint, which goes on its own.
func errorFields(err error) (msg, hint string) {
	msg = cliMessage(err)
	var h *hintError
	if errors.As(err, &h) {
		l := i18n.Default() // (the language cliMessage writes in)
		if full := h.Error(); full != "" && strings.Contains(msg, full) {
			msg = strings.Replace(msg, full, h.what(l), 1)
			hint = h.Hint(l)
		} // (else the error was said in other words: it stays whole, with no hint twice)
	}
	return msg, hint
}

type errorJSON struct {
	Error string `json:"error"`
	Hint  string `json:"hint,omitempty"`
}

// writeErrorJSON writes {"error", "hint"} on one line to w, with the terminal control
// characters that JSON leaves raw escaped (termsafe.JSON, as writeSafeJSON): the error can
// carry a name or an answer from Asana.
func writeErrorJSON(w io.Writer, msg, hint string) {
	b, err := json.Marshal(errorJSON{Error: msg, Hint: hint})
	var line bytes.Buffer
	if err == nil {
		if out, ok := termsafe.JSON(b, ""); ok && json.Compact(&line, out) == nil {
			line.WriteByte('\n')
			_, _ = w.Write(line.Bytes())
			return
		}
	}
	// (not reached: json.Marshal of two strings does not fail, nor its output termsafe.JSON)
	b, _ = json.Marshal(errorJSON{Error: termsafe.String(msg), Hint: termsafe.String(hint)})
	fmt.Fprintln(w, string(b))
}

// hintError is an error with a hint, what to do next (design 4.3), which the JSON of an
// error gives apart. The text says the error and the hint joined by sep (as the one
// sentence it was before), or the error alone when the hint is only for the JSON (no sep).
type hintError struct {
	err      error
	sep      i18n.Text
	hint     i18n.Text
	hintArgs []any
}

// Separators of the error and the hint in the text.
var (
	sepYes      = i18n.New("。", "; ")
	sepSentence = i18n.New("。", ". ")
	sepPara     = i18n.New("\n\n", "\n\n")
)

func (e *hintError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error as the text says it (i18n.Localizer).
func (e *hintError) Localize(l i18n.Lang) string {
	s := e.what(l)
	if sep := e.sep.In(l); sep != "" {
		s += sep + e.Hint(l)
	}
	return s
}

func (e *hintError) what(l i18n.Lang) string { return i18n.Message(l, e.err) }

// Hint is what to do next, in l.
func (e *hintError) Hint(l i18n.Lang) string { return e.hint.F(l, e.hintArgs...) }

func (e *hintError) Unwrap() error { return e.err }

// yesError is the error of a command that needs --yes: what it would do (what with args),
// and the hint how to go ahead, joined in the text as "。" or "; ". The names among args are
// put on one line.
func yesError(what, hint i18n.Text, args ...any) error {
	return &hintError{err: i18n.Errorf(what, oneLineArgs(args)...), sep: sepYes, hint: hint}
}

// oneLineArgs is args with each text on one line (oneLine).
func oneLineArgs(args []any) []any {
	out := slices.Clone(args)
	for i, a := range out {
		if s, ok := a.(string); ok {
			out[i] = oneLine(s)
		}
	}
	return out
}

// yesErrorN is yesError whose what is counted (i18n.ErrorfN).
func yesErrorN(what i18n.Text, n int, hint i18n.Text, args ...any) error {
	return &hintError{err: i18n.ErrorfN(what, n, oneLineArgs(args)...), sep: sepYes, hint: hint}
}

// rootArgs refuses any argument of the root as the groups do (unknownSubcommand): cobra's
// words (`unknown command "x" for "asagao"`), the names like it, and where the help is.
func (a *app) rootArgs(cmd *cobra.Command, args []string) error {
	return a.unknownSubcommand(cmd, args)
}

// usageHint gives err the hint where cmd's help is, in the JSON alone: the text stays the
// error's (a wrong flag, the root's unknown command).
func usageHint(err error, cmd *cobra.Command) error {
	return &hintError{err: err, hint: tUsageHint, hintArgs: []any{cmd.CommandPath()}}
}

// Package childenv is the environment of the commands asagao runs (git, gh, op, open...):
// its own, without its secrets, which none of them needs. Whatever they start in turn (a
// browser, a credential helper) would inherit them.
package childenv

import (
	"os"
	"slices"
	"strings"
)

// Secrets are the variables that hold asagao's own secrets.
var Secrets = []string{"ASANA_TOKEN", "ASANA_CLIENT_SECRET"}

// Environ is os.Environ without Secrets. What is another command's own (GH_TOKEN,
// OP_SERVICE_ACCOUNT_TOKEN) stays.
func Environ() []string { return Without(os.Environ()) }

// Without is environ without Secrets.
func Without(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if name, _, _ := strings.Cut(kv, "="); !Secret(name) {
			out = append(out, kv)
		}
	}
	return out
}

// Secret reports whether the variable name holds a secret of asagao's (in any case, as
// some systems take it).
func Secret(name string) bool { return slices.Contains(Secrets, strings.ToUpper(name)) }

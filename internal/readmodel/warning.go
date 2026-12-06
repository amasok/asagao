package readmodel

import (
	"encoding/json"

	"github.com/amasok/asagao/internal/i18n"
)

// Warning is what a sync or a send has to say without stopping (Issue #184): a pair of
// text and its arguments, as i18n.Errorf takes them, written in the language of whoever
// shows it (In). An error argument is written in that language too.
type Warning struct{ e *i18n.Error }

// NewWarning makes a warning of t and args.
func NewWarning(t i18n.Text, args ...any) Warning {
	return Warning{&i18n.Error{Text: t, Args: args}}
}

// In writes the warning in l.
func (w Warning) In(l i18n.Lang) string {
	if w.e == nil {
		return ""
	}
	return w.e.Localize(l)
}

// String writes the warning in i18n.Default().
func (w Warning) String() string { return w.In(i18n.Default()) }

// MarshalJSON writes the warning as a string in i18n.Default() (the entry points' language):
// the JSON output keeps "warnings" a list of strings.
func (w Warning) MarshalJSON() ([]byte, error) { return json.Marshal(w.String()) }

// Same reports whether w and o say the same.
func (w Warning) Same(o Warning) bool {
	return w.In(i18n.Ja) == o.In(i18n.Ja) && w.In(i18n.En) == o.In(i18n.En)
}

// HasWarning reports whether ws has one that says the same as w.
func HasWarning(ws []Warning, w Warning) bool {
	for _, x := range ws {
		if x.Same(w) {
			return true
		}
	}
	return false
}

// WarningsIn writes ws in l.
func WarningsIn(l i18n.Lang, ws []Warning) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.In(l)
	}
	return out
}

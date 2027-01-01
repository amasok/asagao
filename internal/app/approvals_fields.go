package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/readmodel"
)

// A custom field's value as an approval shows it: what is sent, not only the text a screen
// has for it. A field shows a number rounded, and two options or two people may have one
// name, so what was approved would not be told from what is sent.

// approvalFieldText is value v of a field of type typ (a custom field's, or a GitHub
// field's) as an approval shows it, before or after: a number as it is, an option or a
// person by its name and its gid (as ApprovalCreateItems gives a create's), a text and a
// date as they are; "" for none. names are Approvals.Names (nil: only display names it).
// display is the text kept with the value: put after it when it says something else.
func approvalFieldText(typ string, v any, display string, names map[string]string) string {
	if list, ok := v.([]string); ok {
		l := make([]any, len(list))
		for i, s := range list {
			l[i] = s
		}
		v = l
	}
	if v == nil {
		return ""
	}
	switch typ {
	case readmodel.CFNumber, readmodel.CFText, readmodel.CFDate:
		text := fieldValueText(v, func(s string) string { return s })
		if display == "" || display == text || typ == readmodel.CFDate && strings.HasPrefix(display, text) {
			return text
		}
		if n, ok := v.(float64); ok {
			if d, err := strconv.ParseFloat(display, 64); err == nil {
				if d == n { // ("0.50")
					return text
				}
				display = "≈ " + display
			}
		}
		return text + " (" + display + ")"
	}
	var known []string
	text := fieldValueText(v, func(g string) string {
		if n := names[g]; n != "" {
			known = append(known, n)
			return n + " (" + g + ")"
		}
		return g
	})
	switch {
	case display == "" || display == text || sameNames(strings.Join(known, ", "), display):
		return text
	case len(known) == 0:
		return display + " (" + text + ")"
	}
	return text + " (" + display + ")"
}

// sameNames reports whether a and b list the same names, in any order.
func sameNames(a, b string) bool {
	x, y := strings.Split(a, ", "), strings.Split(b, ", ")
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// ApprovalFieldPair is the value entry op, a change of a custom field or of a GitHub field,
// changes from (before: its value and display, or any other such pair to say as text, such
// as the one the agent wrote) and the one it sends, as approvalFieldText gives them. ok is
// false for another kind of entry.
func ApprovalFieldPair(op outbox.Op, before map[string]any, names map[string]string) (was, now string, ok bool) {
	if op.Kind != outbox.KindSetCustomField && op.Kind != outbox.KindGitHubSetField {
		return "", "", false
	}
	typ, _ := op.Payload["type"].(string)
	text := func(vals map[string]any) string {
		display, _ := vals["display"].(string)
		if _, known := vals["value"]; !known {
			return display
		}
		return approvalFieldText(typ, vals["value"], display, names)
	}
	return text(before), text(op.Payload), true
}

// ApprovalShownOp is op for the words that describe it on an approval's screen
// (format.DescribeChange): the change of a field says the value it sends. op's own payload
// is not changed.
func ApprovalShownOp(op outbox.Op, names map[string]string) outbox.Op {
	if _, now, ok := ApprovalFieldPair(op, nil, names); ok && now != "" {
		outbox.OwnPayload(&op)
		_ = outbox.MergeFields(&op, map[string]any{"display": now})
	}
	return op
}

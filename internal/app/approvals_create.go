package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
)

// What an approval's screen shows of a create's type and custom fields (Issue #280,
// design.md 4.4): the person approving it sees everything the create writes. The entry
// names the fields and their options by gid (its payload is what is signed); their names
// come from the cache (Approvals.Names, which made them safe for a terminal).

// ApprovalItem is one line of what an entry writes: a name and its value, as text (not
// yet made visible: the screen does).
type ApprovalItem struct {
	Name, Value string
}

// CreateApprovalKeys are the items of a create's payload ApprovalCreateItems shows: a
// screen lists the others as they are.
var CreateApprovalKeys = []string{"resource_subtype", "custom_fields"}

// ApprovalCreateItems are the type and the custom fields create entry op writes, in l:
// "種類: マイルストーン", then each field by its name and its value (an option or a
// person by its name), in the order of their gids. names are Approvals.Names; a gid not in
// it is shown as it is. Nil for another kind of entry.
func ApprovalCreateItems(l i18n.Lang, op outbox.Op, names map[string]string) []ApprovalItem {
	if op.Kind != outbox.KindCreateTask {
		return nil
	}
	var out []ApprovalItem
	if s, ok := op.Payload["resource_subtype"].(string); ok && s != "" {
		out = append(out, ApprovalItem{Name: tApvCreateType.In(l), Value: task.SubtypeLabel(l, s)})
	}
	fields, _ := op.Payload["custom_fields"].(map[string]any)
	name := func(g string) string {
		if n, ok := names[g]; ok && n != "" {
			return n
		}
		return g
	}
	// A value named from the cache keeps its gid beside the name: a text that happens to be
	// a gid is not shown as something else.
	value := func(g string) string {
		if n, ok := names[g]; ok && n != "" {
			return n + " (" + g + ")"
		}
		return g
	}
	for _, g := range slices.Sorted(maps.Keys(fields)) {
		out = append(out, ApprovalItem{Name: name(g), Value: fieldValueText(fields[g], value)})
	}
	return out
}

// fieldValueText is a custom field's value in Asana's form as text: an option or a person
// (a gid) by name, a date as it is.
func fieldValueText(v any, name func(string) string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return name(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = fieldValueText(e, name)
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if d, ok := x["date"].(string); ok {
			return d
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// createFieldGIDs are the gids create entry op's custom fields name: the fields, and the
// options and people of their values (to be named from the cache).
func createFieldGIDs(op outbox.Op) []string {
	fields, _ := op.Payload["custom_fields"].(map[string]any)
	var out []string
	for _, g := range slices.Sorted(maps.Keys(fields)) {
		out = append(out, g)
		switch x := fields[g].(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, e := range x {
				if s, ok := e.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

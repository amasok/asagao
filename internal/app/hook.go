package app

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"github.com/amasok/asagao/internal/domain/gid"
)

// What `asagao hook allow-local-only` decides (design.md 3 章 "許可の設定"): Claude Code
// asks before every call of an MCP tool unless it is allowed by name, and a tool's name
// cannot tell a write to the desk from one to Asana. The hook allows the calls of the
// tools that have a LocalOnlyRule (the MCP server keeps them, by its tools' names) whose
// fixed arguments, by prefix, make them work on the desk only. A tool without a rule
// (send_to_asana, copy_to_local, delete_local_project, and any tool added later until it
// is given one) is never allowed, whatever its arguments: the user is asked as usual.
// Nothing else of the input is looked at (a "desk:" in a task's notes allows nothing).
// The tools whose dry run writes nothing (update_task and the 3 comment tools, Issue #189)
// are also allowed with dry_run true and no confirm, wherever they work: then the user
// is asked once, at the write with the token.

// DefaultHookServer is the name the MCP server is registered under in the docs
// (`claude mcp add asana -- asagao mcp`).
const DefaultHookServer = "asana"

// LocalOnlyRule is what makes a call of one tool work on the desk only: Flag set to true,
// or every argument of Desk a desk gid and every argument of DeskOrAbsent left out (or
// empty) or a desk gid.
type LocalOnlyRule struct {
	Flag         string
	Desk         []string
	DeskOrAbsent []string
	// Always: every call works on the desk only (a tool that never reaches Asana).
	Always bool
	// Unless are the arguments that, given as anything but the JSON boolean false (and a
	// key that differs from one of them only in case, whatever its value), keep an Always
	// call from being allowed: what they ask (save_view's overwrite, Issue #255) is asked.
	Unless []string
	// DryRun: a call with dry_run the JSON boolean true and no confirm writes nothing
	// (Issue #189, design.md 9 章の 4), wherever it works.
	DryRun bool
	// OnlyKeys: a call with no key but these works on the desk only, whatever its target
	// (update_task's local projects of an Asana task, Issue #313 design.md 8 章).
	OnlyKeys LocalOnlyKeys
}

// LocalOnlyKeys is the input of a call that works on the desk only by its keys alone: Target
// a non-empty string, at least one of Lists an array of strings (each of them given is),
// and no other key. A key is matched exactly: one that differs from these in case is
// another key, and the call is left to the other rules.
type LocalOnlyKeys struct {
	Target string
	Lists  []string
}

// allows reports whether in is such a call (false for the zero LocalOnlyKeys).
func (k LocalOnlyKeys) allows(in map[string]any) bool {
	if k.Target == "" || len(k.Lists) == 0 {
		return false
	}
	if s, ok := in[k.Target].(string); !ok || s == "" {
		return false
	}
	lists := 0
	for key, v := range in {
		if key == k.Target {
			continue
		}
		if !slices.Contains(k.Lists, key) || !stringArray(v) {
			return false
		}
		lists++
	}
	return lists > 0
}

// stringArray reports whether v is a JSON array of strings (as encoding/json decodes one).
func stringArray(v any) bool {
	a, ok := v.([]any)
	if !ok {
		return false
	}
	for _, e := range a {
		if _, ok := e.(string); !ok {
			return false
		}
	}
	return true
}

// allows reports whether the call with input works on the desk only (or, DryRun, writes
// nothing).
func (r LocalOnlyRule) allows(in map[string]any) bool {
	if r.Always {
		return !givenAny(in, r.Unless)
	}
	if r.DryRun && dryRunOnly(in) {
		return true
	}
	if r.Flag != "" && in[r.Flag] == true {
		return true
	}
	if r.OnlyKeys.allows(in) {
		return true
	}
	if len(r.Desk) == 0 {
		return false
	}
	for _, k := range r.Desk {
		if !deskArg(in, k) {
			return false
		}
	}
	for _, k := range r.DeskOrAbsent {
		if !absentOrDesk(in, k) {
			return false
		}
	}
	return true
}

// AllowLocalOnlyCall reports whether the call of toolName (as Claude Code names it,
// "mcp__<server>__<tool>") with input works on the desk only by the tool's rule in rules,
// so that the hook may allow it without asking. server is the name the MCP server is
// registered under ("" is DefaultHookServer). prefix is the server's --tool-prefix (Issue
// #258, design.md 4.2; checked by the caller): the rules are looked up by what follows
// "mcp__<server>__<prefix>", and a name without the prefix is never allowed (that server
// cannot be called by it). "" is no prefix.
func AllowLocalOnlyCall(rules map[string]LocalOnlyRule, server, prefix, toolName string, input map[string]any) bool {
	if server == "" {
		server = DefaultHookServer
	}
	tool, ok := strings.CutPrefix(toolName, "mcp__"+server+"__"+prefix)
	if !ok || input == nil {
		return false
	}
	rule, ok := rules[tool]
	return ok && rule.allows(input)
}

// givenAny reports whether in has one of keys as anything but the JSON boolean false, or a
// key that differs from one of them only in case (a reader that matches keys in any case,
// as encoding/json does, would take it for that one).
func givenAny(in map[string]any, keys []string) bool {
	for k, v := range in {
		for _, key := range keys {
			if k == key && v != false || k != key && strings.EqualFold(k, key) {
				return true
			}
		}
	}
	return false
}

// dryRunOnly reports whether in asks a dry run alone: dry_run is the JSON boolean true (not
// "true"), and there is no confirm, nor a key that differs from dry_run or confirm only in
// case (the MCP server reads the keys case-sensitively, but a reader that does not would
// take them for these).
func dryRunOnly(in map[string]any) bool {
	if in["dry_run"] != true {
		return false
	}
	for k := range in {
		if k == "dry_run" {
			continue
		}
		if strings.EqualFold(k, "dry_run") || strings.EqualFold(k, "confirm") {
			return false
		}
	}
	return true
}

// DuplicateKeys reports whether the JSON b has an object with a key given twice (anywhere
// in it), or is not JSON: readers differ on which of the two counts, so the hook allows
// nothing for it.
func DuplicateKeys(b []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var walk func() bool // reads one value; false: a key given twice, or bad JSON
	walk = func() bool {
		t, err := dec.Token()
		if err != nil {
			return false
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				k, err := dec.Token()
				key, ok := k.(string)
				if err != nil || !ok || seen[key] {
					return false
				}
				seen[key] = true
				if !walk() {
					return false
				}
			}
			_, err = dec.Token() // '}'
			return err == nil
		case json.Delim('['):
			for dec.More() {
				if !walk() {
					return false
				}
			}
			_, err = dec.Token() // ']'
			return err == nil
		}
		return true
	}
	if !walk() {
		return true
	}
	_, err := dec.Token()
	return err != io.EOF // something after the value
}

// deskArg reports whether argument key is a string that starts with the desk prefix.
func deskArg(in map[string]any, key string) bool {
	s, ok := in[key].(string)
	return ok && strings.HasPrefix(s, gid.DeskPrefix)
}

// absentOrDesk reports whether argument key is not given (or empty), or is a desk gid.
func absentOrDesk(in map[string]any, key string) bool {
	v, ok := in[key]
	if !ok || v == nil || v == "" {
		return true
	}
	return deskArg(in, key)
}

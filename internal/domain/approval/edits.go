package approval

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
)

// Edits is the edits column of an approval (Issue #294, design-edit.md 4 章): which write
// of a batch made each of its entries (InputN), and what a person changed before approving
// it (the agent's values, the entries taken out, who changed it when). It is read with
// termsafe (an agent wrote what it holds).
type Edits struct {
	// InputN is, by an entry's seq (as text, JSON's keys), the number (from 1) of the
	// batch's write that made it (the first one, when later writes folded into it).
	InputN map[string]int `json:"input_n,omitempty"`
	// Groups are, by an entry's seq, the groups (ValidGroup) of the batch's writes that
	// made it (sorted, each once): taking one entry of a group out takes the group out.
	Groups map[string][]string `json:"groups,omitempty"`
	// Entries are, by seq, the agent's values of the fields a person changed.
	Entries map[string]EntryEdit `json:"entries,omitempty"`
	// Excluded are the entries a person took out, as the agent wrote them.
	Excluded []ExcludedEntry `json:"excluded,omitempty"`
	// AddedRows are the entries a person added (by seq; design-fields.md 6.3): no agent
	// wrote them. One taken out is dropped from here, not kept in Excluded.
	AddedRows []int `json:"added_rows,omitempty"`
	// Kept is, by seq, what the store's cache showed that the entry (its payload and base)
	// does not hold, to show it again (Issue #407). It is for the local display only: it is
	// neither sent nor in the fingerprint.
	Kept map[string]map[string]any `json:"kept,omitempty"`
	// History is who changed it and when (up to MaxEditHistory, the oldest dropped).
	History []EditStep `json:"history,omitempty"`
}

// MaxEditHistory is how many steps Edits.History keeps.
const MaxEditHistory = 100

// EntryEdit is what a person changed of one entry (payload keys): the agent's value of
// each field changed or removed (AgentAfter), the fields removed (Removed: not sent, the
// agent's value kept in AgentAfter) and those added (Added: the agent wrote none).
type EntryEdit struct {
	AgentAfter map[string]any `json:"agent_after,omitempty"`
	Removed    []string       `json:"removed,omitempty"`
	Added      []string       `json:"added,omitempty"`
}

// Empty reports whether e records nothing.
func (e EntryEdit) Empty() bool {
	return len(e.AgentAfter) == 0 && len(e.Removed) == 0 && len(e.Added) == 0
}

// Touch records a person's change of payload key k of an entry: it held had (has: whether
// it held a value) and now holds to (holds: whether it holds one); same compares two
// values. The agent's value is kept the first time; a field back at the agent's value (or
// an added field removed again) is no longer recorded (design-fields.md 6.3).
func (e *EntryEdit) Touch(k string, had any, has bool, to any, holds bool, same func(a, b any) bool) {
	agent, agentHas := had, has
	switch {
	case slices.Contains(e.Added, k):
		agent, agentHas = nil, false
	default:
		if v, ok := e.AgentAfter[k]; ok {
			agent, agentHas = v, true
		}
	}
	e.Added = slices.DeleteFunc(e.Added, func(s string) bool { return s == k })
	e.Removed = slices.DeleteFunc(e.Removed, func(s string) bool { return s == k })
	delete(e.AgentAfter, k)
	switch {
	case !agentHas && holds:
		e.Added = append(e.Added, k)
	case !agentHas:
	case holds && same(agent, to):
	default:
		if e.AgentAfter == nil {
			e.AgentAfter = map[string]any{}
		}
		e.AgentAfter[k] = agent
		if !holds {
			e.Removed = append(e.Removed, k)
		}
	}
	slices.Sort(e.Added)
	slices.Sort(e.Removed)
	if len(e.AgentAfter) == 0 {
		e.AgentAfter = nil
	}
}

// AgentPayload is the payload the agent wrote of an entry whose payload is now payload and
// e its edits: the fields changed or removed back at the agent's value, those added out.
func (e EntryEdit) AgentPayload(payload map[string]any) map[string]any {
	out := maps.Clone(payload)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, e.AgentAfter)
	for _, k := range e.Added {
		delete(out, k)
	}
	return out
}

// ExcludedEntry is an entry a person took out of an approval, as the agent wrote it
// (AgentAfter: its payload with the agent's values of the fields a person changed). Step
// is the number (from 1) of the taking out it went with (the entries of one go, and come
// back, together); OutboxID, Place, Base, Payload and CreatedAt are the entry as it was
// when it was taken out (to put it back).
type ExcludedEntry struct {
	Seq        int            `json:"seq"`
	Kind       string         `json:"kind"`
	Target     string         `json:"target"`
	AgentAfter map[string]any `json:"agent_after,omitempty"`
	Step       int            `json:"step,omitempty"`
	OutboxID   int64          `json:"outbox_id,omitempty"`
	Place      string         `json:"place,omitempty"`
	Base       map[string]any `json:"base,omitempty"`
	Payload    map[string]any `json:"payload,omitempty"`
	CreatedAt  string         `json:"created_at,omitempty"`
	// Edit is what a person had changed of it (put back with it).
	Edit EntryEdit `json:"edit,omitzero"`
	// Kept is what the cache showed that the entry does not hold (Edits.Kept).
	Kept map[string]any `json:"kept,omitempty"`
}

// EditStep is one change by a person (ApprovedBy's value) at At, of the entries Seqs:
// the entries it added (Added) and the fields (AddedFields, "seq:field").
type EditStep struct {
	By          string   `json:"by"`
	At          string   `json:"at"`
	Seqs        []int    `json:"seqs,omitempty"`
	Added       []int    `json:"added,omitempty"`
	AddedFields []string `json:"added_fields,omitempty"`
}

// Edited reports whether a person changed the approval (its entries, or took some out).
func (e Edits) Edited() bool {
	return len(e.Entries) > 0 || len(e.Excluded) > 0 || len(e.History) > 0 || len(e.AddedRows) > 0
}

// AddedRow reports whether a person added entry seq.
func (e Edits) AddedRow(seq int) bool { return slices.Contains(e.AddedRows, seq) }

// AddedBy is who added entry seq ("" when a person did not, or no step says it).
func (e Edits) AddedBy(seq int) string {
	if !e.AddedRow(seq) {
		return ""
	}
	for _, h := range slices.Backward(e.History) {
		if slices.Contains(h.Added, seq) {
			return h.By
		}
	}
	return ""
}

// Removed reports whether a person removed field k (a payload key) of entry seq.
func (e Edits) Removed(seq int, k string) bool {
	return slices.Contains(e.Entries[strconv.Itoa(seq)].Removed, k)
}

// Added reports whether a person added field k (a payload key) of entry seq.
func (e Edits) Added(seq int, k string) bool {
	return slices.Contains(e.Entries[strconv.Itoa(seq)].Added, k)
}

// AgentValue is the agent's value of field k of entry seq whose payload is now payload:
// the one kept when a person changed it, else payload's.
func (e Edits) AgentValue(seq int, k string, payload map[string]any) (any, bool) {
	ee := e.Entries[strconv.Itoa(seq)]
	if v, ok := ee.AgentAfter[k]; ok {
		return v, true
	}
	if slices.Contains(ee.Added, k) {
		return nil, false
	}
	v, ok := payload[k]
	return v, ok
}

// Changed reports whether a person changed field k of entry seq.
func (e Edits) Changed(seq int, k string) bool {
	_, ok := e.Entries[strconv.Itoa(seq)].AgentAfter[k]
	return ok
}

// ChangedEntry reports whether a person changed a field of entry seq.
func (e Edits) ChangedEntry(seq int) bool { return !e.Entries[strconv.Itoa(seq)].Empty() }

// AddStep adds a person's change to History (the oldest dropped past MaxEditHistory).
func (e *Edits) AddStep(s EditStep) {
	e.History = append(e.History, s)
	if n := len(e.History) - MaxEditHistory; n > 0 {
		e.History = append([]EditStep(nil), e.History[n:]...)
	}
}

// InputOf is the number of the batch's write that made entry seq (0: none, an entry not of
// a batch's write).
func (e Edits) InputOf(seq int) int { return e.InputN[strconv.Itoa(seq)] }

// GroupsOf are the groups of entry seq (none when its writes had none). Only the names
// ValidGroup takes are returned: the column is read back as it is.
func (e Edits) GroupsOf(seq int) []string {
	var out []string
	for _, g := range e.Groups[strconv.Itoa(seq)] {
		if ValidGroup(g) {
			out = append(out, g)
		}
	}
	return out
}

// ParseEdits reads the edits column with unmarshal (termsafe's); what cannot be read is
// none.
func ParseEdits(raw string, unmarshal func([]byte, any) error) Edits {
	var e Edits
	if raw == "" {
		return e
	}
	if err := unmarshal([]byte(raw), &e); err != nil {
		return Edits{}
	}
	return e
}

// JSON is e as the edits column keeps it.
func (e Edits) JSON() (string, error) {
	b, err := json.Marshal(e)
	return string(b), err
}

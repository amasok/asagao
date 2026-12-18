package approval

import (
	"encoding/json"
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
	// History is who changed it and when (up to MaxEditHistory, the oldest dropped).
	History []EditStep `json:"history,omitempty"`
}

// MaxEditHistory is how many steps Edits.History keeps.
const MaxEditHistory = 100

// EntryEdit is what a person changed of one entry: the agent's value of each field
// changed (AgentAfter).
type EntryEdit struct {
	AgentAfter map[string]any `json:"agent_after,omitempty"`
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
}

// EditStep is one change by a person (ApprovedBy's value) at At, of the entries Seqs.
type EditStep struct {
	By   string `json:"by"`
	At   string `json:"at"`
	Seqs []int  `json:"seqs,omitempty"`
}

// Edited reports whether a person changed the approval (its entries, or took some out).
func (e Edits) Edited() bool {
	return len(e.Entries) > 0 || len(e.Excluded) > 0 || len(e.History) > 0
}

// AgentValue is the agent's value of field k of entry seq whose payload is now payload:
// the one kept when a person changed it, else payload's.
func (e Edits) AgentValue(seq int, k string, payload map[string]any) (any, bool) {
	if v, ok := e.Entries[strconv.Itoa(seq)].AgentAfter[k]; ok {
		return v, true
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
func (e Edits) ChangedEntry(seq int) bool { return len(e.Entries[strconv.Itoa(seq)].AgentAfter) > 0 }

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

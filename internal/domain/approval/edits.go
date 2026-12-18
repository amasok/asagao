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

// ExcludedEntry is an entry a person took out of an approval, as the agent wrote it.
type ExcludedEntry struct {
	Seq        int            `json:"seq"`
	Kind       string         `json:"kind"`
	Target     string         `json:"target"`
	AgentAfter map[string]any `json:"agent_after,omitempty"`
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

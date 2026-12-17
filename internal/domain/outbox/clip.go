package outbox

import "maps"

// ClipTexts is op with the text values of its payload and of its conflict longer than n
// runes cut at n runes (copies of the maps when they change; op's own are not touched).
// A screen that draws an entry every frame reads it through this, since a value (a task's
// notes) can be megabytes long. The entry is only read: it is never stored or sent.
func ClipTexts(op Op, n int) Op {
	op.Payload, op.Conflict = clipTexts(op.Payload, n), clipTexts(op.Conflict, n)
	return op
}

// clipTexts is m (a copy when it changes) with its text values longer than n runes cut at
// n runes.
func clipTexts(m map[string]any, n int) map[string]any {
	var out map[string]any
	for k, v := range m {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if c := clipRunes(s, n); len(c) < len(s) {
			if out == nil {
				out = maps.Clone(m)
			}
			out[k] = c
		}
	}
	if out == nil {
		return m
	}
	return out
}

// clipRunes is s cut at n runes, reading no more of it.
func clipRunes(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}

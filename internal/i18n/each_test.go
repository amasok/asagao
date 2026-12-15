package i18n

import (
	"slices"
	"testing"
)

var (
	eachTestPair   = New("Each の確かめ %s", "checking Each %s")
	eachTestPlural = NewN("Each の確かめ %d 件", "checking Each: %d item", "checking Each: %d items")
)

// TestEachGivesEveryPair: Each gives every registered pair, with both English forms of
// a NewN pair (singular first), so that a test can check every text (Issue #258).
func TestEachGivesEveryPair(t *testing.T) {
	_, _ = eachTestPair, eachTestPlural
	var got [][]string
	Each(func(ja string, en ...string) {
		got = append(got, append([]string{ja}, en...))
	})
	want := [][]string{
		{"Each の確かめ %s", "checking Each %s"},
		{"Each の確かめ %d 件", "checking Each: %d item", "checking Each: %d items"},
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, func(g []string) bool { return slices.Equal(g, w) }) {
			t.Errorf("Each did not give %q", w)
		}
	}
	registryMu.Lock()
	n := len(registry)
	registryMu.Unlock()
	if len(got) != n {
		t.Errorf("Each gave %d pairs, the registry has %d", len(got), n)
	}
}

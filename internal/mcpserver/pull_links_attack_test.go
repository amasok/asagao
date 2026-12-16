package mcpserver

import (
	"encoding/json"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// The truncation boundary of fitPullLinks (Issue #266): the pairs that fit are exactly
// those whose JSON (plus a comma each, and 2 for the brackets) is within max - 1024.
func TestFitPullLinksBoundary(t *testing.T) {
	pair := readmodel.PullLinkPair{Pull: readmodel.PullLinkPull{ID: "gh:x"}, Task: "123"}
	b, _ := json.Marshal(pair)
	per := len(b) + 1
	const n = 20
	pairs := make([]readmodel.PullLinkPair, n)
	for i := range pairs {
		pairs[i] = pair
	}
	// budget exactly holds k pairs
	for _, k := range []int{0, 1, 7, n - 1, n} {
		max := 1024 + 2 + k*per
		if got := fitPullLinks(pairs, max); got != k {
			t.Errorf("exact budget for %d: got %d", k, got)
		}
		if k < n {
			// one byte short of k+1
			if got := fitPullLinks(pairs, max+per-1); got != k {
				t.Errorf("one byte short of %d: got %d", k+1, got)
			}
		}
		if k > 0 {
			if got := fitPullLinks(pairs, max-1); got != k-1 {
				t.Errorf("one byte under %d: got %d", k, got)
			}
		}
	}
	// the head is kept, never a middle: a big first pair does not let later small ones in
	big := pair
	big.Task = string(make([]byte, 5000))
	if got := fitPullLinks(append([]readmodel.PullLinkPair{big}, pairs...), 1024+2000); got != 0 {
		t.Errorf("big first pair: got %d", got)
	}
	// the real limit: a full result is within maxPullLinksOutput
	k := fitPullLinks(pairs, maxPullLinksOutput)
	if k != n {
		t.Errorf("small pairs under the real limit: %d", k)
	}
}

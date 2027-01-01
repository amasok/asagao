package sync

import "testing"

// What a create made is found again though its name was sent with a character the store no
// longer hands out; another name is not taken for it.
func TestSameName(t *testing.T) {
	for _, c := range []struct {
		server, sent string
		want         bool
	}{
		{"買い物", "買い物", true},
		{"買い\u200b物", "買い物", true},
		{"買い物\U000e0101\U000e0102", "買い物\U000e0101", true},
		{"買い物2", "買い物", false},
		{"買い 物", "買い物", false},
	} {
		if got := sameName(c.server, c.sent); got != c.want {
			t.Errorf("sameName(%+q, %+q) = %v", c.server, c.sent, got)
		}
	}
}

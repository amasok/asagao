package cli

import "testing"

// The TUI's y sends only OSC 52 on the far side of SSH (Issue #287, design.md 4.3).
func TestRemoteSession(t *testing.T) {
	for _, tt := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{}, false},
		{map[string]string{"SSH_CONNECTION": "10.0.0.1 22 10.0.0.2 22"}, true},
		{map[string]string{"SSH_TTY": "/dev/ttys001"}, true},
		{map[string]string{"SSH_AUTH_SOCK": "/tmp/x"}, false},
	} {
		if got := remoteSession(func(k string) string { return tt.env[k] }); got != tt.want {
			t.Errorf("remoteSession(%v) = %v, want %v", tt.env, got, tt.want)
		}
	}
}

package browser

import (
	"strings"
	"testing"
)

// OpenLoopback opens only http://localhost:<port>/… (Issue #247): nothing is started for
// any other URL.
func TestOpenLoopbackRefusesOtherURLs(t *testing.T) {
	var started []string
	orig := start
	start = func(u string) error { started = append(started, u); return nil }
	t.Cleanup(func() { start = orig })

	for _, u := range []string{
		"", "http://localhost:53122", "https://localhost:53122/", "http://127.0.0.1:53122/",
		"http://[::1]:53122/", "http://localhost/", "http://localhost:/", "http://localhost:0/",
		"http://localhost:65536/", "http://localhost:053122/", "http://localhost:+5312/",
		"http://localhost:53122@evil.example/", "http://user@localhost:53122/",
		"http://localhost.evil.example:53122/", "http://localhost:53122.evil/",
		"http://localhost:53122\\@evil.example/", "http://localhost:53122/ x",
		"http://localhost:53122/\n", "file:///etc/passwd", "javascript:alert(1)",
		"http://localhost:53122/‮", "HTTP://localhost:53122/",
	} {
		if err := OpenLoopback(u); err == nil || !strings.Contains(err.Error(), "http://localhost:<port>/") {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	if len(started) != 0 {
		t.Fatalf("started %q", started)
	}
	for _, u := range []string{"http://localhost:53122/", "http://localhost:1/?t=abc", "http://localhost:65535/a/apv_x?t=Zk3-_"} {
		if err := OpenLoopback(u); err != nil {
			t.Errorf("OpenLoopback(%q) = %v", u, err)
		}
	}
	if len(started) != 3 {
		t.Fatalf("started %q", started)
	}
}

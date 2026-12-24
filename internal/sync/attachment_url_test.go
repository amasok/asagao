package sync

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The errors of a download do not show its pre-signed URL (whoever has it can read the
// file), nor the one it was redirected to: only the host.
func TestDownloadErrorHidesURL(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	redirect := func(to string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", to)
			w.WriteHeader(http.StatusFound)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = io.WriteString(w, "abc")
	}))
	defer cut.Close()
	const secret = "/files/top?X-Amz-Signature=s3cret"
	closedHost := strings.TrimPrefix(closed.URL, "http://")
	for _, tc := range []struct {
		name, url, host string
		is              error
	}{
		{"refused", closed.URL + secret, closedHost, syscall.ECONNREFUSED},
		{"redirected, refused", redirect(closed.URL+secret) + secret, closedHost, syscall.ECONNREFUSED},
		{"redirected to a bad URL", redirect("http://h.example/%zzs3cret") + secret, "127.0.0.1", nil},
		{"redirected to a bad path", redirect("/%zz;Signature=s3cret") + secret, "127.0.0.1", nil},
		{"redirected to another scheme", redirect("ftp://h.example"+secret) + secret, "h.example", nil},
		{"a bad URL", "http://h.example/%zz" + secret, "", nil},
		{"control character", "http://h.example/\n" + secret, "", nil},
		{"cut short", cut.URL + secret, "", io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (&Details{}).saveDownload(context.Background(), tc.url, "a.png", filepath.Join(t.TempDir(), "a.png"))
			if err == nil {
				t.Fatal("downloaded")
			}
			for e := err; e != nil; e = errors.Unwrap(e) {
				for _, s := range []string{"s3cret", "Signature", "/files", "%zz"} {
					if strings.Contains(e.Error(), s) {
						t.Errorf("%q shows %q", e, s)
					}
				}
			}
			if !strings.Contains(err.Error(), "a.png") || !strings.Contains(err.Error(), tc.host) {
				t.Errorf("%q does not say what failed", err)
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("%v is not %v", err, tc.is)
			}
		})
	}
}

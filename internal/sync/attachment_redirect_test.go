package sync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A download follows a redirect (a signed URL may send one) and carries no token.
func TestDownloadFollowsRedirectWithoutToken(t *testing.T) {
	check := func(r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("%s carries credentials", r.URL)
		}
	}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check(r)
		w.Write([]byte("img"))
	}))
	defer store.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check(r)
		http.Redirect(w, r, store.URL+"/file", http.StatusFound)
	}))
	defer first.Close()
	if b, err := httpDownload(context.Background(), first.URL); err != nil || string(b) != "img" {
		t.Fatalf("download = %q, %v", b, err)
	}
}

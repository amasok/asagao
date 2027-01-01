package fakehttp

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// The request armed fails, once, and only what each fault says reaches the service.
func TestFaults(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fault  Fault
		served bool
		status int   // 0: no answer
		err    error // of the request, or of reading its answer
	}{
		{"refused", Refused, false, 0, syscall.ECONNREFUSED},
		{"dropped", Dropped, false, 0, syscall.ECONNRESET},
		{"lost", Lost, true, 0, io.EOF},
		{"cut", Cut, true, 200, io.ErrUnexpectedEOF},
		{"status", Status(429, "{}", 30), false, 429, nil},
		{"status, done", StatusDone(503, "{}"), true, 503, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(t)
			s.Handle("/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "an answer") })
			f := NewFaults(s)
			f.Arm(2, tc.fault)
			post := func(path string) (*http.Response, error) {
				resp, err := f.Client().Post(s.URL+path, "text/plain", strings.NewReader("x"))
				if err != nil {
					return nil, err
				}
				defer resp.Body.Close()
				_, err = io.ReadAll(resp.Body)
				return resp, err
			}
			for _, path := range []string{"/1", "/2", "/3"} {
				resp, err := post(path)
				if path != "/2" {
					if err != nil || resp.StatusCode != 200 {
						t.Errorf("%s: %v %v", path, resp, err)
					}
					continue
				}
				if !errors.Is(err, tc.err) || (resp != nil) != (tc.status != 0) || resp != nil && resp.StatusCode != tc.status {
					t.Errorf("the one that fails: %v, %v", resp, err)
				}
				if tc.status == 429 && resp.Header.Get("Retry-After") != "30" {
					t.Errorf("headers %v", resp.Header)
				}
			}
			served := slices.ContainsFunc(s.Requests(), func(r Request) bool { return r.URL == "/2" })
			if served != tc.served {
				t.Errorf("reached the service: %v", served)
			}
			if f.Fired() != "POST /2" || !slices.Equal(f.Sent(), []string{"POST /1", "POST /2", "POST /3"}) {
				t.Errorf("fired %q of %q", f.Fired(), f.Sent())
			}
			f.Down(true)
			if _, err := post("/4"); !errors.Is(err, syscall.ECONNREFUSED) {
				t.Errorf("down: %v", err)
			}
		})
	}
}

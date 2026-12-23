package asana

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
)

// A response past the limit is an error, though what was read of it could be decoded; one
// of exactly the limit is read.
func TestResponseTooLarge(t *testing.T) {
	const answer = `{"data":{"gid":"9"}}`
	size, status := 0, http.StatusOK
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, answer+strings.Repeat(" ", size-len(answer)))
	})
	c.maxResponse = 1000
	ctx := context.Background()
	calls := map[string]func() error{
		"get":    func() error { _, err := c.Me(ctx); return err },
		"post":   func() error { _, err := c.CreateProject(ctx, "1", "", "x"); return err },
		"upload": func() error { _, err := c.UploadAttachment(ctx, "1", "a.txt", []byte("x")); return err },
		"raw": func() error {
			_, b, err := c.Raw(ctx, http.MethodGet, "/users/me", nil)
			if err != nil && len(b) > 0 {
				t.Errorf("raw gave %d bytes with %v", len(b), err)
			}
			return err
		},
	}
	for name, call := range calls {
		size, status = 1000, http.StatusOK
		if err := call(); err != nil {
			t.Errorf("%s: at the limit: %v", name, err)
		}
		size = 1001
		if err := call(); !errors.Is(err, model.ErrTooLarge) {
			t.Errorf("%s: past the limit: %v, want ErrTooLarge", name, err)
		}
		// an error keeps its status, which says what became of the request
		status = http.StatusForbidden
		var apiErr *model.Error
		if err := call(); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
			t.Errorf("%s: a large 403: %v", name, err)
		}
	}
}

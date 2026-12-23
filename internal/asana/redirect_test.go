package asana

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"

	"github.com/amasok/asagao/internal/asana/model"
)

// No call follows a redirect, to another host or the same one: the token and the body
// would go with it. It is an error (a network one, so that a change waits), sent once.
func TestRedirectsAreNotFollowed(t *testing.T) {
	calls := map[string]func(*Client) error{
		"get":  func(c *Client) error { _, err := c.Me(context.Background()); return err },
		"list": func(c *Client) error { _, err := c.StatusUpdates(context.Background(), "1"); return err },
		"post": func(c *Client) error {
			_, err := c.CreateProject(context.Background(), "1", "", "secret")
			return err
		},
		"put": func(c *Client) error {
			_, err := c.SetProjectArchived(context.Background(), "1", true)
			return err
		},
		"upload": func(c *Client) error {
			_, err := c.UploadAttachment(context.Background(), "1", "a.txt", []byte("secret"))
			return err
		},
	}
	for name, call := range calls {
		for _, status := range []int{301, 302, 303, 307, 308} {
			for _, same := range []bool{false, true} {
				var followed, sent atomic.Int32
				other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed.Add(1) }))
				var c *Client
				c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
					if strings.HasPrefix(r.URL.Path, "/steal") {
						followed.Add(1)
						return
					}
					sent.Add(1)
					to := other.URL
					if same {
						to = c.BaseURL
					}
					w.Header().Set("Location", to+"/steal")
					w.WriteHeader(status)
				})
				c.HTTP = oauth2.NewClient(context.Background(), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "t"}))
				err := call(c)
				other.Close()
				if !errors.Is(err, model.ErrRedirect) || !errors.As(err, new(*url.Error)) {
					t.Errorf("%s %d: err = %v, want ErrRedirect", name, status, err)
				}
				if followed.Load() != 0 || sent.Load() != 1 {
					t.Errorf("%s %d (same host %v): %d followed, %d sent", name, status, same, followed.Load(), sent.Load())
				}
			}
		}
	}
}

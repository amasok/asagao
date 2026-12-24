package asana

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/amasok/asagao/internal/netlimit"
)

// stalling answers 200 and stops in the middle of the body.
type stalling struct{ sent int }

func (s *stalling) RoundTrip(*http.Request) (*http.Response, error) {
	s.sent++
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(stopped{})}, nil
}

type stopped struct{}

func (stopped) Read([]byte) (int, error) { return 0, &netlimit.StallError{Limit: netlimit.Stall} }

// An answer that stops coming is told as one that does not begin (a *url.Error that timed
// out: "cannot reach Asana"), and the request is not sent again by the client.
func TestStalledAnswerIsATimeout(t *testing.T) {
	for name, do := range map[string]func(c *Client) error{
		"read":  func(c *Client) error { _, err := c.Me(context.Background()); return err },
		"write": func(c *Client) error { return c.AddProject(context.Background(), "1", "2", "") },
		"upload": func(c *Client) error {
			_, err := c.UploadAttachment(context.Background(), "1", "a.txt", []byte("a"))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &stalling{}
			err := do(NewClient(&http.Client{Transport: rt}))
			var ue *url.Error
			if !errors.As(err, &ue) || !ue.Timeout() || rt.sent != 1 {
				t.Errorf("err = %#v, sent %d times", err, rt.sent)
			}
		})
	}
}

package asana

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/amasok/asagao/internal/asana/model"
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

// cutShort answers status, and the connection goes in the middle of the body.
type cutShort struct{ status int }

func (c cutShort) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: c.status, Header: http.Header{}, Body: io.NopCloser(cutBody{})}, nil
}

type cutBody struct{}

func (cutBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// An answer cut short is a connection that went; but an error's status was told already, and
// says what became of the request.
func TestAnswerCutShort(t *testing.T) {
	do := func(status int) error {
		_, err := NewClient(&http.Client{Transport: cutShort{status}}).Me(context.Background())
		return err
	}
	var ue *url.Error
	if err := do(http.StatusOK); !errors.As(err, &ue) || !errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, model.ErrAnswerCut) {
		t.Errorf("200: %#v", err)
	}
	var apiErr *model.Error
	if err := do(http.StatusForbidden); !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Errorf("403: %#v", err)
	}
}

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
			if !errors.As(err, &ue) || !ue.Timeout() || errors.Is(err, model.ErrAnswerCut) || rt.sent != 1 {
				t.Errorf("err = %#v, sent %d times", err, rt.sent)
			}
		})
	}
}

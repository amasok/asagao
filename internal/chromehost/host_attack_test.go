package chromehost

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

// Attacks on the host (Issue #367 段 1).

// stuckStore is a fakeStore whose Stats waits until its command is given up.
type stuckStore struct {
	fakeStore
	stuck bool
}

func (s *stuckStore) Stats(ctx context.Context) (readmodel.Stats, error) {
	if s.stuck {
		s.stuck = false
		<-ctx.Done()
		return readmodel.Stats{}, errors.New("interrupted /Users/someone")
	}
	return readmodel.Stats{}, nil
}

// A read that stops is busy after 10 seconds, and the next command is answered.
func TestAttackStoppedReadIsBusy(t *testing.T) {
	s := &stuckStore{stuck: true}
	opt := s.options()
	opt.Open = func(context.Context) (*Store, error) {
		return &Store{Reader: s, ApproveIn: func() (string, error) { return ApproveInTUI, nil }, Close: func() error { return nil }}, nil
	}
	hello := `{"v":1,"id":7,"lang":"ja","cmd":"hello"}`
	start := time.Now()
	got := serve(t, opt, frame(hello)+frame(hello))
	took := time.Since(start)
	if len(got) != 2 || got[0] != fails(7, "busy") || !strings.Contains(got[1], `"ok":true`) {
		t.Errorf("%s", got)
	}
	if took < commandTimeout || took > commandTimeout+5*time.Second {
		t.Errorf("took %v", took)
	}
}

// Input that comes a byte at a time, and many messages one after another, are answered each
// in order.
func TestAttackTrickledAndMany(t *testing.T) {
	const n = 500
	in := strings.Repeat(frame(pollMsg), n)
	opt := (&fakeStore{}).options()
	var out strings.Builder
	if err := Serve(context.Background(), iotest.OneByteReader(strings.NewReader(in)), &out, opt); err != nil {
		t.Fatal(err)
	}
	b := []byte(out.String())
	count := 0
	for len(b) > 0 {
		l := int(binary.NativeEndian.Uint32(b))
		if !strings.HasPrefix(string(b[4:4+l]), `{"v":1,"id":7,"ok":true`) {
			t.Fatalf("%s", b[4:4+l])
		}
		b = b[4+l:]
		count++
	}
	if count != n {
		t.Errorf("%d answers", count)
	}
}

// An input that fails in the middle ends the host with nothing said.
func TestAttackInputFails(t *testing.T) {
	in := io.MultiReader(strings.NewReader(frame(pollMsg)[:6]), iotest.ErrReader(errors.New("broken /Users/someone")))
	var out strings.Builder
	if err := Serve(context.Background(), in, &out, (&fakeStore{}).options()); err != nil || out.Len() != 0 {
		t.Errorf("%v, %q", err, out.String())
	}
}

// Deep nesting, repeated items and odd text are refused or answered, never a crash, and
// nothing of them is said back.
func TestAttackOddJSON(t *testing.T) {
	msg := func(args string) string {
		return frame(`{"v":1,"id":7,"lang":"ja","cmd":"poll","args":` + args + `}`)
	}
	deep := strings.Repeat("[", 3000) + strings.Repeat("]", 3000)
	for name, tc := range map[string]struct{ in, want string }{
		"deep args":       {msg(deep), fails(7, "bad_request")},
		"deep object":     {msg(strings.Repeat(`{"a":`, 1000) + "1" + strings.Repeat("}", 1000)), fails(7, "bad_request")},
		"deep unclosed":   {frame(strings.Repeat("[", maxRequest)), unread(0, "bad_request")},
		"args a string":   {msg(`"{}"`), fails(7, "bad_request")},
		"args a number":   {msg(`0`), fails(7, "bad_request")},
		"v twice":         {frame(`{"v":1,"id":7,"lang":"ja","cmd":"poll","v":4}`), `{"v":3,"id":7,"ok":false,"error":{"code":"protocol","supported":3}}`},
		"cmd twice":       {frame(`{"v":1,"id":7,"lang":"ja","cmd":"poll","cmd":"/etc/passwd"}`), fails(7, "unknown_command")},
		"a byte order":    {frame("\ufeff" + pollMsg), unread(0, "bad_request")},
		"a NUL after":     {frame(pollMsg + "\x00"), unread(0, "bad_request")},
		"controls in cmd": {frame(`{"v":1,"id":7,"lang":"ja","cmd":"\u001b[31m"}`), fails(7, "unknown_command")},
	} {
		t.Run(name, func(t *testing.T) {
			var log strings.Builder
			opt := (&fakeStore{}).options()
			opt.Log = &log
			got := serve(t, opt, tc.in)
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
			if strings.Contains(log.String(), "passwd") || strings.Contains(log.String(), "\x1b") {
				t.Errorf("log: %q", log.String())
			}
		})
	}
}

package chromehost

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

// A message of Chrome's native messaging is its length in 32 bits, in the byte order of the
// computer, then that many bytes of JSON in UTF-8.

const (
	// maxRequest is the longest message taken from the extension: a comment of 2,000
	// characters of 4 bytes and a URL of 2,048 bytes fit in it (add_comment, Issue #436).
	maxRequest = 16 << 10
	// maxResponse is the longest message sent: Chrome cuts the connection at 1 MiB.
	maxResponse = 1_000_000
)

// errTooLarge is a message longer than it may be, either way.
var errTooLarge = errors.New("too large")

// readMessage reads one message. One longer than maxRequest is errTooLarge, with nothing of
// it read (nor room made for it): where the next one starts is not to be trusted then.
// io.EOF is the end between two messages, io.ErrUnexpectedEOF one within a message.
func readMessage(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.NativeEndian.Uint32(head[:])
	if n > maxRequest {
		return nil, errTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return body, nil
}

// writeMessage writes v as one message, in one write. One longer than maxResponse is
// errTooLarge, with nothing written.
func writeMessage(w io.Writer, v any) error {
	var b bytes.Buffer
	b.Write(make([]byte, 4)) // the length, filled in below
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // (a page of text would grow up to six times)
	if err := enc.Encode(v); err != nil {
		return err
	}
	msg := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	n := len(msg) - 4
	if n > maxResponse {
		return errTooLarge
	}
	binary.NativeEndian.PutUint32(msg, uint32(n))
	_, err := w.Write(msg)
	return err
}

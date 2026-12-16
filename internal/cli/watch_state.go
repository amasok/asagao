package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
)

// The file of watch --state (Issue #279, design 4 章): where each source goes on from, as
// JSON ({"local": 1045, "asana": 19}), or a bare number (the local seq, as #278's
// example keeps it). Keys it does not know are kept as they are.

// watchStateMax is the most bytes a state file may have.
const watchStateMax = 4 << 10

// watchStateLocal and watchStateAsana are the keys of the sources.
const (
	watchStateLocal = "local"
	watchStateAsana = "asana"
)

// watchState is an open state file: locked (<path>.lock) until close, with what it held.
type watchState struct {
	path string
	lock io.Closer
	// keys are the file's keys as they were read (the unknown ones are written back as
	// they are); nil when there was no file.
	keys map[string]json.RawMessage
}

// openWatchState locks path's watch (<path>.lock, refused when another watch holds it) and
// reads path. found is false when there is no file, or it has no local seq. A file that
// is not a regular one (a symbolic link, a folder, a FIFO), is larger than watchStateMax
// or cannot be read as a state is refused: it is not read from 0 again silently.
func openWatchState(path string) (s *watchState, local int64, found bool, err error) {
	lockPath := path + ".lock"
	_, statErr := os.Lstat(lockPath)
	made := errors.Is(statErr, fs.ErrNotExist)
	lock, err := lockWatchState(lockPath)
	if err != nil {
		return nil, 0, false, err
	}
	defer func() {
		if err != nil {
			if made { // (a path refused keeps no lock file of this run)
				_ = os.Remove(lockPath)
			}
			_ = lock.Close()
		}
	}()
	b, err := readWatchState(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &watchState{path: path, lock: lock}, 0, false, nil
	} else if err != nil {
		return nil, 0, false, err
	}
	keys, err := parseWatchState(b)
	if err != nil {
		return nil, 0, false, i18n.Errorf(tWatchStateBad, path, err)
	}
	s = &watchState{path: path, lock: lock, keys: keys}
	raw, ok := keys[watchStateLocal]
	if !ok {
		return s, 0, false, nil
	}
	local, _ = strconv.ParseInt(string(raw), 10, 64) // (checked by parseWatchState)
	return s, local, true, nil
}

// parseWatchState reads b as a state: a JSON object with local (an integer of 0 or more)
// or asana, or a bare number (the local seq).
func parseWatchState(b []byte) (map[string]json.RawMessage, error) {
	b = bytes.TrimSpace(b)
	if n, err := strconv.ParseInt(string(b), 10, 64); err == nil {
		if n < 0 {
			return nil, i18n.Errorf(tWatchStateNeg, n)
		}
		return map[string]json.RawMessage{watchStateLocal: json.RawMessage(strconv.FormatInt(n, 10))}, nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil || keys == nil {
		return nil, i18n.Errorf(tWatchStateNotJSON)
	}
	_, hasLocal := keys[watchStateLocal]
	_, hasAsana := keys[watchStateAsana]
	if !hasLocal && !hasAsana {
		return nil, i18n.Errorf(tWatchStateNoKey)
	}
	// both are seqs: what has another value there is another file, not written over
	for _, k := range []string{watchStateLocal, watchStateAsana} {
		raw, ok := keys[k]
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil {
			return nil, i18n.Errorf(tWatchStateNotJSON)
		}
		if n < 0 {
			return nil, i18n.Errorf(tWatchStateNeg, n)
		}
		keys[k] = json.RawMessage(strconv.FormatInt(n, 10))
	}
	return keys, nil
}

// asana is the file's asana seq, and whether it has one (design-asana.md 3.1).
func (s *watchState) asana() (int64, bool) {
	raw, ok := s.keys[watchStateAsana]
	if !ok {
		return 0, false
	}
	n, _ := strconv.ParseInt(string(raw), 10, 64) // (checked by parseWatchState)
	return n, true
}

// save writes seqs (by the keys watchStateLocal・watchStateAsana) into the file, with the
// other keys as they were: whole, private (0600) and never through a symbolic link
// (privfile).
func (s *watchState) save(seqs map[string]int64) error {
	keys := make(map[string]json.RawMessage, len(s.keys)+len(seqs))
	for k, v := range s.keys {
		keys[k] = v
	}
	for k, n := range seqs {
		keys[k] = json.RawMessage(strconv.FormatInt(n, 10))
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // (the unknown keys keep their size)
	if err := enc.Encode(keys); err != nil {
		return err
	}
	if b.Len() > watchStateMax { // (the next run would refuse it)
		return i18n.Errorf(tWatchStateLarge, s.path, watchStateMax)
	}
	if err := privfile.WriteFile(s.path, b.Bytes()); err != nil {
		return err
	}
	s.keys = keys
	return nil
}

// close lets another watch use the file.
func (s *watchState) close() {
	if s != nil && s.lock != nil {
		_ = s.lock.Close()
	}
}

// readAtMost reads f up to watchStateMax bytes, refusing a larger file.
func readAtMost(f *os.File, path string) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(f, watchStateMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > watchStateMax {
		return nil, i18n.Errorf(tWatchStateLarge, path, watchStateMax)
	}
	return b, nil
}

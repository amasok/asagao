// Package approvalkey is the key that signs the user's approvals of the agents' writes,
// and the list of the approvals that may no longer be sent (Issue #246, design.md 6.4;
// copied from yugao's package of the same name). Both live in the settings folder, apart
// from the store: a sandboxed agent that can write the store cannot write them, so an
// entry it adds or writes back has no valid signature, or is revoked, and is not sent.
package approvalkey

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/i18n"
)

// FileName is the key's file in asagao's settings folder.
const FileName = "approval.key"

// Size is the key's length in bytes.
const Size = 32

// RevokedFile is the list of the revoked approvals, next to the key: one line each,
// "<ID>\t<UnixNano>", the ID an approval's (apv_…) or one of its entries' (apv_…#<seq>).
const RevokedFile = "revoked-approvals"

// maxRevoked bounds the list (some 100,000 lines).
const maxRevoked = 4 << 20

// KeepRevoked is how long a line stays in the list: older ones are dropped when it is
// written. An approval approved longer ago than this is never sent (approval.MaxAge), so a
// dropped ID cannot be sent again.
const KeepRevoked = approval.MaxAge

// Key is the key file at a path. It is read on every use, so that a key that was changed,
// widened or replaced by a link is noticed.
type Key struct {
	path string
	uid  int              // the user whose files are trusted (os.Getuid; a test pretends another)
	now  func() time.Time // the clock of the list's times (a test sets another)
	// write writes a new key to its temporary file (nil: writeKey). A test looks at the
	// key's place while it is being written.
	write func(f *os.File, key []byte) error
}

// New is the key at path (xdg.ApprovalKeyFile).
func New(path string) *Key { return &Key{path: path, uid: os.Getuid()} }

// Path is the key's file.
func (k *Key) Path() string { return k.path }

// ErrNoKey is why an approval cannot be checked: there is no key yet.
var ErrNoKey = i18n.Errorf(tNoKey)

// errBusy: another process holds the list's lock.
var errBusy = i18n.Errorf(tLockBusy)

// Sign is the HMAC-SHA256 of msg (hex), making the key first if there is none.
func (k *Key) Sign(msg []byte) (string, error) {
	key, err := k.load(true)
	if err != nil {
		return "", err
	}
	defer zero(key)
	return mac(key, msg), nil
}

// Verify reports whether sig is msg's signature. It does not make a key: with none, no
// signature is valid (ErrNoKey).
func (k *Key) Verify(msg []byte, sig string) (bool, error) {
	key, err := k.load(false)
	if err != nil {
		return false, err
	}
	defer zero(key)
	want, err := hex.DecodeString(sig)
	if err != nil || len(want) != sha256.Size {
		return false, nil
	}
	got, _ := hex.DecodeString(mac(key, msg))
	return hmac.Equal(got, want), nil
}

// Check reads the key as Verify does, without making one: ErrNoKey with none, and the
// place's errors (a link, another user's, others may read it, not 32 bytes).
func (k *Key) Check() error {
	key, err := k.load(false)
	zero(key)
	return err
}

// Prepare makes the key when there is none, and checks it as Verify does: the TUI calls it
// before a passkey's registration, whose file the key signs (Issue #247, design.md 3.1).
func (k *Key) Prepare() error {
	key, err := k.load(true)
	zero(key)
	return err
}

func mac(key, msg []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return hex.EncodeToString(h.Sum(nil))
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// load reads the key, making it when create is set and there is none.
func (k *Key) load(create bool) ([]byte, error) {
	key, err := k.read()
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return nil, ErrNoKey
		}
		if err := k.create(); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, i18n.Errorf(tKeyNotMade, err)
		}
		key, err = k.read()
	}
	return key, err
}

// read reads the key, refusing a link, another user's file, a file others can read or
// one of the wrong size, in a folder that is a link, another user's or others may write.
func (k *Key) read() ([]byte, error) {
	if err := k.checkDir(); err != nil {
		return nil, err
	}
	b, err := k.readFile(tKeyWhat, k.path, Size)
	if err != nil {
		return nil, err
	}
	if len(b) != Size {
		zero(b)
		return nil, i18n.Errorf(tKeySize, k.path)
	}
	return b, nil
}

// readFile reads the file what at path: looked at with Lstat (not a link, a regular file
// of the user's, 0600), opened without following a link or waiting on a FIFO, the same
// file, at most max bytes (more is tTooLarge; Size for the key, whose wrong size the
// caller says).
func (k *Key) readFile(what i18n.Text, path string, max int64) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := k.checkFile(what, path, fi); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openFlags, 0)
	if err != nil {
		if isLinkErr(err) {
			return nil, i18n.Errorf(tSwapped, what, path)
		}
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(fi, st) {
		return nil, i18n.Errorf(tSwapped, what, path)
	}
	if err := k.checkFile(what, path, st); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		if what == tKeyWhat {
			return b, nil // the caller says its size is wrong
		}
		return nil, i18n.Errorf(tTooLarge, what, path)
	}
	return b, nil
}

// checkDir checks the key's folder: not a link itself, and, where it really is (the
// folders above it may be links), a folder of the user's that no one else may write.
func (k *Key) checkDir() error {
	dir := filepath.Dir(k.path)
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // made with the key
	}
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return i18n.Errorf(tDirSymlink, tKeyWhat, dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if fi, err = os.Stat(real); err != nil {
		return err
	}
	switch {
	case !fi.IsDir():
		return i18n.Errorf(tDirNotDir, tKeyWhat, dir)
	case !ownedBy(fi, k.uid):
		return i18n.Errorf(tDirNotMine, tKeyWhat, dir)
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return i18n.Errorf(tDirWritable, tKeyWhat, dir)
	}
	return nil
}

// checkFile checks the file what at path, looked at as fi: not a link, a regular file of
// the user's that only they may read and write.
func (k *Key) checkFile(what i18n.Text, path string, fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tFileSymlink, what, path)
	case !fi.Mode().IsRegular():
		return i18n.Errorf(tFileNotRegular, what, path)
	case !ownedBy(fi, k.uid):
		return i18n.Errorf(tFileNotMine, what, path)
	case checkPerms && fi.Mode().Perm() != 0o600:
		return i18n.Errorf(tFilePerm, what, path)
	}
	return nil
}

// writeKey writes the new key to its temporary file.
func writeKey(f *os.File, key []byte) error {
	_, err := f.Write(key)
	return err
}

// create writes a new random key, only the user's. The key is written whole to a
// temporary file first and then linked to its name, which fails if the name is taken:
// another process never sees a half-written key, and when several make one at once, one
// key wins and all of them read it. A key there already is never replaced.
func (k *Key) create() error {
	dir := filepath.Dir(k.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := k.checkDir(); err != nil {
		return err
	}
	key := make([]byte, Size)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	defer zero(key)
	// CreateTemp opens a new name with O_EXCL (never through a link) and mode 0600.
	f, err := os.CreateTemp(dir, "."+FileName+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	write := k.write
	if write == nil {
		write = writeKey
	}
	err = write(f, key)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// link does not replace a name that is taken, even by a dangling link (ErrExist).
	if err := os.Link(tmp, k.path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		return i18n.Errorf(tNoHardLink, err)
	}
	syncDir(dir)
	return nil
}

// syncDir makes the folder's new entry durable, where the system allows it.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// revokedPath is the list of the revoked approvals.
func (k *Key) revokedPath() string { return filepath.Join(filepath.Dir(k.path), RevokedFile) }

func (k *Key) clock() time.Time {
	if k.now != nil {
		return k.now()
	}
	return time.Now()
}

// Revoke adds id (an approval's ID, or one of its entries': approval.ValidID) to the
// list of those not to send again, dropping the lines older than KeepRevoked. The list
// is written whole to a temporary file and renamed over the old one, under a lock.
func (k *Key) Revoke(id string) error {
	if !approval.ValidID(id) {
		return i18n.Errorf(tBadID)
	}
	if _, err := k.load(true); err != nil {
		return err // the folder is checked and made with the key
	}
	dir := filepath.Dir(k.path)
	lf, err := k.openLock(dir)
	if err != nil {
		return err
	}
	defer lf.Close()
	unlock, err := lockFile(lf)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := k.readFile(tRevokedWhat, k.revokedPath(), maxRevoked)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	now := k.clock()
	var b bytes.Buffer
	for _, line := range strings.Split(string(old), "\n") {
		rid, at, ok := parseLine(line)
		if !ok || rid == id || now.Sub(at) > KeepRevoked {
			continue
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(id + "\t" + strconv.FormatInt(now.UnixNano(), 10) + "\n")
	if b.Len() > maxRevoked {
		return i18n.Errorf(tTooLarge, tRevokedWhat, k.revokedPath())
	}
	return k.replaceList(dir, b.Bytes())
}

// openLock opens (making it) the lock file of the list, checked as the list is.
func (k *Key) openLock(dir string) (*os.File, error) {
	path := filepath.Join(dir, "."+RevokedFile+".lock")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|openFlags, 0o600)
	if err != nil {
		if isLinkErr(err) {
			return nil, i18n.Errorf(tFileSymlink, tRevokedWhat, path)
		}
		return nil, err
	}
	st, err := f.Stat()
	if err == nil {
		err = k.checkFile(tRevokedWhat, path, st)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// replaceList writes the list b to a temporary file in dir and renames it over the list.
func (k *Key) replaceList(dir string, b []byte) error {
	f, err := os.CreateTemp(dir, "."+RevokedFile+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, k.revokedPath()); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// parseLine reads a line of the list: the ID and when it was revoked.
func parseLine(line string) (id string, at time.Time, ok bool) {
	id, nano, found := strings.Cut(line, "\t")
	if !found || !approval.ValidID(id) {
		return "", time.Time{}, false
	}
	n, err := strconv.ParseInt(nano, 10, 64)
	if err != nil {
		return "", time.Time{}, false
	}
	return id, time.Unix(0, n), true
}

// readTries is how many times Revoked reads the list that changed while it was read.
const readTries = 5

// Revoked reports whether id was revoked. The list is checked as the key is; one that
// cannot be read is an error (the caller sends nothing then).
func (k *Key) Revoked(id string) (bool, error) {
	if err := k.checkDir(); err != nil {
		return false, err
	}
	// a Revoke renaming the list over between the checks of the read is not a swap: read
	// it again (a list that stays wrong is an error still)
	var b []byte
	var err error
	for try := 0; ; try++ {
		b, err = k.readFile(tRevokedWhat, k.revokedPath(), maxRevoked)
		if err == nil || errors.Is(err, fs.ErrNotExist) || try == readTries-1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if rid, _, ok := parseLine(line); ok && rid == id {
			return true, nil
		}
	}
	return false, nil
}

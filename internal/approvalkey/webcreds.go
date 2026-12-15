package approvalkey

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// The passkeys that may approve in the browser (asagao web, Issue #247, design.md 3.2;
// copied from yugao's file of the same name): web-credentials.json in the settings
// folder, next to the approval key and checked like it (not a link, the user's own,
// 0600, in a folder no one else may write), with an HMAC of the approval key over the
// keys, after the purpose webCredentialsPurpose (so that it is never one of an approval's
// signatures). It holds no secret: each key's id, public key (SPKI), algorithm, sign
// count, AAGUID and when it was registered.

// WebCredentialsFile is the file of the passkeys, in the settings folder.
const WebCredentialsFile = "web-credentials.json"

// webCredentialsLock is the lock the file is read again and written under.
const webCredentialsLock = "web-credentials.lock"

// webCredentialsPurpose is put before what the approval key signs for the file, so that
// its HMAC is never one of an approval's.
const webCredentialsPurpose = "asagao-web-credentials/v1\x00"

// MaxWebCredentials is how many passkeys may be registered.
const MaxWebCredentials = 20

// maxWebCredentialsFile bounds the file read.
const maxWebCredentialsFile = 256 << 10

// ErrWebCredentialsSignature is why the file is not used: its HMAC does not check (it was
// written by something that does not have the approval key, or changed by hand).
var ErrWebCredentialsSignature = i18n.Errorf(tWebCredsSignature)

// ErrWebCredentialsBroken is why the file is not used: it is not a file of keys this
// version reads.
var ErrWebCredentialsBroken = i18n.Errorf(tWebCredsBroken)

// ErrWebCredentialGone is why a sign count is not saved: the key is no longer registered
// (removed in the TUI after it was read).
var ErrWebCredentialGone = i18n.Errorf(tWebCredGone)

// ErrWebCredentialExists is why a key is not added: it is registered already.
var ErrWebCredentialExists = i18n.Errorf(tWebCredExists)

// ErrTooManyWebCredentials is why a key is not added: MaxWebCredentials are registered.
var ErrTooManyWebCredentials = i18n.Errorf(tTooManyWebCreds, MaxWebCredentials)

// errWebCredsBusy: another process holds the file's lock.
var errWebCredsBusy = i18n.Errorf(tWebCredsBusy)

// WebCredentials is the file of the passkeys in a folder, signed with an approval key. It
// is the port app.WebCredentials. Each call reads the file again; the changes are made
// under web-credentials.lock on what is read under it.
type WebCredentials struct {
	key  *Key             // signs the file
	file *Key             // the file's path and the user whose files are trusted (its checks)
	now  func() time.Time // when a key is registered (a test sets another)
}

// NewWebCredentials is the file of the passkeys in dir (xdg.ConfigDir, where the approval
// key is), signed with key.
func NewWebCredentials(dir string, key *Key) *WebCredentials {
	return &WebCredentials{key: key, file: &Key{path: filepath.Join(dir, WebCredentialsFile), uid: key.uid}, now: time.Now}
}

// Path is the file.
func (w *WebCredentials) Path() string { return w.file.path }

// webCredentialsDoc is the file: the keys as they were signed, and their HMAC.
type webCredentialsDoc struct {
	Credentials json.RawMessage `json:"credentials"`
	MAC         string          `json:"mac"`
}

type webCredentialJSON struct {
	ID        string    `json:"id"`         // base64url
	PublicKey string    `json:"public_key"` // SPKI, base64url
	Alg       int       `json:"alg"`
	SignCount uint32    `json:"sign_count"`
	AAGUID    string    `json:"aaguid"` // hex
	CreatedAt time.Time `json:"created_at"`
}

// Load is the registered keys (none without a file).
func (w *WebCredentials) Load() ([]webauthn.Credential, error) {
	return w.read()
}

// Add registers c, stamping now when it has no time. A file that cannot be trusted (its
// HMAC does not check, there is no approval key, or it does not read) is set aside as
// web-credentials.json.bad-<time> and replaced by one holding c only: Add is called only
// when the user says y in the TUI. A file in an unsafe place (a link, another user's,
// others may read it) is not replaced.
func (w *WebCredentials) Add(c webauthn.Credential) error {
	if len(c.ID) == 0 || len(c.ID) > webauthn.MaxCredentialID || len(c.PublicKey) == 0 || len(c.PublicKey) > webauthn.MaxPublicKey ||
		(c.Alg != webauthn.AlgES256 && c.Alg != webauthn.AlgRS256) || len(c.AAGUID) != 0 && len(c.AAGUID) != 16 {
		return i18n.Errorf(tBadCredential)
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = w.now()
	}
	c.CreatedAt = c.CreatedAt.UTC().Truncate(time.Second)
	return w.change(true, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		for _, x := range cs {
			if bytes.Equal(x.ID, c.ID) {
				return nil, false, ErrWebCredentialExists
			}
		}
		if len(cs) >= MaxWebCredentials {
			return nil, false, ErrTooManyWebCredentials
		}
		return append(cs, c), true, nil
	})
}

// Remove forgets the key id (nothing when it is not registered).
func (w *WebCredentials) Remove(id []byte) error {
	return w.change(false, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		out := cs[:0:0]
		for _, x := range cs {
			if !bytes.Equal(x.ID, id) {
				out = append(out, x)
			}
		}
		return out, len(out) != len(cs), nil
	})
}

// RaiseSignCount saves count for the key id when it is greater than the saved one, under
// the lock. A key that is not in the file (removed in the TUI meanwhile) is not added back
// (ErrWebCredentialGone). A count not greater than the saved one is webauthn.ErrSignCount
// (another approval with the same count came first, or the key was copied), unless both
// are 0 (Apple's passkeys).
func (w *WebCredentials) RaiseSignCount(id []byte, count uint32) error {
	return w.change(false, func(cs []webauthn.Credential) ([]webauthn.Credential, bool, error) {
		for i := range cs {
			if !bytes.Equal(cs[i].ID, id) {
				continue
			}
			switch {
			case count > cs[i].SignCount:
				cs[i].SignCount = count
				return cs, true, nil
			case count == 0 && cs[i].SignCount == 0:
				return cs, false, nil
			default:
				return nil, false, webauthn.ErrSignCount
			}
		}
		return nil, false, ErrWebCredentialGone
	})
}

// change reads the file again under the lock, and writes what f makes of it when it
// changed something. With reset, a file that cannot be trusted is set aside and taken as
// empty (see Add).
func (w *WebCredentials) change(reset bool, f func([]webauthn.Credential) ([]webauthn.Credential, bool, error)) error {
	dir := filepath.Dir(w.file.path)
	if err := w.file.checkDir(); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := w.file.checkDir(); err != nil {
		return err
	}
	unlock, err := w.lock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	cs, err := w.read()
	if err != nil && reset && (errors.Is(err, ErrWebCredentialsSignature) || errors.Is(err, ErrNoKey) || errors.Is(err, ErrWebCredentialsBroken)) {
		bad := fmt.Sprintf("%s.bad-%d", w.file.path, w.now().UnixNano())
		if rerr := os.Rename(w.file.path, bad); rerr != nil {
			return rerr
		}
		cs, err = nil, nil
	}
	if err != nil {
		return err
	}
	cs, changed, err := f(cs)
	if err != nil || !changed {
		return err
	}
	return w.write(dir, cs)
}

// lock takes the lock of the file (web-credentials.lock in dir, checked as the file is).
func (w *WebCredentials) lock(dir string) (func(), error) {
	path := filepath.Join(dir, webCredentialsLock)
	lf, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|openFlags, 0o600)
	if err != nil {
		if isLinkErr(err) {
			return nil, i18n.Errorf(tFileSymlink, tWebCredsWhat, path)
		}
		return nil, err
	}
	st, err := lf.Stat()
	if err == nil {
		err = w.file.checkFile(tWebCredsWhat, path, st)
	}
	if err != nil {
		lf.Close()
		return nil, err
	}
	unlock, err := lockFile(lf)
	if err != nil {
		lf.Close()
		if errors.Is(err, errBusy) {
			return nil, errWebCredsBusy
		}
		return nil, err
	}
	return func() { unlock(); lf.Close() }, nil
}

// read reads and checks the file: its folder and place (not a link, the user's own and
// only theirs), its size, its HMAC and its keys.
func (w *WebCredentials) read() ([]webauthn.Credential, error) {
	path := w.file.path
	if err := w.file.checkDir(); err != nil {
		return nil, err
	}
	b, err := w.file.readFile(tWebCredsWhat, path, maxWebCredentialsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc webCredentialsDoc
	if err := strictJSON(b, &doc); err != nil || len(doc.Credentials) == 0 {
		return nil, i18n.Errorf(tWebCredsIn, tWebCredsWhat, path, ErrWebCredentialsBroken)
	}
	ok, err := w.key.Verify(signedCredentials(doc.Credentials), doc.MAC)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrWebCredentialsSignature
	}
	var list []webCredentialJSON
	if err := strictJSON(doc.Credentials, &list); err != nil || len(list) > MaxWebCredentials {
		return nil, i18n.Errorf(tWebCredsIn, tWebCredsWhat, path, ErrWebCredentialsBroken)
	}
	out := make([]webauthn.Credential, 0, len(list))
	for _, j := range list {
		c, ok := fromJSON(j)
		if !ok {
			return nil, i18n.Errorf(tWebCredsIn, tWebCredsWhat, path, ErrWebCredentialsBroken)
		}
		for _, x := range out {
			if bytes.Equal(x.ID, c.ID) {
				return nil, i18n.Errorf(tWebCredsIn, tWebCredsWhat, path, ErrWebCredentialsBroken)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// write signs cs and writes the file through a new file (0600) renamed over it.
func (w *WebCredentials) write(dir string, cs []webauthn.Credential) error {
	list := make([]webCredentialJSON, 0, len(cs))
	for _, c := range cs {
		list = append(list, webCredentialJSON{
			ID:        base64.RawURLEncoding.EncodeToString(c.ID),
			PublicKey: base64.RawURLEncoding.EncodeToString(c.PublicKey),
			Alg:       c.Alg,
			SignCount: c.SignCount,
			AAGUID:    hex.EncodeToString(c.AAGUID),
			CreatedAt: c.CreatedAt,
		})
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	mac, err := w.key.Sign(signedCredentials(raw))
	if err != nil {
		return err
	}
	b, err := json.Marshal(webCredentialsDoc{Credentials: raw, MAC: mac})
	if err != nil {
		return err
	}
	// CreateTemp opens a new name with O_EXCL (never through a link) and mode 0600.
	f, err := os.CreateTemp(dir, ".web-credentials.tmp-*")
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
	if err := os.Rename(tmp, w.file.path); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

func signedCredentials(raw []byte) []byte {
	return append([]byte(webCredentialsPurpose), raw...)
}

func fromJSON(j webCredentialJSON) (webauthn.Credential, bool) {
	id, err := base64.RawURLEncoding.Strict().DecodeString(j.ID)
	if err != nil || len(id) == 0 || len(id) > webauthn.MaxCredentialID {
		return webauthn.Credential{}, false
	}
	pub, err := base64.RawURLEncoding.Strict().DecodeString(j.PublicKey)
	if err != nil || len(pub) == 0 || len(pub) > webauthn.MaxPublicKey {
		return webauthn.Credential{}, false
	}
	if j.Alg != webauthn.AlgES256 && j.Alg != webauthn.AlgRS256 {
		return webauthn.Credential{}, false
	}
	aaguid, err := hex.DecodeString(j.AAGUID)
	if err != nil || len(aaguid) != 0 && len(aaguid) != 16 {
		return webauthn.Credential{}, false
	}
	if len(aaguid) == 0 {
		aaguid = nil
	}
	return webauthn.Credential{ID: id, PublicKey: pub, Alg: j.Alg, SignCount: j.SignCount, AAGUID: aaguid, CreatedAt: j.CreatedAt}, true
}

// strictJSON decodes b into v, refusing unknown fields and anything after the value.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

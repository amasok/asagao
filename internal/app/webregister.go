package app

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// WebRegistrar starts the TUI's registration of a passkey (Issue #247, openspec/changes/
// web-passkey-approval design.md 3.1, copied from yugao's port of the same name): a Web
// server on this computer's loopback only, with the guards of asagao web and the
// registration's API only, that takes one key. internal/webui gives it, the wiring makes
// it and the TUI runs it. The TUI saves the key (WebCredentials.Add) only when the user
// says y, and only when nothing broke in.
type WebRegistrar interface {
	// Start starts the server; registered are the keys the browser must not register
	// again. It stops when ctx is done or the registration is closed.
	Start(ctx context.Context, registered []webauthn.Credential) (WebRegistration, error)
}

// WebRegistration is one registration's server.
type WebRegistration interface {
	// URL is what the browser opens (with its one-time token).
	URL() string
	// Received waits for the key: checked (create, then a get with the new key), or why
	// none came (ErrWebRegistrationInterrupted, ErrWebRegistrationTimeout, the check's
	// error, ctx's).
	Received(ctx context.Context) (webauthn.Credential, error)
	// Interrupted is closed once the guards refused a request (the token's second use, a
	// request without the cookie, a CSRF token, an Origin or a Host that does not match)
	// or a second registration came: the key received must not be saved. It is closed
	// too, and the server stopped, when the key received waited WebRegistrationHold for
	// the user's y (the server does not wait without end).
	Interrupted() <-chan struct{}
	// Close stops the server and waits for it: no request is handled after it.
	Close()
}

var (
	tRegistrationInterrupted = i18n.New("ほかの要求が来たので登録を取り消しました。自動操作を止めて、もう一度登録してください",
		"another request came, so the registration was called off; stop any automation of the browser and register again")
	tRegistrationTimeout = i18n.New("登録が時間内に終わりませんでした。登録しませんでした",
		"the registration did not finish in time; nothing was registered")
)

// WebRegistrationHold is how long a registration's server keeps a key received for the
// user's y in the TUI: then it is called off (Interrupted) and stops.
const WebRegistrationHold = 5 * time.Minute

var (
	// ErrWebRegistrationInterrupted is a registration called off by a request that broke
	// in (design.md 3.1 の 4).
	ErrWebRegistrationInterrupted = i18n.Errorf(tRegistrationInterrupted)
	// ErrWebRegistrationTimeout is a registration that did not come in time.
	ErrWebRegistrationTimeout = i18n.Errorf(tRegistrationTimeout)
)

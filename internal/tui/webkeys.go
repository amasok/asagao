package tui

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/webauthn"
)

// The passkeys' screen (P in the outbox overlay; Issue #247, design-web.md 5 章,
// design.md 3.1, copied from yugao's webkeys.go): the passkeys registered, a to register
// one through a registration's server in the browser (app.WebRegistrar), x to remove one.
// A key received is saved only when the user says y to the question whether the OS's
// Touch ID asked for a finger (a virtual authenticator a driven browser adds asks for
// none), and only when no request broke into the registration meanwhile.

// webSettle is how long after the browser was opened y is not taken: the one-time token
// is in the command that opens the browser (ps shows it), so another program may use it
// before a browser slow to start does. The browser coming later then breaks in (the
// token's second use), which is seen only if y waits for it.
const webSettle = 10 * time.Second

// webKeys is the passkeys' screen's state.
type webKeys struct {
	deps   *Deps
	lang   i18n.Lang
	ctx    context.Context
	now    func() time.Time
	list   []webauthn.Credential
	loaded bool
	cursor int
	status string
	isErr  bool
	ask    string         // a y/n question ("" none)
	yes    func() tea.Cmd // what y does
	reg    *webReg        // the registration running
	busy   bool           // saving or removing
}

// webReg is one registration.
type webReg struct {
	ctx    context.Context
	cancel context.CancelFunc
	r      app.WebRegistration // nil while it starts
	cred   *webauthn.Credential
	at     time.Time
	opened time.Time // when the browser was opened
}

// stop stops the registration's server (Close waits for it).
func (g *webReg) stop() {
	g.cancel()
	if g.r != nil {
		g.r.Close()
	}
}

// The screen's messages: each names its screen, so that one of a screen closed is only
// cleaned up after.
type (
	wkMsg interface{ owner() *webKeys }

	wkLoadedMsg struct {
		w    *webKeys
		list []webauthn.Credential
		err  error
	}
	wkStartedMsg struct {
		w   *webKeys
		reg *webReg
		r   app.WebRegistration
		err error
	}
	wkReceivedMsg struct {
		w    *webKeys
		reg  *webReg
		cred webauthn.Credential
		err  error
	}
	wkInterruptedMsg struct {
		w   *webKeys
		reg *webReg
	}
	wkDoneMsg struct {
		w      *webKeys
		status string
		err    error
	}
)

func (m wkLoadedMsg) owner() *webKeys      { return m.w }
func (m wkStartedMsg) owner() *webKeys     { return m.w }
func (m wkReceivedMsg) owner() *webKeys    { return m.w }
func (m wkInterruptedMsg) owner() *webKeys { return m.w }
func (m wkDoneMsg) owner() *webKeys        { return m.w }

// openWebKeys opens the passkeys' screen over the outbox overlay, or says why it does not
// open.
func (m *Model) openWebKeys() tea.Cmd {
	d := &m.deps
	switch {
	case !d.WebApproval:
		m.status = tWkDisabled.In(m.lang)
		if d.WebApprovalOthersCanWrite {
			m.status += tWkOthersWrite.In(m.lang)
		}
		return nil
	case d.WebCredentials == nil || d.WebRegistrar == nil || d.OpenLoopback == nil:
		m.status = tWkUnavailable.In(m.lang)
		return nil
	}
	w := &webKeys{deps: d, lang: m.lang, ctx: m.ctx, now: d.Now}
	m.wk = w
	return w.load()
}

// updateWebKeys handles the screen's messages; one of a screen closed only stops what it
// left running.
func (m *Model) updateWebKeys(msg tea.Msg) (tea.Cmd, bool) {
	wm, ok := msg.(wkMsg)
	if !ok {
		return nil, false
	}
	return wm.owner().update(wm), true
}

// handleWebKeysKey is a key while the passkeys' screen is open.
func (m *Model) handleWebKeysKey(key string) (tea.Model, tea.Cmd) {
	cmd, closed := m.wk.key(key)
	if closed {
		m.wk = nil
	}
	return m, cmd
}

func (w *webKeys) load() tea.Cmd {
	creds := w.deps.WebCredentials
	return func() tea.Msg {
		list, err := creds.Load()
		return wkLoadedMsg{w: w, list: list, err: err}
	}
}

func (w *webKeys) setStatus(s string) { w.status, w.isErr = s, false }
func (w *webKeys) setErr(err error)   { w.status, w.isErr = errText(w.lang, err), true }

// close stops a registration still running (nothing is saved).
func (w *webKeys) close() {
	if w.reg != nil {
		reg := w.reg
		w.reg = nil
		reg.stop()
	}
}

// update handles one of the screen's messages.
func (w *webKeys) update(msg wkMsg) tea.Cmd {
	switch msg := msg.(type) {
	case wkLoadedMsg:
		if msg.err != nil {
			w.setErr(msg.err)
			return nil
		}
		w.list, w.loaded = msg.list, true
		w.cursor = max(min(w.cursor, len(w.list)-1), 0)
	case wkStartedMsg:
		if msg.reg != w.reg { // called off meanwhile: the server started is stopped
			if msg.r != nil {
				return func() tea.Msg { msg.r.Close(); return nil }
			}
			return nil
		}
		if msg.err != nil {
			w.reg = nil
			w.setErr(msg.err)
			return nil
		}
		msg.reg.r, msg.reg.opened = msg.r, w.now()
		reg := msg.reg
		return func() tea.Msg {
			cred, err := reg.r.Received(reg.ctx)
			return wkReceivedMsg{w: w, reg: reg, cred: cred, err: err}
		}
	case wkReceivedMsg:
		if msg.reg != w.reg {
			return nil
		}
		reg := msg.reg
		if msg.err != nil {
			w.reg = nil
			if errors.Is(msg.err, app.ErrWebRegistrationInterrupted) || errors.Is(msg.err, app.ErrWebRegistrationTimeout) {
				w.setErr(msg.err)
			} else {
				w.status, w.isErr = tWkNotRegistered.F(w.lang, errText(w.lang, msg.err)), true
			}
			return func() tea.Msg { reg.stop(); return nil }
		}
		cred := msg.cred
		reg.cred, reg.at = &cred, w.now()
		// Something breaking in while the user is asked calls it off.
		return func() tea.Msg {
			select {
			case <-reg.r.Interrupted():
				return wkInterruptedMsg{w: w, reg: reg}
			case <-reg.ctx.Done():
				return nil
			}
		}
	case wkInterruptedMsg:
		if msg.reg != w.reg {
			return nil
		}
		w.reg = nil
		if reg := msg.reg; reg.cred != nil && w.now().Sub(reg.at) >= app.WebRegistrationHold {
			// the server stopped waiting for y (nothing broke in)
			w.setErr(app.ErrWebRegistrationTimeout)
		} else {
			w.setErr(app.ErrWebRegistrationInterrupted)
		}
		reg := msg.reg
		return func() tea.Msg { reg.stop(); return nil }
	case wkDoneMsg:
		w.busy = false
		if msg.err != nil {
			w.setErr(msg.err)
		} else {
			w.setStatus(msg.status)
		}
		return w.load()
	}
	return nil
}

// key handles a key on the screen: closed when it goes back to the outbox overlay.
func (w *webKeys) key(s string) (cmd tea.Cmd, closed bool) {
	if w.ask != "" {
		yes := w.yes
		w.ask, w.yes = "", nil
		if s == "y" {
			return yes(), false
		}
		w.setStatus(tWkKept.In(w.lang))
		return nil, false
	}
	if w.reg != nil {
		return w.regKey(s), false
	}
	w.status = ""
	switch s {
	case "esc", "q":
		if w.busy {
			// Its outcome (an error saving or removing) is shown here: not dropped.
			w.setStatus(tWkBusy.In(w.lang))
			return nil, false
		}
		w.close()
		return nil, true
	case "j", "down":
		w.cursor = min(w.cursor+1, max(len(w.list)-1, 0))
	case "k", "up":
		w.cursor = max(w.cursor-1, 0)
	case "a":
		if w.busy || !w.loaded {
			return nil, false
		}
		return w.start(), false
	case "x":
		if w.busy || w.cursor >= len(w.list) {
			return nil, false
		}
		c := w.list[w.cursor]
		label := webauthn.KeyLabel(c.ID)
		w.ask = tWkRemoveAsk.F(w.lang, label)
		if len(w.list) == 1 {
			w.ask = tWkRemoveLastAsk.F(w.lang, label)
		}
		id, creds := c.ID, w.deps.WebCredentials
		w.yes = func() tea.Cmd {
			w.busy = true
			return func() tea.Msg {
				err := creds.Remove(id)
				return wkDoneMsg{w: w, status: tWkRemoved.F(w.lang, label), err: err}
			}
		}
	}
	return nil, false
}

// start makes the approval key when there is none (it signs the passkeys' file), starts a
// registration's server and opens its page in the browser.
func (w *webKeys) start() tea.Cmd {
	ctx, cancel := context.WithCancel(w.ctx)
	reg := &webReg{ctx: ctx, cancel: cancel}
	w.reg = reg
	w.setStatus("")
	registered := append([]webauthn.Credential(nil), w.list...)
	d, l := w.deps, w.lang
	return func() tea.Msg {
		if d.PrepareApprovalKey != nil {
			if err := d.PrepareApprovalKey(); err != nil {
				cancel()
				return wkStartedMsg{w: w, reg: reg, err: errors.New(tWkNoKey.F(l, errText(l, err)))}
			}
		}
		r, err := d.WebRegistrar.Start(ctx, registered)
		if err != nil {
			cancel()
			return wkStartedMsg{w: w, reg: reg, err: err}
		}
		if err := d.OpenLoopback(r.URL()); err != nil {
			cancel()
			r.Close()
			return wkStartedMsg{w: w, reg: reg, err: errors.New(tWkNoBrowser.F(l, errText(l, err)))}
		}
		return wkStartedMsg{w: w, reg: reg, r: r}
	}
}

// regKey handles a key while registering: y saves the key received (when nothing broke
// in), n and esc call it off.
func (w *webKeys) regKey(s string) tea.Cmd {
	reg := w.reg
	switch s {
	case "n", "esc", "q":
		w.reg = nil
		w.setStatus(tWkDropped.In(w.lang))
		return func() tea.Msg { reg.stop(); return nil }
	case "y":
		if reg.cred == nil || reg.r == nil {
			return nil
		}
		settle := w.deps.WebSettle
		if settle <= 0 {
			settle = webSettle
		}
		if left := settle - w.now().Sub(reg.opened); left > 0 {
			secs := int((left + time.Second - 1) / time.Second)
			w.setStatus(tWkSettle.N(w.lang, secs, secs))
			return nil
		}
		w.reg = nil
		w.busy = true
		cred, creds, l := *reg.cred, w.deps.WebCredentials, w.lang
		return func() tea.Msg {
			// The server is stopped first: no request comes after the look below.
			reg.stop()
			select {
			case <-reg.r.Interrupted():
				return wkDoneMsg{w: w, err: app.ErrWebRegistrationInterrupted}
			default:
			}
			err := creds.Add(cred)
			return wkDoneMsg{w: w, status: tWkSaved.F(l, webauthn.KeyLabel(cred.ID)), err: err}
		}
	}
	return nil
}

// authenticator is what an AAGUID says the key's authenticator is.
func (w *webKeys) authenticator(aaguid []byte) string {
	if n := webauthn.AuthenticatorNameIn(w.lang, aaguid); n != "" {
		return tWkClaimed.F(w.lang, n)
	}
	return tWkUnknownAuth.In(w.lang)
}

// renderWebKeys draws the passkeys' screen in the outbox overlay's place.
func (m *Model) renderWebKeys(wd, h int) string {
	w := m.wk
	l := m.lang
	inner := max(10, wd-4)
	var lines []string
	add := func(style func(...string) string, text string) {
		for _, s := range wrapLines(text, inner) {
			if style != nil {
				s = style(s)
			}
			lines = append(lines, s)
		}
	}
	keys := tWkKeys.In(l)
	if g := w.reg; g != nil {
		keys = tWkCancelKeys.In(l)
		switch {
		case g.cred != nil:
			add(nil, tWkReceived.F(l, webauthn.KeyLabel(g.cred.ID), w.authenticator(g.cred.AAGUID), g.at.Local().Format("01/02 15:04")))
			add(m.st.today.Render, tWkAskTouch.In(l))
			add(m.st.today.Render, tWkAskTouchNo.In(l))
			add(m.st.dim.Render, tWkAskTouchWhy.In(l))
			keys = tWkYesNoKeys.In(l)
		case g.r == nil:
			add(m.st.dim.Render, tWkStarting.In(l))
		default:
			add(nil, tWkOpened.In(l))
			add(m.st.dim.Render, tWkNoDriving.In(l))
		}
	} else {
		add(m.st.label.Render, tWkEnabled.In(l))
		lines = append(lines, "")
		switch {
		case !w.loaded && w.status == "":
			add(m.st.dim.Render, tWkReading.In(l))
		case w.loaded && len(w.list) == 0:
			add(nil, tWkNone.In(l))
		}
		for i, c := range w.list {
			line := webauthn.KeyLabel(c.ID) + "  " + w.authenticator(c.AAGUID)
			if !c.CreatedAt.IsZero() {
				line += "   " + tWkRegisteredAt.F(l, c.CreatedAt.Local().Format("2006-01-02 15:04"))
			}
			lines = append(lines, m.highlight(line, inner, i == w.cursor, true))
		}
	}
	status, isErr := w.status, w.isErr
	if w.ask != "" {
		status, isErr = w.ask, false
	}
	lines = append(lines, "")
	if status != "" {
		style := m.st.dim
		if isErr {
			style = m.st.errorText
		}
		add(style.Render, status)
	}
	add(m.st.dim.Render, keys)
	return m.pane(tWkTitle.In(l), lines, wd, h, true)
}

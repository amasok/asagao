package tui

// y: copy the task's (or, in the sidebar, the project's) URL, a Markdown link to it, or its
// gid (Issue #287, openspec copy-url design.md). The text goes both to the terminal (OSC 52,
// tea.SetClipboard) and to the OS's command (Deps.CopyText = clipboard.Copy). The functions
// that make the text are pure: what is copied came from Asana or GitHub, so the URL is
// checked and the name escaped before it is pasted where it becomes a link.

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/clipboard"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/i18n"
)

// copyTarget is what the copy menu copies, decided when it opens (not read again when a
// row is chosen: the list may change meanwhile).
type copyTarget struct {
	gid     string
	name    string // as it came (not on one line yet)
	url     string // "": none (local, a draft)
	place   localgid.Place
	draft   bool // a draft item of a GitHub Project: no URL of its own
	project bool // a project of the sidebar, not a task
}

// The values of the copy menu's rows (and their keys).
const (
	copyURL      = "u"
	copyMarkdown = "m"
	copyGID      = "g"
)

const (
	maxCopyURL     = 2048 // bytes
	maxCopyGID     = 128  // bytes
	maxLinkName    = 200  // runes
	copyHeadWidth  = 60   // cells of the copied text told in the status line
	copyHintWidth  = 48   // cells of the copied text shown on a row of the menu
	copyNameInMenu = 60   // cells of the name in the menu's title
)

// copyURLOK reports whether u may be copied as the URL of a thing of place: https, no user
// nor port, only the ASCII characters of design.md 5.1 (no space, control, parenthesis,
// angle or square bracket, backslash, quote nor ; $ ! *: Issue #289), at most maxCopyURL bytes, and on Asana's
// host (app.asana.com) or, for GitHub's, github.com.
func copyURLOK(place localgid.Place, u string) bool {
	if u == "" || len(u) > maxCopyURL {
		return false
	}
	for i := 0; i < len(u); i++ {
		if !urlChar(u[i]) {
			return false
		}
	}
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.User != nil || p.Port() != "" || p.Opaque != "" {
		return false
	}
	host := "app.asana.com"
	if place == localgid.PlaceGitHub {
		host = "github.com"
	}
	return strings.EqualFold(p.Host, host)
}

// urlChar reports whether c may be in a URL copied (design.md 5.1).
func urlChar(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	// Not ; $ ! * ' (design.md 5.1 had them, Issue #289): a URL pasted into a shell without
	// quotes would end a command there or expand. Asana's and GitHub's URLs need none.
	return strings.IndexByte("-._~:/?#@&+,=%", c) >= 0
}

// asanaFallbackURL is the URL of Asana's task (or project) gid when its permalink_url is
// not cached yet (sent a moment ago): "" when gid is not all digits.
func asanaFallbackURL(gid string, project bool) string {
	if gid == "" || len(gid) > 64 {
		return ""
	}
	for i := 0; i < len(gid); i++ {
		if gid[i] < '0' || gid[i] > '9' {
			return ""
		}
	}
	if project {
		return "https://app.asana.com/0/" + gid
	}
	return "https://app.asana.com/0/0/" + gid
}

// linkEscaped are the ASCII punctuation characters escaped in a link's text (design.md
// 5.2): CommonMark lets a backslash escape any of them.
const linkEscaped = "\\[]<>`&*_|!"

// linkName is name as the text of a Markdown link: on one line, cut at maxLinkName runes,
// its punctuation escaped; "(untitled)" when nothing is left.
func linkName(name string, l i18n.Lang) string {
	s := oneline.String(name)
	if utf8.RuneCountInString(s) > maxLinkName {
		s = string([]rune(s)[:maxLinkName-1]) + "…"
	}
	if s == "" {
		return tCopyUntitled.In(l)
	}
	var b strings.Builder
	for _, r := range s {
		if r < utf8.RuneSelf && strings.IndexByte(linkEscaped, byte(r)) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// markdownLink is "[name](url)", name made safe by linkName (url checked by copyURLOK).
func markdownLink(name, u string, l i18n.Lang) string {
	return "[" + linkName(name, l) + "](" + u + ")"
}

// copyGIDOK reports whether g may be copied as a gid: printable ASCII without spaces, at
// most maxCopyGID bytes.
func copyGIDOK(g string) bool {
	if g == "" || len(g) > maxCopyGID {
		return false
	}
	for i := 0; i < len(g); i++ {
		if g[i] <= ' ' || g[i] > '~' {
			return false
		}
	}
	return true
}

// urlState is t's URL to copy, or why there is none (a text to show).
func (t copyTarget) urlState(l i18n.Lang) (string, string) {
	switch {
	case t.place == localgid.PlaceDesk || app.LocalOnly(t.gid) || localgid.IsLocal(t.gid):
		return "", tCopyNotInAsana.In(l)
	case t.draft:
		return "", tCopyDraftNoURL.In(l)
	}
	u := t.url
	if u == "" && t.place != localgid.PlaceGitHub {
		u = asanaFallbackURL(t.gid, t.project)
	}
	if !copyURLOK(t.place, u) {
		return "", tCopyBadURL.In(l)
	}
	return u, ""
}

// copyText is the text of row value for t ("" when it cannot be copied).
func (t copyTarget) copyText(value string, l i18n.Lang) string {
	switch value {
	case copyURL, copyMarkdown:
		u, _ := t.urlState(l)
		if u == "" || value == copyURL {
			return u
		}
		return markdownLink(t.name, u, l)
	case copyGID:
		if copyGIDOK(t.gid) {
			return t.gid
		}
	}
	return ""
}

// copyItems are the menu's three rows for t: what each copies on the right, or, greyed
// out, why it cannot.
func copyItems(t copyTarget, l i18n.Lang) []pickerItem {
	names := []string{tCopyRowURL.In(l), tCopyRowMarkdown.In(l), tCopyRowGID.In(l)}
	w := 0
	for _, n := range names {
		w = max(w, ansi.StringWidth(n))
	}
	why, gidWhy := "", ""
	if _, r := t.urlState(l); r != "" {
		why = r
	}
	if !copyGIDOK(t.gid) {
		gidWhy = tCopyBadGID.In(l)
	}
	var items []pickerItem
	for i, v := range []string{copyURL, copyMarkdown, copyGID} {
		it := pickerItem{label: v + "  " + padRight(names[i], w), value: v, name: names[i]}
		reason := why
		if v == copyGID {
			reason = gidWhy
		}
		if reason != "" {
			it.disabled, it.hint = true, reason
		} else {
			it.hint = ansi.Truncate(oneline.String(t.copyText(v, l)), copyHintWidth, "…")
		}
		items = append(items, it)
	}
	return items
}

// copyReady: y is offered on a task, and in the sidebar on a project only.
func (m *Model) copyReady() bool {
	return m.keyContext() != ctxSidebar || m.copyReadyInSidebar()
}

// copyReadyInSidebar: y works in the sidebar on a project (Asana's, GitHub's or a local one).
func (m *Model) copyReadyInSidebar() bool {
	if m.focus != paneSidebar || m.inDetail() || len(m.scopes) == 0 {
		return false
	}
	sc := m.currentScope()
	return sc.kind == scopeProject && sc.project != ""
}

// copyTargetNow is what y acts on now: the sidebar's project, or the task o opens.
func (m *Model) copyTargetNow() (copyTarget, bool) {
	if m.copyReadyInSidebar() {
		sc := m.currentScope()
		t := copyTarget{gid: sc.project, name: sc.name, url: sc.permalink, project: true}
		switch {
		case sc.gh != nil:
			t.place, t.url = localgid.PlaceGitHub, sc.gh.URL
		case sc.local:
			t.place = localgid.PlaceDesk
		}
		return t, true
	}
	if m.focus == paneSidebar && !m.inDetail() {
		return copyTarget{}, false
	}
	task := m.actionTask()
	if task == nil {
		return copyTarget{}, false
	}
	t := copyTarget{gid: task.GID, name: task.Name, url: task.PermalinkURL, place: task.Place}
	if task.GitHub != nil || app.OnGitHub(task.GID) {
		t.place = localgid.PlaceGitHub
		t.draft = task.GitHub != nil && task.GitHub.Type == ghmodel.ItemDraft
	}
	return t, true
}

// openCopyMenu opens the copy menu for what y acts on.
func (m *Model) openCopyMenu() tea.Cmd {
	t, ok := m.copyTargetNow()
	if !ok {
		return nil
	}
	name := ansi.Truncate(oneline.String(t.name), copyNameInMenu, "…")
	if t.place == localgid.PlaceDesk {
		name = markLocal + " " + name
	}
	title := tCopyTitle.F(m.lang, name)
	if t.project {
		title = tCopyTitleProject.F(m.lang, name)
	}
	items := copyItems(t, m.lang)
	m.picker = &picker{kind: pickCopy, title: title, items: items, cursor: nextChoosable(items, 0, 1),
		note: tCopyNote.In(m.lang), copy: &t}
	return nil
}

// handleCopyKey is a key of the copy menu (design.md 2.3): u / m / g copy that row at once
// (a greyed one says why and stays open), enter / space / y the cursor's; the other
// choosers' g, G and / do nothing here. ok is false for the keys left to handlePickerKey.
func (m *Model) handleCopyKey(p *picker, key string) (tea.Cmd, bool) {
	switch key {
	case copyURL, copyMarkdown, copyGID:
		for _, it := range p.items {
			if it.value != key {
				continue
			}
			if it.disabled {
				m.status = it.hint
				return nil, true
			}
			return m.copyChosen(p, it), true
		}
		return nil, true
	case "enter", "space", "y":
		if !p.selectable(p.cursor) {
			return nil, true
		}
		return m.copyChosen(p, p.items[p.cursor]), true
	case "G", "end", "home", "/":
		return nil, true
	}
	return nil, false
}

// copyDoneMsg is the OS command's result of copy number seq.
type copyDoneMsg struct {
	seq     int
	head    string
	command string
	err     error
}

// copyChosen copies row it of p: to the terminal (OSC 52) and, but on the far side of SSH
// (where it would fill that computer's clipboard), with the OS's command.
func (m *Model) copyChosen(p *picker, it pickerItem) tea.Cmd {
	if p.copy == nil {
		return nil
	}
	text := p.copy.copyText(it.value, m.lang)
	if text == "" {
		return nil
	}
	m.picker = nil
	m.copySeq++
	seq := m.copySeq
	head := ansi.Truncate(oneline.String(text), copyHeadWidth, "…")
	run := m.deps.CopyText
	if run == nil || m.deps.RemoteSession {
		m.status = tCopySentOSC52.F(m.lang, head)
		return tea.SetClipboard(text)
	}
	ctx := m.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	copyCmd := func() tea.Msg {
		name, err := run(ctx, text)
		return copyDoneMsg{seq: seq, head: head, command: name, err: err}
	}
	return tea.Batch(tea.SetClipboard(text), copyCmd)
}

// copyDone tells the result of the OS's command, only of the last copy (an older one
// arriving late leaves the status line alone).
func (m *Model) copyDone(msg copyDoneMsg) {
	if msg.seq != m.copySeq {
		return
	}
	l := m.lang
	var re *clipboard.RunError
	switch {
	case msg.err == nil:
		m.status = tCopied.F(l, msg.head)
	case errors.Is(msg.err, clipboard.ErrNoCommand):
		m.status = tCopySentOSC52.F(l, msg.head)
	case errors.As(msg.err, &re) && re.Timeout:
		m.status = tCopyOSC52Timeout.F(l, oneline.String(re.Command), int(clipboard.Timeout/time.Second))
	case errors.As(msg.err, &re) && re.Code >= 0:
		m.status = tCopyOSC52Failed.F(l, oneline.String(re.Command), re.Code)
	default:
		m.status = tCopyOSC52Error.F(l, oneline.String(i18n.Message(l, msg.err)))
	}
}

// updateCopy handles the copy's messages.
func (m *Model) updateCopy(msg tea.Msg) (tea.Cmd, bool) {
	if msg, ok := msg.(copyDoneMsg); ok {
		m.copyDone(msg)
		return nil, true
	}
	return nil, false
}

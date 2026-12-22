package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/asagao/internal/app"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/domain/oneline"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// o 外で開く・コピー (Issue #326, design-2.md 6 章): the browser, the clipboard, the images
// and the attachments. What is copied and which URLs may be is copy.go's.

// openOut is o: on a task, on marked tasks, or in the sidebar on a project.
func (m *Model) openOut() tea.Cmd {
	if m.keyContext() == ctxSidebar {
		if !m.copyReadyInSidebar() {
			return nil
		}
		return m.showAct(&actWindow{kind: windowOut, loaded: true})
	}
	return m.openAct(windowOut)
}

// copyTargetOf is what copying t gives.
func copyTargetOf(t readmodel.TaskSummary) copyTarget {
	c := copyTarget{gid: t.GID, name: t.Name, url: t.PermalinkURL, place: t.Place}
	if t.GitHub != nil || app.OnGitHub(t.GID) {
		c.place = localgid.PlaceGitHub
		c.draft = t.GitHub != nil && t.GitHub.Type == ghmodel.ItemDraft
	}
	return c
}

// outRows are the rows of the o window.
func (m *Model) outRows() []windowRow {
	w, l := m.act, m.lang
	var targets []copyTarget
	if len(w.tasks) == 0 {
		t, ok := m.copyTargetNow()
		if !ok {
			return nil
		}
		targets = []copyTarget{t}
	}
	for _, t := range w.tasks {
		targets = append(targets, copyTargetOf(t))
	}
	browser := windowRow{key: "o", label: tWinOpenBrowser.In(l)}
	switch {
	case w.bulk:
		browser.why = tOneByOne.In(l)
	case len(w.tasks) == 0:
		if u, why := targets[0].urlState(l); why != "" {
			browser.why = why
		} else {
			browser.act = func(m *Model) tea.Cmd { return m.openURL(u) }
		}
	default:
		browser.act = (*Model).openInBrowser
		if _, why := targets[0].urlState(l); why != "" {
			browser.why, browser.act = why, nil
		}
		browser = m.gated("browser", browser)
	}
	if w.pull != nil {
		u := w.pull.URL
		browser = windowRow{key: "o", label: tWinOpenBrowser.In(l), value: pullRef(*w.pull), act: func(m *Model) tea.Cmd { return m.openURL(u) }}
	}
	rows := []windowRow{browser}
	for _, c := range []struct{ key, value, label, row string }{
		{"u", copyURL, tCopyRowURL.In(l), tWinCopyURL.In(l)},
		{"l", copyMarkdown, tCopyRowMarkdown.In(l), tWinCopyLink.In(l)},
		{"g", copyGID, tCopyRowGID.In(l), tWinCopyGID.In(l)},
	} {
		r := windowRow{key: c.key, label: c.row}
		text, skipped := copyTexts(m, targets, c.value)
		if text == "" {
			r.why = tWinNothingToCopy.In(l)
			if !w.bulk {
				for _, it := range copyItems(targets[0], l) {
					if it.value == c.value && it.disabled {
						r.why = it.hint
					}
				}
			}
			rows = append(rows, r)
			continue
		}
		if w.bulk {
			n := len(targets) - skipped
			r.value = tWinCount.N(l, n, n)
			if skipped > 0 {
				r.value += tWinSkipped.N(l, skipped, skipped)
			}
		} else {
			r.value = ansi.Truncate(oneline.String(text), copyHintWidth, "…")
		}
		n := len(targets) - skipped
		r.act = func(m *Model) tea.Cmd {
			head := ansi.Truncate(oneline.String(text), copyHeadWidth, "…")
			if w.bulk {
				head = c.label + " " + tWinCount.N(m.lang, n, n)
			}
			return m.copyOut(text, head)
		}
		rows = append(rows, r)
	}
	if len(w.tasks) == 0 {
		return rows
	}
	images := windowRow{key: "i", label: tWinImages.In(l)}
	files := windowRow{key: "a", label: tWinAttachments.In(l)}
	switch {
	case w.bulk:
		images.why, files.why = tOneByOne.In(l), tOneByOne.In(l)
	case w.detail == nil && !w.loaded: // (read in a moment)
		wait := func(key string) func(*Model) tea.Cmd {
			return func(m *Model) tea.Cmd { m.act.pending = key; return nil }
		}
		images.act, images.stays, files.act, files.stays = wait("i"), true, wait("a"), true
	case w.detail == nil:
		images.why, files.why = tMoreOff.In(l), tMoreOff.In(l)
	default:
		d := w.detail
		n := len(taskImages(d))
		images.value = tWinImageCount.N(l, n, n)
		images.act = func(m *Model) tea.Cmd { return m.viewImagesOf(d) }
		if n == 0 && d.DetailsFetchedAt != "" {
			images.why, images.act = tImgNone.In(l), nil
		}
		names := make([]string, len(d.Attachments))
		for i, a := range d.Attachments {
			names[i] = one(a.Name)
		}
		if len(names) == 0 {
			files.why = tWinNoAttachment.In(l)
		} else {
			files.value = m.andMore(names)
			files.act = func(m *Model) tea.Cmd { return m.openAttachments(d) }
		}
	}
	return append(rows, m.gated("images", images), m.gated("images", files))
}

// copyTexts is row value of each of targets, a line for each in their order; skipped are
// those that have none (local-only, not sent yet, a draft…).
func copyTexts(m *Model, targets []copyTarget, value string) (string, int) {
	var out []string
	for _, t := range targets {
		if s := t.copyText(value, m.lang); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n"), len(targets) - len(out)
}

// copyOut copies text, told as head in the status line: to the terminal (OSC 52) and, but
// on the far side of SSH (where it would fill that computer's clipboard), with the OS's
// command.
func (m *Model) copyOut(text, head string) tea.Cmd {
	m.copySeq++
	seq := m.copySeq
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

// openAttachments opens the attachment of d, or chooses which.
func (m *Model) openAttachments(d *readmodel.TaskDetail) tea.Cmd {
	if len(d.Attachments) == 1 {
		return m.openAttachmentOf(d, d.Attachments[0])
	}
	p := &picker{kind: pickAttachment, title: tWinAttachments.In(m.lang), detail: d}
	for _, a := range d.Attachments {
		p.items = append(p.items, pickerItem{label: one(a.Name), value: a.GID})
	}
	m.picker = p
	return nil
}

// attachmentChosen opens the attachment item of p.
func (m *Model) attachmentChosen(p *picker, item pickerItem) tea.Cmd {
	i := slices.IndexFunc(p.detail.Attachments, func(a readmodel.AttachmentView) bool { return a.GID == item.value })
	if i < 0 {
		return nil
	}
	return m.openAttachmentOf(p.detail, p.detail.Attachments[i])
}

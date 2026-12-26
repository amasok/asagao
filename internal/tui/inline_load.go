package tui

import (
	"cmp"
	"context"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/imageview"
)

// The images of a text are loaded just by looking at the task, and anyone who can comment on
// it can put many there. So a few are downloaded and decoded at a time, the others wait
// their turn, and what is loaded is kept only up to a limit.

const (
	// maxInlineLoads is how many images are downloaded and decoded at the same time: two, so
	// that a slow one does not hold up all the others.
	maxInlineLoads = 2
	// maxInlineBytes is how much of the images loaded (PNG) is kept: over ten photos of 12
	// megapixels, which are about 20MB each as PNG.
	maxInlineBytes = 256 << 20
)

// inlineLoads are the images of one task being loaded, and those waiting for their turn.
type inlineLoads struct {
	task    string   // whose images they are ("" none)
	waiting []string // attachment gids, in reading order
	running int      // loads not ended, those of a task left included
	gen     int      // counts the tasks left: what a load begun before brings is not used
	most    int      // how many bytes of images are kept (0: maxInlineBytes; the tests set it)
	ctx     context.Context
	cancel  context.CancelFunc
}

type inlineLoadedMsg struct {
	gid      string
	gen      int
	png      []byte
	pxW, pxH int
	err      error
}

// prepareInline starts loading the images of the current task for inline display.
func (m *Model) prepareInline() tea.Cmd {
	d := m.detail.task
	if !m.deps.InlineImages || d == nil {
		return nil
	}
	loads := &m.cache.loads
	if loads.task != d.GID {
		m.leaveInline()
		loads.task = d.GID
		loads.ctx, loads.cancel = context.WithCancel(m.ctx)
	}
	if m.cache.inline == nil {
		m.cache.inline = map[string]*inlineImage{}
	}
	for _, gid := range taskImages(d) {
		if img := m.cache.inline[gid]; img != nil && (img.loading || img.png != nil || img.noRoom) {
			continue // loading or loaded; failed images are tried again, but for want of room
		}
		m.cache.inline[gid] = &inlineImage{loading: true}
		loads.waiting = append(loads.waiting, gid)
	}
	return m.loadInline()
}

// loadInline starts the loads whose turn it is.
func (m *Model) loadInline() tea.Cmd {
	loads := &m.cache.loads
	var cmds []tea.Cmd
	for loads.running < maxInlineLoads && len(loads.waiting) > 0 {
		gid := loads.waiting[0]
		loads.waiting = loads.waiting[1:]
		loads.running++
		cmds = append(cmds, m.loadImage(gid))
	}
	return m.background(tea.Batch(cmds...))
}

func (m *Model) loadImage(gid string) tea.Cmd {
	loads := m.cache.loads
	syncer := m.attachments(true) // offline: cached files only
	return func() tea.Msg {
		msg := inlineLoadedMsg{gid: gid, gen: loads.gen}
		path, err := syncer.DownloadAttachment(loads.ctx, loads.task, gid)
		if err == nil {
			err = loads.ctx.Err() // the task was left meanwhile: nothing to read
		}
		if err != nil {
			msg.err = err
			return msg
		}
		data, err := os.ReadFile(path)
		if err != nil {
			msg.err = err
			return msg
		}
		msg.png, msg.pxW, msg.pxH, err = imageview.ToPNG(data)
		if err != nil {
			msg.err = i18n.Errorf(tImgUnreadable, filepath.Base(path), err)
		}
		return msg
	}
}

// leaveInline gives up on the images still loading: those waiting are not begun, and those
// begun are told to stop. They count as running until they did.
func (m *Model) leaveInline() {
	loads := &m.cache.loads
	if loads.task == "" {
		return
	}
	loads.cancel()
	loads.task, loads.waiting = "", nil
	loads.gen++
	for gid, img := range m.cache.inline {
		if img.loading || img.noRoom {
			delete(m.cache.inline, gid)
		}
	}
}

// leaveInlineOfOthers is leaveInline once another task is shown, or none. It is called
// after every update, as what is shown changes in many places.
func (m *Model) leaveInlineOfOthers() {
	if d := m.detail.task; d == nil || d.GID != m.cache.loads.task {
		m.leaveInline()
	}
}

func (m *Model) onInlineLoaded(msg inlineLoadedMsg) tea.Cmd {
	loads := &m.cache.loads
	loads.running = max(0, loads.running-1)
	img := m.cache.inline[msg.gid]
	if msg.gen != loads.gen || img == nil {
		return m.loadInline() // of a task left
	}
	if msg.err == nil && !m.roomForInline(len(msg.png)) {
		img.noRoom, msg.err = true, i18n.Errorf(tImgTooMuch, maxInlineBytes>>20)
	}
	img.loading, img.err = false, msg.err
	if msg.err != nil {
		// Keep the error so the image line says why; prepareInline tries again next time.
		if d := m.detail.task; d != nil {
			for i, g := range taskImages(d) {
				if g == msg.gid {
					m.status = tImgShowFailed.F(m.lang, i+1, errText(m.lang, msg.err))
					break
				}
			}
		}
		m.refreshDetailView()
		return m.loadInline()
	}
	m.cache.nextImageID = m.cache.nextImageID%255 + 1
	img.id, img.png, img.pxW, img.pxH = m.cache.nextImageID, msg.png, msg.pxW, msg.pxH
	m.refreshDetailView()
	return m.loadInline()
}

// roomForInline reports whether n more bytes may be kept, dropping the images of the other
// tasks when they are in the way (they are loaded again from their files).
func (m *Model) roomForInline(n int) bool {
	most := cmp.Or(m.cache.loads.most, maxInlineBytes)
	if m.inlineBytes()+n <= most {
		return true
	}
	shown := map[string]bool{}
	if d := m.detail.task; d != nil {
		for _, gid := range taskImages(d) {
			shown[gid] = true
		}
	}
	for gid := range m.cache.inline {
		if !shown[gid] {
			delete(m.cache.inline, gid)
		}
	}
	return m.inlineBytes()+n <= most
}

func (m *Model) inlineBytes() int {
	n := 0
	for _, img := range m.cache.inline {
		n += len(img.png)
	}
	return n
}

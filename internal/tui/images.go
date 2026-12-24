package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/domain/rich"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
)

type imagesReadyMsg struct {
	paths []string
	err   error
}

// taskImages lists the images of a task in reading order: images pasted into the
// description, then into comments, then other image attachments.
func taskImages(d *readmodel.TaskDetail) []string {
	var gids []string
	seen := map[string]bool{}
	add := func(gid string) {
		if !seen[gid] {
			seen[gid] = true
			gids = append(gids, gid)
		}
	}
	textImages := func(htmlText, plain string) []string {
		if htmlText != "" {
			return richtext.Images(htmlText)
		}
		return rich.InlineAssets(plain)
	}
	for _, g := range textImages(d.HTMLNotes, d.Notes) {
		add(g)
	}
	for _, st := range d.Stories {
		if st.Type == "comment" {
			for _, g := range textImages(st.HTMLText, st.Text) {
				add(g)
			}
		}
	}
	for _, a := range d.Attachments {
		if a.IsImage {
			add(a.GID)
		}
	}
	return gids
}

// viewImages downloads (or reuses cached copies of) the selected task's images and then
// hands the terminal to the image viewer.
func (m *Model) viewImages() tea.Cmd {
	if m.detail.task == nil {
		return nil
	}
	return m.viewImagesOf(m.detail.task)
}

// viewImagesOf is viewImages for task d.
func (m *Model) viewImagesOf(d *readmodel.TaskDetail) tea.Cmd {
	images := taskImages(d)
	if len(images) == 0 {
		if d.DetailsFetchedAt == "" {
			m.status = tImgNotFetched.In(m.lang)
		} else {
			m.status = tImgNone.In(m.lang)
		}
		return nil
	}
	if m.deps.ViewImages == nil {
		m.status = tImgCannotShow.In(m.lang)
		return nil
	}
	syncer, l := m.attachments(true), m.lang // offline: cached files only
	taskGID := d.GID
	m.status = tImgPreparing.N(l, len(images), len(images))
	return m.background(func() tea.Msg {
		var paths []string
		var errs []string
		for _, gid := range images {
			p, err := syncer.DownloadAttachment(m.ctx, taskGID, gid)
			if err != nil {
				errs = append(errs, i18n.Message(l, err))
				continue
			}
			if _, err := os.Stat(p); err == nil {
				paths = append(paths, p)
			}
		}
		var err error
		if len(errs) > 0 {
			err = errors.New(strings.Join(errs, " / "))
		}
		return imagesReadyMsg{paths: paths, err: err}
	})
}

func (m *Model) onImagesReady(msg imagesReadyMsg) tea.Cmd {
	if len(msg.paths) == 0 {
		m.status = tImgFetchFailed.In(m.lang)
		if msg.err != nil {
			m.status += ": " + msg.err.Error()
		}
		return nil
	}
	m.status = ""
	if msg.err != nil {
		m.status = tImgSomeFailed.F(m.lang, msg.err.Error())
	}
	cmd := m.deps.ViewImages(msg.paths)
	m.arrive.imagesOpen = cmd != nil // (until ImagesClosed)
	return cmd
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1fMB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%dKB", n>>10)
	case n > 0:
		return fmt.Sprintf("%dB", n)
	}
	return ""
}

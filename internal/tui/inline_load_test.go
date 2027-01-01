package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// heldSource tells which attachment is asked for, and gives it once let go (or gives up
// with its context).
type heldSource struct {
	path    string
	started chan string
	letGo   chan struct{}
}

func (s *heldSource) DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error) {
	s.started <- taskGID + "/" + gid
	select {
	case <-s.letGo:
		return s.path, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func imageTask(gid string, images ...string) *readmodel.TaskDetail {
	d := &readmodel.TaskDetail{}
	d.GID, d.Name = gid, gid
	d.HTMLNotes = "<body>"
	for _, i := range images {
		d.HTMLNotes += fmt.Sprintf(`<img data-asana-gid="%s">`, i)
	}
	d.HTMLNotes += "</body>"
	return d
}

type inlineLoop struct {
	t    *testing.T
	m    *Model
	src  *heldSource
	msgs chan tea.Msg
}

func newInlineLoop(t *testing.T) *inlineLoop {
	path := filepath.Join(t.TempDir(), "1-a.png")
	if err := os.WriteFile(path, pngBytes(t, 40, 20), 0o600); err != nil {
		t.Fatal(err)
	}
	src := &heldSource{path: path, started: make(chan string, 20), letGo: make(chan struct{}, 20)}
	m := New(context.Background(), onStore(fixtureStore(t), Deps{
		Now: func() time.Time { return testNow }, InlineImages: true,
		Remote: app.NewRemote(app.RemoteConfig{Downloaded: func(string) app.AttachmentSource { return src }}),
	}))
	return &inlineLoop{t: t, m: m, src: src, msgs: make(chan tea.Msg, 20)}
}

// start runs the loads cmd holds at the same time, as Bubble Tea does, and gives how many.
func (l *inlineLoop) start(cmd tea.Cmd) int {
	l.t.Helper()
	if cmd == nil {
		return 0
	}
	n := l.m.cache.loads.running
	if n < 2 { // (a batch of one is the command itself)
		go func() { l.msgs <- cmd() }()
		return 1
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		l.t.Fatalf("%d loads begun, but no batch", n)
	}
	for _, c := range batch {
		go func() { l.msgs <- c() }()
	}
	return len(batch)
}

// end handles the next load that ended, and starts what comes after it.
func (l *inlineLoop) end() {
	l.t.Helper()
	msg := (<-l.msgs).(inlineLoadedMsg)
	if cmd := l.m.onInlineLoaded(msg); cmd != nil {
		go func() { l.msgs <- cmd() }()
	}
}

// However many images a task has, two are downloaded and decoded at a time, in the order of
// the text, and all of them come in the end.
func TestInlineImagesLoadTwoAtATime(t *testing.T) {
	t.Parallel()
	l := newInlineLoop(t)
	l.m.detail.task = imageTask("a", "1", "2", "3", "4", "5")
	if n := l.start(l.m.prepareInline()); n != 2 {
		t.Fatalf("%d images were begun at once, want 2", n)
	}
	first := []string{<-l.src.started, <-l.src.started}
	slices.Sort(first)
	if !slices.Equal(first, []string{"a/1", "a/2"}) {
		t.Errorf("begun first: %v", first)
	}
	if l.m.prepareInline() != nil { // (the task is read again)
		t.Error("the task read again begins more")
	}
	for _, next := range []string{"a/3", "a/4", "a/5"} {
		l.src.letGo <- struct{}{}
		l.end()
		if got := <-l.src.started; got != next {
			t.Errorf("begun %s, want %s", got, next)
		}
		if n := l.m.cache.loads.running; n != 2 {
			t.Errorf("%d running", n)
		}
	}
	for range 2 {
		l.src.letGo <- struct{}{}
		l.end()
	}
	for _, gid := range []string{"1", "2", "3", "4", "5"} {
		if img := l.m.cache.inline[gid]; img == nil || img.png == nil || img.loading {
			t.Errorf("image %s = %+v", gid, img)
		}
	}
	if n := l.m.cache.loads.running; n != 0 {
		t.Errorf("%d still running", n)
	}
}

// Leaving a task stops its images: those begun give up, those waiting are never begun, and
// the next task's wait until the begun ones ended.
func TestInlineImagesOfATaskLeftStop(t *testing.T) {
	t.Parallel()
	l := newInlineLoop(t)
	l.m.detail.task = imageTask("a", "1", "2", "3", "4")
	l.start(l.m.prepareInline())
	<-l.src.started
	<-l.src.started

	l.m.detail.task = nil
	l.m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(l.m.cache.inline) != 0 || len(l.m.cache.loads.waiting) != 0 {
		t.Errorf("left: images %v, waiting %v", l.m.cache.inline, l.m.cache.loads.waiting)
	}
	l.m.detail.task = imageTask("b", "3")
	l.m.status = ""
	if l.m.prepareInline() != nil {
		t.Error("begun while two are still running")
	}
	l.end() // (not let go: it gave up)
	if got := <-l.src.started; got != "b/3" {
		t.Errorf("begun %s, want b/3", got)
	}
	l.end()
	l.src.letGo <- struct{}{}
	l.end()
	if img := l.m.cache.inline["3"]; img == nil || img.png == nil {
		t.Errorf("b's image = %+v", img)
	}
	if l.m.status != "" || len(l.m.cache.inline) != 1 || len(l.src.started) != 0 {
		t.Errorf("status %q, images %v", l.m.status, l.m.cache.inline)
	}
}

// What is kept has a limit: the other tasks' images make room, and what does not fit even
// so is shown as an image that cannot be shown.
func TestInlineImagesKeptUpToALimit(t *testing.T) {
	t.Parallel()
	l := newInlineLoop(t)
	size := len(pngBytes(t, 40, 20))
	l.m.cache.loads.most = 2 * size
	load := func(n int) {
		t.Helper()
		if l.start(l.m.prepareInline()) == 0 {
			t.Fatalf("no load begun: %v", l.m.cache.inline)
		}
		for range n {
			l.src.letGo <- struct{}{}
			l.end()
		}
	}
	l.m.detail.task = imageTask("a", "1", "2")
	load(2)
	l.m.detail.task = imageTask("b", "3", "4", "5")
	load(3)
	shown := 0
	var refused []string // (the last to come, which two loaded at a time do not settle)
	for _, gid := range []string{"3", "4", "5"} {
		switch img := l.m.cache.inline[gid]; {
		case img != nil && img.png != nil:
			shown++
		case img != nil && img.err != nil && strings.Contains(img.err.Error(), "大きすぎます"):
			refused = append(refused, gid)
		}
	}
	if shown != 2 || len(refused) != 1 || l.m.inlineBytes() > 2*size || l.m.cache.inline["1"] != nil {
		t.Fatalf("shown %d, refused %v, %d bytes: %v", shown, refused, l.m.inlineBytes(), l.m.cache.inline)
	}
	if l.m.prepareInline() != nil { // (the task is read again)
		t.Error("what there was no room for is decoded again")
	}
	l.m.detail.task = imageTask("c", refused[0])
	load(1)
	if img := l.m.cache.inline[refused[0]]; img == nil || img.png == nil {
		t.Errorf("another task with the image: %+v", img)
	}
}

package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/readmodel"
)

type copyStore struct{ relationStore }

func (f *copyStore) DuplicateTaskLocal(_ context.Context, gid, name string, now time.Time) (string, error) {
	return "local:copy", f.write("DuplicateTaskLocal", "%s %q at=%s", gid, name, now.Format(time.TimeOnly))
}

func (f *copyStore) UploadAttachmentLocal(_ context.Context, taskGID, srcPath, cacheDir string, now time.Time) (string, error) {
	return "local:att", f.write("UploadAttachmentLocal", "%s %s into %s at=%s", taskGID, srcPath, cacheDir, now.Format(time.TimeOnly))
}

func (f *copyStore) UploadAttachmentFileLocal(_ context.Context, taskGID string, src *os.File, cacheDir string, now time.Time) (string, error) {
	return "local:att", f.write("UploadAttachmentFileLocal", "%s %s into %s at=%s", taskGID, src.Name(), cacheDir, now.Format(time.TimeOnly))
}

// AttachmentOfTask only reads: it is not logged with the writes.
func (f *copyStore) AttachmentOfTask(_ context.Context, gid string) (readmodel.AttachmentView, string, error) {
	if gid != "a1" {
		return readmodel.AttachmentView{}, "", errNotFound
	}
	return readmodel.AttachmentView{GID: gid, Name: "見積もり.pdf"}, "t1", nil
}

func (f *copyStore) DeleteAttachmentLocal(_ context.Context, gid string, now time.Time) error {
	return f.write("DeleteAttachmentLocal", "%s at=%s", gid, now.Format(time.TimeOnly))
}

func TestCopies(t *testing.T) {
	st := &copyStore{}
	c := &Copies{Store: st, CacheDir: "/cache/attachments", Clock: ticking()}
	ctx := context.Background()
	if gid, err := c.Duplicate(ctx, "t1", ""); gid != "local:copy" || err != nil {
		t.Errorf("Duplicate = %q, %v", gid, err)
	}
	if gid, err := c.Attach(ctx, "t1", "/home/me/図面.png"); gid != "local:att" || err != nil {
		t.Errorf("Attach = %q, %v", gid, err)
	}
	if err := c.Detach(ctx, "a1"); err != nil {
		t.Errorf("Detach: %v", err)
	}
	want := []string{`DuplicateTaskLocal t1 "" at=10:00:01`, "UploadAttachmentLocal t1 /home/me/図面.png into /cache/attachments at=10:00:02",
		"DeleteAttachmentLocal a1 at=10:00:03"}
	if !slices.Equal(st.calls, want) {
		t.Errorf("calls\n%s\nwant\n%s", strings.Join(st.calls, "\n"), strings.Join(want, "\n"))
	}
	st = &copyStore{}
	c = &Copies{Store: st, Clock: ticking()}
	st.failWrite = "DuplicateTaskLocal"
	if _, err := c.Duplicate(ctx, "t1", "x"); !errors.Is(err, errWrite) {
		t.Errorf("Duplicate: err = %v, want the store's", err)
	}
	st.failWrite = "UploadAttachmentLocal"
	if _, err := c.Attach(ctx, "t1", "x"); !errors.Is(err, errWrite) {
		t.Errorf("Attach: err = %v, want the store's", err)
	}
	st.failWrite = "DeleteAttachmentLocal"
	if err := c.Detach(ctx, "a1"); !errors.Is(err, errWrite) {
		t.Errorf("Detach: err = %v, want the store's", err)
	}
}

// AttachFile hands the file already opened (and checked) to the store, not its path.
func TestCopiesAttachFile(t *testing.T) {
	st := &copyStore{}
	c := &Copies{Store: st, CacheDir: "/cache/attachments", Clock: ticking()}
	ctx := context.Background()
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if gid, err := c.AttachFile(ctx, "t1", f); gid != "local:att" || err != nil {
		t.Errorf("AttachFile = %q, %v", gid, err)
	}
	want := []string{"UploadAttachmentFileLocal t1 " + os.DevNull + " into /cache/attachments at=10:00:01"}
	if !slices.Equal(st.calls, want) {
		t.Errorf("calls\n%s\nwant\n%s", strings.Join(st.calls, "\n"), strings.Join(want, "\n"))
	}
	if _, err := c.AttachFile(ctx, "desk:t1", f); err == nil {
		t.Error("a local-only task takes no attachment")
	}
	if len(st.calls) != 1 {
		t.Errorf("the store was called for a local-only task: %v", st.calls)
	}
}

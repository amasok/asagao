package app

import (
	"context"
	"os"
	"time"

	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/readmodel"
)

// CopyStore is the part of the local cache that duplicating a task and attaching a file
// need. *store.Store satisfies it.
type CopyStore interface {
	DuplicateTaskLocal(ctx context.Context, gid, name string, now time.Time) (string, error)
	UploadAttachmentLocal(ctx context.Context, taskGID, srcPath, cacheDir string, now time.Time) (string, error)
	UploadAttachmentFileLocal(ctx context.Context, taskGID string, src *os.File, cacheDir string, now time.Time) (string, error)
	DeleteAttachmentLocal(ctx context.Context, gid string, now time.Time) error
	AttachmentOfTask(ctx context.Context, gid string) (readmodel.AttachmentView, string, error)
}

// Copies is the use cases that copy something into Asana: a duplicate of a task, and a
// file attached to a task. Each is one local write, queued in the outbox.
type Copies struct {
	Store CopyStore
	// CacheDir is where an attached file is copied until it is sent.
	CacheDir string
	Clock    Clock
}

// Duplicate duplicates task gid, named name ("" for task.CopyName's, "… のコピー"), with its subtasks,
// attachments and followers once it is sent. It returns the copy's local gid. The errors
// are the store's, as they are.
func (c *Copies) Duplicate(ctx context.Context, gid, name string) (string, error) {
	if err := needOp(capability.OpDuplicate, "duplicate_task", gid); err != nil {
		return "", err
	}
	return c.Store.DuplicateTaskLocal(ctx, gid, name, c.Clock())
}

// Attach attaches the file at path to task taskGID: the file is copied into CacheDir and
// sent on the next push. Which paths an entry point accepts is its own policy (the MCP
// server's UploadPolicy), checked before. It returns the attachment's local gid. The
// errors are the store's, as they are (a missing file, one over the size limit).
func (c *Copies) Attach(ctx context.Context, taskGID, path string) (string, error) {
	if err := needOp(capability.OpAttach, "upload_attachment", taskGID); err != nil {
		return "", err
	}
	return c.Store.UploadAttachmentLocal(ctx, taskGID, path, c.CacheDir, c.Clock())
}

// AttachFile is Attach for a file the entry point opened and checked already (the MCP
// server's UploadPolicy.Open): the file copied is the one checked, even if its path is
// changed meanwhile. The caller closes src.
func (c *Copies) AttachFile(ctx context.Context, taskGID string, src *os.File) (string, error) {
	if err := needOp(capability.OpAttach, "upload_attachment", taskGID); err != nil {
		return "", err
	}
	return c.Store.UploadAttachmentFileLocal(ctx, taskGID, src, c.CacheDir, c.Clock())
}

// Detach deletes the attachment gid, locally and queued in the outbox (a file not uploaded
// yet is just dropped). The errors are the store's, as they are.
func (c *Copies) Detach(ctx context.Context, gid string) error {
	return c.Store.DeleteAttachmentLocal(ctx, gid, c.Clock())
}

// PlanDetach is Detach without the delete (a dry run): the attachment gid and the gid of
// its task, or the error Detach would return for one not in the cache. It writes nothing.
func (c *Copies) PlanDetach(ctx context.Context, gid string) (readmodel.AttachmentView, string, error) {
	return c.Store.AttachmentOfTask(ctx, gid)
}

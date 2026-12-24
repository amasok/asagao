package chromehost

import (
	"context"
	"errors"
	"io"

	"github.com/amasok/asagao/internal/readmodel"
)

// pullTask gets one Asana task the cache does not have (design-pull.md): the only command
// that reaches Asana, with the user's login, and writes the store. The extension sends it
// when the user presses the button, on a port of its own; the host cannot tell whether
// that was so. It does nothing for a task that is there already, and the answer says only
// that it worked: the extension reads the task with "page".
//
// The end of the input (the user hid or closed the panel) stops it: h.gone.
func pullTask(ctx context.Context, h *host, r request) (any, error) {
	var args struct {
		GID string `json:"gid"`
	}
	if err := decodeArgs(r, &args); err != nil {
		return nil, err
	}
	if len(args.GID) > 32 || !digits([]byte(args.GID)) { // (gid.IsServer takes letters too)
		return nil, CodeBadRequest
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // (it goes on until the input ends, which the process may do first)
		_, _ = io.Copy(io.Discard, h.in)
		h.gone.Store(true)
		cancel()
	}()
	there, err := h.taskThere(ctx, args.GID)
	if err != nil {
		return nil, err
	}
	if !there {
		if err := h.opt.PullTask(ctx, args.GID); err != nil {
			return nil, err
		}
	}
	return struct{}{}, nil
}

// taskThere reports whether Asana task g is in the cache. One whose delete waits to be sent
// is CodePendingDelete: it is still in the cache, and hidden.
func (h *host) taskThere(ctx context.Context, g string) (_ bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = CodeBusy // (as for the commands that only read)
		}
	}()
	queued, err := h.store.Reader.DeleteQueued(ctx, g)
	if err != nil {
		return false, err
	}
	if queued {
		return false, CodePendingDelete
	}
	switch _, err := h.store.Reader.Task(ctx, g); {
	case err == nil:
		return true, nil
	case errors.Is(err, readmodel.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

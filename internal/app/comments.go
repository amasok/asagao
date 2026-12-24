package app

import (
	"context"

	"github.com/amasok/asagao/internal/domain/gid"
)

// Comments is the comment use case.
type Comments struct {
	Store CommentStore
	Text  RichText
	Clock Clock
	// Desk takes the comments of local-only (desk:) tasks.
	Desk *Desk
	// required says whether a confirm token is required (Guarded; nil: never).
	required func() (bool, error)
	// footer reads [write] agent_comment_footer (Ports.AgentFooter; nil: none).
	footer func() (string, error)
}

// Add adds a comment, written in Markdown, to the task taskGID (a gid, not a name) as me,
// locally and queued in the outbox. It returns the comment's local gid. The errors are the
// store's, as they are (no logged-in user, an empty comment, a task not in the cache).
// The result's GIDs is the comment's gid.
func (c *Comments) Add(ctx context.Context, taskGID, md string) (WriteResult, error) {
	b, err := c.writer(taskGID)
	if err != nil {
		return WriteResult{}, err
	}
	g, err := b.add(ctx, taskGID, md)
	if err != nil {
		return WriteResult{}, err
	}
	return wroteTo(taskGID, g), nil
}

// Edit replaces the text of one of the user's comments (storyGID) with md, written in
// Markdown, locally and queued in the outbox. A comment not sent yet is sent with the new
// text instead. The errors are the store's, as they are (someone else's comment, an empty
// comment, a comment not in the cache).
func (c *Comments) Edit(ctx context.Context, storyGID, md string) (WriteResult, error) {
	b, err := c.writer(storyGID)
	if err != nil {
		return WriteResult{}, err
	}
	if err := b.edit(ctx, storyGID, md); err != nil {
		return WriteResult{}, err
	}
	return wroteTo(storyGID, storyGID), nil
}

// Delete deletes one of the user's comments, locally and queued in the outbox (a comment
// not sent yet is just dropped). The errors are the store's, as they are.
func (c *Comments) Delete(ctx context.Context, storyGID string) (WriteResult, error) {
	b, err := c.writer(storyGID)
	if err != nil {
		return WriteResult{}, err
	}
	if err := b.delete(ctx, storyGID); err != nil {
		return WriteResult{}, err
	}
	return wroteTo(storyGID, storyGID), nil
}

// commentBackend is what one place does with comments.
type commentBackend interface {
	add(ctx context.Context, taskGID, md string) (string, error)
	edit(ctx context.Context, storyGID, md string) error
	delete(ctx context.Context, storyGID string) error
}

// writer is backend for a write without a confirm token: an Asana comment is refused
// while a token is required (Issue #189), before anything is written.
func (c *Comments) writer(g string) (commentBackend, error) {
	b, err := c.backend(g)
	if err != nil {
		return nil, err
	}
	if _, ok := b.(asanaComments); ok {
		if err := requireConfirm(c.required); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// backend is the comment backend of g's place (route).
func (c *Comments) backend(g string) (commentBackend, error) {
	if p := route(g); p == gid.PlaceGitHub {
		return readOnly{p}, nil
	}
	if route(g) == gid.PlaceDesk {
		d, err := needDesk(c.Desk)
		if err != nil {
			return nil, err
		}
		return deskComments{d}, nil
	}
	return asanaComments{c}, nil
}

// asanaComments writes Asana's comments to the cache, queued in the outbox.
type asanaComments struct{ c *Comments }

func (a asanaComments) add(ctx context.Context, taskGID, md string) (string, error) {
	me, err := a.c.Store.Me(ctx)
	if err != nil {
		return "", err
	}
	line, err := a.c.agentFooter()
	if err != nil {
		return "", err
	}
	if err := checkFootedLen(md, line); err != nil {
		return "", err
	}
	html, plain, err := footedComment(a.c.Text, md, line)
	if err != nil {
		return "", err
	}
	return a.c.Store.AddRichCommentLocal(ctx, taskGID, plain, html, me, a.c.Clock())
}

func (a asanaComments) edit(ctx context.Context, storyGID, md string) error {
	line, err := a.c.agentFooter()
	if err != nil {
		return err
	}
	if err := checkFootedLen(md, line); err != nil && !a.c.sameComment(ctx, storyGID, md, line) {
		return err
	}
	html, plain, err := footedComment(a.c.Text, md, line)
	if err != nil {
		return err
	}
	return a.c.Store.EditCommentLocal(ctx, storyGID, plain, html, a.c.Clock())
}

// agentFooter is the line an Asana comment written by c's writer ends with (Issue #248):
// the settings are read again for an agent, "" for a person (not read).
func (c *Comments) agentFooter() (string, error) {
	if c.Desk == nil {
		return "", nil
	}
	return readFooter(c.footer, c.Desk.By)
}

func (a asanaComments) delete(ctx context.Context, storyGID string) error {
	return a.c.Store.DeleteCommentLocal(ctx, storyGID, a.c.Clock())
}

// deskComments writes the comments of local-only tasks (Desk).
type deskComments struct{ d *Desk }

func (d deskComments) add(ctx context.Context, taskGID, md string) (string, error) {
	return d.d.AddComment(ctx, taskGID, md)
}

func (d deskComments) edit(ctx context.Context, storyGID, md string) error {
	return d.d.EditComment(ctx, storyGID, md)
}

func (d deskComments) delete(ctx context.Context, storyGID string) error {
	_, err := d.d.DeleteComment(ctx, storyGID)
	return err
}

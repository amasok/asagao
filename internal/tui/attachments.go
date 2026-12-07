package tui

import (
	"context"

	"github.com/amasok/asagao/internal/i18n"
)

// attachmentSource downloads a task's attachment (or finds it downloaded before).
// app.AsanaOnline is one.
type attachmentSource interface {
	DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error)
}

// errNoAttachments is what an attachment comes to when there is neither Asana nor the
// attachments downloaded before (none given by Deps.Remote).
var errNoAttachments = i18n.Errorf(tNoAttachments)

// noAttachments finds no attachment.
type noAttachments struct{}

func (noAttachments) DownloadAttachment(context.Context, string, string) (string, error) {
	return "", errNoAttachments
}

// attachments is where attachments come from: Asana while online, or offline what was
// downloaded before (Remote.Downloaded; in Deps.CacheDir when inCacheDir), or none at all.
func (m *Model) attachments(inCacheDir bool) attachmentSource {
	if a := m.asana(); a != nil {
		return a
	}
	dir := ""
	if inCacheDir {
		dir = m.deps.CacheDir
	}
	if d := m.deps.Remote.Downloaded(dir); d != nil {
		return d
	}
	return noAttachments{}
}

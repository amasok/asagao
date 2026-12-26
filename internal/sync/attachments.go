package sync

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/asana/model"
	localgid "github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/xdg"
)

// maxAttachmentSize guards against huge downloads (Asana's free plan limit is 100MB per file).
const maxAttachmentSize = 100 << 20

// DownloadAttachment returns a local path for an attachment of a task, downloading it on
// first use. Once downloaded, the file is reused (and is available offline). Attachments
// not yet in the store (e.g. images pasted into the description) are looked up first, see
// downloadUnknown.
func (s *Details) DownloadAttachment(ctx context.Context, taskGID, gid string) (string, error) {
	if taskGID != "" && localgid.PlaceOf(taskGID) != localgid.PlaceAsana || localgid.PlaceOf(gid) != localgid.PlaceAsana {
		return "", fmt.Errorf("attachment %s of %s: %w", gid, taskGID, model.ErrNotAsanaGID)
	}
	a, err := s.Store.GetAttachment(ctx, gid)
	if errors.Is(err, readmodel.ErrNotFound) {
		return s.downloadUnknown(ctx, gid)
	} else if err != nil {
		return "", err
	}
	dir := s.cacheDir()
	path := filepath.Join(dir, gid+"-"+safeName(a.Name))
	if a.LocalPath != "" {
		if _, err := os.Stat(a.LocalPath); err == nil {
			if a.LocalPath == path || filepath.Base(a.LocalPath) == filepath.Base(path) {
				return a.LocalPath, nil
			}
			// Downloaded by an older version under a name with spaces: rename it so the
			// path can be used as a Markdown link (editor image plugins need that).
			if err := os.MkdirAll(dir, 0o700); err == nil {
				if err := os.Rename(a.LocalPath, path); err == nil {
					// The file is usable even if the path cannot be recorded now; the
					// check below finds it next time.
					_ = s.Store.SetAttachmentPath(ctx, gid, path)
					return path, nil
				}
			}
			return a.LocalPath, nil
		}
	}
	// Already in the cache under its usual name (e.g. the path could not be recorded).
	if _, err := os.Stat(path); err == nil {
		_ = s.Store.SetAttachmentPath(ctx, gid, path)
		return path, nil
	}
	if s.API == nil {
		return "", i18n.Errorf(tOfflineDownload)
	}
	fresh, err := s.API.Attachment(ctx, gid) // download_url expires quickly; get a new one
	if err != nil {
		return "", err
	}
	if fresh.DownloadURL == "" {
		return "", i18n.Errorf(tNotDownloadable, a.Name, fresh.Host)
	}
	if err := s.saveDownload(ctx, fresh.DownloadURL, a.Name, path); err != nil {
		return "", err
	}
	return path, s.Store.SetAttachmentPath(ctx, gid, path)
}

func (s *Details) cacheDir() string {
	if s.CacheDir != "" {
		return s.CacheDir
	}
	return filepath.Join(xdg.CacheDir(), "attachments")
}

// saveDownload downloads url to path, which gets the whole file at once: another asagao
// downloading the same one at the same time has a temporary file of its own.
func (s *Details) saveDownload(ctx context.Context, url, name, path string) error {
	download := s.Download
	if download == nil {
		download = httpDownload
	}
	data, err := download(ctx, url)
	if err != nil {
		return i18n.Errorf(tDownload, name, withoutURL(err))
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	privfile.RemoveTemps(dir) // a stopped download's: up to maxAttachmentSize each
	// an old version's, unless it may be downloading now
	if fi, err := os.Lstat(path + ".tmp"); err == nil && time.Since(fi.ModTime()) > time.Hour {
		_ = os.Remove(path + ".tmp")
	}
	return privfile.Replace(path, privfile.ReplaceLink, data)
}

// withoutURL is err of a download without the URL it was for, or was redirected to: a
// pre-signed one lets whoever sees it read the file. The host stays.
func withoutURL(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	host := "?"
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		host = termsafe.String(u.Host)
	}
	for _, refused := range []error{errNotHTTPS, errInnerPlace} { // (download.go)
		if errors.Is(err, refused) {
			return i18n.Errorf(tDownloadRefused, host, refused)
		}
	}
	for next := ue; errors.As(ue.Err, &next); {
		ue = next
	}
	// A URL that cannot be read, the first or a redirect's, is quoted in the cause too.
	msg := ue.Err.Error()
	if ue.Op == "parse" || strings.Contains(msg, "?") || strings.Contains(msg, "://") || strings.Contains(msg, "parse Location") {
		return fmt.Errorf("%s: invalid URL", host)
	}
	return fmt.Errorf("%s: %w", host, ue.Err)
}

var digits = regexp.MustCompile(`^[0-9]+$`)

// downloadUnknown handles an attachment that is not in the store, such as an image pasted
// into a description (often copied from another task). It is recorded under the task Asana
// says it belongs to when that task is in the store, and then downloaded as usual.
// Otherwise it is not recorded (it must not appear among the attachments of a task it does
// not belong to), but it is still downloaded to the cache so it can be shown; offline, the
// cached file is used.
func (s *Details) downloadUnknown(ctx context.Context, gid string) (string, error) {
	if !digits.MatchString(gid) {
		return "", i18n.Errorf(tImageGID, gid)
	}
	dir := s.cacheDir()
	// Downloaded before (attachments do not change): no API call, and it works offline.
	if p := cachedFile(dir, gid); p != "" {
		return p, nil
	}
	if s.API == nil {
		return "", i18n.Errorf(tOfflineImage)
	}
	meta, err := s.API.Attachment(ctx, gid)
	if err != nil {
		return "", i18n.Errorf(tImageFetch, gid, err)
	}
	if meta.GID != gid {
		// recording it would not make gid known, and the download below would ask again
		return "", i18n.Errorf(tImageOther, gid, termsafe.String(meta.GID))
	}
	// not read through the store, so make the text safe for the terminal here (it ends up
	// in error messages shown in the TUI)
	meta.Name, meta.Host = termsafe.String(meta.Name), termsafe.String(meta.Host)
	if parent := s.cachedParent(ctx, meta); parent != "" {
		if err := s.Store.UpsertAttachment(ctx, parent, *meta); err != nil {
			return "", err
		}
		return s.DownloadAttachment(ctx, parent, gid)
	}
	path := filepath.Join(dir, gid+"-"+safeName(meta.Name))
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if meta.DownloadURL == "" {
		return "", i18n.Errorf(tNotDownloadable, meta.Name, meta.Host)
	}
	if err := s.saveDownload(ctx, meta.DownloadURL, meta.Name, path); err != nil {
		return "", err
	}
	return path, nil
}

// cachedParent returns the gid of the task an attachment belongs to in Asana, if that task
// is in the store, or "".
func (s *Details) cachedParent(ctx context.Context, a *model.Attachment) string {
	if a.Parent == nil || a.Parent.GID == "" {
		return ""
	}
	if _, err := s.Store.GetTask(ctx, a.Parent.GID); err != nil {
		return ""
	}
	return a.Parent.GID
}

// cachedFile returns a file downloaded earlier for attachment gid ("<gid>-name"), or "".
func cachedFile(dir, gid string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, gid+"-") && !strings.HasSuffix(n, ".tmp") {
			return filepath.Join(dir, n)
		}
	}
	return ""
}

// unsafeChars are replaced in cached file names: path separators, control characters, and
// whitespace / brackets, which would break the path when used as a Markdown link target.
var unsafeChars = regexp.MustCompile(`[/\\:\x00-\x1f\s()<>\[\]]`)

const (
	// maxName is how many bytes of an attachment's name its cached file keeps: file systems
	// take 255 for the whole name, "<gid>-" included.
	maxName = 200
	// maxExt is the longest ending taken for an extension (with its dot): longer than any
	// that opening a file goes by (imageview.Risky).
	maxExt = 32
)

func safeName(name string) string {
	name = shorten(unsafeChars.ReplaceAllString(name, "_"))
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	return name
}

// shorten cuts name to maxName bytes, between characters. The extension stays, also one
// followed by dots (opening "x.command..." goes by it): a file that is not opened by its
// name is not opened by the short one either. Two attachments with the same short name
// have files of their own, by the gid before it.
func shorten(name string) string {
	if len(name) <= maxName {
		return name
	}
	name = strings.TrimRight(name, ".")
	ext := filepath.Ext(name)
	if len(ext) > maxExt {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	if n := maxName - len(ext); len(stem) > n {
		for n > 0 && !utf8.RuneStart(stem[n]) {
			n--
		}
		stem = stem[:n]
	}
	return stem + ext
}

package mcpserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// UploadPolicy limits which local files upload_attachment may send to Asana. An agent can
// be steered by text it reads (a task description, a web page), so without a limit it
// could be told to attach ~/.ssh/id_ed25519 or a token file. The CLI's `task attach` is
// typed by the user and is not limited.
type UploadPolicy struct {
	// Allowed folders: a file must be inside one of them (after resolving symlinks).
	Allowed []string
	// Denied folders: never uploaded even inside an allowed folder (asagao's own
	// config, data and cache: the token file, the store, downloaded attachments).
	Denied []string
}

// NewUploadPolicy builds the default policy: the folder the server was started in (unless
// that is /, the home folder or a hidden folder of it, where it would allow too much),
// ~/Downloads and ~/Desktop, plus the folders in config ([mcp] upload_dirs).
func NewUploadPolicy(cwd, home string, extra, denied []string) UploadPolicy {
	var p UploadPolicy
	if cwd != "" && usableCwd(cwd, home) {
		p.Allowed = append(p.Allowed, cwd)
	}
	if home != "" {
		p.Allowed = append(p.Allowed, filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"))
	}
	p.Allowed = append(p.Allowed, extra...)
	p.Denied = denied
	return p
}

func usableCwd(cwd, home string) bool {
	// Compare the real folders: os.Getwd returns $PWD, which may be a symlink to the
	// home folder or to ~/.ssh, and Check resolves the allowed folders.
	cwd = resolveDir(cwd)
	if cwd == string(filepath.Separator) || filepath.Dir(cwd) == cwd { // / or C:\
		return false
	}
	if home == "" {
		return true
	}
	home = resolveDir(home)
	if within(home, cwd) { // the home folder or one of its parents
		return false
	}
	if rel, ok := relInside(fold(home), fold(cwd)); ok && strings.HasPrefix(rel, ".") { // ~/.ssh, ~/.config/...
		return false
	}
	return true
}

var errUploadChanged = errors.New("upload_attachment: the file was changed while it was being checked; try again")

// Open checks path as Check does and opens the real file, once: the checks of the file
// itself (a hard link, the same file as at the checked path) are made on the file opened,
// and what is uploaded is read from it. So a file, or a folder above it, replaced by a
// symlink to ~/.ssh/id_ed25519 after the path was checked is not uploaded. The caller
// closes the file.
func (p UploadPolicy) Open(path string) (*os.File, error) {
	real, err := p.checkPath(path)
	if err != nil {
		return nil, err
	}
	f, err := openNoFollow(real)
	if err != nil {
		if hitSymlink(err) {
			return nil, errUploadChanged // a symlink in the path now (O_NOFOLLOW refused it)
		}
		return nil, err
	}
	if err := checkOpened(f, real); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// checkOpened checks the file f, opened at real (a path with no symlink in it when it was
// checked).
func checkOpened(f *os.File, real string) error {
	info, err := statOpened(f)
	if err != nil {
		return err
	}
	// O_NOFOLLOW covers the last element of the path only: a folder above it replaced by
	// a symlink between the check and the open leads somewhere else. The path must still
	// have no symlink in it, and the file opened must be the one at it.
	if again, err := filepath.EvalSymlinks(real); err != nil || again != real {
		return errUploadChanged
	}
	at, err := lstatChecked(real)
	if err != nil || !os.SameFile(at, info) {
		return errUploadChanged
	}
	// A hard link has no symlink to resolve: a link here to ~/.ssh/id_ed25519 or to
	// asagao's token would look like an ordinary file of this folder. The link count is
	// read from the Lstat above, in the same call that showed the file at the path is the
	// one opened (#124): the count from f.Stat is from an earlier moment, and the name
	// can be swapped away (the secret back to one link) and back in between.
	if at.Mode().IsRegular() && (links(at) > 1 || links(info) > 1) {
		return errHardLink
	}
	// While a rename over the name is in flight, a lookup of the name can still return
	// the file it replaced (a hard link to the secret) after that file's link count has
	// dropped to 1, so the Lstat above sees "the secret, one link" (macOS, #126). Where
	// the system can say which name and folder the opened file has now, they must be the
	// ones of the path. (What is not a regular file is refused when it is copied.)
	if at.Mode().IsRegular() {
		return checkOpenedName(f, real)
	}
	return nil
}

var errHardLink = errors.New("upload_attachment: files with more than one hard link cannot be uploaded (copy the file instead)")

// statOpened is f.Stat; a test swaps the file at the path right after it (#124).
var statOpened = (*os.File).Stat

// lstatChecked is os.Lstat; a test stands in for a lookup during a rename that returns
// the replaced file (#126).
var lstatChecked = os.Lstat

// checkPath resolves path and returns the real file to upload, or why it is refused, by
// its path: the folders it may be in, and not hidden.
func (p UploadPolicy) checkPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("upload_attachment: pass an absolute path (got %q)", path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return "", err
	}
	for _, d := range p.Denied {
		if d == "" {
			continue
		}
		if within(real, resolveDir(d)) || within(real, filepath.Clean(d)) {
			return "", errors.New("upload_attachment: files of asagao itself (config, token, store, cache) cannot be uploaded")
		}
	}
	for _, a := range p.Allowed {
		if a == "" {
			continue
		}
		rel, ok := relInside(resolveDir(a), real)
		if !ok {
			continue
		}
		if hidden(rel) {
			return "", errors.New("upload_attachment: hidden files and files in hidden folders (names starting with \".\") cannot be uploaded")
		}
		return real, nil
	}
	return "", fmt.Errorf("upload_attachment: %s is not in a folder that allows uploads (%s). "+
		"Ask the user to move the file to one of them, or to add its folder to upload_dirs under [mcp] in asagao's config.toml",
		path, strings.Join(p.Allowed, ", "))
}

// resolveDir resolves symlinks of a folder (e.g. /var -> /private/var on macOS) if it exists.
func resolveDir(d string) string {
	if r, err := filepath.EvalSymlinks(d); err == nil {
		d = r
	}
	if a, err := filepath.Abs(d); err == nil {
		d = a
	}
	return d
}

// relInside returns path relative to dir when path is dir itself or inside it.
func relInside(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// within reports whether path is dir or inside it. On macOS and Windows file names are
// usually case-insensitive, so ~/.Config/ASAGAO must match too.
func within(path, dir string) bool {
	_, ok := relInside(fold(dir), fold(path))
	return ok
}

// fold lowercases a path where file names are usually case-insensitive.
func fold(path string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func hidden(rel string) bool {
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") && part != "." {
			return true
		}
	}
	return false
}

// uploadFolders lists the allowed folders for the tool description.
func (s *Server) uploadFolders() string {
	if len(s.Upload.Allowed) == 0 {
		return "(none configured)"
	}
	return strings.Join(s.Upload.Allowed, ", ")
}

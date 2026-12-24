// Package repoctx reads .asana.json, the file that ties a folder (usually a repository) to
// the Asana project, section and task worked on there. The CLI uses it as the default
// project of `task create` and `task list` and the default task of `task show`; the MCP
// server returns it from get_context; both print it with `asagao context`.
//
//	{"project": "新居", "section": "家具", "task": "1203455468597469"}
//
// Every field is optional. project and section are a gid or a name (as --project and
// --section take them); task is a task gid.
package repoctx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/termsafe"
)

// FileName is the name of the file.
const FileName = ".asana.json"

// maxSize is the most of the file that is read: it holds three short strings.
const maxSize = 64 << 10

// Context is the content of a .asana.json.
type Context struct {
	Project string `json:"project,omitempty"`
	Section string `json:"section,omitempty"`
	Task    string `json:"task,omitempty"`
	// Path is the file it was read from.
	Path string `json:"-"`
}

// Lookup is Find from the folder where says (the CLI's current folder, the MCP server's
// folder): nil, and no error, when where is nil (.asana.json is not used) or says ""
// (no folder is set). An error of where is returned as it is.
func Lookup(where func() (string, error)) (*Context, error) {
	if where == nil {
		return nil, nil
	}
	dir, err := where()
	if err != nil || dir == "" {
		return nil, err
	}
	return Find(dir)
}

// Find looks for .asana.json in dir and, when dir is in a repository, in each parent
// folder up to the repository's root (the first folder that has a .git, folder or file).
// Outside a repository only dir itself is looked at: a .asana.json in a parent folder that
// others can write to (/tmp, say) must not choose where the changes go. The search never
// goes above the home folder (a repository whose root is above it counts as none). It
// returns nil (and no error) when there is none. A file that is there but cannot be read
// or is invalid is an error: silently working on another project than the one written
// down would be worse.
func Find(dir string) (*Context, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	top := dir // the last folder to look in
	if root, ok := repoRoot(dir); ok {
		top = root
	}
	for d := dir; ; d = filepath.Dir(d) {
		path := filepath.Join(d, FileName)
		if _, err := os.Lstat(path); err == nil {
			return Load(path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if d == top || filepath.Dir(d) == d {
			return nil, nil
		}
	}
}

// RepoRoot is the root of the repository dir (an absolute path) is in: the nearest folder
// from dir up that has a .git (a folder, or a worktree's file), not above the home folder.
// ok is false when there is none.
func RepoRoot(dir string) (root string, ok bool) { return repoRoot(dir) }

// repoRoot is the root of the repository dir is in: the nearest folder from dir up that
// has a .git, not above the home folder.
func repoRoot(dir string) (string, bool) {
	home, _ := os.UserHomeDir()
	isHome := func(string) bool { return false }
	if home != "" {
		// $HOME may be a symbolic link to where dir really is, or the other way round:
		// compare the folders the paths lead to.
		home, realHome := filepath.Clean(home), realPath(home)
		isHome = func(d string) bool { return d == home || realPath(d) == realHome }
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		if isHome(d) || filepath.Dir(d) == d {
			return "", false
		}
	}
}

// realPath is path with symbolic links resolved (path itself when that fails).
func realPath(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		return p
	}
	return filepath.Clean(path)
}

// Load reads the .asana.json at path.
func Load(path string) (*Context, error) {
	fail := func(err error) (*Context, error) { return nil, i18n.Errorf(tAtPath, path, err) }
	// The file opened is the one checked: another may be put in its place at any moment.
	b, _, err := privfile.ReadLimited(path, privfile.FollowLink, maxSize, func(fi fs.FileInfo) error {
		// Someone else's file (in a shared folder such as /tmp) must not choose the project.
		if !ownedByMe(fi) {
			return i18n.Errorf(tNotMine)
		}
		return nil
	})
	switch {
	case errors.Is(err, privfile.ErrNotRegular): // (a FIFO would block the read)
		return fail(i18n.Errorf(tNotRegular))
	case errors.Is(err, privfile.ErrTooLarge):
		return fail(i18n.Errorf(tTooLarge, maxSize>>10))
	case err != nil:
		return fail(err)
	}
	c, err := Parse(b)
	if err != nil {
		return fail(err)
	}
	c.Path = path
	return c, nil
}

// Parse reads the content of a .asana.json. Unknown keys are an error (a misspelt key
// would otherwise be ignored without a word).
func Parse(b []byte) (*Context, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var c Context
	if err := dec.Decode(&c); err != nil {
		return nil, i18n.Errorf(tNotJSON, err)
	}
	if dec.More() {
		return nil, i18n.Errorf(tAfterJSON)
	}
	c.Project = strings.TrimSpace(c.Project)
	c.Section = strings.TrimSpace(c.Section)
	c.Task = strings.TrimSpace(c.Task)
	if c.Task != "" && strings.Trim(c.Task, "0123456789") != "" {
		// it goes into Asana's URL (/tasks/<gid>): a gid is digits only
		return nil, i18n.Errorf(tTaskNotGID, termsafe.String(c.Task))
	}
	if c.Section != "" && c.Project == "" {
		return nil, i18n.Errorf(tSectionAlone)
	}
	for k, v := range map[string]string{"project": c.Project, "section": c.Section, "task": c.Task} {
		if strings.ContainsFunc(v, isControl) {
			return nil, i18n.Errorf(tControlChars, k)
		}
	}
	return &c, nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }

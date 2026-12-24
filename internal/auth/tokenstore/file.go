package tokenstore

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/privfile"
)

// maxTokenFile is the most a token file may hold: tokens take a few KiB (#383).
const maxTokenFile = 64 << 10

// File stores credentials as JSON in a 0600 file. Fallback for environments without a keychain.
type File struct {
	Path string
}

func defaultFilePath() string { return filepath.Join(config.ConfigDir(), "token.json") }

// githubFilePath is GitHub's token file, beside Asana's (#104).
func githubFilePath() string { return filepath.Join(config.ConfigDir(), "token-github.json") }

func (f *File) Name() string            { return "file" }
func (f *File) CachesAccessToken() bool { return true }

// Load reads the credentials. A token file that is not a regular file, or a symbolic link
// to a file someone else could have written, or larger than maxTokenFile, is refused
// (readPrivate).
func (f *File) Load(context.Context) (*Credentials, error) {
	b, err := readPrivate(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var c Credentials
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save replaces the token file whole (0600, privfile.Replace); when it is a symbolic link,
// the link itself is replaced, not what it points to. The folder is made 0700 as well
// (privateDir; a folder that is a symbolic link is checked instead, see file_unix.go).
func (f *File) Save(_ context.Context, c *Credentials) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(f.Path)
	if err := privateDir(dir); err != nil {
		return err
	}
	// an old version wrote "token.json.tmp": do not leave a copy of a token lying around
	// (Remove does not follow a symbolic link)
	_ = os.Remove(f.Path + ".tmp")
	privfile.RemoveTemps(dir) // nor that of a Save that was stopped
	return privfile.Replace(f.Path, privfile.ReplaceLink, b)
}

func (f *File) Delete(context.Context) error {
	err := os.Remove(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

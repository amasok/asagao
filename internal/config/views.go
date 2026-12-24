package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/xdg"
)

// ViewFile is views.toml, the named views of the projects (Issue #242). It is written as
// searches.toml is (tomlfile.go), and satisfies app.ViewFile.
type ViewFile struct {
	// Path is the file; "" is ViewsFilePath() at the time of each call.
	Path string
}

// ViewsFilePath is views.toml in ConfigDir.
func ViewsFilePath() string { return filepath.Join(xdg.ConfigDir(), "views.toml") }

func (f ViewFile) path() string {
	if f.Path != "" {
		return f.Path
	}
	return ViewsFilePath()
}

// viewsDoc is the file's shape: one [[view]] table per view.
type viewsDoc struct {
	View []readmodel.SavedView `toml:"view"`
}

// LoadViews reads the views in the file's order; no file means none. It reads at most
// readmodel.MaxViewsFileSize bytes (a larger file is readmodel.ErrViewsTooLarge), and only
// a regular file (a symbolic link to a FIFO is an error, not a wait). A file that is not
// TOML, or has a key that is not a view's, is an error: it is not read in part, and so
// never rewritten without what it had.
func (f ViewFile) LoadViews() ([]readmodel.SavedView, error) {
	path := f.path()
	b, err := readLimited(path, readmodel.MaxViewsFileSize)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, privfile.ErrTooLarge):
		return nil, fmt.Errorf("%s: %w", path, readmodel.ErrViewsTooLarge)
	case err != nil:
		return nil, err
	}
	var doc viewsDoc
	dec := toml.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) {
			return nil, fmt.Errorf("parse %s: unknown keys:\n%s", path, strict.String())
		}
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc.View, nil
}

// UpdateViews changes the views: change gets them as LoadViews reads them and returns
// what to save (an error saves nothing). Changes run one at a time, also across processes
// (the lock file .views.lock next to views.toml), so two saves at once keep both.
func (f ViewFile) UpdateViews(change func([]readmodel.SavedView) ([]readmodel.SavedView, error)) error {
	path := f.path()
	unlock, err := lockTOML(filepath.Join(filepath.Dir(path), ".views.lock"), "the views")
	if err != nil {
		return err
	}
	defer unlock()
	vs, err := f.LoadViews()
	if err != nil {
		return err
	}
	vs, err = change(vs)
	if err != nil {
		return err
	}
	return f.SaveViews(vs)
}

// SaveViews replaces the file with vs, as SaveSearches does (a temporary file renamed over
// it; a symbolic link's file is replaced). A file that would be larger than
// readmodel.MaxViewsFileSize is not written (readmodel.ErrViewsTooLarge): the old one
// stays, and can still be read. It does not take the lock: changes go through UpdateViews.
func (f ViewFile) SaveViews(vs []readmodel.SavedView) error {
	body, err := toml.Marshal(viewsDoc{View: vs})
	if err != nil {
		return err
	}
	if len(vs) == 0 {
		body = nil
	}
	header := tViewsHeader.In(i18n.Default())
	if len(header)+len(body) > readmodel.MaxViewsFileSize {
		return fmt.Errorf("%s: %w", f.path(), readmodel.ErrViewsTooLarge)
	}
	return replaceFile(f.path(), header, body)
}

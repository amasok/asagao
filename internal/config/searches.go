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

// SearchFile is searches.toml, the saved searches (Issue #10). It is a file of its own so
// that saving a search does not rewrite config.toml (and lose its comments). It satisfies
// app.SearchFile.
type SearchFile struct {
	// Path is the file; "" is SearchesFilePath() at the time of each call.
	Path string
}

// SearchesFilePath is searches.toml in ConfigDir.
func SearchesFilePath() string { return filepath.Join(xdg.ConfigDir(), "searches.toml") }

func (f SearchFile) path() string {
	if f.Path != "" {
		return f.Path
	}
	return SearchesFilePath()
}

// searchesDoc is the file's shape: one [[search]] table per saved search.
type searchesDoc struct {
	Search []readmodel.SavedSearch `toml:"search"`
}

// LoadSearches reads the saved searches in the file's order; no file means none. It reads
// at most readmodel.MaxSearchesFileSize bytes (a larger file is
// readmodel.ErrSearchesTooLarge), and only a regular file (a FIFO is an error, not a
// wait). A file that is not TOML, or has a key that is not a saved search's, is an error:
// it is not read in part, and so never rewritten without what it had.
func (f SearchFile) LoadSearches() ([]readmodel.SavedSearch, error) {
	path := f.path()
	b, err := readLimited(path, readmodel.MaxSearchesFileSize)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, privfile.ErrTooLarge):
		return nil, fmt.Errorf("%s: %w", path, readmodel.ErrSearchesTooLarge)
	case err != nil:
		return nil, err
	}
	var doc searchesDoc
	dec := toml.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) {
			return nil, fmt.Errorf("parse %s: unknown keys:\n%s", path, strict.String())
		}
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc.Search, nil
}

// UpdateSearches changes the saved searches: change gets them as LoadSearches reads them
// and returns what to save (an error saves nothing). Changes run one at a time, also
// across processes (a lock file next to searches.toml), so two saves at once keep both.
func (f SearchFile) UpdateSearches(change func([]readmodel.SavedSearch) ([]readmodel.SavedSearch, error)) error {
	path := f.path()
	unlock, err := lockTOML(filepath.Join(filepath.Dir(path), ".searches.lock"), "the saved searches")
	if err != nil {
		return err
	}
	defer unlock()
	ss, err := f.LoadSearches()
	if err != nil {
		return err
	}
	ss, err = change(ss)
	if err != nil {
		return err
	}
	return f.SaveSearches(ss)
}

// SaveSearches replaces the file with ss: it writes a temporary file (0600) in the same
// folder, syncs it, and renames it over the file, so a crash leaves the old file or the
// new one. A symbolic link is followed: the file it points to is replaced (or made). It
// does not take the lock: changes go through UpdateSearches. A file that would be larger
// than readmodel.MaxSearchesFileSize is not written (readmodel.ErrSearchesTooLarge): the
// old one stays, and can still be read.
func (f SearchFile) SaveSearches(ss []readmodel.SavedSearch) error {
	body, err := toml.Marshal(searchesDoc{Search: ss})
	if err != nil {
		return err
	}
	if len(ss) == 0 {
		body = nil
	}
	header := tSearchesHeader.In(i18n.Default())
	if len(header)+len(body) > readmodel.MaxSearchesFileSize {
		return fmt.Errorf("%s: %w", f.path(), readmodel.ErrSearchesTooLarge)
	}
	return replaceFile(f.path(), header, body)
}

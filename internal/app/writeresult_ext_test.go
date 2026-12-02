package app_test

import "github.com/amasok/asagao/internal/app"

// gidOf is the first gid a write returned, with its error (for the tests that check it).
func gidOf(r app.WriteResult, err error) (string, error) { return r.GID(), err }

// errOf is a write's error, without its result.
func errOf(_ app.WriteResult, err error) error { return err }

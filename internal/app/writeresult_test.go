package app

// gidOf is the first gid a write returned, with its error (for the tests that check it).
func gidOf(r WriteResult, err error) (string, error) { return r.GID(), err }

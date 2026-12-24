//go:build !unix

package privfile

// Opening a file here does not wait for a writer, as a FIFO's does on unix, and cannot be
// told not to follow a link.
const openNoWait, openNoFollow = 0, 0

func isLinkErr(error) bool { return false }

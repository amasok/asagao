//go:build unix

package privfile

import (
	"errors"
	"os"
	"syscall"

	"github.com/amasok/asagao/internal/i18n"
)

// checkOwner: the folder is the user's, and no one else may write in it (they could put
// a name in place of another's while a file is written).
func checkOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return i18n.Errorf(tOwnerUnknown)
	}
	if int(st.Uid) != os.Geteuid() {
		return i18n.Errorf(tNotMyDir)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return i18n.Errorf(tOthersWrite)
	}
	return nil
}

// checkOwnFile: the file is the user's. Its link count is not asked: the name is replaced,
// so a hard link's other names keep their contents, and a write going on at the same name
// can show a passing count (the race tests saw 2 on APFS).
func checkOwnFile(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return errors.New("its owner is not known")
	case int(st.Uid) != os.Geteuid():
		return errors.New("is another user's")
	}
	return nil
}

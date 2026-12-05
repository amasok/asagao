//go:build unix

package privfile

import (
	"errors"
	"os"
	"syscall"
)

// checkOwner: the folder is the user's, and no one else may write in it (they could put
// a name in place of another's while a file is written).
func checkOwner(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("持ち主が分かりません")
	}
	if int(st.Uid) != os.Geteuid() {
		return errors.New("自分のフォルダではありません")
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return errors.New("ほかの人も書けるフォルダです (chmod go-w で外してください)")
	}
	return nil
}

// checkOwnFile: the file is the user's, with no other name (a hard link).
func checkOwnFile(fi os.FileInfo) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return errors.New("its owner is not known")
	case int(st.Uid) != os.Geteuid():
		return errors.New("is another user's")
	case st.Nlink != 1:
		return errors.New("has other names (hard links)")
	}
	return nil
}

package mcpserver

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
	"golang.org/x/text/unicode/norm"
)

var errUploadUnconfirmed = errors.New("upload_attachment: the file system did not tell the name and folder of the file, so it cannot be uploaded (copy the file to a folder on this Mac first)")

// checkOpenedName checks, on the file f opened at real, that the file has one link, and
// that its name and folder (asked of the file system on the open file, not looked up by
// the path) are the ones of real (#126). During a rename over the name, a lookup can
// return the replaced file, a hard link to the secret, with its link count already
// down to 1; the open file then reports the secret's own name (".hidden-secret" or
// ~/.ssh's "id_ed25519"), not the name it was opened by.
//
// The three come from one fgetattrlist, so they are of the same moment. The name is
// compared without case and Unicode normalization (the default APFS is insensitive to
// both, and reports the stored spelling: "A.TXT" opens "a.txt"). A name equal in that way
// in the same folder is the same file there, or, on a case-sensitive volume, a sibling
// with an equally plain name, which could be uploaded by its own path anyway.
func checkOpenedName(f *os.File, real string) error {
	a, err := openedAttrs(f)
	if err != nil {
		return err
	}
	if a.links > 1 {
		return errHardLink
	}
	dir, err := os.Lstat(filepath.Dir(real))
	if err != nil {
		return errUploadChanged
	}
	st, ok := dir.Sys().(*syscall.Stat_t)
	if !ok || st.Ino != a.parent || !sameName(a.name, filepath.Base(real)) {
		return errUploadChanged
	}
	return nil
}

// sameName reports whether two file names are the same to a file system that ignores
// case and Unicode normalization.
func sameName(a, b string) bool {
	return a == b || strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

type openedAttr struct {
	name   string
	parent uint64
	links  uint32
}

// The reply of fgetattrlist for attrRequest with FSOPT_PACK_INVAL_ATTRS (each attribute
// at a fixed place, see getattrlist(2)):
//
//	u_int32_t       length
//	attribute_set_t returned attributes (5 × u_int32_t)
//	attrreference_t ATTR_CMN_NAME (int32 offset from itself, u_int32_t length with the NUL)
//	u_int64_t       ATTR_CMN_PARENTID
//	u_int32_t       ATTR_FILE_LINKCOUNT
const (
	attrReturnedCommon = 4
	attrReturnedFile   = 16
	attrName           = 24
	attrParent         = 32
	attrLinks          = 40
	attrFixed          = 44
)

var attrRequest = unix.Attrlist{
	Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
	Commonattr:  unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_NAME | unix.ATTR_CMN_PARENTID,
	Fileattr:    unix.ATTR_FILE_LINKCOUNT,
}

// openedAttrs asks the file system for the name, the folder and the link count of the
// open file f.
func openedAttrs(f *os.File) (openedAttr, error) {
	// A name is at most 255 UTF-16 units, up to 3 bytes each in UTF-8, plus the NUL.
	buf := make([]byte, attrFixed+3*255+1+64)
	req := attrRequest
	rc, err := f.SyscallConn()
	if err != nil {
		return openedAttr{}, err
	}
	var errno syscall.Errno
	if err := rc.Control(func(fd uintptr) {
		for {
			_, _, errno = unix.Syscall6(unix.SYS_FGETATTRLIST, fd, uintptr(unsafe.Pointer(&req)),
				uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), unix.FSOPT_PACK_INVAL_ATTRS, 0)
			if errno != unix.EINTR {
				return
			}
		}
	}); err != nil {
		return openedAttr{}, err
	}
	if errno != 0 {
		return openedAttr{}, &os.PathError{Op: "fgetattrlist", Path: f.Name(), Err: errno}
	}
	return parseOpenedAttrs(buf)
}

// parseOpenedAttrs reads the reply of fgetattrlist (see attrRequest).
func parseOpenedAttrs(buf []byte) (openedAttr, error) {
	le := binary.LittleEndian // darwin runs on little-endian CPUs only
	if len(buf) < attrFixed {
		return openedAttr{}, errUploadUnconfirmed
	}
	n := int(le.Uint32(buf))
	common, file := le.Uint32(buf[attrReturnedCommon:]), le.Uint32(buf[attrReturnedFile:])
	want := uint32(unix.ATTR_CMN_NAME | unix.ATTR_CMN_PARENTID)
	if n < attrFixed || n > len(buf) || common&want != want || file&unix.ATTR_FILE_LINKCOUNT == 0 {
		return openedAttr{}, errUploadUnconfirmed
	}
	off, size := int64(int32(le.Uint32(buf[attrName:]))), int64(le.Uint32(buf[attrName+4:]))
	start := attrName + off
	if off <= 0 || size < 2 || start+size > int64(n) || buf[start+size-1] != 0 {
		return openedAttr{}, errUploadUnconfirmed
	}
	return openedAttr{
		name:   string(buf[start : start+size-1]),
		parent: le.Uint64(buf[attrParent:]),
		links:  le.Uint32(buf[attrLinks:]),
	}, nil
}

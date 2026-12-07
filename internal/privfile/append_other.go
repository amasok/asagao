//go:build !unix

package privfile

import (
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// AppendLockWait is how long AppendLine waits for the lock of the file (unix only).
var AppendLockWait = 2 * time.Second

// AppendLine is for unix only (Issue #190, design-file.md 6.1): the checks of the file
// (owner, permissions, links) cannot be made here, so [audit] file is refused.
func AppendLine(string, []byte) error { return i18n.Errorf(tNotOnThisOS) }

// CheckAppend refuses as AppendLine does.
func CheckAppend(string) error { return i18n.Errorf(tNotOnThisOS) }

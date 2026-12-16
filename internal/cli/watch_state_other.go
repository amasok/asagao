//go:build !unix

package cli

import (
	"io"

	"github.com/amasok/asagao/internal/i18n"
)

// watch --state needs O_NOFOLLOW and flock (design 4.2): refused on other systems.

func readWatchState(string) ([]byte, error) { return nil, i18n.Errorf(tWatchStateOS) }

func lockWatchState(string) (io.Closer, error) { return nil, i18n.Errorf(tWatchStateOS) }

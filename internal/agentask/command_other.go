//go:build !unix

package agentask

import (
	"context"
	"time"

	"github.com/amasok/asagao/internal/i18n"
)

// NewCommand: running the agent's command is unix only (its process group is stopped as a
// whole there).
func NewCommand([]string, time.Duration, bool) Asker { return unsupported{} }

type unsupported struct{}

func (unsupported) Ask(context.Context, string) (Answer, error) {
	return Answer{}, i18n.Errorf(tUnsupportedOS)
}

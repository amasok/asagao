//go:build !unix

package agentask

import (
	"context"
	"errors"
	"time"
)

// NewCommand: running the agent's command is unix only (its process group is stopped as a
// whole there).
func NewCommand([]string, time.Duration) Asker { return unsupported{} }

type unsupported struct{}

func (unsupported) Ask(context.Context, string) (Answer, error) {
	return Answer{}, errors.New("この OS では [agent] command は使えません")
}

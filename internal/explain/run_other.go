//go:build !unix

package explain

import "github.com/amasok/asagao/internal/i18n"

// Start: running the command of [explain] is unix only (it is run in a new session,
// without a terminal). Nothing is run.
func (r *Runner) Start(string) (*Run, error) { return nil, i18n.Errorf(tUnsupported) }

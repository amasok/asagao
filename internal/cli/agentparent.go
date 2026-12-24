package cli

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/procid"
)

// agent wait --parent (Issue #372, openspec/changes/agent-wait-parent design.md): the wait
// ends with the agent that started it.

// parentPID is the value of --parent: a process' number, "" until it is given.
type parentPID struct {
	pid int
	set bool
}

func (p *parentPID) String() string {
	if !p.set {
		return ""
	}
	return strconv.Itoa(p.pid)
}

func (*parentPID) Type() string { return "pid" }

// Set takes decimal digits only. It is refused here, before the count of the arguments is
// looked at: with an empty $PPID the next flag is taken for the value, and what follows (the
// watcher's id) would be named as an argument too many.
func (p *parentPID) Set(s string) error {
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || strings.Trim(s, "0123456789") != "" { // (ParseInt takes a sign)
		return errParentPID
	}
	p.pid, p.set = int(n), true
	return nil
}

var errParentPID = i18n.Errorf(tAgentParentBad)

// parentFlagError is the error of a flag of agent wait, without what was given for --parent:
// it may be the next flag, with the watcher's id in it.
func parentFlagError(cmd *cobra.Command, err error) error {
	if errors.Is(err, errParentPID) {
		err = errParentPID
	}
	return cmd.Root().FlagErrorFunc()(cmd, err)
}

// findProcess is procid.Find: whether the process ended since (a.watch replaces it in tests).
func (a *app) findProcess(pid int) (gone func() bool, err error) {
	if a.watch != nil && a.watch.find != nil {
		return a.watch.find(pid)
	}
	p, err := procid.Find(pid)
	if err != nil {
		return nil, err
	}
	return p.Gone, nil
}

// waitParent is what tells that the process of --parent ended, nil when there is none to
// look at: without --parent, and (said on standard error) for one that cannot be watched
// here. One that does not run, or is this one, is refused.
func (a *app) waitParent(cmd *cobra.Command, p parentPID) (func() bool, error) {
	if !p.set {
		return nil, nil
	}
	if p.pid == os.Getpid() {
		return nil, i18n.Errorf(tAgentParentSelf, p.pid)
	}
	var gone func() bool
	err := procid.ErrUnknown
	if p.pid > 1 { // (0 and 1 are what $PPID is in a container)
		gone, err = a.findProcess(p.pid)
	}
	switch {
	case errors.Is(err, procid.ErrGone):
		return nil, i18n.Errorf(tAgentParentNone, p.pid)
	case err != nil:
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), tAgentParentUnknown.F(a.lang, p.pid))
		return nil, nil
	}
	// once ended it stays so, also when its number can no longer be read
	ended := false
	return func() bool {
		ended = ended || gone()
		return ended
	}, nil
}

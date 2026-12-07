package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// --redact (Issue #169): the JSON of task list/search/show names people by their role
// (readmodel.Redactor), for putting it where others read it.

const redactHelp = `Replace people's names in the JSON with role words (such as "自分" (me) and "担当者" (assignee)) and drop their gids (with --json or --output; descriptions and comment text are not changed, but for the writer's name at the start of a comment copied to this computer)`

func (a *app) registerRedact(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&a.redact, "redact", false, redactHelp)
}

// checkRedact refuses --redact with an output that is not JSON (output: --output's value).
func (a *app) checkRedact(output string) error {
	if a.redact && !a.json && output == "" {
		return i18n.Errorf(tRedactWith)
	}
	return nil
}

// redactor is the Redactor of --redact (nil without it: nothing changes).
func (a *app) redactor(ctx context.Context, st *Local) (*readmodel.Redactor, error) {
	if !a.redact {
		return nil, nil
	}
	me, err := st.App.Query().SyncedMeGID(ctx) // "" before the first sync: nobody is 自分
	if err != nil {
		return nil, err
	}
	return &readmodel.Redactor{Me: me}, nil
}

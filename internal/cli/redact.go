package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/readmodel"
)

// --redact (Issue #169): the JSON of task list/search/show names people by their role
// (readmodel.Redactor), for putting it where others read it.

const redactHelp = "JSON の人の名前を役割の言葉（自分・担当者など）に置き換え、人の gid を外す（--json か --output と使う。説明やコメントの本文は変えない）"

func (a *app) registerRedact(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&a.redact, "redact", false, redactHelp)
}

// checkRedact refuses --redact with an output that is not JSON (output: --output's value).
func (a *app) checkRedact(output string) error {
	if a.redact && !a.json && output == "" {
		return errors.New("--redact は --json か --output と一緒に使ってください")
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

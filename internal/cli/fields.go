package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// projectFieldsCmd lists a project's custom fields, and adds a field of the workspace to
// it or removes one (#37). The changes are queued like any other.
func (a *app) projectFieldsCmd() *cobra.Command {
	var add, remove []string
	var all bool
	cmd := &cobra.Command{
		Use:   "fields <project> [--all] [--add <field>]... [--remove <field>]... [--yes]",
		Short: "Show custom fields, or add workspace fields to the project or remove them (queued even offline)",
		Example: `  asagao project fields Home --all         # with the workspace fields that can be added
  asagao project fields Home --add Estimate
  asagao project fields Home --remove Estimate --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			pf := st.App.ProjectFields(time.Now)
			if len(remove) > 0 {
				if yes, _ := cmd.Flags().GetBool("yes"); !yes && !a.dryRun {
					return yesError(tFieldRemoveAsk, hFieldRemoveAsk)
				}
			}
			var done []string
			for _, c := range []struct {
				names []string
				add   bool
				verb  i18n.Text
			}{{add, true, tFieldAdded}, {remove, false, tFieldRemoved}} {
				for _, name := range c.names {
					f, err := pf.Set(ctx, args[0], name, c.add)
					if err != nil {
						return err
					}
					done = append(done, c.verb.F(a.lang, f.Name))
				}
			}
			if len(done) > 0 {
				msg := tFieldDone.F(a.lang, strings.Join(done, tListComma.In(a.lang)))
				return a.reportWrite(cmd, st, writeResult{}, msg)
			}
			gid, fields, err := pf.List(ctx, args[0], all)
			if err != nil {
				return err
			}
			if fields == nil {
				fields = []readmodel.ProjectFieldView{} // --json: [] rather than null
			}
			if a.json {
				return a.printJSON(fields)
			}
			out := cmd.OutOrStdout()
			heading := false
			for _, f := range fields {
				if !f.Attached && !heading {
					fmt.Fprintln(out, tFieldAddable.In(a.lang))
					heading = true
				}
				line := fmt.Sprintf("%s  (%s)  %s", f.Name, f.GID, f.Type)
				if f.Important {
					line += "  " + tFieldImportant.In(a.lang)
				}
				if f.Pending {
					line += "  " + tFieldUnsent.In(a.lang)
				}
				fmt.Fprintln(out, line)
			}
			if len(fields) == 0 {
				refused, err := st.App.Query().ProjectCustomFieldsRefused(ctx, gid)
				if err != nil {
					return err
				}
				switch {
				case refused: // Asana answered 402: the plan cannot read them (Issue #231)
					fmt.Fprintln(out, tFieldNonePlan.In(a.lang))
				case all:
					fmt.Fprintln(out, tFieldNoneAll.In(a.lang))
				default:
					fmt.Fprintln(out, tFieldNone.In(a.lang))
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "Also show the other workspace fields that can be added to this project")
	cmd.Flags().StringSliceVar(&add, "add", nil, "Field to add (name or gid, from the workspace's fields)")
	cmd.Flags().StringSliceVar(&remove, "remove", nil, "Field to remove (needs --yes)")
	cmd.Flags().BoolP("yes", "y", false, "Remove without asking")
	return a.addDryRunFlag(cmd)
}

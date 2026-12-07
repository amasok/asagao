package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/repoctx"
)

// getwd is where .asana.json is looked for from (the tests point it elsewhere, so that a
// .asana.json around the source tree does not change what they do).
var getwd = os.Getwd

// repoContext is the .asana.json for the current folder (nil when there is none, or with
// --no-context).
func (a *app) repoContext() (*repoctx.Context, error) {
	if a.noContext {
		return nil, nil
	}
	dir, err := getwd()
	if err != nil {
		return nil, err
	}
	return repoctx.Find(dir)
}

// noteContext says on the error output that a default came from .asana.json (the output
// itself stays as it is, for --json): what says it, in l, of the file's path.
func noteContext(cmd *cobra.Command, l i18n.Lang, c *repoctx.Context, what i18n.Text) {
	fmt.Fprintln(cmd.ErrOrStderr(), what.F(l, c.Path))
}

func (a *app) contextCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "context",
		Short: "Show this folder's .asana.json (the project, section and task being worked on)",
		Long: "Look for .asana.json from the current directory upward (up to the repository root; outside a repository, only the current directory),\n" +
			"and show the project, section and task it names, looked up in the cache.\n\n" +
			"An example .asana.json:\n" +
			`  {"project": "Home", "section": "Furniture", "task": "1203455468597469"}` + "\n\n" +
			"project and section are a gid or a name, task is a gid. Each can be left out.\n" +
			"task create and task list use the project of .asana.json when there is no --project\n" +
			"(task create uses the section too). task show shows the task of .asana.json when there is no gid.\n" +
			"--no-context runs without .asana.json.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.repoContext()
			if err != nil {
				return err
			}
			if c == nil {
				if a.json {
					return a.printJSON(struct {
						Found bool `json:"found"`
					}{})
				}
				fmt.Fprintln(cmd.OutOrStdout(), tContextNone.In(a.lang))
				return nil
			}
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			w := usecase.LookupWorkContext(ctx, a.lang, st.App.Query(), c)
			if a.json {
				return a.printJSON(struct {
					Found bool `json:"found"`
					usecase.WorkContext
				}{true, w})
			}
			printWorkContext(cmd.OutOrStdout(), a.lang, w)
			return nil
		},
	}
}

func printWorkContext(out io.Writer, l i18n.Lang, w usecase.WorkContext) {
	fmt.Fprintln(out, ".asana.json: "+w.Path)
	ref := func(label string, r *usecase.ContextRef, extra string) {
		switch {
		case r == nil:
			return
		case r.Error != "":
			fmt.Fprintln(out, tContextError.F(l, label, r.Value, r.Error))
		case r.Name == "":
			fmt.Fprintf(out, "%s: %s\n", label, r.GID)
		default:
			fmt.Fprintf(out, "%s: %s (%s)%s\n", label, r.Name, r.GID, extra)
		}
	}
	ref(tContextProject.In(l), w.Project, "")
	ref(tContextSection.In(l), w.Section, "")
	if w.Task != nil {
		extra := "  " + tContextOpen.In(l)
		if w.Task.Completed {
			extra = "  " + tContextDone.In(l)
		}
		if w.Task.DueOn != "" {
			extra += "  " + tContextDue.F(l, w.Task.DueOn)
		}
		ref(tContextTask.In(l), &w.Task.ContextRef, extra)
	}
}

package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// task link / task unlink (Issue #313, openspec/changes/archive/2026-12-21-local-link design.md 3.1): list
// Asana tasks in local projects by reference, on this computer only.

var (
	tLinkDone      = i18n.NewN("⇢ %[1]d 件を「%[2]s」の「%[3]s」に並べました (Asana には送りません)", "⇢ Listed %[1]d task in \"%[3]s\" of \"%[2]s\" (not sent to Asana)", "⇢ Listed %[1]d tasks in \"%[3]s\" of \"%[2]s\" (not sent to Asana)")
	tLinkUnchanged = i18n.NewN("%d 件はもう並べてあります", "%d task is listed there already", "%d tasks are listed there already")
	tUnlinkDone    = i18n.NewN("⇢ %d 件の参照を外しました (Asana は変えません)", "⇢ Took %d reference off (Asana is not changed)", "⇢ Took %d references off (Asana is not changed)")
	tUnlinkNone    = i18n.New("%s: 並べていません", "%s: not listed")
	tLinkMissing   = i18n.New("(Asana に見つかりません)", "(not found in Asana)")
)

// linkJSON is task link's --json output.
type linkJSON struct {
	Linked    []linkedJSON `json:"linked"`
	LocalOnly bool         `json:"local_only"`
}

type linkedJSON struct {
	GID        string `json:"gid"`
	ProjectGID string `json:"project_gid"`
	SectionGID string `json:"section_gid"`
}

// unlinkJSON is task unlink's --json output.
type unlinkJSON struct {
	Unlinked  []linkedJSON `json:"unlinked"`
	NotLinked []string     `json:"not_linked"`
	LocalOnly bool         `json:"local_only"`
}

func (a *app) taskLinkCmd() *cobra.Command {
	var project, section string
	cmd := &cobra.Command{
		Use:   "link <gid>... --project <local-project> [--section <section>]",
		Short: "List Asana tasks in a local project by reference (on this computer only; Asana is not changed)",
		Long: fmt.Sprintf("List Asana tasks (in the local store) in a local project, after its local tasks; nothing is sent to Asana.\n"+
			"--project looks among the local projects only (a name or a desk: gid). --section is a section of it (a name or a desk: gid;\n"+
			"the first one when omitted). A task listed there already moves to --section, or stays where it is without it.\n"+
			"Up to %d gids; when one of them cannot be listed, none is (the reason is said for each).\n"+
			"Local tasks (desk:) move with task move; a task not sent yet (local:) is listed once it is sent.", usecase.MaxLinkTasks),
		Example: `  asagao task link 1203455468597469 --project "Front desk"
  asagao task link 1203455468597469 1203455468597470 --project "Front desk" --section "This week" --json`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			res, err := st.App.Desk(time.Now).LinkTasks(ctx, args, project, section)
			if err != nil {
				return err
			}
			if a.json {
				out := linkJSON{Linked: []linkedJSON{}, LocalOnly: true}
				for _, g := range append(append([]string{}, res.Linked...), res.Moved...) {
					out.Linked = append(out.Linked, linkedJSON{GID: g, ProjectGID: res.ProjectGID, SectionGID: res.SectionGID})
				}
				return a.printJSON(out)
			}
			w := cmd.OutOrStdout()
			if n := len(res.Linked) + len(res.Moved); n > 0 {
				fmt.Fprintln(w, tLinkDone.N(a.lang, n, n, res.ProjectName, res.SectionName))
			}
			if n := len(res.Unchanged); n > 0 {
				fmt.Fprintln(w, tLinkUnchanged.N(a.lang, n, n))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Local project to list the tasks in (a name or a desk: gid; only local projects are searched)")
	cmd.Flags().StringVar(&section, "section", "", "Section of it (a name or a desk: gid; the first section when omitted)")
	_ = cmd.MarkFlagRequired("project")
	return cmd
}

func (a *app) taskUnlinkCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "unlink <gid>... [--project <local-project>]",
		Short: "Take Asana tasks listed by reference off a local project (Asana is not changed)",
		Long: "Take the references of Asana tasks off a local project (a name or a desk: gid), or off every local project\n" +
			"they are listed in when --project is omitted. The Asana tasks are not changed. A task not listed is said so; the others are taken off.",
		Example: `  asagao task unlink 1203455468597469 --project "Front desk"
  asagao task unlink 1203455468597469`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			removed, notLinked, err := st.App.Desk(time.Now).UnlinkTasks(ctx, args, project)
			if err != nil {
				return err
			}
			if a.json {
				out := unlinkJSON{Unlinked: []linkedJSON{}, NotLinked: notLinked, LocalOnly: true}
				if out.NotLinked == nil {
					out.NotLinked = []string{}
				}
				for _, r := range removed {
					out.Unlinked = append(out.Unlinked, linkedJSON{GID: r.TaskGID, ProjectGID: r.ProjectGID, SectionGID: r.SectionGID})
				}
				return a.printJSON(out)
			}
			w := cmd.OutOrStdout()
			if n := len(removed); n > 0 {
				fmt.Fprintln(w, tUnlinkDone.N(a.lang, n, n))
			}
			for _, g := range notLinked {
				fmt.Fprintln(cmd.ErrOrStderr(), tUnlinkNone.F(a.lang, g))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Local project to take them off (a name or a desk: gid; every one when omitted)")
	return cmd
}

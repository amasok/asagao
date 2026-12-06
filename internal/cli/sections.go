package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/capability"
	"github.com/amasok/asagao/internal/domain/tag"
)

// Commands that change sections and tags themselves (#33). Deleting cannot be undone in
// Asana, so `rm` asks for --yes (--dry-run shows what it would do without it).

func (a *app) sectionCreateCmd() *cobra.Command {
	var project, before, after string
	cmd := &cobra.Command{
		Use:   "create <name> --project <project> [--before <section> | --after <section>]",
		Short: "Create a section (works offline; tasks can be moved into it at once)",
		Example: `  asagao section create "Waiting for review" --project Home
  asagao section create "On hold" --project Home --after Done`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			name := strings.Join(args, " ")
			sections := st.App.Sections(time.Now)
			res, err := sections.Create(ctx, project, name, usecase.SectionPlace{Before: before, After: after})
			if err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{SectionGID: res.GID()}.wrote(res), "セクションを作りました: "+name)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Project (gid or name)")
	cmd.Flags().StringVar(&before, "before", "", "Put it before this section (gid or name)")
	cmd.Flags().StringVar(&after, "after", "", "Put it after this section (gid or name)")
	_ = cmd.MarkFlagRequired("project")
	cmd.MarkFlagsMutuallyExclusive("before", "after")
	return a.addDryRunFlag(cmd)
}

// sectionName is the name of section gid of project projectGID: a local-only one's from the
// local project, an Asana one's from the cache.
func sectionName(ctx context.Context, st *Local, sections *usecase.Sections, projectGID, gid string) (string, error) {
	if !usecase.LocalOnly(gid) {
		return sections.Store.SectionName(ctx, gid)
	}
	v, _, err := st.App.Query().DeskProjectDetail(ctx, projectGID)
	if err != nil {
		return "", err
	}
	for _, s := range v.Sections {
		if s.GID == gid {
			return s.Name, nil
		}
	}
	return gid, nil
}

func (a *app) sectionRmCmd() *cobra.Command {
	var project string
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <section> --project <project> --yes",
		Aliases: []string{"delete"},
		Short:   "Delete an empty section (it cannot be undone, so --yes is needed)",
		Example: `  asagao section rm "On hold" --project Home --dry-run
  asagao section rm "On hold" --project Home --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			sections := st.App.Sections(time.Now)
			projectGID, gid, err := sections.ResolveIn(ctx, project, args[0])
			if err != nil {
				return err
			}
			sent := usecase.CapabilitiesOf(gid).Can(capability.OpSend)
			name, err := sectionName(ctx, st, sections, projectGID, gid)
			if err != nil {
				return err
			}
			if !yes && !a.dryRun {
				if !sent {
					return fmt.Errorf("手元のセクション「%s」を削除します。よろしければ --yes を付けて実行してください（--dry-run で確かめられます）", name)
				}
				return fmt.Errorf("セクション「%s」を削除します。Asana でも取り消せません。よろしければ --yes を付けて実行してください（--dry-run で確かめられます）", name)
			}
			res, err := sections.DeleteHere(ctx, gid)
			if err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}.wrote(res), "セクションを削除しました: "+name)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Project (gid or name)")
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without asking")
	_ = cmd.MarkFlagRequired("project")
	return a.addDryRunFlag(cmd)
}

func (a *app) sectionMoveCmd() *cobra.Command {
	var project, before, after string
	cmd := &cobra.Command{
		Use:     "move <section> --project <project> (--before <section> | --after <section>)",
		Short:   "Reorder sections",
		Example: `  asagao section move "On hold" --project Home --before Done`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			sections := st.App.Sections(time.Now)
			res, err := sections.Reorder(ctx, project, args[0], usecase.SectionPlace{Before: before, After: after})
			if err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}.wrote(res), "セクションを並べ替えました: "+args[0])
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "Project (gid or name)")
	cmd.Flags().StringVar(&before, "before", "", "Move it before this section (gid or name)")
	cmd.Flags().StringVar(&after, "after", "", "Move it after this section (gid or name)")
	_ = cmd.MarkFlagRequired("project")
	cmd.MarkFlagsMutuallyExclusive("before", "after")
	cmd.MarkFlagsOneRequired("before", "after")
	return a.addDryRunFlag(cmd)
}

func (a *app) tagRenameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rename <tag> <new-name>",
		Short:   "Rename a tag",
		Example: `  asagao tag rename urgent asap`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			name := strings.Join(args[1:], " ")
			if err := st.App.Tags(time.Now).Rename(ctx, args[0], name); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}, "タグの名前を変えました: "+name)
		},
	}
	return a.addDryRunFlag(cmd)
}

func (a *app) tagColorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "color <tag> <color>",
		Short: "Change a tag's color (none for no color)",
		Long: "Change a tag's color. Colors: none, " + strings.Join(tag.Colors, ", ") +
			"\nThe newer names Asana shows (" + strings.Join(tag.NewColors(), ", ") + ") work too. " +
			"They are sent as the older name of the same color (where two colors share a newer name, such as blue, cool-gray and yellow, the one earlier in the list above).",
		Example: `  asagao tag color urgent dark-red
  asagao tag color urgent red
  asagao tag color urgent none`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			if err := st.App.Tags(time.Now).SetColor(ctx, args[0], args[1]); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}, "タグの色を変えました: "+args[1])
		},
	}
	return a.addDryRunFlag(cmd)
}

func (a *app) tagRmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "rm <tag> --yes",
		Aliases: []string{"delete"},
		Short:   "Delete a tag (it comes off every task; it cannot be undone, so --yes is needed)",
		Example: `  asagao tag rm old-tag --dry-run
  asagao tag rm old-tag --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			tags := st.App.Tags(time.Now)
			t, err := tags.Resolve(ctx, args[0])
			if err != nil {
				return err
			}
			if !yes && !a.dryRun {
				return fmt.Errorf("タグ「%s」を削除します（このキャッシュにあるタスクでは %d 件から外れます）。Asana でも取り消せません。よろしければ --yes を付けて実行してください（--dry-run で確かめられます）", t.Name, t.Total)
			}
			if err := tags.DeleteHere(ctx, t.GID); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}, fmt.Sprintf("タグを削除しました: %s（キャッシュにあるタスク %d 件から外しました）", t.Name, t.Total))
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "Delete without asking")
	return a.addDryRunFlag(cmd)
}

func (a *app) sectionMineCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mine",
		Short: "List the sections of My Tasks (such as Do today or Do later)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			secs, err := st.App.Sections(time.Now).MySections(ctx, "")
			if err != nil {
				return err
			}
			if a.json {
				return a.printJSON(secs)
			}
			if len(secs) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "マイタスクのセクションはまだ分かりません（同期のあとに表示します）")
				return nil
			}
			rows := [][]string{}
			for _, s := range secs {
				rows = append(rows, []string{s.Name, s.GID})
			}
			printTable(cmd.OutOrStdout(), rows)
			return nil
		},
	}
}

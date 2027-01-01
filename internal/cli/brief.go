package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/tui"
)

// `project brief`: a project's brief (#60). Shown as editable Markdown (its tables and
// embeds as asana-html blocks, see richtext), so that it can be written to a file, edited
// and given back with --file; --edit opens it in the editor. Changes are queued like any
// other (offline too); a brief changed in Asana meanwhile is a conflict in the outbox.

// briefJSON is what `project brief --json` prints.
type briefJSON struct {
	ProjectGID string `json:"project_gid"`
	State      string `json:"state"` // none, available, unavailable, or "" (not fetched yet)
	Title      string `json:"title,omitempty"`
	Markdown   string `json:"markdown,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
}

// briefWriteJSON is what --json prints for a write that changes nothing.
type briefWriteJSON struct {
	ProjectGID string `json:"project_gid"`
	Changed    bool   `json:"changed"`
}

func (a *app) projectBriefCmd() *cobra.Command {
	var title, file string
	var edit, offline bool
	cmd := &cobra.Command{
		Use:   "brief <project> [--title <title>] [--file <file> | --edit]",
		Short: "Show or write the project brief (the overview page; queued even offline)",
		Long: `Show the project brief. With --title, --file or --edit, rewrite it (or create it if there is none).
The text is Markdown (a | a | b | table becomes an Asana table). Tables and embeds in Asana (external media, milestones, goals) come in ` + "```asana-html" + ` blocks
as Asana's HTML. Blocks left in place are sent back as they are (the text of a table can be fixed inside them).`,
		Example: `  asagao project brief Home > brief.md          # the current brief to a file
  asagao project brief Home --file brief.md      # rewrite it with the fixed file
  asagao project brief Home --edit               # rewrite it in an editor
  echo "## Goal" | asagao project brief Home --title Plan --file -
  asagao project brief rm Home                   # delete it`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if file != "" && edit {
				return i18n.Errorf(tFileOrEdit)
			}
			writing := cmd.Flags().Changed("title") || file != "" || edit
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			gid, err := st.App.Query().ResolveProject(ctx, args[0])
			if err != nil {
				return err
			}
			// The latest brief for what is shown, or opened in the editor. Not before --file or
			// --title: what they were made from is the cached brief, and a change made in Asana
			// since must be found when it is sent (a conflict), not taken as the base.
			if !offline && !a.dryRun && (!writing || edit) {
				if s, err := a.onlineAsana(ctx, st); err == nil {
					if err := s.FetchProjectOverview(ctx, gid); err != nil && !writing {
						fmt.Fprintln(cmd.ErrOrStderr(), tStaleCache.F(a.lang, i18n.Message(a.lang, err)))
					}
				}
			}
			briefs := st.App.Briefs(time.Now)
			if !writing {
				return a.printBrief(cmd, st, gid)
			}
			var in usecase.BriefInput
			edited := "" // the editor's file, until what was written in it is saved
			if cmd.Flags().Changed("title") {
				in.Title = &title
			}
			switch {
			case file != "":
				md, err := readBriefFile(cmd, file)
				if err != nil {
					return err
				}
				in.Markdown = &md
			case edit:
				if err := briefs.Available(ctx, gid); err != nil {
					return err
				}
				md, path, changed, err := a.editBriefBody(ctx, st, gid)
				if err != nil {
					return err
				}
				if changed {
					in.Markdown, edited = &md, path
					break
				}
				os.Remove(path) // (closed as it was: nothing of the text is written)
				if in.Title == nil {
					return a.briefUnchanged(cmd, gid)
				}
			}
			changed, err := briefs.SaveHere(ctx, gid, in)
			if err != nil {
				if edited != "" {
					return i18n.Errorf(tBriefNotSaved, edited, err)
				}
				return flagErr(err, map[string]string{})
			}
			switch {
			case edited == "":
			case changed && a.dryRun: // (saved nowhere: what was written is only in the file)
				fmt.Fprintln(cmd.ErrOrStderr(), tBriefDryRunKept.F(a.lang, edited))
			default:
				os.Remove(edited)
			}
			if !changed {
				return a.briefUnchanged(cmd, gid)
			}
			return a.reportWrite(cmd, st, writeResult{}, tBriefChanged.In(a.lang))
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Title")
	cmd.Flags().StringVar(&file, "file", "", `Markdown file of the text ("-" for stdin; replaces the whole of it)`)
	cmd.Flags().BoolVar(&edit, "edit", false, "Rewrite the text in an editor (ui.editor, $VISUAL, $EDITOR)")
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana; use only the local store")
	cmd.AddCommand(a.projectBriefRmCmd())
	return a.addDryRunFlag(cmd)
}

// briefUnchanged says that a write changed nothing.
func (a *app) briefUnchanged(cmd *cobra.Command, gid string) error {
	if a.json {
		return a.printJSON(briefWriteJSON{ProjectGID: gid, Changed: false})
	}
	fmt.Fprintln(cmd.ErrOrStderr(), tNoChange.In(a.lang))
	return nil
}

func (a *app) projectBriefRmCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "rm <project>",
		Aliases: []string{"delete"},
		Short:   "Delete the project brief (queued even offline)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			st, err := a.openStore(ctx)
			if err != nil {
				return err
			}
			defer st.Close()
			briefs := st.App.Briefs(time.Now)
			if _, err := briefs.Delete(ctx, args[0]); err != nil {
				return err
			}
			return a.reportWrite(cmd, st, writeResult{}, tBriefDeleted.In(a.lang))
		},
	}
	return a.addDryRunFlag(cmd)
}

// printBrief prints a project's brief as editable Markdown (a title line first, if it has
// one), or says why there is none.
func (a *app) printBrief(cmd *cobra.Command, st *Local, gid string) error {
	o, err := st.App.Query().ProjectOverview(cmd.Context(), gid)
	if err != nil {
		return err
	}
	out := briefJSON{ProjectGID: gid, State: o.BriefState, Pending: o.BriefPending}
	if o.Brief != nil {
		out.Title, out.Markdown = o.Brief.Title, briefMarkdown(o.Brief.HTMLText, o.Brief.Text)
	}
	if a.json {
		return a.printJSON(out)
	}
	w := cmd.OutOrStdout()
	switch {
	case o.Brief != nil:
		if out.Title != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), tBriefTitle.F(a.lang, out.Title))
		}
		fmt.Fprintln(w, out.Markdown)
	case o.BriefState == "unavailable":
		return i18n.Errorf(tBriefForbidden)
	case o.BriefState == "":
		return i18n.Errorf(tBriefNotYet)
	default:
		fmt.Fprintln(cmd.ErrOrStderr(), tBriefNone.In(a.lang))
	}
	if o.BriefPending {
		fmt.Fprintln(cmd.ErrOrStderr(), tBriefUnsent.In(a.lang))
	}
	return nil
}

// briefMarkdown is a brief's body as editable Markdown.
func briefMarkdown(htmlText, text string) string {
	if htmlText != "" {
		return richtext.BriefToEditableMarkdown(richtext.SafeHTML(htmlText), nil)
	}
	return richtext.FromPlainEditable(text)
}

// readBriefFile reads the body from a file, or standard input for "-". The file may be one
// --edit left (its text was not saved): the lines asagao put in it are not the brief's.
func readBriefFile(cmd *cobra.Command, path string) (string, error) {
	var r io.Reader = cmd.InOrStdin()
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, 4<<20))
	return tui.ReadEditorText("", string(b)), err
}

// editBriefBody opens the brief's body in the editor and returns it as saved, with the
// file it is in, for the caller to remove, and whether it was changed there. The file is
// left (and named in the error) when the editor fails.
func (a *app) editBriefBody(ctx context.Context, st *Local, gid string) (text, path string, changed bool, err error) {
	o, err := st.App.Query().ProjectOverview(ctx, gid)
	if err != nil {
		return "", "", false, err
	}
	body := ""
	if o.Brief != nil {
		body = briefMarkdown(o.Brief.HTMLText, o.Brief.Text)
	}
	f, err := os.CreateTemp("", "asagao-brief-*.md")
	if err != nil {
		return "", "", false, err
	}
	path = f.Name()
	_, err = f.WriteString(tui.EditorText(a.lang, "", body))
	f.Close()
	if err != nil {
		return "", "", false, err
	}
	args := strings.Fields(a.editorCommand())
	c := exec.CommandContext(ctx, args[0], append(args[1:], path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = c.Run()
	_ = os.Chmod(path, 0o600) // (an editor may write a new file in its place; it may be left)
	if err != nil {
		return "", "", false, i18n.Errorf(tEditorFailed, path, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", false, err
	}
	text = strings.TrimSpace(tui.ReadEditorText("", string(b)))
	return text, path, text != strings.TrimSpace(body), nil
}

// editorCommand is ui.editor, $VISUAL, $EDITOR, nvim or vi (in that order).
func (a *app) editorCommand() string {
	cmdline := a.cfg.UI.Editor
	for _, env := range []string{"VISUAL", "EDITOR"} {
		if cmdline == "" {
			cmdline = os.Getenv(env)
		}
	}
	if cmdline == "" {
		cmdline = "vi"
		if _, err := exec.LookPath("nvim"); err == nil {
			cmdline = "nvim"
		}
	}
	return cmdline
}

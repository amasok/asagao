package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	usecase "github.com/amasok/asagao/internal/app" // the cli package has its own type app
	"github.com/amasok/asagao/internal/domain/gid"
	"github.com/amasok/asagao/internal/gitrepo"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/termsafe"
)

// The git commands (#8): `git scan` reads commit messages and comments on the tasks they
// reference ("#<gid>", "asana#<gid>"), completing those they fix ("fixes #<gid>"); the
// changes go through the outbox like any other write. `git install-hook` puts a
// post-commit hook that runs `git scan --hook HEAD` after each commit.

func (a *app) gitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "git",
		Short: "Comment on and complete tasks from git commit messages",
		Long: "#<task-id> in a commit message comments on the task, and fixes #<task-id> completes it.\n" +
			"#<number> is read as a task ID only when it has 10 digits or more (GitHub Issue numbers such as #123 are not read).\n" +
			"Write a short ID as asana#<task-id>. The keywords that complete a task are fix / fixes / fixed / close / closes / closed /\n" +
			"resolve / resolves / resolved (in any case, right before the ID on the same line).",
	}
	cmd.AddCommand(a.gitScanCmd(), a.gitInstallHookCmd(), a.gitUninstallHookCmd())
	return cmd
}

// gitScanCommit is one commit of `git scan --json`.
type gitScanCommit struct {
	SHA     string                  `json:"sha"`
	Subject string                  `json:"subject"`
	Actions []usecase.GitLinkAction `json:"actions"`
}

// gitScanResult is the JSON output of `git scan`.
type gitScanResult struct {
	DryRun  bool            `json:"dry_run,omitempty"`
	Commits []gitScanCommit `json:"commits"`
	// Planned is what --dry-run would queue (as the other write commands' dry run says).
	Planned []plannedChange       `json:"planned,omitempty"`
	Sent    bool                  `json:"sent"`
	Push    *readmodel.PushResult `json:"push,omitempty"`
	// approvalFields say the changes wait for the user's approval (nothing was sent).
	approvalFields
	// Discarded lists queued changes dropped because what they changed was deleted in Asana.
	Discarded []readmodel.Discard `json:"discarded,omitempty"`
	Error     string              `json:"error,omitempty"`
	// Warnings are what did not stop the command: the tasks could not be refreshed from
	// Asana, say.
	Warnings []string `json:"warnings,omitempty"`
}

func (a *app) gitScanCmd() *cobra.Command {
	var dir string
	var offline, hook bool
	cmd := &cobra.Command{
		Use:   "scan [<commit>|<range>...]",
		Short: "Read commit messages and comment on or complete the tasks they refer to",
		Long: "Comment on the tasks whose IDs are in the message of a commit (HEAD when omitted), and complete them for fixes #<task-id>.\n" +
			"A range such as main..HEAD works too. The changes are queued in the outbox and sent at once when online.\n" +
			"However often a commit is read, there is one comment (told apart by asagao-git: <commit> at the end of the comment).\n" +
			"Online, the tasks are fetched again from Asana before deciding.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = []string{"HEAD"}
			}
			err := a.gitScan(cmd, dir, args, offline, hook)
			if err != nil && hook {
				// A hook does not fail the commit (it is made already): say what went wrong.
				fmt.Fprintln(cmd.ErrOrStderr(), "asagao:", termsafe.String(err.Error()))
				return nil
			}
			return err
		},
	}
	cmd.Flags().StringVarP(&dir, "repo", "C", ".", "Folder of the git repository")
	cmd.Flags().BoolVar(&offline, "offline", false, "Do not ask Asana; decide from the local store alone and queue in the outbox (sent at the next sync)")
	a.addDryRunFlag(cmd) // #3: the commits are handled on a throwaway copy of the store
	cmd.Flags().BoolVar(&hook, "hook", false, "Called from the post-commit hook (skips commits made by rebase and the like; does not fetch from Asana again, tries sending once, briefly; exits 0 even on failure)")
	_ = cmd.Flags().MarkHidden("hook")
	return cmd
}

func (a *app) gitScan(cmd *cobra.Command, dir string, revs []string, offline, hook bool) error {
	ctx := cmd.Context()
	dryRun := a.dryRun
	out := cmd.OutOrStdout()
	var read []gitrepo.Commit
	var err error
	if hook {
		read, err = gitrepo.HookCommits(ctx, dir)
	} else {
		read, err = gitrepo.ReadCommits(ctx, dir, revs)
	}
	if err != nil {
		return err
	}
	var commits []usecase.GitCommit
	for _, c := range read {
		commits = append(commits, usecase.GitCommit{SHA: c.SHA, Message: c.Message, Repo: c.Repo, Amends: c.Amends})
	}
	res := gitScanResult{DryRun: dryRun, Commits: []gitScanCommit{}}
	var gids []string
	seen := map[string]bool{}
	for _, c := range commits {
		for _, r := range c.Refs() {
			if r.TaskGID != "" && !seen[r.TaskGID] {
				seen[r.TaskGID] = true
				gids = append(gids, r.TaskGID)
			}
		}
	}
	customIDs := usecase.CustomIDs(commits)
	if len(gids) == 0 && len(customIDs) == 0 {
		if a.json {
			for _, c := range commits {
				res.Commits = append(res.Commits, gitScanCommit{SHA: c.SHA, Subject: c.Subject(), Actions: []usecase.GitLinkAction{}})
			}
			return a.printJSON(res)
		}
		if dryRun {
			_ = a.printDryRun(cmd, dryRunResult{})
		}
		if !hook {
			fmt.Fprintln(out, tGitNoRefs.In(a.lang))
		}
		return nil
	}

	st, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	// Tasks named by custom ID ("asana#ENG-123") are found in Asana (the hook gives it a
	// short try), or as found before.
	custom, warn := a.resolveCustomIDs(ctx, st, customIDs, offline, hook)
	if warn != "" {
		res.Warnings = append(res.Warnings, warn)
	}
	for _, id := range customIDs {
		if gid := custom[id]; gid != "" && !seen[gid] {
			seen[gid] = true
			gids = append(gids, gid)
		}
	}
	// The cache may not have the comment that marks a commit as handled (made on another
	// computer, say): refresh the tasks first, and judge by the cache when that fails. The
	// hook does not wait for Asana: it judges by the cache. (A dry run refreshes its copy.)
	if !offline && !hook && len(gids) > 0 {
		if warn := a.refreshTasks(ctx, st, gids); warn != "" {
			res.Warnings = append(res.Warnings, warn)
		}
	}
	link := st.App.GitLink(time.Now, custom)
	wrote := false
	for _, c := range commits {
		acts, err := link.Apply(ctx, c, false) // a dry run writes to its copy
		if err != nil {
			return fmt.Errorf("%s: %w", shortRev(c.SHA), err)
		}
		if acts == nil {
			acts = []usecase.GitLinkAction{}
		}
		for i, act := range acts {
			wrote = wrote || act.Result == usecase.GitLinkCommented
			if dryRun {
				acts[i].CommentGID = "" // a local gid of the copy means nothing
			}
		}
		res.Commits = append(res.Commits, gitScanCommit{SHA: c.SHA, Subject: c.Subject(), Actions: acts})
	}

	if d, ok := st.Store.(*dryRunStore); ok {
		if res.Planned, _, err = d.queuedChanges(ctx, a.lang); err != nil {
			return err
		}
	}
	var pushErr error
	awaitLine := ""
	if wrote && !dryRun { // nothing of it can be sent: not pushed (Issues #246, #252)
		if f, line, ok := a.awaiting(ctx, st, tGitAwaitingDone.In(a.lang)); ok {
			res.approvalFields, awaitLine = f, line
		}
	}
	if wrote && !dryRun && !offline && awaitLine == "" {
		push := a.pushUseCase(st)
		if hook {
			// One short try: a commit is not held up by a slow network. What is not sent
			// stays queued for the next sync (a request cut off is checked then).
			push.Timeout = hookPushTimeout
		}
		rep := push.Run(ctx, a.pushConnect(st), usecase.PushTarget{})
		res.Push, pushErr = rep.Result, rep.Err
		if pushErr != nil {
			res.Error = pushErr.Error()
		}
		// The commits' changes are told apart from one another by the discards shown below,
		// not by the target (the scan names many tasks).
		res.Sent = rep.Outcome == usecase.PushSent
	}
	if wrote && !dryRun {
		res.Discarded = a.takeDiscards(ctx, st, out, !a.json)
	}
	if a.json {
		return a.printJSON(res)
	}
	errOut := cmd.ErrOrStderr()
	for _, w := range res.Warnings {
		fmt.Fprintln(errOut, tGitNote.F(a.lang, w))
	}
	if dryRun { // as the other write commands' dry run, and the tasks left alone
		_ = a.printDryRun(cmd, dryRunResult{Planned: res.Planned})
		printGitScan(out, a.lang, res, hook, true)
		return nil
	}
	printGitScan(out, a.lang, res, hook, false)
	switch {
	case !wrote:
	case awaitLine != "":
		fmt.Fprintln(out, awaitLine)
	case offline:
		fmt.Fprintln(out, tGitQueued.In(a.lang))
	case readmodel.IsErrorIn(pushErr, readmodel.ErrAccountChanged):
		fmt.Fprintln(out, tGitAccount.F(a.lang, i18n.Message(a.lang, accountChanged(ctx, a.lang, st))))
	case hook && errors.Is(pushErr, context.DeadlineExceeded):
		fmt.Fprintln(out, tGitLater.In(a.lang))
	case readmodel.IsErrorIn(pushErr, readmodel.ErrPushBusy):
		fmt.Fprintln(out, tGitBusy.In(a.lang))
	case pushErr != nil:
		fmt.Fprintln(out, tGitOffline.F(a.lang, i18n.Message(a.lang, pushErr)))
	case !res.Sent:
		fmt.Fprintln(out, tGitUnsent.In(a.lang))
	default:
		fmt.Fprintln(out, tGitSent.In(a.lang))
	}
	return nil
}

// hookPushTimeout is how long the hook tries to send what it queued.
var hookPushTimeout = 3 * time.Second

// resolveCustomIDs finds the gids of the tasks with the custom IDs (app.ResolveCustomIDs):
// in Asana unless offline (the hook waits for it at most hookPushTimeout), else as found
// before. It returns a warning when Asana could not be asked.
func (a *app) resolveCustomIDs(ctx context.Context, st *Local, ids []string, offline, hook bool) (map[string]string, string) {
	if len(ids) == 0 {
		return nil, ""
	}
	var find usecase.CustomIDFinder
	var problem error
	if !offline {
		timeout := 20 * time.Second
		if hook {
			timeout = hookPushTimeout
		}
		// The limit is Asana's only: the gids found before are read without it.
		deadline := time.Now().Add(timeout)
		actx, cancel := context.WithDeadline(ctx, deadline)
		r := a.remote(ctx, st)
		err := r.Connect(actx, gid.PlaceAsana)
		cancel()
		if err != nil {
			problem = err
		} else {
			find = deadlineFinder{r.Asana(), deadline}
		}
	}
	custom, err := st.App.ResolveCustomIDs(find)(ctx, ids)
	if err == nil {
		err = problem
	}
	if err != nil {
		return custom, tGitCustomIDs.F(a.lang, strings.Join(ids, ", "), i18n.Message(a.lang, err))
	}
	return custom, ""
}

// deadlineFinder asks Asana for custom IDs until deadline.
type deadlineFinder struct {
	f        usecase.CustomIDFinder
	deadline time.Time
}

func (d deadlineFinder) TaskByCustomID(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithDeadline(ctx, d.deadline)
	defer cancel()
	return d.f.TaskByCustomID(ctx, id)
}

// refreshTasks fetches the tasks gids from Asana. It returns a warning when that could not
// be done, for the commands to go on with the cache.
func (a *app) refreshTasks(ctx context.Context, st *Local, gids []string) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r := a.remote(ctx, st)
	if err := r.Connect(ctx, gid.PlaceAsana); err != nil {
		return tGitRefetch.F(a.lang, i18n.Message(a.lang, err))
	}
	var failed []string
	var last error
	for _, g := range gids {
		var attErr *readmodel.AttachmentsError
		if err := r.Details(ctx, g); err != nil && !errors.As(err, &attErr) {
			failed, last = append(failed, g), err
		}
	}
	if len(failed) == 0 {
		return ""
	}
	return tGitRefetchSome.F(a.lang, strings.Join(failed, ", "), i18n.Message(a.lang, last))
}

// printGitScan prints what was done for each commit; with skipped, only the tasks left
// alone (handled already, not found), after a dry run's list of changes.
func printGitScan(w io.Writer, l i18n.Lang, res gitScanResult, hook, skipped bool) {
	for _, c := range res.Commits {
		if skipped {
			c.Actions = slices.DeleteFunc(slices.Clone(c.Actions), func(act usecase.GitLinkAction) bool {
				return act.Result == usecase.GitLinkCommented
			})
			if len(c.Actions) == 0 {
				continue
			}
		}
		if len(c.Actions) == 0 && hook {
			continue
		}
		fmt.Fprintf(w, "%s %s\n", shortRev(c.SHA), c.Subject)
		if len(c.Actions) == 0 {
			fmt.Fprintln(w, tGitNoRefsCommit.In(l))
		}
		for _, act := range c.Actions {
			name := act.TaskName
			if name == "" {
				name = act.TaskGID
			} else {
				name += " (" + act.TaskGID + ")"
			}
			if act.CustomID != "" {
				name = act.CustomID + " " + name
			}
			switch {
			case act.Result == usecase.GitLinkNotFound && act.CustomID != "" && act.TaskGID == "":
				fmt.Fprintln(w, tGitNoCustomID.F(l, act.CustomID))
			case act.Result == usecase.GitLinkNotFound:
				fmt.Fprintln(w, tGitNotInStore.F(l, act.TaskGID))
			case act.Result == usecase.GitLinkAlready:
				fmt.Fprintln(w, tGitAlready.F(l, name))
			case act.Completed:
				fmt.Fprintln(w, tGitCompleted.F(l, name))
			default:
				fmt.Fprintln(w, tGitCommented.F(l, name))
			}
		}
	}
}

func shortRev(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// hookMarker is the line that marks the post-commit hook asagao installed.
const hookMarker = "# asagao-git-hook"

// hookLine is what a hook runs; it is shown for adding to a hook that exists already.
const hookLine = `asagao git scan --hook HEAD`

// hookScript is the post-commit hook, running the asagao at exe (or the one on PATH when
// exe is gone), its comment in l.
func hookScript(l i18n.Lang, exe string) string {
	return "#!/bin/sh\n" +
		hookMarker + ": " + tGitHookComment.In(l) + "\n" +
		"asagao=" + shQuote(exe) + "\n" +
		"if [ ! -x \"$asagao\" ]; then\n" +
		"\tasagao=$(command -v asagao) || exit 0\n" +
		"fi\n" +
		"\"$asagao\" git scan --hook HEAD\n" +
		"exit 0\n"
}

// isOurHook reports whether content is a hook asagao installed and nobody changed, its
// comment in either language (one installed in Japanese stays ours in English).
func isOurHook(content string) bool {
	_, rest, ok := strings.Cut(content, "\nasagao=")
	if !ok {
		return false
	}
	line, _, _ := strings.Cut(rest, "\n")
	exe, ok := shUnquote(line)
	return ok && (content == hookScript(i18n.Ja, exe) || content == hookScript(i18n.En, exe))
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// shUnquote reverses shQuote.
func shUnquote(s string) (string, bool) {
	if len(s) < 2 || s[0] != '\'' || s[len(s)-1] != '\'' {
		return "", false
	}
	out := strings.ReplaceAll(s[1:len(s)-1], `'\''`, "'")
	return out, shQuote(out) == s
}

func (a *app) gitInstallHookCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "install-hook",
		Short: "Install a post-commit hook that runs git scan on every commit",
		Long: "Install a post-commit hook, so that every commit comments on or completes tasks by its message.\n" +
			"When there is another post-commit hook already, it is not overwritten; the line to add is shown instead.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := gitrepo.HookPath(cmd.Context(), dir)
			if err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				exe = "asagao"
			}
			out := cmd.OutOrStdout()
			b, err := os.ReadFile(path)
			switch {
			case err == nil && isOurHook(string(b)):
				// Ours: rewrite it, for the path of this asagao.
				if err := writeHook(path, hookScript(a.lang, exe), true); err != nil {
					return err
				}
				fmt.Fprintln(out, tGitHookUpdated.F(a.lang, path))
				return nil
			case err == nil && strings.Contains(string(b), hookLine):
				fmt.Fprintln(out, tGitHookCalls.F(a.lang, path))
				return nil
			case err == nil:
				return i18n.Errorf(tGitHookExistsAdd, path, hookLine)
			case !errors.Is(err, os.ErrNotExist):
				return err
			}
			if _, lerr := os.Lstat(path); lerr == nil { // a dangling symbolic link: not ours either
				return i18n.Errorf(tGitHookExists, path)
			}
			if err := writeHook(path, hookScript(a.lang, exe), false); err != nil {
				return err
			}
			fmt.Fprintln(out, tGitHookInstalled.F(a.lang, path))
			return nil
		},
	}
	cmd.Flags().StringVarP(&dir, "repo", "C", ".", "Folder of the git repository")
	return cmd
}

// writeHook writes an executable hook at path. Unless replace is set, a file there (made
// meanwhile) is not overwritten.
func writeHook(path, content string, replace bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if replace {
		// A new file of a random name (O_EXCL): a link placed at a known name is not
		// followed, so what it points to is never written (#149).
		f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.asagao-tmp")
		if err != nil {
			return err
		}
		tmp := f.Name()
		_, err = f.WriteString(content)
		if err == nil {
			err = f.Chmod(0o755) // CreateTemp makes it 0600
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp, path)
		}
		if err != nil {
			_ = os.Remove(tmp)
		}
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return i18n.Errorf(tGitHookExists, path)
		}
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o755)
}

func (a *app) gitUninstallHookCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "uninstall-hook",
		Short: "Remove the post-commit hook install-hook installed",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := gitrepo.HookPath(cmd.Context(), dir)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			b, err := os.ReadFile(path)
			switch {
			case errors.Is(err, os.ErrNotExist):
				fmt.Fprintln(out, tGitHookNone.In(a.lang))
				return nil
			case err != nil:
				return err
			case !isOurHook(string(b)):
				if strings.Contains(string(b), hookLine) {
					return i18n.Errorf(tGitHookChanged, path, hookLine)
				}
				return i18n.Errorf(tGitHookNotOurs, path)
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			fmt.Fprintln(out, tGitHookRemoved.F(a.lang, path))
			return nil
		},
	}
	cmd.Flags().StringVarP(&dir, "repo", "C", ".", "Folder of the git repository")
	return cmd
}

package ghsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/domain/outbox"
	ghmodel "github.com/amasok/asagao/internal/github/model"
	"github.com/amasok/asagao/internal/readmodel"
)

// Sending desk tasks to GitHub (Issue #106 段 3, design 8 章): a draft made in a project, or
// an issue made in a repository then added to the project. A create whose answer was lost
// (verify) is looked for first by the marker its body ends with, made by the viewer: found,
// it is taken as made; looked for to the end (the project's items, or the viewer's issues
// back to two minutes before it was first sent, by GitHub's clock) without finding it, it is
// made again a minute after it was last sent; not looked for to the end (the reads spent, a
// read failed), it waits for the next send. The user is never asked.

// The bounds of the sends (design 6・8 章).
const (
	CreatesPerMinute = 10
	CreatesPerHour   = 100
	MaxLookedAt      = 2000            // a project's items looked at for a draft
	LookBack         = 2 * time.Minute // an issue is looked for back to its first send less this
	ResendAfter      = time.Minute     // made again once looked for, this long after its last send
)

// The sender's keys of gh_state for the sends.
const (
	keyPushCreates = "push:creates" // the times of the creates of the last hour (JSON)
	keyPushRepo    = "push:repo:"   // + owner/name: its node id
)

func isCreate(k outbox.Kind) bool {
	return k == outbox.KindGitHubCreateDraft || k == outbox.KindGitHubCreateIssue
}

func isSend(k outbox.Kind) bool { return isCreate(k) || k == outbox.KindGitHubAddToProject }

// runSends sends the desk tasks' sends among ops (after reading whose the token is: only
// the account they were queued for sends them). stop: nothing more is sent in this send.
func (s *sender) runSends(ctx context.Context, ops []outbox.Op) (stop bool, err error) {
	if s.reads >= PushReads {
		return true, nil
	}
	s.reads++
	v, at, err := s.p.c.ViewerAt(ctx)
	if err != nil {
		return true, s.stopped(err)
	}
	s.viewer, s.serverAt, s.localAt = v, at, s.now()
	for _, op := range ops {
		if w := outbox.GitHubViewer(op); w != "" && w != v.ID {
			s.res.Held = HeldAccount
			s.set[keyPushBlocked] = HeldAccount
			return true, nil
		}
	}
	if s.state[keyPushBlocked] == HeldAccount {
		s.set[keyPushBlocked] = ""
	}
	for _, op := range ops {
		if !isSend(op.Kind) {
			continue
		}
		if stop, err := s.sendOne(ctx, op); err != nil || stop {
			return stop, err
		}
	}
	return false, nil
}

// serverNow is GitHub's time now, by its last answer and this computer's clock since.
func (s *sender) serverNow() time.Time {
	if s.serverAt.IsZero() {
		return s.now()
	}
	return s.serverAt.Add(s.now().Sub(s.localAt))
}

// sendOne sends one entry of a send (a create, or an add to the project).
func (s *sender) sendOne(ctx context.Context, op outbox.Op) (stop bool, err error) {
	if op.ApprovalID != "" { // an approval's create: checked as approved (it has no before)
		ok, err := s.checkApproved(ctx, op)
		if err != nil || !ok {
			return err != nil, err
		}
	}
	if op.Kind == outbox.KindGitHubAddToProject {
		return s.addToProject(ctx, op)
	}
	p, err := outbox.PayloadOf[outbox.GitHubCreate](op)
	if err != nil {
		return false, nil // a newer version's: left as it is
	}
	if why, ok := s.failedProj[nodeID(p.Project)]; ok {
		if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, why); err != nil {
			return true, err
		}
		s.res.Failed++
		return false, nil
	}
	if op.Verify {
		found, exhausted, stop, err := s.look(ctx, op, p)
		if err != nil || stop {
			return stop, err
		}
		if found != nil {
			return s.made(ctx, op, ghmodel.Made{ID: found.ID, Number: found.Number})
		}
		if !exhausted {
			return false, nil
		}
		last := parseTime(op.LastSentAt)
		if last.IsZero() {
			last = parseTime(op.SentAt)
		}
		if !last.IsZero() && s.now().Sub(last) < ResendAfter && !s.now().Before(last) {
			// Looked for, not found: made again once a minute passed since it was sent (it
			// may not show yet); looked for again from the newest then.
			return false, s.p.st.SetGitHubCreateLook(ctx, op.ID, "", 0)
		}
	}
	if !s.mayCreate() { // the next send has it (no wait here)
		return true, nil
	}
	repoID := ""
	if op.Kind == outbox.KindGitHubCreateIssue {
		var stop bool
		if repoID, stop, err = s.repoID(ctx, op, p.Repo); err != nil || stop || repoID == "" {
			return stop, err
		}
	}
	if stop, err := s.beforeWrite(ctx); err != nil || stop {
		return stop, err
	}
	ok, err := s.p.st.BeginGitHubCreate(ctx, op.ID, s.serverNow(), s.now())
	if err != nil || !ok {
		return err != nil, err
	}
	var made ghmodel.Made
	if op.Kind == outbox.KindGitHubCreateDraft {
		made, err = s.p.c.CreateDraft(ctx, nodeID(p.Project), p.Title, p.Body)
	} else {
		made, err = s.p.c.CreateIssue(ctx, repoID, p.Title, p.Body)
	}
	s.wrote(true)
	if err != nil {
		if repoID != "" && errType(err) == "NOT_FOUND" { // made again, or moved: read its id again
			s.set[keyPushRepo+p.Repo] = ""
		}
		return s.sendFailed(ctx, op, p.Project, err)
	}
	s.set[keyPushNextPause] = ""
	return s.made(ctx, op, made)
}

// made records what GitHub made (or what was found) for create op; an issue is added to
// the project next, in this send.
func (s *sender) made(ctx context.Context, op outbox.Op, made ghmodel.Made) (stop bool, err error) {
	if err := s.p.st.GitHubCreateMade(ctx, op.ID, made, s.now()); err != nil {
		return true, err
	}
	if op.ApprovalID != "" {
		s.approvedSent(op, outbox.GitHubSetField{})
	}
	if op.Kind != outbox.KindGitHubCreateIssue {
		s.res.Sent++
		return false, nil
	}
	ops, err := s.p.st.PendingGitHubOps(ctx)
	if err != nil {
		return true, err
	}
	for _, next := range ops {
		// the same entry, now adding the issue to the project; for an approval's, a new
		// entry of no approval on the same placeholder (store.GitHubCreateMade)
		if next.ID == op.ID || (op.ApprovalID != "" && next.ApprovalID == "" &&
			next.Kind == outbox.KindGitHubAddToProject && next.TaskGID == op.TaskGID) {
			return s.addToProject(ctx, next)
		}
	}
	return false, nil
}

// addToProject adds an issue made to its project (the same item however often it is
// asked: sent again whatever happened before).
func (s *sender) addToProject(ctx context.Context, op outbox.Op) (stop bool, err error) {
	p, err := outbox.PayloadOf[outbox.GitHubAddToProject](op)
	if err != nil {
		return false, nil
	}
	if why, ok := s.failedProj[nodeID(p.Project)]; ok {
		if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, why); err != nil {
			return true, err
		}
		s.res.Failed++
		return false, nil
	}
	if stop, err := s.beforeWrite(ctx); err != nil || stop {
		return stop, err
	}
	ok, err := s.p.st.BeginGitHubCreate(ctx, op.ID, s.serverNow(), s.now())
	if err != nil || !ok {
		return err != nil, err
	}
	made, err := s.p.c.AddToProject(ctx, nodeID(p.Project), nodeID(p.Content))
	s.wrote(false)
	if err != nil {
		return s.sendFailed(ctx, op, p.Project, err)
	}
	s.set[keyPushNextPause] = ""
	if err := s.p.st.GitHubCreateMade(ctx, op.ID, made, s.now()); err != nil {
		return true, err
	}
	s.res.Sent++
	return false, nil
}

// look looks for what create op (sent before without an answer) made, by its marker, from
// where the last look stopped. found: what bore it (the oldest of several, said in the
// warnings); exhausted: looked for to the end without finding it.
func (s *sender) look(ctx context.Context, op outbox.Op, p outbox.GitHubCreate) (found *ghmodel.Found, exhausted, stop bool, err error) {
	marker := outbox.GitHubMarker(p.Marker)
	bound := parseTime(p.ServerAt)
	if !bound.IsZero() {
		bound = bound.Add(-LookBack)
	}
	cursor, seen := p.Cursor, p.Seen
	var all []ghmodel.Found
	for {
		if s.reads >= PushReads {
			return nil, false, false, s.p.st.SetGitHubCreateLook(ctx, op.ID, cursor, seen)
		}
		s.reads++
		var page ghmodel.FoundPage
		if op.Kind == outbox.KindGitHubCreateDraft {
			page, err = s.p.c.FindDrafts(ctx, nodeID(p.Project), s.viewer.ID, marker, cursor)
		} else {
			page, err = s.p.c.FindIssues(ctx, p.Repo, s.viewer.Login, marker, cursor)
		}
		if err != nil {
			if e := s.stopped(err); e != nil || s.res.Held != "" {
				return nil, false, true, e
			}
			// Not looked for to the end: it waits (it is not made again without looking).
			return nil, false, false, s.p.st.SetGitHubCreateLook(ctx, op.ID, cursor, seen)
		}
		all = append(all, page.Found...)
		cursor, seen = page.Cursor, seen+page.Seen
		done := !page.More
		if op.Kind == outbox.KindGitHubCreateDraft && seen >= MaxLookedAt {
			done = true
		}
		if op.Kind == outbox.KindGitHubCreateIssue && !bound.IsZero() && !page.Oldest.IsZero() && page.Oldest.Before(bound) {
			done = true
		}
		if len(all) > 0 {
			break
		}
		if done {
			return nil, true, false, nil
		}
	}
	first := slices.MinFunc(all, func(a, b ghmodel.Found) int { return a.CreatedAt.Compare(b.CreatedAt) })
	if len(all) > 1 {
		var names []string
		for _, f := range all {
			names = append(names, foundName(p, f))
		}
		s.res.Warnings = append(s.res.Warnings, warn(tSameMark, len(all), joined(names), foundName(p, first)))
	}
	return &first, false, false, nil
}

// foundName is how what was found is named in a warning.
func foundName(p outbox.GitHubCreate, f ghmodel.Found) string {
	if f.Number > 0 {
		return fmt.Sprintf("%s#%d", p.Repo, f.Number)
	}
	return "gh:" + f.ID
}

// mayCreate reports whether one more create stays within the bounds of a minute and an
// hour (every process's creates, kept in gh_state).
func (s *sender) mayCreate() bool {
	now := s.now()
	var minute, hour int
	for _, at := range s.creates() {
		if d := now.Sub(at); d >= 0 && d < time.Hour {
			hour++
			if d < time.Minute {
				minute++
			}
		}
	}
	return minute < CreatesPerMinute && hour < CreatesPerHour
}

// creates are the times of the creates of the last hour.
func (s *sender) creates() []time.Time {
	var raw []string
	_ = json.Unmarshal([]byte(s.get(keyPushCreates)), &raw)
	var out []time.Time
	now := s.now()
	for _, r := range raw {
		if t := parseTimeNano(r); !t.IsZero() && now.Sub(t) < time.Hour && !t.After(now.Add(time.Hour)) {
			out = append(out, t)
		}
	}
	return out
}

// beforeWrite takes a write of the send's budget, at least WriteGap after the last one.
func (s *sender) beforeWrite(ctx context.Context) (stop bool, err error) {
	if s.writes >= PushWrites {
		return true, nil
	}
	now := s.now()
	if last := parseTimeNano(s.get(keyPushLastAt)); !last.IsZero() && now.Sub(last) < WriteGap && !now.Before(last) {
		if err := s.p.cfg.Sleep(ctx, WriteGap-now.Sub(last)); err != nil {
			return true, err
		}
	}
	s.writes++
	return false, nil
}

// wrote records a write sent now (create: one more create).
func (s *sender) wrote(create bool) {
	now := s.now()
	s.set[keyPushLastAt] = now.UTC().Format(time.RFC3339Nano)
	if !create {
		return
	}
	var times []string
	for _, t := range s.creates() {
		times = append(times, t.UTC().Format(time.RFC3339Nano))
	}
	times = append(times, now.UTC().Format(time.RFC3339Nano))
	b, _ := json.Marshal(times)
	s.set[keyPushCreates] = string(b)
}

// repoID is the node id of repository repo (read once, kept in gh_state): "" when it
// cannot take the issue of op (op is failed then).
func (s *sender) repoID(ctx context.Context, op outbox.Op, repo string) (id string, stop bool, err error) {
	if id := s.get(keyPushRepo + repo); id != "" {
		return id, false, nil
	}
	if s.reads >= PushReads {
		return "", true, nil
	}
	s.reads++
	r, err := s.p.c.RepoForIssues(ctx, repo)
	if err != nil {
		if e := s.stopped(err); e != nil || s.res.Held != "" {
			return "", true, e
		}
		if refused(err) {
			msg := kept(tRepoNotFound, repo)
			if errType(err) == "FORBIDDEN" {
				msg = kept(tNoIssueRight, repo)
				if strings.Contains(strings.ToLower(err.Error()), "saml") {
					msg = kept(tSAML)
				}
			}
			if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, msg); err != nil {
				return "", true, err
			}
			s.res.Failed++
			return "", false, nil
		}
		return "", true, nil // not answered: the next send asks again
	}
	if !r.IssuesEnabled {
		if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, kept(tNoIssues, repo)); err != nil {
			return "", true, err
		}
		s.res.Failed++
		return "", false, nil
	}
	s.set[keyPushRepo+repo] = r.ID
	return r.ID, false, nil
}

// sendFailed handles a create (or an add) GitHub did not answer as asked: a pause, the
// token refused, the scope, a refusal (failed; a project gone takes the send back to the
// desk), or no answer (verify: looked for before it is made again).
func (s *sender) sendFailed(ctx context.Context, op outbox.Op, project string, err error) (stop bool, _ error) {
	var rl *ghmodel.RateLimitedError
	switch {
	case errors.As(err, &rl):
		s.pause(rl.Until)
		return true, s.p.st.ReleaseGitHubOp(ctx, op.ID)
	case secondaryLimit(err):
		wait, _ := time.ParseDuration(s.get(keyPushNextPause))
		if wait <= 0 {
			wait = SecondaryPause
		}
		s.pause(s.now().Add(wait))
		s.set[keyPushNextPause] = min(2*wait, MaxSecondaryWait).String()
		return true, s.p.st.ReleaseGitHubOp(ctx, op.ID)
	case errors.Is(err, ghmodel.ErrUnauthorized):
		if e := s.p.st.ReleaseGitHubOp(ctx, op.ID); e != nil {
			return true, e
		}
		return true, fmt.Errorf("%w: %w", readmodel.ErrTokenRefused, err)
	case errType(err) == "INSUFFICIENT_SCOPES":
		return true, s.blockScope(ctx, op)
	case refused(err):
		switch errType(err) {
		case "FORBIDDEN":
			why := kept(tNoWriteProject)
			if op.Kind == outbox.KindGitHubCreateIssue {
				why = kept(tNoIssueRightHere)
			} else {
				s.failedProj[nodeID(project)] = why
				if err := s.p.st.SetGitHubProjectCannotUpdate(ctx, project); err != nil {
					return true, err
				}
			}
			if strings.Contains(strings.ToLower(err.Error()), "saml") {
				why = kept(tSAML)
			}
			if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, why); err != nil {
				return true, err
			}
		case "NOT_FOUND":
			if op.Kind != outbox.KindGitHubCreateIssue { // the project is gone: back to the desk
				return false, s.gone(ctx, op, ReasonItemGone, true)
			}
			fallthrough
		default:
			if err := s.p.st.MarkGitHubOpFailed(ctx, op.ID, kept(tRefusedBy, gitHubMessage(err))); err != nil {
				return true, err
			}
		}
		s.res.Failed++
		return false, nil
	}
	if e := s.p.st.MarkGitHubOpVerify(ctx, op.ID, kept(tNoAnswer)); e != nil {
		return true, e
	}
	return true, s.stopped(err)
}

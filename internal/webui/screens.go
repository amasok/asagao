package webui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/ui/format"
)

// The list and the screens (design.md 2.2, design-web.md 1・2 章): a screen is made by
// Approvals.Prepare (Asana read again) and kept in the server's memory under a random id
// of the session that made it, bound to (1) the approval's ID (2) its fingerprint (3) the
// SHA-256 of what was shown (webScreenDigest) and (4) its state. Only a screen made so may
// be approved (begin takes screen ids only). Every string that came from an agent or
// Asana is shown as format.Visible makes it (⟨U+202E⟩).

// bound is a screen made for a session, with what its id is bound to.
type bound struct {
	id          string
	approval    string
	fingerprint string
	digest      [32]byte
	state       approval.State
	summary     string
	shown       app.Shown // the before shown: never what the browser sends
}

// fpLen is how much of a fingerprint the browser is shown.
const fpLen = 12

// The words of the screens (the page's own words are in app.js).
var (
	tBadRequest    = i18n.New("要求の形が違います", "the request is not of its form")
	tTooManyScreen = i18n.New("中身を作るのは 1 秒に 2 回までです。少し待ってください", "contents are made at most twice a second; wait a little")
	tNotApprovable = i18n.New("この承認は承認待ちではありません (状態: %s)", "this approval is not awaiting approval (state: %s)")
	tNoScreen      = i18n.New("中身を作れません: %s", "the content cannot be made: %s")
	tNoList        = i18n.New("一覧を読めません: %s", "the list cannot be read: %s")
	tNone          = i18n.New("(なし)", "(none)")
	// what a person changed before approving it (Issue #294 段 3, design-edit.md 6 章)
	tEditedBy       = i18n.New("✎ %s が %s に書き換えました。各行の AI の値は、エージェントが積んだときの値です", "✎ Changed by %s at %s. The AI values are what the agent queued")
	tExcludedL      = i18n.New("外した変更: [%d] %s %s", "taken out: [%d] %s %s")
	tYes            = i18n.New("はい", "yes")
	tNo             = i18n.New("いいえ", "no")
	tBeforeRead     = i18n.New("前 (Asana %s に読んだ値)", "before (Asana's, read at %s)")
	tBeforeFail     = i18n.New("前 (Asana を読めませんでした。キャッシュの値)", "before (Asana could not be read: the local value)")
	tBeforeKind     = i18n.New("前 (キャッシュの値)", "before (the local value)")
	tChangedSince   = i18n.New("⚠ 積んだ後に Asana の値が変わりました: %s %s → %s", "⚠ Asana's value changed after it was queued: %s %s → %s")
	tAttachment     = i18n.New("添付: %s (%s バイト、SHA-256 %s)", "attachment: %s (%s bytes, SHA-256 %s)")
	tStateAwaiting  = i18n.New("承認待ち", "awaiting")
	tStateSending   = i18n.New("送っています", "sending")
	tStateHeld      = i18n.New("保留", "held")
	tStateFailed    = i18n.New("失敗", "failed")
	tStateDone      = i18n.New("送りました", "sent")
	tStateDiscarded = i18n.New("捨てました", "discarded")
	tStateOpen      = i18n.New("書いている途中", "still being written")
	tStateUnknown   = i18n.New("ありません", "none")
)

// laneOf is lane as the page is given it: "" unless it is of a lane's form (the store
// reads them so already; this does not rely on it).
func laneOf(lane string) string {
	if !approval.ValidLane(lane) {
		return ""
	}
	return lane
}

// stateWord is the word of an approval's state.
func (s *Server) stateWord(state approval.State) string {
	t := tStateUnknown
	switch state {
	case approval.StateAwaiting:
		t = tStateAwaiting
	case approval.StateSending:
		t = tStateSending
	case approval.StateHeld:
		t = tStateHeld
	case approval.StateFailed:
		t = tStateFailed
	case approval.StateDone:
		t = tStateDone
	case approval.StateDiscarded:
		t = tStateDiscarded
	}
	return t.In(s.lang)
}

// listItem is one approval of GET /api/approvals.
type listItem struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	StateWord string `json:"state_word"`
	CreatedBy string `json:"created_by"`
	// Lane is the lane the agent gave ("" for none, Issue #303): a mark to filter by only,
	// not checked; the page filters (all are listed, to count those hidden).
	Lane      string `json:"lane"`
	CreatedAt string `json:"created_at"`
	Kind      string `json:"kind"`
	Summary   string `json:"summary"`
	Scope     string `json:"scope"`
	Reason    string `json:"reason,omitempty"`
	// Ops is how many entries it has (Issue #294).
	Ops int `json:"ops"`
	// Approvable: it may be approved; Opened: this session made its screen (only then may
	// it be chosen).
	Approvable bool `json:"approvable"`
	Opened     bool `json:"opened"`
}

type listResponse struct {
	Items []listItem `json:"items"`
}

// getApprovals is the list (design-web.md 1 章): those awaiting, sending, held or failed,
// the oldest first. It does not put off the idle stop (the page reads it every 5 seconds).
func (s *Server) getApprovals(w http.ResponseWriter, r *http.Request, sess *session) {
	items, err := s.opt.Approvals.List(webCtx(r.Context()), false)
	if err != nil {
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusInternalServerError, tNoList.F(s.lang, one(i18n.Message(s.lang, err))))
		return
	}
	s.mu.Lock()
	opened := map[string]bool{}
	if v := s.viewOf(sess); v != nil {
		for _, b := range v.screens {
			opened[b.approval] = true
		}
	}
	s.mu.Unlock()
	out := listResponse{Items: []listItem{}}
	for _, it := range items {
		word := s.stateWord(it.State)
		if !it.Sealed && it.State == approval.StateAwaiting {
			word = tStateOpen.In(s.lang)
		}
		scope := one(it.Scope)
		if it.ScopeName != "" {
			scope = one(it.ScopeName) + " (" + scope + ")"
		}
		out.Items = append(out.Items, listItem{ID: one(it.ID), State: string(it.State), StateWord: word, CreatedBy: one(it.CreatedBy),
			Lane: laneOf(it.Lane), CreatedAt: one(it.CreatedAt), Kind: one(it.Kind), Summary: one(format.ApprovalSummary(s.lang, it.Summary)), Scope: scope, Reason: one(it.Reason),
			Ops: it.Ops, Approvable: it.Choosable(), Opened: opened[it.ID] && it.Choosable()})
	}
	writeJSON(w, http.StatusOK, out)
}

type screenRequest struct {
	Approval string `json:"approval"`
}

// screenResponse is a screen made: its id, the fingerprint's first 12 digits, and what it
// shows.
type screenResponse struct {
	Screen      string     `json:"screen"`
	Fingerprint string     `json:"fingerprint"`
	Content     webScreen  `json:"content"`
	Read        screenRead `json:"read"`
	// Edit is what a person may change of each entry (Issue #294 段 5): made from the same
	// entries as Content, it is not in the screen's digest.
	Edit []editSpec `json:"edit"`
	// Message is said once the screen was made again after a change.
	Message string `json:"message,omitempty"`
}

// allow counts one more of what *made counts (when the last ones were), unless n were
// already in the last second (false: refuse it). It takes s.mu.
func (s *Server) allow(made *[]time.Time, n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Now()
	if len(*made) >= n {
		if d := now.Sub((*made)[len(*made)-n]); d >= 0 && d < time.Second {
			return false
		}
	}
	*made = append(*made, now)
	if len(*made) > n {
		*made = slices.Clone((*made)[len(*made)-n:])
	}
	return true
}

// postScreen makes the screen of an approval (Prepare), at most screensPerSecond a
// second, and binds it to the session.
func (s *Server) postScreen(w http.ResponseWriter, r *http.Request, sess *session) {
	var req screenRequest
	if err := decode(w, r, &req); err != nil || !approval.ValidID(req.Approval) {
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return
	}
	if !s.allow(&s.made, screensPerSecond) {
		fail(w, http.StatusTooManyRequests, tTooManyScreen.In(s.lang))
		return
	}
	ctx := webCtx(r.Context())
	sc, err := s.opt.Approvals.Prepare(ctx, req.Approval)
	if err != nil {
		s.refuseScreen(w, ctx, req.Approval, err)
		return
	}
	resp, ok := s.bind(sess, sc, ctx)
	if !ok {
		fail(w, http.StatusServiceUnavailable, tStopped.In(s.lang))
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// bind binds screen sc to the session under a new id, and is what the page is told of it
// (false: the server stopped).
func (s *Server) bind(sess *session, sc readmodel.ApprovalScreen, ctx context.Context) (screenResponse, bool) {
	content, read := s.webScreenOf(ctx, sc)
	b := &bound{id: s.newID(16), approval: sc.Approval.ID, fingerprint: sc.Fingerprint, digest: webScreenDigest(content),
		state: sc.Approval.State, summary: content.Summary, shown: app.ShownOf(sc)}
	s.mu.Lock()
	v := s.viewOf(sess)
	if v == nil {
		s.mu.Unlock()
		return screenResponse{}, false
	}
	v.screens = append(v.screens, b)
	if len(v.screens) > maxScreens {
		v.screens = slices.Clone(v.screens[len(v.screens)-maxScreens:])
	}
	s.mu.Unlock()
	return screenResponse{Screen: b.id, Fingerprint: fpHead(sc.Fingerprint), Content: content, Read: read,
		Edit: s.editSpecs(sc)}, true
}

// refuseScreen answers a screen that could not be made: one not to approve says its state.
func (s *Server) refuseScreen(w http.ResponseWriter, ctx context.Context, id string, err error) {
	if errors.Is(err, app.ErrApprovalNotReady) || errors.Is(err, approval.ErrNotFound) {
		state := tStateUnknown.In(s.lang)
		if items, lerr := s.opt.Approvals.List(ctx, true); lerr == nil {
			for _, it := range items {
				if it.ID == id {
					state = s.stateWord(it.State)
					if !it.Sealed && it.State == approval.StateAwaiting {
						state = tStateOpen.In(s.lang)
					}
				}
			}
		}
		fail(w, http.StatusConflict, tNotApprovable.F(s.lang, state))
		return
	}
	code := http.StatusInternalServerError
	if waits := (*approval.WaitsForError)(nil); errors.As(err, &waits) || errors.Is(err, approval.ErrIncomplete) {
		code = http.StatusConflict // (the state of the approvals, not a fault of the page's)
	}
	s.logf("%s: %v", s.name, err)
	fail(w, code, tNoScreen.F(s.lang, one(i18n.Message(s.lang, err))))
}

// fpHead is the first fpLen digits of a fingerprint.
func fpHead(fp string) string {
	if len(fp) > fpLen {
		return fp[:fpLen]
	}
	return fp
}

// webScreen is what the content of an approval shows: all of it goes in its digest
// (webScreenDigest). Every string is already as format.Visible makes it.
type webScreen struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
	CreatedBy   string `json:"created_by"`
	// Lane is the approval's lane, shown in the heading ("" for none, Issue #303).
	Lane      string `json:"lane,omitempty"`
	CreatedAt string `json:"created_at"`
	Kind      string `json:"kind"`
	Summary   string `json:"summary"`
	Scope     string `json:"scope"`
	State     string `json:"state"`
	StateWord string `json:"state_word"`
	Reason    string `json:"reason,omitempty"`
	// Rationale is the batch's reason, line by line, made visible (Issue #294): the page
	// shows it in a frame of its own, as text (never markup).
	Rationale []string `json:"rationale,omitempty"`
	// Edited says a person changed it (who, when); Excluded names the entries a person took
	// out (Issue #294 段 3).
	Edited   string   `json:"edited,omitempty"`
	Excluded []string `json:"excluded,omitempty"`
	// Ops is how many entries it has.
	Ops      int           `json:"ops"`
	Warnings []string      `json:"warnings"`
	Entries  []screenEntry `json:"entries"`
}

// screenEntry is one entry: its target, what it does, and its values in one of three
// forms (fields: before and after; body: a text in full with its links; generic: every
// item of its payload).
type screenEntry struct {
	// Seq is its number in the approval; Group the groups of the batch's writes that made
	// it (taken out together, Issue #294).
	Seq      int           `json:"seq"`
	Group    string        `json:"group,omitempty"`
	Kind     string        `json:"kind"`
	What     string        `json:"what"`
	Target   string        `json:"target"`
	Deletes  bool          `json:"deletes,omitempty"`
	Notifies bool          `json:"notifies,omitempty"`
	Form     string        `json:"form"`
	Fields   []screenField `json:"fields,omitempty"`
	Title    string        `json:"title,omitempty"`
	Before   *string       `json:"before,omitempty"` // the text before (a rewrite)
	Body     *string       `json:"body,omitempty"`
	Links    []screenLink  `json:"links,omitempty"`
	Mentions []string      `json:"mentions,omitempty"`
	Items    []screenItem  `json:"items,omitempty"`
	// More: the text does not say all of the HTML sent, which is among Items (the page does
	// not say that there are no links or mentions).
	More     bool   `json:"more,omitempty"`
	Attached string `json:"attached,omitempty"`
	// Edited: a person changed it; Agent are the agent's values of what was changed (the
	// page folds a long one).
	Edited bool         `json:"edited,omitempty"`
	Agent  []screenItem `json:"agent,omitempty"`
	// sent is a GitHub field and the value it is sent, for headsOf (its Items are the whole
	// payload, in which the value may be past what headsOf shows).
	sent string
}

type screenField struct {
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type screenLink struct {
	Text   string `json:"text"`
	Href   string `json:"href"`
	Unsafe bool   `json:"unsafe,omitempty"` // not http, https nor mailto
}

type screenItem struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// screenRead is where the values before were read (left out of the digest: a begin
// reads them again, and that changes when and from where).
type screenRead struct {
	Offline bool     `json:"offline,omitempty"`
	Before  []string `json:"before"` // each entry's heading of its values before
}

// webScreenDigest is the SHA-256 of what a screen shows (design.md 2.2 の (3)): the
// approval's ID, fingerprint, its entries' targets and values (before and after), texts,
// links, attachments and writer, as JSON of a fixed order. When and where the values were
// read are not in it.
func webScreenDigest(sc webScreen) [32]byte {
	b, err := json.Marshal(sc)
	if err != nil { // cannot be: strings, slices and bools only
		panic(err)
	}
	return sha256.Sum256(b)
}

// webScreenOf is what Prepare's screen sc shows, and where its values before were read.
func (s *Server) webScreenOf(ctx context.Context, sc readmodel.ApprovalScreen) (webScreen, screenRead) {
	l := s.lang
	names := s.opt.Approvals.Names(ctx, sc)
	p := painter{lang: l, names: names, refs: s.opt.Approvals.Refs(ctx, sc), local: s.opt.Approvals.LocalViews(ctx, sc)}
	rec := sc.Approval
	// (the browser is given the fingerprint's head only, design.md 2.2; the whole is the
	// bound's, compared at the begin)
	out := webScreen{ID: one(rec.ID), Fingerprint: fpHead(one(sc.Fingerprint)), CreatedBy: one(rec.CreatedBy),
		Lane: laneOf(rec.Lane), CreatedAt: one(rec.CreatedAt), Kind: one(rec.Kind), Summary: one(format.ApprovalSummary(l, rec.Summary)), Scope: p.person(rec.Scope),
		State: string(rec.State), StateWord: s.stateWord(rec.State), Warnings: []string{}, Entries: []screenEntry{}}
	if rec.State == approval.StateHeld || rec.State == approval.StateFailed {
		out.Reason = one(rec.Reason)
	}
	out.Ops = len(rec.Ops)
	for _, line := range approval.RationaleLines(rec.Rationale) {
		out.Rationale = append(out.Rationale, format.VisibleEnds(line))
	}
	if rec.EditedBy != "" {
		out.Edited = tEditedBy.F(l, one(rec.EditedBy), one(rec.EditedAt))
	}
	for _, x := range rec.Edits.Excluded {
		out.Excluded = append(out.Excluded, tExcludedL.F(l, x.Seq, one(x.Kind), p.taskRef(x.Target, sc)))
	}
	read := screenRead{Offline: sc.Offline, Before: []string{}}
	for _, e := range sc.Entries {
		out.Warnings = append(out.Warnings, p.changedSinceQueued(e)...)
		se := p.entry(e)
		se.Seq = e.Op.ApprovalSeq
		se.Group = one(strings.Join(rec.Edits.GroupsOf(e.Op.ApprovalSeq), ", "))
		if rec.Edits.ChangedEntry(e.Op.ApprovalSeq) {
			after := rec.Edits.Entries[strconv.Itoa(e.Op.ApprovalSeq)].AgentAfter
			if body, ok := after["body"].(string); ok && e.Op.Kind == outbox.KindGitHubAddComment { // without its marker
				after = map[string]any{"body": outbox.GitHubEditableBody(body, outbox.FieldStr(e.Op, "marker"))}
			}
			if s, _, ok := app.ApprovalFieldPair(e.Op, after, p.names); ok && after["value"] != nil { // (its name is in it)
				after = map[string]any{"value": s}
			}
			se.Edited, se.Agent = true, p.agent(after)
		}
		out.Entries = append(out.Entries, se)
		switch {
		case e.BeforeRead:
			read.Before = append(read.Before, tBeforeRead.F(l, s.opt.Now().Local().Format("15:04")))
		case e.Unread != "" || sc.Offline:
			read.Before = append(read.Before, tBeforeFail.In(l))
		default:
			read.Before = append(read.Before, tBeforeKind.In(l))
		}
	}
	return out, read
}

// painter words the values of an approval's entries, as the TUI's screen does
// (internal/tui/approval.go).
type painter struct {
	lang  i18n.Lang
	names map[string]string
	refs  app.ApprovalRefs // whom the texts mention, and the projects, sections and tasks
	// local: what the creates of local-only tasks do with their own assignee and
	// prerequisites (Issue #296), by the placeholder they create.
	local map[string]*readmodel.ApprovalLocalView
}

// one is a value that must stay on one line (a name, a link, who wrote it): visible, its
// line breaks as ⏎.
func one(s string) string { return strings.ReplaceAll(format.VisibleEnds(s), "\n", "⏎") }

// agent words the agent's values of the fields a person changed (keys of a payload): a
// rich text as its text, a description's plain twin left out when its rich one is there.
func (p painter) agent(after map[string]any) []screenItem {
	out := []screenItem{}
	for _, k := range slices.Sorted(maps.Keys(after)) {
		f := approval.FieldKey(k)
		if _, rich := after["html_"+k]; rich {
			continue
		}
		label := p.label(f)
		v := p.value(after[k])
		if strings.HasPrefix(k, "html_") {
			v = p.richText(after[k])
		}
		out = append(out, screenItem{Key: one(label), Value: v})
	}
	return out
}

// taskRef is task gid by its name in screen sc when it has one there: "name (gid)".
func (p painter) taskRef(gid string, sc readmodel.ApprovalScreen) string {
	for _, e := range sc.Entries {
		if e.Op.TaskGID == gid && e.Op.TaskName != "" {
			return one(e.Op.TaskName) + " (" + one(gid) + ")"
		}
	}
	return one(gid)
}

// label is the name of item k of a payload (its key when it is not known).
func (p painter) label(k string) string { return cmp.Or(format.PayloadLabel(p.lang, k), k) }

// person is a person or a workspace by gid: "name (gid)", or the gid alone.
func (p painter) person(g string) string { return named(p.names, g) }

// named is gid g as "name (gid)" by its name in names, or the gid alone.
func named(names map[string]string, g string) string {
	if n := names[g]; n != "" {
		return one(n) + " (" + one(g) + ")"
	}
	return one(g)
}

// sourceOf is the text of field f (notes or text) of payload vals.
func sourceOf(vals map[string]any, f string) richtext.Source {
	return richtext.Source{HTML: str(vals, "html_"+f), Plain: str(vals, f)}
}

func str(vals map[string]any, k string) string { s, _ := vals[k].(string); return s }

// shownPair is a text before and after as it is read: whom it mentions by the name the
// cache has, if the entry's mentions (links) name them by gid too.
func (p painter) shownPair(before, after richtext.Source) (b, a string) {
	_, mentions := app.ApprovalLinks(after.HTML)
	listed := make([]string, len(mentions))
	for i, m := range mentions {
		listed[i] = m.GID
	}
	b, a = richtext.ShownPair(p.refs.Named(), listed, before, after)
	return format.VisibleEnds(b), format.VisibleEnds(a)
}

// sameNotes reports whether the rich description of op, as it is shown, says all of its
// plain one (richtext's Twin): only then is the plain one not shown.
func (p painter) sameNotes(op outbox.Op) bool {
	html, okHTML := op.Payload["html_notes"].(string)
	plain, okPlain := op.Payload["notes"].(string)
	return okHTML && okPlain && richtext.TaskNotes.Twin(p.refs.People, html, plain)
}

// links puts in out the links of the rich text html and whom it mentions, and html as it is
// when its Markdown, shown as the text, does not say all of it.
func (p painter) links(html string, out *screenEntry) {
	if !richtext.Kept(html) {
		out.More = true
		out.Items = append(out.Items, screenItem{Key: format.SentHTMLLabel(p.lang), Value: format.VisibleEnds(html)})
	}
	links, mentions := app.ApprovalLinks(html)
	for _, ln := range links {
		out.Links = append(out.Links, screenLink{Text: one(ln.Text), Href: one(ln.Href), Unsafe: ln.UnsafeScheme})
	}
	for _, m := range mentions {
		out.Mentions = append(out.Mentions, named(p.refs.People, m.GID))
	}
	out.Notifies = out.Notifies || len(mentions) > 0
}

// value is a value of an entry as text.
func (p painter) value(v any) string {
	switch v := v.(type) {
	case nil:
		return tNone.In(p.lang)
	case string:
		if v == "" {
			return tNone.In(p.lang)
		}
		return format.VisibleEnds(v)
	case bool:
		if v {
			return tYes.In(p.lang)
		}
		return tNo.In(p.lang)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return format.VisibleEnds(fmt.Sprint(v))
	}
	return format.VisibleEnds(string(b))
}

func (p painter) personValue(v any) string {
	if g, ok := v.(string); ok && g != "" {
		return p.person(g)
	}
	return p.value(v)
}

func (p painter) payloadValue(k string, v any) string {
	switch k {
	case "assignee", "user", "workspace":
		return p.personValue(v)
	}
	if g, ok := v.(string); ok && g != "" && app.ApprovalPlaceKey(k) {
		return named(p.refs.Places, g)
	}
	return p.value(v)
}

func (p painter) richText(v any) string {
	s, _ := v.(string)
	if s == "" {
		return tNone.In(p.lang)
	}
	return format.VisibleEnds(richtext.ToEditableMarkdown(s))
}

// form is how an entry of kind k is shown.
func form(k outbox.Kind) string {
	switch k {
	case outbox.KindUpdateTask, outbox.KindSetCustomField, outbox.KindUpdateProject:
		return "fields"
	case outbox.KindAddComment, outbox.KindUpdateStory, outbox.KindCreateStatus, outbox.KindUpdateProjectBrief:
		return "body"
	}
	return "generic"
}

// entry is one entry of an approval as its screen shows it.
func (p painter) entry(e readmodel.ApprovalEntry) screenEntry {
	op := e.Op
	k := string(op.Kind)
	out := screenEntry{Kind: one(k), What: one(format.DescribeChange(p.lang, app.ApprovalShownOp(op, p.names))), Target: one(op.TaskName) + " (" + one(op.TaskGID) + ")",
		Form: form(op.Kind)}
	out.Deletes = strings.HasPrefix(k, "delete_") || strings.HasPrefix(k, "remove_")
	out.Notifies = op.Kind == outbox.KindAddFollower || op.Kind == outbox.KindUpdateStory
	switch out.Form {
	case "fields":
		out.Fields = p.fields(e)
		p.links(str(op.Payload, "html_notes"), &out)
	case "body":
		p.body(e, &out)
	default:
		if op.Kind == outbox.KindUploadAttachment {
			a, _ := outbox.BestEffortPayload[outbox.UploadAttachment](op)
			out.Attached = tAttachment.F(p.lang, one(a.Source), one(a.Size), one(a.SHA256))
		}
		if op.Kind == outbox.KindGitHubAddComment { // where it goes, all of its text (Issue #327)
			op = outbox.ShownOp(op)
			body, _ := op.Payload["body"].(string)
			vb := format.VisibleEnds(body)
			out.Body, out.Notifies = &vb, true
			out.Items = p.items(op, []string{"body"})
			break
		}
		if op.Kind == outbox.KindCreateTask { // its type and custom fields by name (#280)
			for _, it := range app.ApprovalCreateItems(p.lang, op, p.names) {
				out.Items = append(out.Items, screenItem{Key: one(it.Name), Value: one(it.Value)})
			}
			out.Items = append(out.Items, p.items(op, app.CreateApprovalKeys)...)
			p.links(str(op.Payload, "html_notes"), &out)
			for _, it := range app.ApprovalLocalItems(p.lang, p.local[op.TaskGID]) { // its own, not sent (#296)
				out.Items = append(out.Items, screenItem{Key: one(it.Name), Value: one(it.Value)})
			}
			break
		}
		if _, now, ok := app.ApprovalFieldPair(op, nil, p.names); ok {
			out.sent = one(str(op.Payload, "field_name")) + ": " + p.value(now)
		}
		out.Items = p.items(op, nil)
		p.links(str(op.Payload, "html_notes"), &out)
	}
	return out
}

// fields are the fields an entry of the fields' form changes, before and after.
func (p painter) fields(e readmodel.ApprovalEntry) []screenField {
	op := e.Op
	if op.Kind == outbox.KindSetCustomField {
		c, _ := outbox.BestEffortPayload[outbox.SetCustomField](op)
		before, after, _ := app.ApprovalFieldPair(op, e.Before, p.names)
		return []screenField{{Label: one(c.FieldName), Before: p.value(before), After: p.value(after)}}
	}
	keys := make([]string, 0, len(op.Payload))
	for k := range op.Payload {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, format.ComparePayloadKeys)
	_, plain := op.Payload["notes"]
	same := p.sameNotes(op)
	out := []screenField{}
	for _, k := range keys {
		label := p.label(k)
		before, after := p.value(e.Before[k]), p.value(op.Payload[k])
		switch k {
		case "notes":
			if same { // (html_notes, what is sent, says all of it)
				continue
			}
		case "html_notes":
			if _, ok := op.Payload[k].(string); !ok {
				break // (not a text: as it is)
			}
			was := sourceOf(e.Before, "notes")
			if plain && !same {
				label, was.Plain = format.RichNotesLabel(p.lang), ""
			}
			b, a := p.shownPair(was, richtext.Source{HTML: str(op.Payload, k)})
			before, after = cmp.Or(b, tNone.In(p.lang)), cmp.Or(a, tNone.In(p.lang))
		case "assignee", "workspace":
			before, after = p.personValue(e.Before[k]), p.personValue(op.Payload[k])
		}
		out = append(out, screenField{Label: one(label), Before: before, After: after})
	}
	return out
}

// body fills an entry of the body's form: the text in full (and the one before for a
// rewrite), its links and mentions, and every other item of its payload.
func (p painter) body(e readmodel.ApprovalEntry, out *screenEntry) {
	op := e.Op
	if op.Kind == outbox.KindCreateStatus || op.Kind == outbox.KindUpdateProjectBrief {
		out.Title = one(str(op.Payload, "title"))
	}
	if d, _ := op.Payload["delete"].(bool); d && op.Kind == outbox.KindUpdateProjectBrief {
		out.Deletes = true
	}
	var was richtext.Source
	rewrite := op.Kind == outbox.KindUpdateStory || op.Kind == outbox.KindUpdateProjectBrief
	if rewrite {
		was = sourceOf(e.Before, "text")
	}
	before, body := p.shownPair(was, sourceOf(op.Payload, "text"))
	out.Body = &body
	if rewrite {
		out.Before = &before
	}
	p.links(str(op.Payload, "html_text"), out)
	out.Items = append(out.Items, p.items(op, app.ApprovalBodyKeys(op))...)
}

// items are the items of an entry's payload, but skip and asagao's own that is never sent
// (one not known by its key; a description once when its two forms say the same).
func (p painter) items(op outbox.Op, skip []string) []screenItem {
	keys := make([]string, 0, len(op.Payload))
	same := p.sameNotes(op)
	for k := range op.Payload {
		if !slices.Contains(skip, k) && !app.ApprovalOwnItem(op, k) && !(k == "notes" && same) {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, format.ComparePayloadKeys)
	_, plain := op.Payload["notes"]
	out := []screenItem{}
	for _, k := range keys {
		label, v := p.label(k), p.payloadValue(k, op.Payload[k])
		if k == "html_notes" {
			if html := str(op.Payload, k); html != "" {
				_, v = p.shownPair(richtext.Source{}, richtext.Source{HTML: html})
			}
			if plain && !same {
				label = format.RichNotesLabel(p.lang)
			}
		}
		out = append(out, screenItem{Key: one(label), Value: v})
	}
	return out
}

// changedSinceQueued are the warnings that Asana's value of a field changed after the
// entry was queued (its base) and before it was shown (read again).
func (p painter) changedSinceQueued(e readmodel.ApprovalEntry) []string {
	if !e.BeforeRead || form(e.Op.Kind) != "fields" {
		return nil
	}
	keys := make([]string, 0, len(e.Op.Base))
	for k := range e.Op.Base {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []string
	changed := func(k string) bool {
		before, ok := e.Before[k]
		return ok && !sameJSON(before, e.Op.Base[k])
	}
	for _, k := range keys {
		if k == "display" || !changed(k) {
			continue
		}
		if _, plain := e.Op.Base["notes"]; k == "html_notes" && plain && changed("notes") {
			continue // (the description is said once, by its text)
		}
		before := e.Before[k]
		label := p.label(k)
		if e.Op.Kind == outbox.KindSetCustomField {
			c, _ := outbox.BestEffortPayload[outbox.SetCustomField](e.Op)
			label = c.FieldName
		}
		was, now := p.payloadValue(k, e.Op.Base[k]), p.payloadValue(k, before)
		if s, _, ok := app.ApprovalFieldPair(e.Op, e.Op.Base, p.names); ok && k == "value" {
			n, _, _ := app.ApprovalFieldPair(e.Op, e.Before, p.names)
			was, now = p.value(s), p.value(n)
		}
		if k == "html_notes" {
			was, now = p.richText(e.Op.Base[k]), p.richText(before)
		}
		out = append(out, tChangedSince.F(p.lang, one(label), oneLine(was), oneLine(now)))
	}
	return out
}

func oneLine(s string) string { return strings.ReplaceAll(s, "\n", "⏎") }

// sameJSON reports whether a and b are the same values once in JSON.
func sameJSON(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(normalJSON(ja)) == string(normalJSON(jb))
}

// normalJSON is b decoded and encoded again (a number read back is a float64, one
// queued may be an int).
func normalJSON(b []byte) []byte {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return b
	}
	out, _ := json.Marshal(v)
	return out
}

package webui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/richtext"
	"github.com/amasok/asagao/internal/ui/format"
	"github.com/amasok/asagao/internal/webauthn"
)

// A person changes an approval in asagao web (Issue #294 段 5, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-web-edit.md): the screen says what each entry's fields are
// (editSpec, made from the entries the screen was made of); GET /api/edit/options gives
// the values to choose (the approval's workspace's only); POST /api/edit/preview reads a
// draft (gids and texts only), makes it and puts it back (app.PreviewWebEdit) and keeps it
// in the session; /api/edit/begin makes the passkey's challenge of that draft (an edit's,
// never an approval's); /api/edit/finish checks the passkey's answer once and makes the
// draft (app.EditVerified), then makes the approval's screen again: the screens made
// before of that approval, in every session, can no longer be approved. The approval is
// not approved: the person looks at it again and approves it with a passkey.

const (
	// MaxEditBody is the most bytes of an edit's request (a 413 above it, not read).
	MaxEditBody = 256 << 10
	// PreviewTTL is how long a preview may be saved (begin).
	PreviewTTL = 10 * time.Minute
	// maxPreviews is how many previews a session keeps (the oldest is dropped).
	maxPreviews = 8
	// maxQueryParam is how many bytes a parameter of the options has at most (but q).
	maxQueryParam = 200
)

var (
	tTooLarge      = i18n.New("書き換えが大きすぎます (%d KiB まで)", "the change is too large (up to %d KiB)")
	tNoPreview     = i18n.New("確かめた書き換えがありません。もう一度「変更を確かめる」を押してください", "there is no change looked at; press “Check the changes” again")
	tEditSaved     = i18n.New("書き換えました。中身を確かめてから、もう一度 passkey で承認してください", "changed; look at its content, then approve it with a passkey again")
	tPreviewLine   = i18n.New("[%d] %s: %s → %s", "[%d] %s: %s → %s")
	tPreviewAdded  = i18n.New("[%d] ＋ %s", "[%d] + %s")
	tPreviewOut    = i18n.New("[%d] を外す: %s", "[%d] taken out: %s")
	tPreviewGroup  = i18n.New("組 (%s) で一緒に外れます: %s", "taken out with their group (%s): %s")
	tPreviewDep    = i18n.New("外す変更が作るものを指すので一緒に外れます: %s", "taken out as they name what one taken out makes: %s")
	tPreviewFPNote = i18n.New("指紋は変わります。保存したあと、もう一度中身を見て承認してください", "the fingerprint changes; once saved, look at the content again and approve it")
	tTooManyEdit   = i18n.New("確かめるのと候補を読むのは、それぞれ 1 秒に 2 回までです。少し待ってください", "changes are checked, and choices read, at most twice a second each; wait a little")
	tPreviewNone   = i18n.New("変わるものはありません", "nothing changes")
	tPreviewPart   = i18n.New("(違いが長いので、一部だけ出しています)", "(the differences are long: only a part of them is shown)")
	tPreviewSame   = i18n.New("(ここでは同じに見えますが、改行などの文字が違います)", "(they look the same here, but differ in characters such as line breaks)")
	tHiddenChars   = i18n.New("[%d] の %s は見えない文字や制御文字を含むので、web では書き換えられません (TUI で書き換えるか、送らないにしてください)",
		"the %[2]s of [%[1]d] holds invisible or control characters, so it cannot be changed in the browser (change it in the TUI, or do not send it)")
)

// editPreview is a draft the server made and put back (preview), kept for the session.
type editPreview struct {
	id      string
	screen  *bound
	draft   app.WebDraft
	created time.Time
}

// editBegun is an edit's challenge waiting for its passkey.
type editBegun struct {
	id      string
	sess    *session
	preview *editPreview
	input   app.EditChallengeInput
	ch      []byte
	created time.Time
}

// editSpec is what a person may change of an entry (the page draws its inputs from it).
type editSpec struct {
	Seq      int         `json:"seq"`
	Target   string      `json:"target"`
	Editable bool        `json:"editable"`
	Fields   []editField `json:"fields"`
	Addable  []editField `json:"addable"`
	Rows     []editRow   `json:"rows"`
}

// editField is a field of an entry: its doc field, label, type (approval.FieldType, or
// custom_field), value as a person writes it (made visible) and the name of that value.
type editField struct {
	Field     string `json:"field"`
	Label     string `json:"label"`
	Type      string `json:"type"`
	Value     string `json:"value"`
	Name      string `json:"name,omitempty"`
	Droppable bool   `json:"droppable,omitempty"`
	// Hidden: Value is the value in another form (it holds invisible or control characters,
	// made visible): the page does not let it be changed (hiddenChanged).
	Hidden bool `json:"hidden,omitempty"`
}

// editRow is an entry a person may add next to an entry, with its fields.
type editRow struct {
	Kind   string      `json:"kind"`
	Label  string      `json:"label"`
	Fields []editField `json:"fields"`
}

// rowFields are the doc fields of each kind of entry a person adds (design-fields.md 6.1).
var rowFields = map[outbox.Kind][]string{
	outbox.KindAddTag: {"tag"}, outbox.KindRemoveTag: {"tag"},
	outbox.KindAddFollower: {"user"}, outbox.KindRemoveFollower: {"user"},
	outbox.KindAddProject: {"project", "section"}, outbox.KindRemoveProject: {"project"},
	outbox.KindAddDependency: {"dependency"}, outbox.KindRemoveDependency: {"dependency"},
	outbox.KindSetCustomField: {"field", "value"}, outbox.KindSetParent: {"parent"},
	outbox.KindMoveTask: {"project", "section"},
}

// fieldType is the type of doc field f of an entry of kind k, as the page takes it.
func fieldType(k outbox.Kind, f string) string {
	if f == "field" {
		return "custom_field"
	}
	return string(approval.TypeOf(k, f))
}

// editSpecs are what a person may change of the entries of sc.
func (s *Server) editSpecs(sc readmodel.ApprovalScreen) []editSpec {
	out := []editSpec{}
	label := func(f string) string {
		if l := format.FieldLabel(s.lang, f); l != "" {
			return one(l)
		}
		return one(f)
	}
	for _, e := range sc.Entries {
		op := e.Op
		sp := editSpec{Seq: op.ApprovalSeq, Target: one(op.TaskGID), Editable: approval.Editable(op), Fields: []editField{},
			Addable: []editField{}, Rows: []editRow{}}
		if !sp.Editable {
			out = append(out, sp)
			continue
		}
		doc := entryDoc(op)
		for _, f := range approval.DocFields(op) {
			v := format.Visible(doc[f])
			sp.Fields = append(sp.Fields, editField{Field: f, Label: label(f), Type: fieldType(op.Kind, f),
				Value: v, Name: one(nameOf(op, f)), Droppable: approval.Removable(op, f), Hidden: v != doc[f]})
		}
		for _, f := range approval.AddableFields(op) {
			sp.Addable = append(sp.Addable, editField{Field: f, Label: label(f), Type: fieldType(op.Kind, f)})
		}
		if op.Kind == outbox.KindCreateTask {
			sp.Addable = append(sp.Addable, editField{Field: "custom_field", Label: label("custom_fields"), Type: "custom_field"})
		}
		if approval.TargetIsTask(op.Kind) && op.Kind != outbox.KindDeleteTask && !strings.HasPrefix(op.TaskGID, "github") {
			for _, k := range approval.RowKinds {
				r := editRow{Kind: string(k), Label: one(format.DescribeChange(s.lang, outbox.Op{Kind: k}))}
				for _, f := range rowFields[k] {
					r.Fields = append(r.Fields, editField{Field: f, Label: label(f), Type: fieldType(k, f)})
				}
				sp.Rows = append(sp.Rows, r)
			}
		}
		out = append(out, sp)
	}
	return out
}

// nameOf is the name entry op holds of the value of doc field f (a tag's, a person's …).
func nameOf(op outbox.Op, f string) string {
	key := f + "_name"
	switch f {
	case "value":
		key = "display"
	case "user":
		key = "user_name"
	}
	s, _ := op.Payload[key].(string)
	return s
}

// entryDoc is entry op's fields as a person reads them (the TUI's docOf): a description
// and a text as editable Markdown, a GitHub send's body without its marker, a value as it
// is written.
func entryDoc(op outbox.Op) map[string]string {
	doc := map[string]string{}
	str := func(k string) string { s, _ := op.Payload[k].(string); return s }
	for _, f := range approval.DocFields(op) {
		switch f {
		case "completed", "liked":
			b, _ := op.Payload[f].(bool)
			doc[f] = strconv.FormatBool(b)
		case "notes":
			doc[f] = str("notes")
			if h := str("html_notes"); h != "" {
				doc[f] = richtext.ToEditableMarkdown(h)
			}
		case "text":
			doc[f] = str("text")
			if h := str("html_text"); h != "" {
				doc[f] = richtext.ToEditableMarkdown(h)
				if op.Kind == outbox.KindUpdateProjectBrief {
					doc[f] = richtext.BriefToEditableMarkdown(h, nil)
				}
			}
		case "body":
			doc[f] = outbox.GitHubEditableBody(str("body"), str("marker"))
		default:
			if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok {
				cf, _ := op.Payload["custom_fields"].(map[string]any)
				doc[f] = docValue(cf[g])
				continue
			}
			doc[f] = docValue(op.Payload[f])
		}
	}
	return doc
}

// docValue is a stored value as a person writes it.
func docValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		var parts []string
		for _, e := range x {
			parts = append(parts, docValue(e))
		}
		return strings.Join(parts, ",")
	case map[string]any:
		if d, ok := x["date"].(string); ok {
			return d
		}
	}
	return ""
}

// decodeEdit reads an edit's request into v: at most MaxEditBody bytes (413 above it, the
// body not read when its length says so). It answers the refusal itself (false).
func (s *Server) decodeEdit(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.ContentLength > MaxEditBody {
		fail(w, http.StatusRequestEntityTooLarge, tTooLarge.F(s.lang, MaxEditBody>>10))
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxEditBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		if _, terr := dec.Token(); !errors.Is(terr, io.EOF) {
			err = errors.New("webui: something follows the JSON")
		}
	}
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		fail(w, http.StatusRequestEntityTooLarge, tTooLarge.F(s.lang, MaxEditBody>>10))
		return false
	case err != nil:
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return false
	}
	return true
}

// screenOf is the screen id of the session's view (nil: none). s.mu held.
func (s *Server) screenOf(sess *session, id string) *bound {
	v := s.viewOf(sess)
	if v == nil || id == "" {
		return nil
	}
	var found *bound
	for _, b := range v.screens {
		if equal(id, b.id) {
			found = b
		}
	}
	return found
}

type optionsResponse struct {
	Options []readmodel.EditOption `json:"options"`
}

// getEditOptions is GET /api/edit/options: the values a person may choose for a field of
// an entry of a screen of the session (the approval's workspace's only).
func (s *Server) getEditOptions(w http.ResponseWriter, r *http.Request, sess *session) {
	q := r.URL.Query()
	for k, v := range q {
		if len(v) != 1 || k != "q" && len(v[0]) > maxQueryParam {
			fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
			return
		}
	}
	text := q.Get("q")
	seq, err := strconv.Atoi(q.Get("seq"))
	if err != nil || seq <= 0 || utf8.RuneCountInString(text) > app.MaxWebOptionQuery || !utf8.ValidString(text) || q.Get("field") == "" {
		fail(w, http.StatusBadRequest, tBadRequest.In(s.lang))
		return
	}
	s.mu.Lock()
	b := s.screenOf(sess, q.Get("screen"))
	s.mu.Unlock()
	if b == nil {
		fail(w, http.StatusBadRequest, tNotOpened.In(s.lang))
		return
	}
	if !s.allow(&s.optioned, editsPerSecond) {
		fail(w, http.StatusTooManyRequests, tTooManyEdit.In(s.lang))
		return
	}
	opts, err := s.opt.Approvals.WebEditOptions(webCtx(r.Context()), app.WebOptionsQuery{ID: b.approval, Seq: seq,
		Field: q.Get("field"), RowKind: q.Get("kind"), Project: q.Get("project"), CustomType: q.Get("custom_type"),
		FieldGID: q.Get("field_gid"), Text: text})
	if err != nil {
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusBadRequest, one(i18n.Message(s.lang, err)))
		return
	}
	out := optionsResponse{Options: []readmodel.EditOption{}}
	for _, o := range opts {
		out.Options = append(out.Options, readmodel.EditOption{GID: one(o.GID), Name: one(o.Name), Local: o.Local, Seq: o.Seq})
	}
	writeJSON(w, http.StatusOK, out)
}

type previewRow struct {
	Kind   string            `json:"kind"`
	Target string            `json:"target"`
	Fields map[string]string `json:"fields"`
}

type previewRequest struct {
	Screen  string          `json:"screen"`
	Changes []app.WebChange `json:"changes"`
	Exclude []int           `json:"exclude"`
	AddRows []previewRow    `json:"add_rows"`
}

type previewResponse struct {
	Preview string   `json:"preview"`
	Lines   []string `json:"lines"`
	Note    string   `json:"note"`
}

// postEditPreview reads a draft of a screen of the session, makes it and puts it back,
// and keeps it for the session: what changes, what is taken out (and what goes with it).
func (s *Server) postEditPreview(w http.ResponseWriter, r *http.Request, sess *session) {
	var req previewRequest
	if !s.decodeEdit(w, r, &req) {
		return
	}
	s.mu.Lock()
	b := s.screenOf(sess, req.Screen)
	s.mu.Unlock()
	if b == nil {
		fail(w, http.StatusBadRequest, tNotOpened.In(s.lang))
		return
	}
	d := app.WebDraft{Changes: req.Changes, Exclude: req.Exclude}
	for _, row := range req.AddRows {
		d.Rows = append(d.Rows, app.RowInput{Kind: outbox.Kind(row.Kind), Target: row.Target, Doc: app.EditDoc(row.Fields)})
	}
	if !s.allow(&s.previewed, editsPerSecond) {
		fail(w, http.StatusTooManyRequests, tTooManyEdit.In(s.lang))
		return
	}
	res, err := s.opt.Approvals.PreviewWebEdit(webCtx(r.Context()), b.shown, d)
	switch {
	case err != nil:
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusBadRequest, one(i18n.Message(s.lang, err)))
		return
	case res.Changed:
		fail(w, http.StatusConflict, tChanged.In(s.lang))
		return
	}
	if f, seq := hiddenChanged(res.Before, d.Changes); f != "" {
		fail(w, http.StatusBadRequest, tHiddenChars.F(s.lang, seq, one(f)))
		return
	}
	if len(d.Exclude) > 0 {
		d.Range = res.Range.All
	}
	p := &editPreview{id: s.newID(16), screen: b, draft: d.Normal(), created: s.opt.Now()}
	s.mu.Lock()
	v := s.viewOf(sess)
	if v == nil {
		s.mu.Unlock()
		fail(w, http.StatusServiceUnavailable, tStopped.In(s.lang))
		return
	}
	v.previews = append(v.previews, p)
	if len(v.previews) > maxPreviews {
		v.previews = slices.Clone(v.previews[len(v.previews)-maxPreviews:])
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, previewResponse{Preview: p.id, Lines: s.previewLines(r.Context(), res), Note: tPreviewFPNote.In(s.lang)})
}

// hiddenChanged is the first change (its field and entry) of a field whose value holds what
// the page shows in another form (format.Visible: a control or invisible character, a tab):
// the page's input holds that form, so a change of it would send the form, not the value.
// Such a field is changed in the TUI, or not sent (Drop).
func hiddenChanged(ops []outbox.Op, changes []app.WebChange) (string, int) {
	for _, c := range changes {
		if c.Drop { // (a field added is not in the entry's doc: nothing to look at)
			continue
		}
		for _, op := range ops {
			if op.ApprovalSeq != c.Seq {
				continue
			}
			if v, ok := entryDoc(op)[c.Field]; ok && format.Visible(v) != v {
				return c.Field, c.Seq
			}
		}
	}
	return "", 0
}

// previewLines word what a preview changes: each field before and after (a long one where
// it differs, excerpts), the entries added, those taken out and why the others go with them.
// The value of a field is the one sent, as the approval's screen has it.
func (s *Server) previewLines(ctx context.Context, res readmodel.EditBatchResult) []string {
	l := s.lang
	var all readmodel.ApprovalScreen // (for the names of both)
	for _, op := range slices.Concat(res.Before, res.After) {
		all.Entries = append(all.Entries, readmodel.ApprovalEntry{Op: op})
	}
	names := s.opt.Approvals.Names(ctx, all)
	describe := func(op outbox.Op) string { return one(format.DescribeChange(l, app.ApprovalShownOp(op, names))) }
	before := map[int]outbox.Op{}
	for _, op := range res.Before {
		before[op.ApprovalSeq] = op
	}
	after := map[int]bool{}
	var out []string
	value := func(op outbox.Op, doc map[string]string, f string) string {
		if _, now, ok := app.ApprovalFieldPair(op, nil, names); ok && f == "value" {
			return one(now)
		}
		if g, ok := strings.CutPrefix(f, approval.CustomFieldPrefix); ok { // (of a create)
			fields, _ := op.Payload["custom_fields"].(map[string]any)
			items := app.ApprovalCreateItems(l, op, names) // (the fields last, in the order of their gids)
			if i, ok := slices.BinarySearch(slices.Sorted(maps.Keys(fields)), g); ok && len(items) >= len(fields) {
				return one(items[len(items)-len(fields)+i].Value)
			}
		}
		v := doc[f]
		if n := nameOf(op, f); n != "" && v != "" {
			v = n + " (" + v + ")"
		}
		return one(v)
	}
	for _, op := range res.After {
		after[op.ApprovalSeq] = true
		was, ok := before[op.ApprovalSeq]
		if !ok {
			out = append(out, tPreviewAdded.F(l, op.ApprovalSeq, describe(op)))
			continue
		}
		bdoc, adoc := entryDoc(was), entryDoc(op)
		var fields []string
		for _, f := range append(approval.DocFields(was), approval.DocFields(op)...) {
			if !slices.Contains(fields, f) {
				fields = append(fields, f)
			}
		}
		for _, f := range fields {
			if bdoc[f] == adoc[f] {
				continue
			}
			lab := format.FieldLabel(l, f)
			if lab == "" {
				lab = f
			}
			b, a, all := excerpts(value(was, bdoc, f), value(op, adoc, f))
			line := tPreviewLine.F(l, op.ApprovalSeq, one(lab), cmp.Or(b, tNone.In(l)), cmp.Or(a, tNone.In(l)))
			switch {
			case !all:
				line += " " + tPreviewPart.In(l)
			case a == b:
				line += " " + tPreviewSame.In(l)
			}
			out = append(out, line)
		}
	}
	for _, op := range res.Before {
		if !after[op.ApprovalSeq] {
			out = append(out, tPreviewOut.F(l, op.ApprovalSeq, describe(op)))
		}
	}
	if len(res.Range.Grouped) > 0 {
		out = append(out, tPreviewGroup.F(l, one(strings.Join(res.Range.Groups, ", ")), approval.SeqList(res.Range.Grouped)))
	}
	if len(res.Range.Dependent) > 0 {
		out = append(out, tPreviewDep.F(l, approval.SeqList(res.Range.Dependent)))
	}
	if len(out) == 0 {
		out = append(out, tPreviewNone.In(l))
	}
	return out
}

type editBeginRequest struct {
	Preview string `json:"preview"`
}

type editBeginResponse struct {
	Begin     string   `json:"begin"`
	Challenge string   `json:"challenge"`
	RPID      string   `json:"rp_id"`
	Allow     []string `json:"allow"`
	TimeoutMS int64    `json:"timeout_ms"`
}

// sessionTag is the value of session sess an edit's challenge names (not its secret).
func sessionTag(sess *session) string {
	sum := sha256.Sum256([]byte("asagao-web-edit-session\x00" + sess.id))
	return hex.EncodeToString(sum[:16])
}

// postEditBegin makes the passkey's challenge of a preview of the session.
func (s *Server) postEditBegin(w http.ResponseWriter, r *http.Request, sess *session) {
	var req editBeginRequest
	if !s.decodeEdit(w, r, &req) {
		return
	}
	s.mu.Lock()
	var p *editPreview
	if v := s.viewOf(sess); v != nil && req.Preview != "" {
		for _, x := range v.previews {
			if equal(req.Preview, x.id) {
				p = x
			}
		}
	}
	busy := s.editPending != nil && s.editPending.sess != sess && s.liveAt(s.editPending.created)
	s.mu.Unlock()
	if p == nil || !s.liveEdit(p.created) || !s.liveScreen(p.screen) {
		fail(w, http.StatusBadRequest, tNoPreview.In(s.lang))
		return
	}
	if busy {
		fail(w, http.StatusConflict, tBusy.In(s.lang))
		return
	}
	creds, err := s.opt.WebCredentials.Load()
	if err != nil {
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusInternalServerError, i18n.Message(s.lang, err))
		return
	}
	if len(creds) == 0 {
		fail(w, http.StatusConflict, i18n.Message(s.lang, app.ErrNoWebCredentials))
		return
	}
	in, err := s.opt.Approvals.NewEditChallenge(s.origin, sessionTag(sess), p.screen.shown, p.draft)
	if err != nil {
		fail(w, http.StatusBadRequest, i18n.Message(s.lang, err))
		return
	}
	ch, err := in.Challenge()
	if err != nil {
		fail(w, http.StatusInternalServerError, i18n.Message(s.lang, err))
		return
	}
	bg := &editBegun{id: s.newID(16), sess: sess, preview: p, input: in, ch: ch, created: s.opt.Now()}
	s.mu.Lock()
	if s.stopped || s.editPending != nil && s.editPending.sess != sess && s.liveAt(s.editPending.created) {
		s.mu.Unlock()
		fail(w, http.StatusConflict, tBusy.In(s.lang))
		return
	}
	s.editPending = bg // the session's earlier challenge, if any, is dropped
	s.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	resp := editBeginResponse{Begin: bg.id, Challenge: enc(ch), RPID: "localhost", TimeoutMS: 60_000, Allow: []string{}}
	for _, c := range creds {
		resp.Allow = append(resp.Allow, enc(c.ID))
	}
	writeJSON(w, http.StatusOK, resp)
}

// liveEdit reports whether something made at created is within PreviewTTL.
func (s *Server) liveEdit(created time.Time) bool {
	age := s.opt.Now().Sub(created)
	return age >= 0 && age <= PreviewTTL
}

// liveScreen reports whether b is still a screen of some session (a change of its
// approval drops it).
func (s *Server) liveScreen(b *bound) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.views {
		if slices.Contains(v.screens, b) {
			return true
		}
	}
	return false
}

// postEditFinish checks the passkey's answer to the session's edit's challenge (once,
// within ChallengeTTL), makes the draft it names (app.EditVerified) and answers the
// approval's new screen.
func (s *Server) postEditFinish(w http.ResponseWriter, r *http.Request, sess *session) {
	var req finishRequest
	if !s.decodeEdit(w, r, &req) {
		return
	}
	s.mu.Lock()
	bg := s.editPending
	if bg == nil || bg.sess != sess || !equal(req.Begin, bg.id) {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, tNoBegin.In(s.lang))
		return
	}
	s.editPending = nil // used once, whatever comes of it
	if !s.liveAt(bg.created) || s.stopped {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, tNoBegin.In(s.lang))
		return
	}
	s.mu.Unlock()
	if !s.liveScreen(bg.preview.screen) {
		fail(w, http.StatusConflict, tChanged.In(s.lang))
		return
	}
	in, err := assertion(regProofRequest{CredentialID: req.ID, ClientDataJSON: req.ClientDataJSON,
		AuthenticatorData: req.AuthenticatorData, Signature: req.Signature}, bg.ch)
	var proof *app.WebEditProof
	if err == nil {
		var creds []webauthn.Credential
		if creds, err = s.opt.WebCredentials.Load(); err == nil {
			var res webauthn.Result
			if res, err = webauthn.VerifyAssertion(webauthn.Config{RPID: "localhost", Origin: s.origin}, creds, in); err == nil {
				proof, err = s.opt.Approvals.NewWebEditProof(res, bg.input)
			}
		}
	}
	if err != nil {
		s.logf("%s: %v", s.name, err)
		if errors.Is(err, webauthn.ErrSignCount) {
			fail(w, http.StatusBadRequest, tCopiedKey.In(s.lang))
			return
		}
		fail(w, http.StatusBadRequest, tBadProof.In(s.lang))
		return
	}
	ctx := webCtx(r.Context())
	p := bg.preview
	changed, err := s.opt.Approvals.EditVerified(ctx, p.screen.shown, p.draft, proof)
	switch {
	case err != nil:
		s.logf("%s: %v", s.name, err)
		fail(w, http.StatusBadRequest, one(i18n.Message(s.lang, err)))
		return
	case changed:
		fail(w, http.StatusConflict, tChanged.In(s.lang))
		return
	}
	s.dropApproval(p.screen.approval)
	s.newScreen(w, ctx, sess, p.screen.approval, tEditSaved.In(s.lang))
}

// dropApproval drops every session's screens and previews of approval id: they show what
// it no longer holds.
func (s *Server) dropApproval(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.views {
		v.screens = slices.DeleteFunc(v.screens, func(b *bound) bool { return b.approval == id })
		v.previews = slices.DeleteFunc(v.previews, func(p *editPreview) bool { return p.screen.approval == id })
	}
	if s.editPending != nil && s.editPending.preview.screen.approval == id {
		s.editPending = nil
	}
}

// newScreen makes approval id's screen again for the session and answers it, with msg.
func (s *Server) newScreen(w http.ResponseWriter, ctx context.Context, sess *session, id, msg string) {
	sc, err := s.opt.Approvals.Prepare(ctx, id)
	if err != nil {
		s.refuseScreen(w, ctx, id, err)
		return
	}
	resp, ok := s.bind(sess, sc, ctx)
	if !ok {
		fail(w, http.StatusServiceUnavailable, tStopped.In(s.lang))
		return
	}
	resp.Message = msg
	writeJSON(w, http.StatusOK, resp)
}

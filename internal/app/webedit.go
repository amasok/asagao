package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/tag"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/webauthn"
)

// A person changes an approval in asagao web (Issue #294 段 5, openspec/changes/
// archive/2026-12-18-approval-edit-batch design-web-edit.md): the browser sends a draft (WebDraft: fields
// changed, entries taken out, entries added, gids and texts only), the server previews it
// (PreviewWebEdit: made and put back, nothing kept), then the passkey signs the SHA-256 of
// an EditChallengeInput naming the approval, the fingerprint shown, the draft's digest
// and the session; NewWebEditProof binds the checked assertion to it, once; EditVerified
// makes the draft in one transaction only with that proof. An approval's challenge and an
// edit's are told apart by their first value, and their proofs are of other types: one
// never stands for the other.

const (
	// editChallengeVersion is the first value of an EditChallengeInput's JSON.
	editChallengeVersion = "asagao-web-edit/v1"
	// draftVersion is the first value of a WebDraft's digest's JSON.
	draftVersion = "asagao-web-edit-draft/v1"
	// MaxWebChanges is how many fields a draft changes at most.
	MaxWebChanges = 500
	// MaxWebOptions is how many values WebEditOptions gives at most.
	MaxWebOptions = 50
	// MaxWebOptionQuery is how many characters a search of WebEditOptions has at most.
	MaxWebOptionQuery = 200
)

var (
	tWebDraft    = i18n.New("書き換えの形が違います", "the change is not of its form")
	tWebDraftBig = i18n.New("書き換えが多すぎます (欄は %d まで、行は %d まで)", "too many changes (up to %d fields and %d entries)")
)

// errWebDraft: a draft that is not well formed.
var errWebDraft = i18n.Errorf(tWebDraft)

// WebChange is one field of an entry a person changes in asagao web: Value as written
// (a gid, a date, a text); Plus, a field the entry lacks (added); Drop, the field not
// sent any more.
type WebChange struct {
	Seq   int    `json:"seq"`
	Field string `json:"field"`
	Value string `json:"value"`
	Plus  bool   `json:"plus,omitempty"`
	Drop  bool   `json:"drop,omitempty"`
}

// WebDraft is a person's change of an approval in asagao web: Changes of its entries'
// fields, entries Exclude taken out, Rows added; Range is what goes with Exclude, as the
// preview told the person (the server's, never the browser's).
type WebDraft struct {
	Changes []WebChange
	Exclude []int
	Rows    []RowInput
	Range   []int
}

// Normal is d with its changes in the order of their entries and fields, and the numbers
// taken out once each, in order.
func (d WebDraft) Normal() WebDraft {
	out := WebDraft{Changes: slices.Clone(d.Changes), Exclude: slices.Clone(d.Exclude), Rows: slices.Clone(d.Rows),
		Range: slices.Clone(d.Range)}
	slices.SortStableFunc(out.Changes, func(a, b WebChange) int {
		if a.Seq != b.Seq {
			return a.Seq - b.Seq
		}
		return strings.Compare(a.Field, b.Field)
	})
	slices.Sort(out.Exclude)
	out.Exclude = slices.Compact(out.Exclude)
	slices.Sort(out.Range)
	out.Range = slices.Compact(out.Range)
	return out
}

// Digest is the SHA-256 (hex) of d's normal form as JSON: what an edit's challenge names.
func (d WebDraft) Digest() string {
	n := d.Normal()
	type row struct {
		Kind   string            `json:"kind"`
		Target string            `json:"target"`
		Doc    map[string]string `json:"doc"`
	}
	rows := make([]row, 0, len(n.Rows))
	for _, r := range n.Rows {
		rows = append(rows, row{Kind: string(r.Kind), Target: r.Target, Doc: r.Doc})
	}
	b, err := json.Marshal([]any{draftVersion, n.Changes, n.Exclude, rows, n.Range})
	if err != nil { // cannot be: strings, numbers and bools only
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// check reports whether d is of its form and size.
func (d WebDraft) check() error {
	if len(d.Changes) > MaxWebChanges || len(d.Rows) > approval.MaxEntries || len(d.Exclude) > approval.MaxEntries ||
		len(d.Range) > approval.MaxEntries {
		return i18n.Errorf(tWebDraftBig, MaxWebChanges, approval.MaxEntries)
	}
	if len(d.Changes) == 0 && len(d.Rows) == 0 && len(d.Exclude) == 0 {
		return errWebDraft
	}
	for _, c := range d.Changes {
		if c.Seq <= 0 || c.Field == "" || c.Plus && c.Drop {
			return errWebDraft
		}
	}
	for _, s := range d.Exclude {
		if s <= 0 {
			return errWebDraft
		}
	}
	return nil
}

// webEditStore is the store's part of changing an approval, for asagao web's person of
// ctx only (ErrWebOnly else).
func (a *Approvals) webEditStore(ctx context.Context) (ApprovalEditStore, error) {
	if _, err := webHuman(ctx); err != nil {
		return nil, err
	}
	es, ok := a.Store.(ApprovalEditStore)
	if a.Store == nil || !ok {
		return nil, approval.ErrNotEditor
	}
	return es, nil
}

// webBatch is the store's batch of draft d of approval shown.ID: each change read as its
// type takes it (as the TUI's are, EntryEdit and AddRows), against the entries it holds
// now.
func (a *Approvals) webBatch(ctx context.Context, es ApprovalEditStore, shown Shown, d WebDraft) (readmodel.EditBatch, error) {
	b := readmodel.EditBatch{ID: shown.ID, Fingerprint: shown.Fingerprint, Before: shown.Before, At: a.now()}
	if err := d.check(); err != nil {
		return b, err
	}
	d = d.Normal()
	rec, err := a.Store.GetApprovalRecord(ctx, shown.ID)
	if err != nil {
		return b, err
	}
	bySeq := map[int]*EntryChange{}
	var seqs []int
	for _, c := range d.Changes {
		ch := bySeq[c.Seq]
		if ch == nil {
			ch = &EntryChange{Seq: c.Seq, After: EditDoc{}}
			bySeq[c.Seq] = ch
			seqs = append(seqs, c.Seq)
		}
		if c.Drop {
			ch.Remove = append(ch.Remove, c.Field)
			continue
		}
		if _, twice := ch.After[c.Field]; twice {
			return b, errWebDraft
		}
		ch.After[c.Field] = c.Value
	}
	for _, seq := range seqs {
		i := slices.IndexFunc(rec.Ops, func(op outbox.Op) bool { return op.ApprovalSeq == seq })
		if i < 0 {
			return b, &approval.NoEntryError{Seq: seq}
		}
		req, err := a.entryRequest(ctx, es, rec.Ops[i], rec.Edits, *bySeq[seq])
		if err != nil {
			return b, err
		}
		if req != nil {
			b.Edits = append(b.Edits, *req)
		}
	}
	if b.Rows, err = a.rowRequests(ctx, es, d.Rows); err != nil {
		return b, err
	}
	b.Exclude, b.Range = d.Exclude, d.Range
	return b, nil
}

// PreviewWebEdit makes draft d of approval shown.ID as EditVerified would, and puts it all
// back (design-web-edit.md 2 章の 3): what it would change (the entries before and after),
// what taking out d.Exclude takes with them, or Changed when the approval no longer holds
// what was shown. Only asagao web's person (ErrWebOnly else); no passkey: nothing is kept.
func (a *Approvals) PreviewWebEdit(ctx context.Context, shown Shown, d WebDraft) (readmodel.EditBatchResult, error) {
	es, err := a.webEditStore(ctx)
	if err != nil {
		return readmodel.EditBatchResult{}, err
	}
	b, err := a.webBatch(ctx, es, shown, d)
	if err != nil {
		return readmodel.EditBatchResult{}, err
	}
	b.DryRun = true
	return es.ApplyApprovalEdits(ctx, b)
}

// WebOptionsQuery asks asagao web's values a person may choose for doc field Field of
// entry Seq of approval ID (or of an entry of kind RowKind added to it): Project,
// CustomType and FieldGID narrow them (the sections of a project, …), Text searches the
// names.
type WebOptionsQuery struct {
	ID         string
	Seq        int
	Field      string
	RowKind    string
	Project    string
	CustomType string
	FieldGID   string
	Text       string
}

// WebEditOptions are the values a person may choose in asagao web (design-web-edit.md 2
// 章の 2): those of the approval's workspace only (its scope), at most MaxWebOptions, whose
// name or gid holds q.Text. A GitHub field's are its entry's own. Only asagao web's person
// (ErrWebOnly else).
func (a *Approvals) WebEditOptions(ctx context.Context, q WebOptionsQuery) ([]readmodel.EditOption, error) {
	es, err := a.webEditStore(ctx)
	if err != nil {
		return nil, err
	}
	if len([]rune(q.Text)) > MaxWebOptionQuery {
		return nil, errWebDraft
	}
	rec, err := a.Store.GetApprovalRecord(ctx, q.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(rec.Ops, func(op outbox.Op) bool { return op.ApprovalSeq == q.Seq })
	if i < 0 {
		return nil, &approval.NoEntryError{Seq: q.Seq}
	}
	op := rec.Ops[i]
	kind := op.Kind
	if q.RowKind != "" {
		if !slices.Contains(approval.RowKinds, outbox.Kind(q.RowKind)) || !approval.TargetIsTask(op.Kind) {
			return nil, &approval.RowKindError{Kind: q.RowKind}
		}
		kind = outbox.Kind(q.RowKind)
	}
	typ := string(approval.TypeOf(kind, q.Field))
	if q.Field == "field" || q.Field == "custom_field" { // a field to set, or to add to a create
		typ = "custom_field"
	}
	var opts []readmodel.EditOption
	fixed := func(vals []string) {
		for _, v := range vals {
			opts = append(opts, readmodel.EditOption{GID: v, Name: v})
		}
	}
	payload := func(k string) string { s, _ := op.Payload[k].(string); return s }
	switch approval.FieldType(typ) {
	case approval.TypeColor:
		if kind == outbox.KindUpdateTag {
			fixed(append(slices.Clone(tag.Colors), "none"))
		} else {
			fixed(project.Colors)
		}
	case approval.TypeStatusType:
		fixed(project.StatusTypes)
	case approval.TypeSubtype:
		fixed(task.Subtypes)
	case approval.TypeApproval:
		fixed(task.ApprovalStatuses)
	default:
		eq := readmodel.EditOptionsQuery{ID: q.ID, Target: op.TaskGID, Type: typ, Project: q.Project,
			CustomType: q.CustomType, FieldGID: q.FieldGID, Workspace: rec.Scope}
		switch {
		case approval.FieldType(typ) == approval.TypeGitHubValue: // the entry's own, never the browser's
			eq.Project, eq.FieldGID, eq.Workspace = payload("project"), payload("field"), ""
		case strings.HasPrefix(q.Field, approval.CustomFieldPrefix):
			eq.FieldGID = strings.TrimPrefix(q.Field, approval.CustomFieldPrefix)
		case q.Field == "value" && q.RowKind == "" && eq.FieldGID == "":
			eq.FieldGID = payload("field")
		}
		if eq.Project == "" && approval.FieldType(typ) != approval.TypeGitHubValue {
			eq.Project = payload("project")
		}
		if eq.CustomType == "" {
			eq.CustomType = payload("custom_type")
		}
		if opts, err = es.ApprovalEditOptions(ctx, eq); err != nil {
			return nil, err
		}
		if approval.FieldType(typ) == approval.TypeRepo { // (only the repositories a send may go to)
			watched := a.GitHub.Repos()
			opts = slices.DeleteFunc(opts, func(o readmodel.EditOption) bool { return !slices.Contains(watched, o.GID) })
		}
	}
	text := strings.ToLower(strings.TrimSpace(q.Text))
	out := []readmodel.EditOption{}
	for _, o := range opts {
		if text != "" && !strings.Contains(strings.ToLower(o.Name), text) && o.GID != text {
			continue
		}
		out = append(out, o)
		if len(out) == MaxWebOptions {
			break
		}
	}
	return out, nil
}

// EditChallengeInput is what the passkey's challenge of a change of an approval is the
// SHA-256 of (design-web-edit.md 1 章): the JSON array ["asagao-web-edit/v1", <32 random
// bytes, base64url>, <origin>, <session>, <approval ID>, <fingerprint>, <draft's
// digest>]. Only NewEditChallenge makes one.
type EditChallengeInput struct {
	nonce, origin, session, id, fingerprint, draft string
	created                                        time.Time
}

// NewEditChallenge is the challenge's input of draft d of approval shown.ID, for session
// (a value of the server's session, not its secret) at origin, with a new random value.
func (a *Approvals) NewEditChallenge(origin, session string, shown Shown, d WebDraft) (EditChallengeInput, error) {
	var b [32]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return EditChallengeInput{}, err
	}
	if err := d.check(); err != nil {
		return EditChallengeInput{}, err
	}
	in := EditChallengeInput{nonce: base64.RawURLEncoding.EncodeToString(b[:]), origin: origin, session: session,
		id: shown.ID, fingerprint: shown.Fingerprint, draft: d.Digest(), created: a.now()}
	if err := in.check(); err != nil {
		return EditChallengeInput{}, err
	}
	return in, nil
}

func (in EditChallengeInput) check() error {
	if in.nonce == "" || in.origin == "" || in.session == "" || !approval.ValidID(in.id) || strings.Contains(in.id, "#") ||
		!fingerprintRE.MatchString(in.fingerprint) || !fingerprintRE.MatchString(in.draft) {
		return errChallengeInput
	}
	return nil
}

// JSON is in as the JSON array the challenge is the SHA-256 of.
func (in EditChallengeInput) JSON() ([]byte, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	return json.Marshal([]any{editChallengeVersion, in.nonce, in.origin, in.session, in.id, in.fingerprint, in.draft})
}

// Challenge is the passkey's challenge for in: the SHA-256 of its JSON.
func (in EditChallengeInput) Challenge() ([]byte, error) {
	b, err := in.JSON()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// WebEditProof is a passkey's check of an EditChallengeInput (NewWebEditProof): it makes
// its draft once (EditVerified).
type WebEditProof struct {
	input  EditChallengeInput
	result webauthn.Result
	json   []byte

	mu   sync.Mutex
	used bool
}

// NewWebEditProof binds result, an assertion webauthn.VerifyAssertion checked, to input,
// the edit's challenge's input it was made for, as NewWebProof does an approval's: the
// challenge signed must be input's, within WebChallengeTTL, no proof made from it before,
// the passkey still registered, its sign count saved.
func (a *Approvals) NewWebEditProof(result webauthn.Result, input EditChallengeInput) (*WebEditProof, error) {
	b, err := input.JSON()
	if err != nil {
		return nil, err
	}
	if err := a.prove(result, b, input.created); err != nil {
		return nil, err
	}
	return &WebEditProof{input: input, result: result, json: b}, nil
}

// take reports whether p proves draft d of approval shown.ID, used up: a second take
// fails.
func (p *WebEditProof) take(shown Shown, d WebDraft) error {
	if p == nil || !p.result.OK() {
		return ErrWebProof
	}
	b, err := p.input.JSON()
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(b); !bytes.Equal(b, p.json) || !bytes.Equal(sum[:], p.result.Challenge()) {
		return ErrWebProof
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.used {
		return ErrWebProof
	}
	p.used = true
	if p.input.id != shown.ID || p.input.fingerprint != shown.Fingerprint || p.input.draft != d.Digest() {
		return ErrWebProof
	}
	return nil
}

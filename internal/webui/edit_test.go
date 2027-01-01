package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// A person changes an approval in asagao web with a passkey (Issue #294 段 5,
// design.md 7 章 13〜15).

// editPreview posts a preview of changes of screen sc in b.
func (e *webEnv) editPreview(b *browser, req previewRequest) (int, previewResponse, string) {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/edit/preview", req)
	var r previewResponse
	_ = json.Unmarshal(body, &r)
	return code, r, string(body)
}

func (e *webEnv) editBegin(b *browser, preview string) (int, editBeginResponse, string) {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/edit/begin", editBeginRequest{Preview: preview})
	var r editBeginResponse
	_ = json.Unmarshal(body, &r)
	return code, r, string(body)
}

// editSign is the passkey's answer to an edit's begin (flags: 0x05, user present and
// verified).
func (e *webEnv) editSign(r editBeginResponse, flags byte) finishRequest {
	p := e.pk.proofReq(e.srv.Origin(), r.Challenge, flags)
	return finishRequest{Begin: r.Begin, ID: p.CredentialID, ClientDataJSON: p.ClientDataJSON,
		AuthenticatorData: p.AuthenticatorData, Signature: p.Signature}
}

func (e *webEnv) editFinish(b *browser, req finishRequest) (int, screenResponse, string) {
	e.t.Helper()
	code, body, _ := b.do("POST", "/api/edit/finish", req)
	var r screenResponse
	_ = json.Unmarshal(body, &r)
	return code, r, string(body)
}

func dueChange(screen string) previewRequest {
	return previewRequest{Screen: screen, Changes: []app.WebChange{{Seq: 1, Field: "due_on", Value: "2026-12-26"}}}
}

// 13: the due date changed in the browser and saved with a passkey; edited by user:web
// with its history; the new screen approved with a passkey again sends it.
func TestWebEditThenApprove(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	if len(sc.Edit) != 1 || !sc.Edit[0].Editable || sc.Edit[0].Fields[0].Field != "due_on" || sc.Edit[0].Fields[0].Value != "2026-12-24" {
		t.Fatalf("edit spec = %+v", sc.Edit)
	}
	code, pv, body := e.editPreview(b, dueChange(sc.Screen))
	if code != 200 || pv.Preview == "" || !strings.Contains(strings.Join(pv.Lines, "\n"), "2026-12-24 → 2026-12-26") {
		t.Fatalf("preview = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.EditedBy != "" || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Fatalf("the preview kept something: %+v", rec)
	}
	code, bg, body := e.editBegin(b, pv.Preview)
	if code != 200 || bg.Begin == "" {
		t.Fatalf("begin = %d %s", code, body)
	}
	code, ns, body := e.editFinish(b, e.editSign(bg, 0x05))
	if code != 200 || ns.Screen == "" || ns.Screen == sc.Screen || ns.Message == "" {
		t.Fatalf("finish = %d %s", code, body)
	}
	rec := e.record(apvA)
	if rec.EditedBy != string(approval.ByWeb) || len(rec.Edits.History) != 1 || rec.Edits.History[0].By != string(approval.ByWeb) ||
		rec.Ops[0].Payload["due_on"] != "2026-12-26" || rec.State != approval.StateAwaiting {
		t.Fatalf("record = %+v", rec)
	}
	// the screen made before can no longer be approved
	if code, _, body := e.begin(b, sc.Screen); code != http.StatusBadRequest {
		t.Fatalf("begin with the old screen = %d %s", code, body)
	}
	code, abg, body := e.begin(b, ns.Screen)
	if code != 200 || abg.Begin == "" {
		t.Fatalf("approve begin = %d %s", code, body)
	}
	if code, body := e.finish(b, e.sign(abg, e.srv.Origin())); code != http.StatusAccepted {
		t.Fatalf("approve finish = %d %s", code, body)
	}
	if r := outcomeOf(e.results(b, abg.Begin), apvA); r.Outcome != "sent" {
		t.Fatalf("outcome = %+v", r)
	}
	e.fake.mu.Lock()
	due := e.fake.due
	e.fake.mu.Unlock()
	if due != "2026-12-26" {
		t.Errorf("Asana's due = %s", due)
	}
}

// 13: an edit's challenge does not approve, an approval's does not edit.
func TestWebEditChallengeIsNotApproval(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	_, pv, _ := e.editPreview(b, dueChange(sc.Screen))
	_, bg, _ := e.editBegin(b, pv.Preview)
	// the edit's answer sent to the approval's finish
	if code, body := e.finish(b, e.editSign(bg, 0x05)); code != http.StatusBadRequest {
		t.Fatalf("approve finish with an edit's begin = %d %s", code, body)
	}
	// the approval's answer sent to the edit's finish
	_, abg, _ := e.begin(b, sc.Screen)
	if code, _, body := e.editFinish(b, e.sign(abg, e.srv.Origin())); code != http.StatusBadRequest {
		t.Fatalf("edit finish with an approval's begin = %d %s", code, body)
	}
	// the approval's challenge signed, sent with the edit's begin id
	req := e.sign(abg, e.srv.Origin())
	req.Begin = bg.Begin
	if code, _, body := e.editFinish(b, req); code != http.StatusBadRequest {
		t.Fatalf("edit finish with an approval's signature = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.EditedBy != "" || rec.State != approval.StateAwaiting || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Fatalf("record = %+v", rec)
	}
}

// 14: a wrong CSRF token, Origin, a body over 256 KiB, an answer without UV, and a
// challenge used once change nothing.
func TestAttackWebEditGuards(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	req := dueChange(sc.Screen)
	if code, _, _ := b.do("POST", "/api/edit/preview", req, func(r *http.Request) { r.Header.Set(csrfHeader, "x") }); code != http.StatusForbidden {
		t.Errorf("CSRF = %d", code)
	}
	if code, _, _ := b.do("POST", "/api/edit/preview", req, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); code != http.StatusForbidden {
		t.Errorf("Origin = %d", code)
	}
	if code, _, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=1&field=assignee", nil,
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); code != http.StatusForbidden {
		t.Errorf("options cross-site = %d", code)
	}
	big := dueChange(sc.Screen)
	big.Changes[0].Value = strings.Repeat("x", MaxEditBody)
	if code, _, _ := b.do("POST", "/api/edit/preview", big); code != http.StatusRequestEntityTooLarge {
		t.Errorf("big = %d", code)
	}
	_, pv, _ := e.editPreview(b, req)
	_, bg, _ := e.editBegin(b, pv.Preview)
	if code, _, body := e.editFinish(b, e.editSign(bg, 0x01)); code != http.StatusBadRequest { // no UV
		t.Errorf("no UV = %d %s", code, body)
	}
	// the challenge was used: the right answer to it does nothing now
	if code, _, body := e.editFinish(b, e.editSign(bg, 0x05)); code != http.StatusBadRequest {
		t.Errorf("used = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.EditedBy != "" || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Fatalf("record = %+v", rec)
	}
}

// 14: the store refuses a change by asagao web's context without the mark of a checked
// passkey.
func TestAttackWebEditStoreNeedsMark(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	sc, err := e.apv.Prepare(tui, apvA)
	if err != nil {
		t.Fatal(err)
	}
	shown := app.ShownOf(sc)
	web := webCtx(context.Background())
	if _, err := e.st.EditApprovalEntry(web, readmodel.EditRequest{ID: apvA, Fingerprint: shown.Fingerprint, Before: shown.Before,
		Seq: 1, Set: map[string]any{"due_on": "2026-12-26"}}); !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("edit = %v", err)
	}
	if _, err := e.st.ApplyApprovalEdits(web, readmodel.EditBatch{ID: apvA, Fingerprint: shown.Fingerprint, Before: shown.Before,
		Edits: []readmodel.EditRequest{{Seq: 1, Set: map[string]any{"due_on": "2026-12-26"}}}}); !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("batch = %v", err)
	}
	if _, err := e.st.AddApprovalRows(web, readmodel.AddRowsRequest{ID: apvA, Fingerprint: shown.Fingerprint, Before: shown.Before,
		Rows: []readmodel.AddRow{{Kind: "add_follower", Target: "t1", Fields: map[string]any{"user": "me"}}}}); !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("rows = %v", err)
	}
	if _, err := e.st.ExcludeApprovalEntries(web, readmodel.ExcludeRequest{ID: apvA, Fingerprint: shown.Fingerprint, Before: shown.Before,
		Seqs: []int{1}, Range: []int{1}}); !errors.Is(err, approval.ErrNotEditor) {
		t.Errorf("exclude = %v", err)
	}
	// the mark lets the web's change through, but no other write of asagao web's
	marked := approval.WithWebVerified(web)
	if err := e.st.UpdateTaskLocal(marked, "t1", map[string]any{"name": "x"}, e.clock.Now()); !errors.Is(err, approval.ErrWebWrite) {
		t.Errorf("another write with the mark = %v", err)
	}
	if rec := e.record(apvA); rec.EditedBy != "" || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Fatalf("record = %+v", rec)
	}
}

// 15: the TUI changes the approval between the web's preview and its finish: the finish
// changes nothing ("its content changed").
func TestWebEditChangedMeanwhile(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	_, pv, _ := e.editPreview(b, dueChange(sc.Screen))
	_, bg, _ := e.editBegin(b, pv.Preview)
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	tsc, err := e.apv.Prepare(tui, apvA)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := e.apv.Edit(tui, app.ShownOf(tsc), 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-25"}); err != nil || changed {
		t.Fatalf("tui edit = %v %v", changed, err)
	}
	code, _, body := e.editFinish(b, e.editSign(bg, 0x05))
	if code != http.StatusConflict {
		t.Fatalf("finish = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.EditedBy != string(approval.ByTUI) || rec.Ops[0].Payload["due_on"] != "2026-12-25" {
		t.Fatalf("record = %+v", rec)
	}
}

// A field whose value holds invisible or control characters is shown in another form
// (⟨U+200F⟩): changing it in the browser would send that form, so it is marked and the
// preview refuses it; leaving it out (drop) is not refused.
func TestAttackWebEditHiddenCharsNotSent(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": "ログイン\u200fの不具合"}, e.clock.Now())
	})
	b := e.browser()
	sc := e.screen(b, apvA)
	if len(sc.Edit) != 1 || len(sc.Edit[0].Fields) != 1 || !sc.Edit[0].Fields[0].Hidden ||
		!strings.Contains(sc.Edit[0].Fields[0].Value, "⟨U+200F⟩") {
		t.Fatalf("edit spec = %+v", sc.Edit)
	}
	req := previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "name", Value: "ログイン⟨U+200F⟩の不具合 (直した)"}}}
	if code, _, body := e.editPreview(b, req); code != http.StatusBadRequest {
		t.Fatalf("preview of a hidden field = %d %s", code, body)
	}
	req.Changes[0].Plus = true // (said to be added: the same field all the same)
	if code, _, body := e.editPreview(b, req); code != http.StatusBadRequest {
		t.Fatalf("preview of a hidden field said added = %d %s", code, body)
	}
	if rec := e.record(apvA); rec.Ops[0].Payload["name"] != "ログイン\u200fの不具合" {
		t.Fatalf("name = %q", rec.Ops[0].Payload["name"])
	}
}

// The options are of the approval's workspace only, and need a screen of the session.
func TestWebEditOptions(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	e.exec(`INSERT INTO projects (gid, name, workspace_gid, archived) VALUES ('p1', 'ここ', 'w1', 0), ('p2', 'よそ', 'w2', 0)`)
	b := e.browser()
	sc := e.screen(b, apvA)
	code, body, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=1&field=project&kind=add_project", nil)
	if code != 200 || !strings.Contains(string(body), "p1") || strings.Contains(string(body), "p2") {
		t.Fatalf("projects = %d %s", code, body)
	}
	code, body, _ = b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=1&field=section&kind=add_project&project=p2", nil)
	if code != 200 || strings.Contains(string(body), `"gid"`) {
		t.Fatalf("sections of another workspace = %d %s", code, body)
	}
	if code, _, _ := b.do("GET", "/api/edit/options?screen=nope&seq=1&field=project&kind=add_project", nil); code != http.StatusBadRequest {
		t.Errorf("no screen = %d", code)
	}
	if code, _, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=1&field=project&q="+strings.Repeat("あ", 201), nil); code != http.StatusBadRequest {
		t.Errorf("long q = %d", code)
	}
}

// At most two previews, and two reads of the options, are made a second, each its own
// count (Issue #300): a preview holds the store's write lock while it makes the draft.
func TestWebEditRate(t *testing.T) {
	e := newWebEnv(t)
	e.queueTwo()
	e.start()
	b := e.browser()
	sc := e.screen(b, apvA)
	opts := "/api/edit/options?screen=" + sc.Screen + "&seq=1&field=project&kind=add_project"
	for i := range 3 {
		want := 200
		if i == 2 {
			want = http.StatusTooManyRequests
		}
		if code, _, body := e.editPreview(b, dueChange(sc.Screen)); code != want {
			t.Errorf("preview %d = %d %s", i, code, body)
		}
		if code, body, _ := b.do("GET", opts, nil); code != want {
			t.Errorf("options %d = %d %s", i, code, body)
		}
	}
	e.clock.add(time.Second)
	if code, _, body := e.editPreview(b, dueChange(sc.Screen)); code != 200 {
		t.Errorf("preview a second later = %d %s", code, body)
	}
	if code, body, _ := b.do("GET", opts, nil); code != 200 {
		t.Errorf("options a second later = %d %s", code, body)
	}
}

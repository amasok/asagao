package webui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/domain/approval"
)

// Attack tests of stage 5 (Issue #294, design.md 7 章の 13〜15, design-web-edit.md).

func (e *webEnv) assertDueKept(t *testing.T) {
	t.Helper()
	if rec := e.record(apvA); rec.EditedBy != "" || len(rec.Edits.History) != 0 || rec.Ops[0].Payload["due_on"] != "2026-12-24" {
		t.Fatalf("the approval changed: %+v", rec)
	}
}

// prepared is a screen of apvA, its preview and its begin.
func (e *webEnv) prepared(b *browser) (screenResponse, previewResponse, editBeginResponse) {
	e.t.Helper()
	sc := e.screen(b, apvA)
	code, pv, body := e.editPreview(b, dueChange(sc.Screen))
	if code != 200 {
		e.t.Fatalf("preview = %d %s", code, body)
	}
	code, bg, body := e.editBegin(b, pv.Preview)
	if code != 200 {
		e.t.Fatalf("begin = %d %s", code, body)
	}
	return sc, pv, bg
}

// 3: an edit's challenge answered after its 2 minutes changes nothing; just inside does.
func TestAttackWebEditFinishAfterTTL(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	_, _, bg := e.prepared(b)
	req := e.editSign(bg, 0x05)
	e.clock.add(ChallengeTTL + time.Second)
	if code, _, body := e.editFinish(b, req); code != http.StatusBadRequest {
		t.Fatalf("late finish = %d %s", code, body)
	}
	e.assertDueKept(t)
}

func TestAttackWebEditFinishJustInTime(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	_, _, bg := e.prepared(b)
	req := e.editSign(bg, 0x05)
	e.clock.add(ChallengeTTL - time.Second)
	if code, _, body := e.editFinish(b, req); code != 200 {
		t.Fatalf("finish = %d %s", code, body)
	}
}

// 3: a preview older than PreviewTTL cannot begin.
func TestAttackWebEditBeginOldPreview(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	_, pv, _ := e.editPreview(b, dueChange(sc.Screen))
	e.clock.add(PreviewTTL + time.Second)
	if code, _, body := e.editBegin(b, pv.Preview); code != http.StatusBadRequest {
		t.Fatalf("begin = %d %s", code, body)
	}
}

// 3: another session cannot finish with the begin id (and the answer) of this one, and
// that does not use the challenge up for its owner.
func TestAttackWebEditOtherSessionsBegin(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b1, b2 := e.browser(), e.browser()
	_, _, bg := e.prepared(b1)
	req := e.editSign(bg, 0x05)
	if code, _, body := e.editFinish(b2, req); code != http.StatusBadRequest {
		t.Fatalf("other session = %d %s", code, body)
	}
	e.assertDueKept(t)
	if code, _, body := e.editFinish(b1, req); code != 200 {
		t.Fatalf("the owner = %d %s", code, body)
	}
}

// 3: a begin id that is empty, wrong, or of an earlier challenge (replaced by a new begin
// of the same session) is refused; the earlier answer is not good for the new begin.
func TestAttackWebEditBeginReplaced(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc, pv, bg1 := e.prepared(b)
	_ = sc
	_, bg2, _ := e.editBegin(b, pv.Preview)
	if bg2.Begin == bg1.Begin || bg2.Challenge == bg1.Challenge {
		t.Fatal("a begin repeats")
	}
	old := e.editSign(bg1, 0x05)
	if code, _, body := e.editFinish(b, old); code != http.StatusBadRequest {
		t.Fatalf("earlier begin = %d %s", code, body)
	}
	// the earlier answer under the new id: another challenge's signature
	mixed := e.editSign(bg1, 0x05)
	mixed.Begin = bg2.Begin
	if code, _, body := e.editFinish(b, mixed); code != http.StatusBadRequest {
		t.Fatalf("mixed = %d %s", code, body)
	}
	e.assertDueKept(t)
	empty := e.editSign(bg2, 0x05)
	empty.Begin = ""
	if code, _, _ := e.editFinish(b, empty); code != http.StatusBadRequest {
		t.Errorf("empty begin = %d", code)
	}
}

// 3: an answer that is used again (after a good finish) changes nothing more; the answer
// to another draft's challenge does not make this draft.
func TestAttackWebEditSignatureReuse(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc, pv, bg := e.prepared(b)
	req := e.editSign(bg, 0x05)
	if code, _, body := e.editFinish(b, req); code != 200 {
		t.Fatalf("finish = %d %s", code, body)
	}
	hist := len(e.record(apvA).Edits.History)
	if code, _, _ := e.editFinish(b, req); code != http.StatusBadRequest {
		t.Errorf("again = %d", code)
	}
	// the old screen and preview are gone: neither begins again
	if code, _, _ := e.editBegin(b, pv.Preview); code != http.StatusBadRequest {
		t.Errorf("begin of a dropped preview = %d", code)
	}
	_ = sc
	if got := len(e.record(apvA).Edits.History); got != hist {
		t.Errorf("history %d -> %d", hist, got)
	}
}

// 3: no UV, no user presence, a wrong origin, a wrong challenge: none changes anything.
func TestAttackWebEditBadAnswers(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	for _, flags := range []byte{0x00, 0x01, 0x04} {
		_, _, bg := e.prepared(b)
		if code, _, body := e.editFinish(b, e.editSign(bg, flags)); code != http.StatusBadRequest {
			t.Errorf("flags %#x = %d %s", flags, code, body)
		}
	}
	_, _, bg := e.prepared(b)
	p := e.pk.proofReq("http://evil.example", bg.Challenge, 0x05)
	req := finishRequest{Begin: bg.Begin, ID: p.CredentialID, ClientDataJSON: p.ClientDataJSON, AuthenticatorData: p.AuthenticatorData, Signature: p.Signature}
	if code, _, body := e.editFinish(b, req); code != http.StatusBadRequest {
		t.Errorf("origin = %d %s", code, body)
	}
	e.assertDueKept(t)
}

// 4: a user's row stacked on the same field between the preview and the finish: the
// finish keeps the user's row and changes nothing of the approval.
func TestAttackWebEditStackedAfterPreview(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	_, _, bg := e.prepared(b)
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	if err := e.st.UpdateTaskLocal(tui, "t1", map[string]any{"due_on": "2026-12-30"}, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	code, _, body := e.editFinish(b, e.editSign(bg, 0x05))
	if code == 200 {
		t.Fatalf("finish = %d %s", code, body)
	}
	e.assertDueKept(t)
	tk, err := e.st.GetTask(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if due := tk.DueOn; due != "2026-12-30" {
		t.Errorf("the user's due date = %q", due)
	}
}

// 4: once saved, another session's old screen of the approval cannot begin an approval,
// and its previews and begin are dropped.
func TestAttackWebEditDropsOtherSessionsScreens(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b1, b2 := e.browser(), e.browser()
	old2 := e.screen(b2, apvA)
	_, pv2, _ := e.editPreview(b2, dueChange(old2.Screen))
	_, _, bg := e.prepared(b1)
	if code, _, body := e.editFinish(b1, e.editSign(bg, 0x05)); code != 200 {
		t.Fatalf("finish = %d %s", code, body)
	}
	if code, _, body := e.begin(b2, old2.Screen); code != http.StatusBadRequest {
		t.Errorf("approve begin with an old screen = %d %s", code, body)
	}
	if code, _, body := e.editBegin(b2, pv2.Preview); code != http.StatusBadRequest {
		t.Errorf("edit begin of an old preview = %d %s", code, body)
	}
	if code, _, _ := b2.do("GET", "/api/edit/options?screen="+old2.Screen+"&seq=1&field=project&kind=add_project", nil); code != http.StatusBadRequest {
		t.Errorf("options of an old screen = %d", code)
	}
	if got := e.record(apvA).Ops[0].Payload["due_on"]; got != "2026-12-26" {
		t.Errorf("due = %v", got)
	}
}

// 5: the options hold nothing of another workspace (w2), for every kind of value.
func TestAttackWebEditOptionsOtherWorkspace(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	for _, q := range []string{
		`INSERT INTO projects (gid, name, workspace_gid, archived) VALUES ('p1', 'ここ', 'w1', 0), ('p2', 'よそ', 'w2', 0)`,
		`INSERT INTO sections (gid, project_gid, name, position) VALUES ('s1', 'p1', 'ここの節', 0), ('s2', 'p2', 'よその節', 0)`,
		`INSERT INTO tags (gid, name, workspace_gid) VALUES ('g1', 'ここのタグ', 'w1'), ('g2', 'よそのタグ', 'w2')`,
		`INSERT INTO users (gid, name) VALUES ('u1', 'ここの人'), ('u2', 'よその人')`,
		`INSERT INTO project_members (project_gid, user_gid) VALUES ('p1', 'u1'), ('p2', 'u2')`,
		`INSERT INTO custom_types (gid, name) VALUES ('ct1', 'ここの型'), ('ct2', 'よその型')`,
		`INSERT INTO project_custom_types (project_gid, custom_type_gid) VALUES ('p1', 'ct1'), ('p2', 'ct2')`,
		`INSERT INTO custom_type_status_options (gid, custom_type_gid, name) VALUES ('cs1', 'ct1', 'ここ状態'), ('cs2', 'ct2', 'よそ状態')`,
	} {
		e.exec(q)
	}
	b := e.browser()
	sc := e.screen(b, apvA)
	foreign := []string{"よそ", "p2", "s2", "g2", "u2", "ct2", "cs2"}
	for _, u := range []string{
		"seq=1&field=project&kind=add_project",
		"seq=1&field=section&kind=add_project&project=p2",
		"seq=1&field=section&kind=move_task&project=p2",
		"seq=1&field=tag&kind=add_tag",
		"seq=1&field=user&kind=add_follower",
		"seq=1&field=assignee",
		"seq=1&field=custom_type&custom_type=ct2",
		"seq=1&field=custom_type&project=p2",
		"seq=1&field=custom_status&custom_type=ct2",
		"seq=1&field=dependency&kind=add_dependency",
		"seq=1&field=parent&kind=set_parent",
	} {
		e.clock.add(time.Second) // two reads a second (#300)
		code, body, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&"+u, nil)
		if code != 200 && code != http.StatusBadRequest {
			t.Errorf("%s = %d", u, code)
			continue
		}
		for _, f := range foreign {
			if strings.Contains(string(body), f) {
				t.Errorf("%s: shows %q of another workspace: %s", u, f, body)
			}
		}
	}
}

// 5: the options' query is bounded: q at 200 characters is taken and at 201 is not;
// repeated, missing, bad or oversized parameters are refused; a long other parameter too.
func TestAttackWebEditOptionsQuery(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	e.exec(`INSERT INTO projects (gid, name, workspace_gid, archived) VALUES ('p1', 'ここ', 'w1', 0)`)
	b := e.browser()
	sc := e.screen(b, apvA)
	base := "/api/edit/options?screen=" + sc.Screen + "&seq=1&field=project&kind=add_project"
	get := func(extra string) int {
		code, _, _ := b.do("GET", base+extra, nil)
		return code
	}
	if c := get("&q=" + strings.Repeat("a", 200)); c != 200 {
		t.Errorf("q of 200 = %d", c)
	}
	if c := get("&q=" + strings.Repeat("%E3%81%82", 200)); c != 200 {
		t.Errorf("q of 200 runes = %d", c)
	}
	for name, extra := range map[string]string{
		"q of 201":           "&q=" + strings.Repeat("a", 201),
		"q twice":            "&q=a&q=b",
		"seq twice":          "&seq=2",
		"field twice":        "&field=tag",
		"screen twice":       "&screen=" + sc.Screen,
		"bad utf8":           "&q=%ff%fe",
		"long project":       "&project=" + strings.Repeat("p", 201),
		"long custom_type":   "&custom_type=" + strings.Repeat("p", 201),
		"long field_gid":     "&field_gid=" + strings.Repeat("p", 201),
		"long kind":          "&kind=" + strings.Repeat("p", 201),
		"unknown kind twice": "&kind=add_tag",
	} {
		if c := get(extra); c != http.StatusBadRequest {
			t.Errorf("%s = %d", name, c)
		}
	}
	for name, u := range map[string]string{
		"seq 0":        "/api/edit/options?screen=" + sc.Screen + "&seq=0&field=project",
		"seq negative": "/api/edit/options?screen=" + sc.Screen + "&seq=-1&field=project",
		"seq text":     "/api/edit/options?screen=" + sc.Screen + "&seq=x&field=project",
		"seq huge":     "/api/edit/options?screen=" + sc.Screen + "&seq=99999999999999999999&field=project",
		"no field":     "/api/edit/options?screen=" + sc.Screen + "&seq=1",
		"no screen":    "/api/edit/options?seq=1&field=project",
		"seq of none":  "/api/edit/options?screen=" + sc.Screen + "&seq=77&field=project",
		"bad kind":     "/api/edit/options?screen=" + sc.Screen + "&seq=1&field=project&kind=delete_task",
	} {
		e.clock.add(time.Second) // two reads a second (#300)
		if code, _, _ := b.do("GET", u, nil); code != http.StatusBadRequest {
			t.Errorf("%s = %d", name, code)
		}
	}
}

// 5: no more than 50 options come back.
func TestAttackWebEditOptionsAtMostFifty(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	for i := 0; i < 70; i++ {
		e.exec(`INSERT INTO projects (gid, name, workspace_gid, archived) VALUES (?, ?, 'w1', 0)`, fmt.Sprintf("pp%02d", i), fmt.Sprintf("案件 %02d", i))
	}
	b := e.browser()
	sc := e.screen(b, apvA)
	code, body, _ := b.do("GET", "/api/edit/options?screen="+sc.Screen+"&seq=1&field=project&kind=add_project", nil)
	var r optionsResponse
	if err := json.Unmarshal(body, &r); err != nil || code != 200 || len(r.Options) != app.MaxWebOptions {
		t.Fatalf("options = %d %d %v", code, len(r.Options), err)
	}
}

// 6: a body just over 256 KiB is a 413 (also without a length) and changes nothing; one
// just under is read (and refused for what it holds, not for its size).
func TestAttackWebEditBodyLimit(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	pad := func(n int) previewRequest {
		r := dueChange(sc.Screen)
		r.Changes[0].Value = strings.Repeat("x", n)
		return r
	}
	for _, path := range []string{"/api/edit/preview", "/api/edit/begin", "/api/edit/finish"} {
		big := strings.Repeat("a", MaxEditBody+1)
		code, _, _ := b.do("POST", path, map[string]string{"preview": big, "begin": big})
		if code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s big = %d", path, code)
		}
		// unknown length
		code, _, _ = b.do("POST", path, map[string]string{"preview": big}, func(r *http.Request) { r.ContentLength = -1 })
		if code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s big, no length = %d", path, code)
		}
	}
	if code, _, _ := b.do("POST", "/api/edit/preview", pad(MaxEditBody+10), func(r *http.Request) { r.ContentLength = -1 }); code != http.StatusRequestEntityTooLarge {
		t.Errorf("no length = %d", code)
	}
	if code, _, _ := b.do("POST", "/api/edit/preview", pad(MaxEditBody-1000)); code == http.StatusRequestEntityTooLarge {
		t.Errorf("just under = %d", code)
	}
	e.assertDueKept(t)
}

// 6: the changes of a draft are at most 500 (501 refused, nothing kept); a trailing
// value, an unknown field and a wrong type of body are refused.
func TestAttackWebEditChangesLimitAndForm(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueTwo()
	b := e.browser()
	sc := e.screen(b, apvA)
	many := func(n int) previewRequest {
		r := previewRequest{Screen: sc.Screen}
		for i := 0; i < n; i++ {
			r.Changes = append(r.Changes, app.WebChange{Seq: 1, Field: fmt.Sprintf("f%d", i), Value: "x"})
		}
		return r
	}
	if code, body, _ := b.do("POST", "/api/edit/preview", many(app.MaxWebChanges+1)); code != http.StatusBadRequest ||
		!strings.Contains(string(body), "500") {
		t.Errorf("501 changes = %d %s", code, body)
	}
	// 500 is within the limit (refused for its fields, not for the count)
	if _, body, _ := b.do("POST", "/api/edit/preview", many(app.MaxWebChanges)); strings.Contains(string(body), "too many") ||
		strings.Contains(string(body), "多すぎ") {
		t.Errorf("500 changes refused for the count: %s", body)
	}
	for name, raw := range map[string]string{
		"trailing":      `{"screen":"` + sc.Screen + `","changes":[{"seq":1,"field":"due_on","value":"2026-12-26"}]} {}`,
		"unknown field": `{"screen":"` + sc.Screen + `","zzz":1,"changes":[{"seq":1,"field":"due_on","value":"2026-12-26"}]}`,
		"seq as string": `{"screen":"` + sc.Screen + `","changes":[{"seq":"1","field":"due_on","value":"2026-12-26"}]}`,
		"null body":     `null`,
		"list body":     `[]`,
		"empty":         ``,
		"empty draft":   `{"screen":"` + sc.Screen + `"}`,
		"seq 0":         `{"screen":"` + sc.Screen + `","changes":[{"seq":0,"field":"due_on","value":"x"}]}`,
		"plus and drop": `{"screen":"` + sc.Screen + `","changes":[{"seq":1,"field":"due_on","plus":true,"drop":true}]}`,
		"twice":         `{"screen":"` + sc.Screen + `","changes":[{"seq":1,"field":"due_on","value":"2026-12-26"},{"seq":1,"field":"due_on","value":"2026-12-27"}]}`,
		"exclude 0":     `{"screen":"` + sc.Screen + `","exclude":[0]}`,
		"exclude all":   `{"screen":"` + sc.Screen + `","exclude":[1]}`,
	} {
		code, body, _ := b.do("POST", "/api/edit/preview", json.RawMessage(raw))
		if code == 200 {
			t.Errorf("%s = 200 %s", name, body)
		}
	}
	e.assertDueKept(t)
}

// hostile reports a rune a terminal or a reader's direction may be moved by.
func hostile(r rune) bool {
	switch {
	case r == '\n':
		return false
	case unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r), r == 0x2028, r == 0x2029:
		return true
	}
	return false
}

func walkStrings(v any, f func(string)) {
	switch x := v.(type) {
	case string:
		f(x)
	case []any:
		for _, e := range x {
			walkStrings(e, f)
		}
	case map[string]any:
		for k, e := range x {
			f(k)
			walkStrings(e, f)
		}
	}
}

// 7: an agent's hidden characters in the entries do not reach the edit spec or the
// preview's lines as they are (they are shown as their code).
func TestAttackWebEditShowsNoControl(t *testing.T) {
	const nasty = "ok‮evil\x1b]52;c;AAAA\x07 a​b‏c⁦d e"
	e := newWebEnv(t)
	e.queue(apvA, func(ctx context.Context) error {
		return e.st.UpdateTaskLocal(ctx, "t1", map[string]any{"name": nasty, "notes": "plain"}, e.clock.Now())
	})
	e.start()
	b := e.browser()
	code, body, _ := b.do("POST", "/api/screens", screenRequest{Approval: apvA})
	if code != 200 {
		t.Fatalf("screen = %d %s", code, body)
	}
	var sc screenResponse
	if err := json.Unmarshal(body, &sc); err != nil {
		t.Fatal(err)
	}
	var spec any
	j, _ := json.Marshal(sc.Edit)
	_ = json.Unmarshal(j, &spec)
	walkStrings(spec, func(s string) {
		for _, r := range s {
			if hostile(r) {
				t.Errorf("the edit spec holds %U in %q", r, s)
				return
			}
		}
	})
	if len(sc.Edit) != 1 || len(sc.Edit[0].Fields) == 0 {
		t.Fatalf("edit spec = %+v", sc.Edit)
	}
	// the hostile value itself is not changed in the browser (its visible form would be
	// sent): refused, and the refusal shows nothing hostile
	if code, _, raw := e.editPreview(b, previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "name", Value: "x"}}}); code != http.StatusBadRequest || strings.ContainsAny(raw, "\x1b‮") {
		t.Fatalf("preview of the hostile field = %d %s", code, raw)
	}
	// a preview of a change to a hostile value says it visibly too (of a plain field)
	req := previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "notes", Value: "new\x1b[2J‮x\x07y"}}}
	code, pv, raw := e.editPreview(b, req)
	if code != 200 {
		t.Fatalf("preview = %d %s", code, raw)
	}
	for _, l := range append(pv.Lines, pv.Note) {
		for _, r := range l {
			if hostile(r) {
				t.Errorf("a preview line holds %U: %q", r, l)
				break
			}
		}
	}
	// an error that echoes a value says it visibly
	bad := previewRequest{Screen: sc.Screen, Changes: []app.WebChange{{Seq: 1, Field: "zz\x1b[2J‮", Value: "x"}}}
	_, _, body2 := e.editPreview(b, bad)
	for _, r := range body2 {
		if r == 0x1b || r == 0x202e {
			t.Errorf("an error shows %U: %q", r, body2)
			break
		}
	}
	_ = approval.ByWeb
}

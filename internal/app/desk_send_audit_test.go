package app_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/settings"
	"github.com/amasok/asagao/internal/wire"
)

// auditedSend is e's store recording to a file, and the port the entry points get over
// e's fake Asana (wire.AuditedPort): the creation lines of a local project's send.
func auditedSend(e *sendEnv) (app.DeskProjectAPI, func() []map[string]any) {
	e.t.Helper()
	path := filepath.Join(e.t.TempDir(), "audit.log")
	e.st.SetAudit(audit.New("cli", func() (settings.AuditConfig, error) {
		return settings.AuditConfig{File: path}, nil
	}))
	// as the CLI's startAudit: who, and the call's approval decided (off, Issue #246)
	e.ctx = app.DecideApproval(audit.WithWho(e.ctx, audit.Who{By: "cli", Tool: "project send"}), false, "cli", "project send", "")
	p, err := wire.AuditedPort(e.syncer.API, e.st, config.Default(), "")
	e.must(err)
	return p, func() []map[string]any {
		e.t.Helper()
		f, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		e.must(err)
		defer f.Close()
		var out []map[string]any
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var m map[string]any
			e.must(json.Unmarshal(sc.Bytes(), &m))
			if m["tool"] == wire.ToolCreateProject {
				out = append(out, m)
			}
		}
		return out
	}
}

func lineNote(l map[string]any) string {
	n, _ := l["note"].(string)
	return l["result"].(string) + "/" + n
}

// A project creation recorded maybe_made gets a line once a look in Asana tells: made
// (found: sent, verified, its gid), or not made (looked for enough: failed, before it is
// created again) (Issue #202).
func TestDeskSendProjectMaybeMadeGetsItsResult(t *testing.T) {
	// made, then the answer lost: found at once
	e := newSendEnv(t)
	api, lines := auditedSend(e)
	p := e.project("切れる")
	e.task(desk.NewTask{ProjectGID: p, Name: "1つ"})
	e.fake.loseProject = true
	out, err := e.desk().SendProject(e.ctx, app.DeskSendProjectInput{GID: p}, api)
	e.must(err)
	ls := lines()
	if len(ls) != 2 || lineNote(ls[0]) != "failed/"+wire.NoteMaybeMade || lineNote(ls[1]) != "sent/"+wire.NoteMade {
		t.Fatalf("lines = %v", ls)
	}
	if tg, _ := ls[1]["target"].(map[string]any); tg["gid"] != out.ProjectGID || tg["name"] != "切れる" || ls[1]["verified"] != true {
		t.Fatalf("made line = %v (project %s)", ls[1], out.ProjectGID)
	}

	// not made at all: looked for twice without a line, then not_made before it is made again
	e2 := newSendEnv(t)
	api2, lines2 := auditedSend(e2)
	q := e2.project("作れない")
	e2.fake.failProject = true
	for i := 0; i < 2; i++ {
		if _, err := e2.desk().SendProject(e2.ctx, app.DeskSendProjectInput{GID: q}, api2); !errors.Is(err, app.ErrDeskProjectPending) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if ls := lines2(); len(ls) != 1 || lineNote(ls[0]) != "failed/"+wire.NoteMaybeMade {
		t.Fatalf("while not known: %v", ls)
	}
	e2.now = e2.now.Add(11 * time.Minute)
	e2.fake.failProject = false
	_, err = e2.desk().SendProject(e2.ctx, app.DeskSendProjectInput{GID: q}, api2)
	e2.must(err)
	ls = lines2()
	if len(ls) != 3 || lineNote(ls[1]) != "failed/"+wire.NoteNotMade || lineNote(ls[2]) != "sent/" {
		t.Fatalf("lines = %v", ls)
	}
	if r, _ := ls[1]["reason"].(map[string]any); r["code"] != audit.ReasonOther || r["message"] == "" {
		t.Fatalf("not_made line = %v", ls[1])
	}
}

package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/termsafe"
	"github.com/amasok/asagao/internal/wire"
)

const evilText = "\x1b]52;c;ZXZpbA==\x07\x1b[2J‮\x9b"

// The errors of the tools have no terminal control characters, even when they carry what
// the agent passed: a gid, a path (Issue #201).
func TestToolErrorsWithoutControlCharacters(t *testing.T) {
	st := seed(t)
	allowed := t.TempDir()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		cs := connect(t, &Server{App: wire.UseCases(st), Lang: lang, CacheDir: t.TempDir(), Upload: UploadPolicy{Allowed: []string{allowed}}})
		for _, c := range []struct {
			tool string
			args map[string]any
		}{
			{"copy_to_local", map[string]any{"gid": "desk:1" + evilText}},
			{"copy_to_local", map[string]any{"gid": "gh:o/r#1" + evilText}},
			{"upload_attachment", map[string]any{"task_gid": "t1", "path": filepath.Join(t.TempDir(), "a"+evilText+".pdf")}},
			{"upload_attachment", map[string]any{"task_gid": "t1", "path": filepath.Join(allowed, "no"+evilText+".pdf")}},
		} {
			res := call(t, cs, c.tool, c.args, nil)
			if !res.IsError {
				t.Fatalf("%s %v: not refused", c.tool, c.args)
			}
			if msg := toolError(res); msg == "" || !termsafe.Safe(msg) {
				t.Errorf("%v %s: error %q has control characters", lang, c.tool, msg)
			}
		}
	}
}

// The common refusal of local-only data before a tool runs (receive) has no terminal
// control characters either: it names the agent's gid.
func TestDeskRefusalWithoutControlCharacters(t *testing.T) {
	st := seed(t)
	cs := connect(t, deskServer(t, st))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, tool := range res.Tools {
		if deskTools[tool.Name] {
			continue
		}
		args := deskArgsFor(t, tool, "desk:1"+evilText)
		if len(args) == 0 {
			continue
		}
		r := call(t, cs, tool.Name, args, nil)
		if !r.IsError {
			continue
		}
		refused++
		if msg := toolError(r); !termsafe.Safe(msg) {
			t.Errorf("%s: error %q has control characters", tool.Name, msg)
		}
	}
	if refused == 0 {
		t.Fatal("no tool refused the desk: gid")
	}
}

// localize keeps the error underneath and leaves a clean one that is not a pair as it is.
func TestLocalizeCleansControlCharacters(t *testing.T) {
	base := errors.New("open /x" + evilText)
	err := localize(i18n.En, base)
	if !termsafe.Safe(err.Error()) || !strings.Contains(err.Error(), "open /x") {
		t.Errorf("localize = %q", err.Error())
	}
	if !errors.Is(err, base) {
		t.Error("the error underneath is lost")
	}
	clean := errors.New("plain")
	if got := localize(i18n.En, clean); got != clean {
		t.Errorf("a clean error was wrapped: %#v", got)
	}
	if localize(i18n.En, nil) != nil {
		t.Error("nil became an error")
	}
}

// cleanNote drops the control characters of a result's Note (a struct or a pointer to one)
// and leaves other results alone.
func TestCleanNote(t *testing.T) {
	type out struct {
		Note  string
		Other string
	}
	o := out{Note: "sync failed: " + evilText, Other: evilText}
	cleanNote(&o)
	if !termsafe.Safe(o.Note) || !strings.HasPrefix(o.Note, "sync failed: ") || o.Other != evilText {
		t.Errorf("struct = %+v", o)
	}
	p := &out{Note: evilText}
	cleanNote(&p)
	if !termsafe.Safe(p.Note) {
		t.Errorf("pointer = %+v", p)
	}
	var none *out
	cleanNote(&none)
	s := evilText
	cleanNote(&s) // not a struct: as it is
	if s != evilText {
		t.Errorf("string = %q", s)
	}
}

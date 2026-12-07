package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/i18n"
)

// Issue #189 (design.md 7・8 章): with a confirm token required, every write without one
// to an Asana task's custom fields or an Asana comment is refused, writing nothing; the
// writes with a token, the local-only ones and the use cases not guarded (the TUI's) go on.

func on() (bool, error)  { return true, nil }
func off() (bool, error) { return false, nil }
func broken() (bool, error) {
	return false, errors.New("config.toml: bad toml")
}

func TestRequiredRefusesEveryWriteWithoutToken(t *testing.T) {
	for _, req := range []struct {
		name string
		fn   func() (bool, error)
	}{{"on", on}, {"broken settings", broken}} {
		t.Run(req.name, func(t *testing.T) {
			e := confirmEnv(t)
			c, err := e.comments().Add(e.ctx, "t1", "前のコメント") // not guarded (the TUI's)
			e.must(err)
			story := c.GIDs[0]
			e.sql("DELETE FROM outbox")
			rel := e.relations().Guarded(req.fn)
			comments := e.comments().Guarded(req.fn)
			sets := e.fields("t1", map[string]any{"優先度": "低"}, nil, false)
			appends := e.fields("t1", nil, map[string]string{"メモ欄": "B"}, false)
			edit, err := rel.Resolve(e.ctx, "t1", app.RelationsInput{AddTags: []string{"新しいタグ"}})
			e.must(err)
			paths := map[string]func() error{
				"Apply":           func() error { return rel.Apply(e.ctx, "t1", app.RelationEdit{}, sets) },
				"Apply with tags": func() error { return rel.Apply(e.ctx, "t1", edit, sets) },
				"Apply append":    func() error { return rel.Apply(e.ctx, "t1", app.RelationEdit{}, appends) },
				"WriteFields":     func() error { return rel.WriteFields(e.ctx, "t1", appends, nil) },
				"FieldOptions.Set": func() error {
					_, err := rel.FieldOptions().Set(e.ctx, "t1", sets[0])
					return err
				},
				"SetFieldHere": func() error {
					_, err := rel.SetFieldHere(e.ctx, "t1", "cf2", 1.0)
					return err
				},
				"Comments.Add": func() error {
					_, err := comments.Add(e.ctx, "t1", "x")
					return err
				},
				"Comments.Edit": func() error {
					_, err := comments.Edit(e.ctx, story, "y")
					return err
				},
				"Comments.Delete": func() error {
					_, err := comments.Delete(e.ctx, story)
					return err
				},
				"Comments.Write": func() error {
					_, err := comments.Write(e.ctx, app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "x"}, nil)
					return err
				},
			}
			for name, write := range paths {
				if err := write(); !errors.Is(err, app.ErrConfirmRequired) {
					t.Errorf("%s: %v, want ErrConfirmRequired", name, err)
				}
			}
			e.noOutbox()
			if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A" {
				t.Errorf("メモ欄 written: %+v", f)
			}
			if n := commentCount(t, e, "t1"); n != 1 {
				t.Errorf("comments %d, want 1", n)
			}
			if len(e.detail("t1").Tags) != 0 {
				t.Error("the tag was written before the fields were refused")
			}
		})
	}
}

// The words: MCP's in English, the CLI's naming the setting, and a settings file that
// cannot be read says so.
func TestRequiredWords(t *testing.T) {
	var w app.CLIWorded
	if !errors.As(app.ErrConfirmRequired, &w) {
		t.Fatal("not CLIWorded")
	}
	if got := app.ErrConfirmRequired.Error(); !contains(got, "dry_run: true", "confirm") {
		t.Errorf("MCP: %q", got)
	}
	if got := w.CLIText(i18n.Ja); !contains(got, "[write] require_confirm", "--dry-run", "--confirm") {
		t.Errorf("CLI: %q", got)
	}
	if got := w.CLIText(i18n.En); !contains(got, "[write] require_confirm", "--dry-run", "--confirm") {
		t.Errorf("CLI (en): %q", got)
	}
	if !errors.Is(app.ErrConfirmRequiredAlone, app.ErrConfirmRequired) || !contains(app.ErrConfirmRequiredAlone.Error(), "their own call") {
		t.Errorf("alone: %v", app.ErrConfirmRequiredAlone)
	}
	e := confirmEnv(t)
	_, err := e.comments().Guarded(broken).Add(e.ctx, "t1", "x")
	if !errors.As(err, &w) || !contains(err.Error(), "bad toml") || !contains(w.CLIText(i18n.Ja), "bad toml", "設定を読めない") {
		t.Errorf("broken settings: %v", err)
	}
}

func contains(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestRequiredTakesTokens(t *testing.T) {
	e := confirmEnv(t)
	rel := e.relations().Guarded(on)
	fields := e.fields("t1", nil, map[string]string{"メモ欄": "B"}, false)
	p, err := rel.PlanFields(e.ctx, "t1", fields)
	e.must(err)
	e.must(rel.WriteFields(e.ctx, "t1", fields, &p.Confirm))
	if f, _ := fieldShown(e.detail("t1").CustomFields, "メモ欄"); f.Value != "A B" {
		t.Errorf("メモ欄 %+v", f)
	}
	comments := e.comments().Guarded(on)
	op := app.CommentOp{Op: app.CommentOpAdd, GID: "t1", MD: "札付き"}
	cp, err := comments.Plan(e.ctx, op)
	e.must(err)
	if _, err := comments.Write(e.ctx, op, &cp.Confirm); err != nil {
		t.Fatal(err)
	}
	if commentCount(t, e, "t1") != 1 {
		t.Error("the comment with a token was not written")
	}
	// a wrong token is the token's refusal, not the required one
	bad := "00000000000000000000"
	if _, err := comments.Write(e.ctx, op, &bad); !errors.Is(err, app.ErrCommentConfirm) {
		t.Errorf("wrong token: %v", err)
	}
}

func TestRequiredLeavesLocalOnlyAndUnguarded(t *testing.T) {
	e := confirmEnv(t)
	g := e.placedTask("手元") // placed in 新居: its local values
	rel := e.relations().Guarded(on)
	comments := e.comments().Guarded(on)
	if err := rel.Apply(e.ctx, g, app.RelationEdit{}, e.fields(g, map[string]any{"優先度": "低"}, nil, false)); err != nil {
		t.Errorf("local-only fields: %v", err)
	}
	r, err := comments.Add(e.ctx, g, "手元のコメント")
	if err != nil {
		t.Fatalf("local-only comment: %v", err)
	}
	if _, err := comments.Edit(e.ctx, r.GIDs[0], "直した"); err != nil {
		t.Errorf("local-only edit: %v", err)
	}
	if _, err := comments.Delete(e.ctx, r.GIDs[0]); err != nil {
		t.Errorf("local-only delete: %v", err)
	}
	e.noOutbox()
	// off, and not guarded (the TUI), write as before
	if _, err := e.comments().Guarded(off).Add(e.ctx, "t1", "off"); err != nil {
		t.Errorf("off: %v", err)
	}
	if err := e.relations().Apply(e.ctx, "t1", app.RelationEdit{}, e.fields("t1", map[string]any{"優先度": "低"}, nil, false)); err != nil {
		t.Errorf("not guarded: %v", err)
	}
	// Guarded makes a copy: the use case it came from stays unguarded
	base := e.comments()
	_ = base.Guarded(on)
	if _, err := base.Add(e.ctx, "t1", "base"); err != nil {
		t.Errorf("base guarded: %v", err)
	}
}

package format

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/i18n"
)

// conflictCases are entries in conflict of every kind ConflictLines tells apart, with the
// lines it gave before ConflictValues (openspec tui-charm design-3.md 1.2): the CLI and MCP
// show them, and they must not change.
func conflictCases() []struct {
	name   string
	op     outbox.Op
	ja, en []string
} {
	avail := map[string]any{"state": "available", "title": "Asana の題", "text": "Asana の本文"}
	return []struct {
		name   string
		op     outbox.Op
		ja, en []string
	}{
		{"task fields", outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"due_on": "2026-12-19", "name": "新\nしい"},
			Conflict: map[string]any{"due_on": "2026-12-18", "name": "古い\x1b[31m"}},
			[]string{"期日: こちら=2026-12-19 / Asana=2026-12-18", "名前: こちら=新\nしい / Asana=古い[31m"},
			[]string{"Due date: here=2026-12-19 / Asana=2026-12-18", "Name: here=新\nしい / Asana=古い[31m"}},
		{"task nil and number", outbox.Op{Kind: outbox.KindUpdateTask, Payload: map[string]any{"assignee": nil, "completed": true},
			Conflict: map[string]any{"assignee": "123", "completed": false}},
			[]string{"担当者: こちら=<nil> / Asana=123", "完了: こちら=true / Asana=false"},
			[]string{"Assignee: here=<nil> / Asana=123", "Completed: here=true / Asana=false"}},
		{"custom field", outbox.Op{Kind: outbox.KindSetCustomField, Payload: map[string]any{"field": "1", "field_name": "見積\x07", "value": "a\nb", "display": ""},
			Conflict: map[string]any{"value": nil}},
			[]string{"見積: こちら=a ⏎ b / Asana=（空）"},
			[]string{"見積: here=a ⏎ b / Asana=(empty)"}},
		{"github field", outbox.Op{Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub, Payload: map[string]any{"field_name": "Status", "value": "x", "display": "Done"},
			Conflict: map[string]any{"value": 3.0}},
			[]string{"Status: こちら=Done / GitHub=3"},
			[]string{"Status: here=Done / GitHub=3"}},
		{"github none", outbox.Op{Kind: outbox.KindGitHubSetField, Place: outbox.PlaceGitHub, Payload: map[string]any{"field_name": "Status", "value": nil},
			Conflict: map[string]any{"value": "y", "display": "In Progress"}},
			[]string{"Status: こちら=（空） / GitHub=In Progress"},
			[]string{"Status: here=(empty) / GitHub=In Progress"}},
		{"brief both", outbox.Op{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"title": "新しい題", "text": "新しい本文"}, Conflict: avail},
			[]string{"ブリーフのタイトル: こちら=新しい題 / Asana=Asana の題", "ブリーフ: こちら=新しい本文 / Asana=Asana の本文"},
			[]string{"Brief title: here=新しい題 / Asana=Asana の題", "Brief: here=新しい本文 / Asana=Asana の本文"}},
		{"brief deleted", outbox.Op{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"delete": true}, Conflict: avail},
			[]string{"ブリーフのタイトル: こちら=（削除） / Asana=Asana の題", "ブリーフ: こちら=（削除） / Asana=Asana の本文"},
			[]string{"Brief title: here=(deleted) / Asana=Asana の題", "Brief: here=(deleted) / Asana=Asana の本文"}},
		{"brief gone", outbox.Op{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"title": "題"}, Conflict: map[string]any{"state": "none"}},
			[]string{"ブリーフ: こちら=題 / Asana=（ブリーフがありません。削除されています）"},
			[]string{"Brief: here=題 / Asana=(no brief: it was deleted)"}},
		{"brief same", outbox.Op{Kind: outbox.KindUpdateProjectBrief, Payload: map[string]any{"title": "Asana の題"}, Conflict: avail},
			[]string{"ブリーフ: Asana でも変更されています"},
			[]string{"Brief: it was changed in Asana too"}},
	}
}

func TestConflictLinesUnchanged(t *testing.T) {
	for _, c := range conflictCases() {
		if got := ConflictLines(i18n.Ja, c.op); !slices.Equal(got, c.ja) {
			t.Errorf("%s (ja) = %q, want %q", c.name, got, c.ja)
		}
		if got := ConflictLines(i18n.En, c.op); !slices.Equal(got, c.en) {
			t.Errorf("%s (en) = %q, want %q", c.name, got, c.en)
		}
	}
}

// ConflictValues gives the same fields as ConflictLines, each value on one line (a newline
// as ⏎) and without the terminal's control characters.
func TestConflictValues(t *testing.T) {
	for _, c := range conflictCases() {
		vs := ConflictValues(i18n.Ja, c.op)
		if len(vs) != len(c.ja) {
			t.Fatalf("%s: %d values, want %d: %+v", c.name, len(vs), len(c.ja), vs)
		}
		for _, v := range vs {
			for _, s := range []string{v.Label, v.Mine, v.Theirs, v.Where, v.Note} {
				if strings.ContainsAny(s, "\n\r\x1b\x07") {
					t.Errorf("%s: %q is not one safe line", c.name, s)
				}
			}
		}
	}
	vs := ConflictValues(i18n.Ja, conflictCases()[0].op)
	want := []ConflictValue{
		{Label: "期日", Mine: "2026-12-19", Theirs: "2026-12-18", Where: "Asana"},
		{Label: "名前", Mine: "新 ⏎ しい", Theirs: "古い⟨U+001B⟩[31m", Where: "Asana"}, // (visible, #290)
	}
	if !slices.Equal(vs, want) {
		t.Errorf("task fields = %+v, want %+v", vs, want)
	}
	gh := ConflictValues(i18n.Ja, conflictCases()[3].op)
	if len(gh) != 1 || gh[0].Where != "GitHub" || gh[0].Mine != "Done" || gh[0].Theirs != "3" {
		t.Errorf("github = %+v", gh)
	}
	same := ConflictValues(i18n.Ja, conflictCases()[8].op)
	if len(same) != 1 || same[0].Note == "" || same[0].Mine != "" {
		t.Errorf("brief same = %+v", same)
	}
}

// ConflictValuesApart starts a little before where two long values differ, and gives the
// others as ConflictValues does.
func TestConflictValuesApart(t *testing.T) {
	for _, c := range conflictCases() {
		if got, want := ConflictValuesApart(i18n.Ja, c.op), ConflictValues(i18n.Ja, c.op); !slices.Equal(got, want) {
			t.Errorf("%s = %+v, want %+v", c.name, got, want)
		}
	}
	for _, same := range []int{ConflictValueMax/2 + 1, ConflictValueMax, 3 * ConflictValueMax} {
		head := strings.Repeat("あ", same)
		op := outbox.Op{Kind: outbox.KindUpdateTask, State: outbox.StateConflict,
			Payload: map[string]any{"notes": head + "い\x1b[31m"}, Conflict: map[string]any{"notes": head}}
		vs := ConflictValuesApart(i18n.Ja, op)
		if len(vs) != 1 {
			t.Fatalf("values: %+v", vs)
		}
		kept := "…" + strings.Repeat("あ", conflictBefore)
		if vs[0].Theirs != kept || vs[0].Mine != kept+"い⟨U+001B⟩[31m" {
			t.Errorf("%d the same: %q / %q", same, vs[0].Mine, vs[0].Theirs)
		}
	}
}

// A long value is cut at ConflictValueMax runes with … after; ConflictLines (the CLI and
// MCP) still gives the whole value.
func TestConflictValuesCutLong(t *testing.T) {
	long := strings.Repeat("あ", ConflictValueMax+100)
	op := outbox.Op{Kind: outbox.KindUpdateTask, State: outbox.StateConflict,
		Payload: map[string]any{"notes": long}, Conflict: map[string]any{"notes": long + "z"}}
	vs := ConflictValues(i18n.Ja, op)
	if len(vs) != 1 {
		t.Fatalf("values: %+v", vs)
	}
	want := strings.Repeat("あ", ConflictValueMax) + "…"
	if vs[0].Mine != want || vs[0].Theirs != want {
		t.Errorf("not cut at %d runes: %d / %d runes", ConflictValueMax,
			len([]rune(vs[0].Mine)), len([]rune(vs[0].Theirs)))
	}
	if lines := ConflictLines(i18n.Ja, op); len(lines) != 1 || !strings.Contains(lines[0], long+"z") {
		t.Errorf("ConflictLines cut the value")
	}
	if op.Payload["notes"] != long {
		t.Errorf("the entry's payload changed")
	}
}

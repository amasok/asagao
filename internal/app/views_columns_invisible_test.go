package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// A column with an invisible format character (zero-width space or joiner, BOM; Unicode
// Cf), which termsafe.Safe lets through, is refused: it would hide text in views list and
// in errors.
func TestValidateViewColumnsInvisible(t *testing.T) {
	zwsp, zwj, bom := string(rune(0x200b)), string(rune(0x200d)), string(rune(0xfeff))
	for name, c := range map[string]string{
		"zwsp": "field:a" + zwsp + "b",
		"zwj":  "field:a" + zwj + "b",
		"bom":  "field:" + bom + "a",
		"word": "due" + zwsp,
	} {
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: []string{c}}); err == nil {
			t.Errorf("%s: accepted %q", name, c)
		}
	}
}

// A view's name with an invisible format character is refused as a column's (Issue #276):
// two names that look the same would pick the wrong view by name.
func TestValidateViewNameInvisible(t *testing.T) {
	for name, n := range map[string]string{
		"zwsp": "a" + string(rune(0x200b)) + "b",
		"zwj":  "a" + string(rune(0x200d)),
		"bom":  string(rune(0xfeff)) + "a",
		"rlo":  "a" + string(rune(0x202e)) + "b",
	} {
		err := app.ValidateView(readmodel.SavedView{Project: "1", Name: n})
		var ve *app.ViewError
		if !errors.As(err, &ve) || ve.Field != "name" {
			t.Errorf("%s: want a name error, got %v", name, err)
		}
	}
	if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "今週の締め切り"}); err != nil {
		t.Errorf("plain name refused: %v", err)
	}
}

// A field name not found is repeated in the error cut to 64 bytes, as ValidateView's.
func TestResolveViewColumnsNotFoundCut(t *testing.T) {
	e := newColumnsEnv(t)
	name := "x" + strings.Repeat("あ", 37) // 112 bytes
	_, err := e.q.ResolveView(e.ctx, readmodel.SavedView{Project: "1209", Name: "x", Columns: []string{"field:" + name}}, "")
	if err == nil {
		t.Fatal("no error")
	}
	if msg := err.Error(); strings.Contains(msg, strings.Repeat("あ", 22)) || !strings.Contains(msg, "x"+strings.Repeat("あ", 20)) {
		t.Errorf("not cut at 64 bytes: %q", msg)
	}
}

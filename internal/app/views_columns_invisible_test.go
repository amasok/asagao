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

// The invisible characters of an emoji pass in a view's name and column: a U+200D joining
// two symbols, a flag's tag sequence. Elsewhere they are refused (Issue #276).
func TestValidateViewNameEmoji(t *testing.T) {
	r := func(cs ...rune) string { return string(cs) }
	const zwj, zwsp, vs16 = 0x200d, 0x200b, 0xfe0f
	man, woman, girl, laptop, flag := rune(0x1f468), rune(0x1f469), rune(0x1f467), rune(0x1f4bb), rune(0x1f3f4)
	family := r(man, zwj, woman, zwj, girl)
	england := r(flag, 0xe0067, 0xe0062, 0xe0065, 0xe006e, 0xe0067, 0xe007f)
	rainbow := r(0x1f3f3, vs16, zwj, 0x1f308)
	coder := r(woman, 0x1f3fd, zwj, laptop) // (with a skin tone)
	for _, n := range []string{family, england, rainbow, coder, "家族 " + family + " " + england} {
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: n}); err != nil {
			t.Errorf("%q refused: %v", n, err)
		}
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: []string{"field:" + n}}); err != nil {
			t.Errorf("column %q refused: %v", n, err)
		}
	}
	for name, n := range map[string]string{
		"zwj first":     r(zwj, man),
		"zwj last":      r(man, zwj),
		"zwj twice":     r(man, zwj, zwj, woman),
		"zwj letters":   "a" + r(zwj) + "b",
		"zwj alone":     r(zwj),
		"zwsp":          r(man, zwsp, woman),
		"zwsp letters":  "a" + r(zwsp) + "b",
		"tag alone":     "a" + r(0xe0067) + "b",
		"tags no flag":  "a" + r(0xe0067, 0xe007f),
		"flag no end":   r(flag, 0xe0067, 0xe0062),
		"flag only end": r(flag, 0xe007f),
		"cancel alone":  "a" + r(0xe007f),
		"language tag":  r(flag, 0xe0001, 0xe0067, 0xe007f),
		// a flag of tags that is not England's, Scotland's nor Wales's: text hidden from
		// the screen that would reach an agent as it is (list_views)
		"hidden text":    r(flag, 0xe0068, 0xe0069, 0xe0020, 0xe0061, 0xe007f),
		"other region":   r(flag, 0xe0075, 0xe0073, 0xe0074, 0xe0078, 0xe007f),
		"england longer": r(flag, 0xe0067, 0xe0062, 0xe0065, 0xe006e, 0xe0067, 0xe0067, 0xe007f),
	} {
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: n}); err == nil {
			t.Errorf("%s: name %q accepted", name, n)
		} else if !strings.Contains(err.Error(), "見えない文字") && !strings.Contains(err.Error(), "invisible") {
			t.Errorf("%s: %v", name, err)
		}
		if err := app.ValidateView(readmodel.SavedView{Project: "1", Name: "x", Columns: []string{"field:" + n}}); err == nil {
			t.Errorf("%s: column %q accepted", name, n)
		}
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

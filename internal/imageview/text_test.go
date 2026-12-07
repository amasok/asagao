package imageview

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, the viewer's caption and the image errors have no Japanese (Issue #184).
func TestCaptionAndErrorsInEnglish(t *testing.T) {
	var out bytes.Buffer
	draw(i18n.En, &out, []string{filepath.Join(t.TempDir(), "missing.png")}, 0, ProtocolITerm, Box{Cols: 80, Rows: 24}, nil)
	if s := out.String(); i18n.HasJapanese(s) || !bytes.Contains(out.Bytes(), []byte("q back")) {
		t.Errorf("caption %q", s)
	}
	for i, err := range []error{ErrUnknownSize, checkPixels(image.Config{}), checkPixels(image.Config{Width: 100000, Height: 100000})} {
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
	}
	if got, want := i18n.Message(i18n.En, checkPixels(image.Config{Width: 100000, Height: 100000})), "the image is too large (100000×100000 px; the limit is 5000 × 10,000 pixels)"; got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}

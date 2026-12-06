package richtext

import (
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// In English, a brief's errors have no Japanese (Issue #184).
func TestBriefErrorsInEnglish(t *testing.T) {
	for _, raw := range []string{" ", "<![CDATA[x]]>", "<!-- c -->", "<script>x</script>", `<p onclick="x">a</p>`,
		`<img src="x">`, "<p><strong>a</p>", "<p>a"} {
		err := checkBriefHTML(raw)
		if err == nil {
			t.Fatalf("%q: no error", raw)
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("%q en: %q", raw, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("%q ja: %q", raw, ja)
		}
	}
	inner := checkBriefHTML("<p>a")
	if got, want := i18n.Message(i18n.En, i18n.Errorf(tBriefBlock, 2, BriefFence, inner)), BriefFence+" block 2: "+i18n.Message(i18n.En, inner); got != want {
		t.Errorf("en = %q, want %q", got, want)
	}
}

package chromehost

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
)

// A pasted text is written without its characters that have no width; one of nothing else
// is refused, and so is one with what was refused before.
func TestAddCommentLeavesOutWhatHasNoWidth(t *testing.T) {
	longest := strings.Repeat("あ", desk.ChromeCommentMax)
	for in, want := range map[string]string{
		"\ufeffは\u200bい\u2060\u200d": "はい",
		"❤\ufe0f \ufe0f":             "❤\ufe0f ",
		longest + "\u200b":           longest,
	} {
		var calls []written
		if got := serveOpen(t, commentOptions(&calls, nil), commentMsg(commentArgs(in))); fmt.Sprint(got) != "["+added+"]" {
			t.Errorf("%.20q: %s", in, got)
		}
		if len(calls) != 1 || calls[0].text != want {
			t.Errorf("%.20q: wrote %+.60v", in, calls)
		}
	}
	for _, in := range []string{"\u200b\ufeff \u200d", "a\u200b\u202eb", "a\u200b\x1b[31m", "a\u200b\u2028b", "a\u200b\U000e0041"} {
		var calls []written
		if got := serveOpen(t, commentOptions(&calls, nil), commentMsg(commentArgs(in))); fmt.Sprint(got) != "["+fails3(7, "bad_request")+"]" || len(calls) != 0 {
			t.Errorf("%q: %s, wrote %+v", in, got, calls)
		}
	}
}

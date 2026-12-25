package chromehost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// add_comment with messages no extension of asagao makes, and with the longest one Chrome
// does (Issue #436, chrome-inline design-write.md 2 章).

func TestAddCommentOddMessages(t *testing.T) {
	body := func(text, mine string) string {
		return commentMsg(`{"url":"` + commentURL + `","gid":"` + sampleTask + `","text":` + text + `,"mine":` + mine + `}`)
	}
	const none = `{"count":0,"last":""}`
	for name, msg := range map[string]string{
		"broken UTF-8":        body("\"a\xff\"", none),
		"half a sequence":     body("\"a\xe3\x81\"", none),
		"DEL":                 body(`"a\u007f"`, none),
		"C1":                  body(`"a\u009b31m"`, none),
		"an isolate":          body(`"a\u2069"`, none),
		"NUL":                 body(`"a\u0000"`, none),
		"a count in quotes":   body(`"はい"`, `{"count":"0","last":""}`),
		"half a count":        body(`"はい"`, `{"count":0.5,"last":""}`),
		"a count of 1e99":     body(`"はい"`, `{"count":1e99,"last":""}`),
		"mine a list":         body(`"はい"`, `[0,""]`),
		"a last of Asana":     body(`"はい"`, `{"count":1,"last":"1200000000000001"}`),
		"a last with a break": body(`"はい"`, `{"count":1,"last":"desk:00000000000000aa\n"}`),
		"arguments in a list": commentMsg(`["` + commentURL + `"]`),
		"a second JSON value": body(`"はい"`, none+`}{"a":1`),
	} {
		t.Run(name, func(t *testing.T) {
			var calls []written
			got := serve(t, commentOptions(&calls, nil), msg) // (one that is no command does not end the host)
			if len(got) != 1 || !strings.Contains(got[0], `"code":"bad_request"`) || len(calls) != 0 {
				t.Errorf("%s, wrote %d", got, len(calls))
			}
		})
	}
}

// Chrome writes "<" as six bytes: 2,000 of them with the longest URL still fit in one
// message.
func TestAddCommentLongestAsChromeEscapes(t *testing.T) {
	url := commentURL + "?" + strings.Repeat("a", maxURL-len(commentURL)-1)
	msg := commentMsg(`{"url":"` + url + `","gid":"` + sampleTask + `","text":"` + strings.Repeat(`\u003C`, desk.ChromeCommentMax) + `","mine":{"count":500,"last":"desk:00000000000000aa"}}`)
	var calls []written
	got := serveOpen(t, commentOptions(&calls, nil), msg)
	if len(msg) > maxRequest+4 || len(got) != 1 || len(calls) != 1 || calls[0].text != strings.Repeat("<", desk.ChromeCommentMax) {
		t.Errorf("%d bytes, %.200s, wrote %d", len(msg), got, len(calls))
	}
}

// A failure of the write says its kind and nothing of the text, the path or the error.
func TestAddCommentFailureTellsNothing(t *testing.T) {
	const text = "ないしょの返事"
	for code, err := range map[string]error{
		"internal":        fmt.Errorf("INSERT %q at /somewhere/store.db", text),
		"limit":           fmt.Errorf("%s: %w", text, desk.ErrChromeRate),
		"full":            fmt.Errorf("%s: %w", text, readmodel.ErrDeskFull),
		"comment_changed": fmt.Errorf("%s: %w", text, readmodel.ErrCommentChanged),
		"not_found":       fmt.Errorf("%s: %w", text, readmodel.ErrNotFound),
		"busy":            context.DeadlineExceeded,
		"agent":           errors.Join(CodeAgent),
	} {
		var calls []written
		var log strings.Builder
		opt := commentOptions(&calls, err)
		opt.Log = &log
		got := serveOpen(t, opt, commentMsg(commentArgs(text)))
		if fmt.Sprint(got) != "["+fails3(7, code)+"]" || log.String() != "asagao chrome host: add_comment: "+code+"\n" {
			t.Errorf("%s: %s, log %q", code, got, log.String())
		}
	}
}

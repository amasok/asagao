package chromehost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/amasok/asagao/internal/domain/desk"
	"github.com/amasok/asagao/internal/readmodel"
)

// add_comment (Issue #436, chrome-inline design-write.md 2 章).

const (
	commentURL = "https://app.asana.com/1/1/project/9/task/" + sampleTask
	added      = `{"v":3,"id":7,"ok":true,"data":{}}`
)

// commentMsg is an add_comment of version 3 with args.
func commentMsg(args string) string {
	return frame(`{"v":3,"id":7,"lang":"ja","cmd":"add_comment","args":` + args + `}`)
}

// commentArgs are the arguments that add text to the sample task, seen with no comment of
// the user's.
func commentArgs(text string) string {
	b, _ := json.Marshal(map[string]any{"url": commentURL, "gid": sampleTask, "text": text, "mine": map[string]any{"count": 0, "last": ""}})
	return string(b)
}

// written is what Options.AddComment was called with.
type written struct {
	gid, text string
	mine      readmodel.CommentsMine
}

func commentOptions(calls *[]written, err error) Options {
	opt := (&fakeStore{}).options()
	opt.AddComment = func(_ context.Context, g, text string, mine readmodel.CommentsMine) error {
		*calls = append(*calls, written{g, text, mine})
		return err
	}
	return opt
}

// The comment is given to the cli's function once, as it came, and the host ends.
func TestAddComment(t *testing.T) {
	var calls []written
	msg := commentMsg(`{"url":"` + commentURL + `","gid":"` + sampleTask + `","text":"はい\n そろえて","mine":{"count":2,"last":"desk:00000000000000aa"}}`)
	if got := serveOpen(t, commentOptions(&calls, nil), msg+msg+frame(pollMsg)); fmt.Sprint(got) != "["+added+"]" {
		t.Errorf("%s", got)
	}
	want := written{sampleTask, "はい\n そろえて", readmodel.CommentsMine{Count: 2, Last: "desk:00000000000000aa"}}
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("wrote %+v, want %+v", calls, want)
	}
}

// What is refused before anything is written.
func TestAddCommentRefuses(t *testing.T) {
	bad, moved := fails3(7, "bad_request"), fails3(7, "moved")
	args := func(change func(m map[string]any)) string {
		m := map[string]any{"url": commentURL, "gid": sampleTask, "text": "はい", "mine": map[string]any{"count": 0, "last": ""}}
		change(m)
		b, _ := json.Marshal(m)
		return string(b)
	}
	set := func(k string, v any) string { return args(func(m map[string]any) { m[k] = v }) }
	for name, tc := range map[string]struct{ args, want string }{
		"another task's URL": {set("url", "https://app.asana.com/0/0/1200000000000002/f"), moved},
		"a project's URL":    {set("url", "https://app.asana.com/1/1/project/"+sampleTask+"/list"), moved},
		"not Asana's URL":    {set("url", "https://example.com/0/0/"+sampleTask), moved},
		"another gid":        {set("gid", "1200000000000002"), moved},
		"no URL":             {args(func(m map[string]any) { delete(m, "url") }), bad},
		"a long URL":         {set("url", commentURL+"?"+strings.Repeat("a", maxURL)), bad},
		"no gid":             {args(func(m map[string]any) { delete(m, "gid") }), bad},
		"a local gid":        {set("gid", "desk:0000000000000001"), bad},
		"no text":            {args(func(m map[string]any) { delete(m, "text") }), bad},
		"empty":              {set("text", ""), bad},
		"only spaces":        {set("text", " \n\t　"), bad},
		"2,001 characters":   {set("text", strings.Repeat("あ", desk.ChromeCommentMax+1)), bad},
		"an escape":          {set("text", "a\x1b[31mb"), bad},
		"a carriage return":  {set("text", "a\r\nb"), bad},
		"a line separator":   {set("text", "a\u2028b"), bad},
		"a direction":        {set("text", "a\u202eb"), bad},
		"a tag character":    {set("text", "a\U000e0041b"), bad},
		"text a number":      {set("text", 1), bad},
		"no mine":            {args(func(m map[string]any) { delete(m, "mine") }), bad},
		"mine null":          {set("mine", nil), bad},
		"a negative count":   {set("mine", map[string]any{"count": -1, "last": ""}), bad},
		"a count too large":  {set("mine", map[string]any{"count": desk.MaxThreadComments + 1, "last": "desk:00000000000000aa"}), bad},
		"last without count": {set("mine", map[string]any{"count": 0, "last": "desk:00000000000000aa"}), bad},
		"count without last": {set("mine", map[string]any{"count": 1, "last": ""}), bad},
		"last not a gid":     {set("mine", map[string]any{"count": 1, "last": "1 OR 1=1"}), bad},
		"mine with more":     {set("mine", map[string]any{"count": 0, "last": "", "by": "tui"}), bad},
		"who writes":         {set("by", "tui"), bad},
	} {
		t.Run(name, func(t *testing.T) {
			var calls []written
			got := serveOpen(t, commentOptions(&calls, nil), commentMsg(tc.args))
			if len(got) != 1 || got[0] != tc.want || len(calls) != 0 {
				t.Errorf("%s, wrote %d", got, len(calls))
			}
		})
	}
}

func fails3(id int, code string) string { return unread(id, code) }

// The longest text is taken: 2,000 characters of four bytes, with the longest URL, in one
// message of at most maxRequest.
func TestAddCommentLongest(t *testing.T) {
	text := strings.Repeat("𠮷", desk.ChromeCommentMax)
	url := commentURL + "?" + strings.Repeat("a", maxURL-len(commentURL)-1)
	msg := commentMsg(`{"url":"` + url + `","gid":"` + sampleTask + `","text":"` + text + `","mine":{"count":500,"last":"desk:00000000000000aa"}}`)
	if len(msg) > maxRequest {
		t.Fatalf("the longest message is %d bytes", len(msg))
	}
	var calls []written
	if got := serveOpen(t, commentOptions(&calls, nil), msg); fmt.Sprint(got) != "["+added+"]" || len(calls) != 1 || calls[0].text != text {
		t.Errorf("%.200s, wrote %d", got, len(calls))
	}
}

// It is taken only as the first message of a process, and only since version 3.
func TestAddCommentOnlyFirstAndNew(t *testing.T) {
	var calls []written
	opt := commentOptions(&calls, nil)
	if got := serve(t, opt, frame(`{"v":3,"id":1,"lang":"ja","cmd":"hello"}`)+commentMsg(commentArgs("はい"))); len(got) != 2 || got[1] != fails3(7, "bad_request") {
		t.Errorf("second: %s", got)
	}
	for v, want := range map[string]string{"1": fails(7, "unknown_command"), "2": fails2(7, "unknown_command")} {
		msg := frame(`{"v":` + v + `,"id":7,"lang":"ja","cmd":"add_comment","args":` + commentArgs("はい") + `}`)
		if got := serve(t, opt, msg); len(got) != 1 || got[0] != want { // (the host goes on: it is no command for it)
			t.Errorf("version %s: %s", v, got)
		}
	}
	if len(calls) != 0 {
		t.Errorf("wrote %d", len(calls))
	}
}

// Its failures are told by their kind, and neither the answer nor the log has the text.
func TestAddCommentFailures(t *testing.T) {
	const secret = "ひみつの文 /Users/someone"
	for want, err := range map[string]error{
		"limit":           fmt.Errorf("x: %w", desk.ErrChromeRate),
		"full":            fmt.Errorf("x: %w", readmodel.ErrDeskFull),
		"comment_changed": readmodel.ErrCommentChanged,
		"agent":           CodeAgent,
		"not_found":       fmt.Errorf("task %s: %w", secret, readmodel.ErrNotFound),
		"old_store":       readmodel.ErrOlderSchema,
		"new_store":       readmodel.ErrNewerSchema,
		"internal":        errors.New(secret),
	} {
		var calls []written
		var log bytes.Buffer
		opt := commentOptions(&calls, err)
		opt.Log = &log
		got := serveOpen(t, opt, commentMsg(commentArgs(secret)))
		if len(got) != 1 || got[0] != fails3(7, want) {
			t.Errorf("%s: %s", want, got)
		}
		if strings.Contains(strings.Join(got, ""), "ひみつ") || strings.Contains(log.String(), "ひみつ") || strings.Contains(log.String(), "someone") {
			t.Errorf("%s: the text got out: %s / %s", want, got, log.String())
		}
		if log.String() != "asagao chrome host: add_comment: "+want+"\n" {
			t.Errorf("%s: log %q", want, log.String())
		}
	}
}

// A write that does not end is given up after commandTimeout (the result is not known then),
// and the end of the input does not stop one that goes on.
func TestAddCommentTimeAndInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opt := (&fakeStore{}).options()
		opt.AddComment = func(ctx context.Context, _, _ string, _ readmodel.CommentsMine) error {
			<-ctx.Done()
			return ctx.Err()
		}
		// (the input ends right after the message)
		if got := serve(t, opt, commentMsg(commentArgs("はい"))); len(got) != 1 || got[0] != fails3(7, "timeout") {
			t.Errorf("%s", got)
		}
	})
}

// page tells what add_comment is to be given back.
func TestPageTellsMine(t *testing.T) {
	f := sampleStore()
	f.mine = map[string]readmodel.CommentsMine{sampleTask: {Count: 3, Last: "desk:00000000000000aa"}}
	got := serve(t, f.options(), frame(`{"v":1,"id":7,"lang":"ja","cmd":"page","args":{"url":"`+commentURL+`"}}`))
	if len(got) != 1 || !strings.Contains(got[0], `"mine":{"count":3,"last":"desk:00000000000000aa"}`) {
		t.Errorf("%s", got)
	}
}

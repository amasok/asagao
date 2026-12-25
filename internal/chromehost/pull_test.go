package chromehost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/readmodel"
)

// pull_task (design-pull.md 10.2).

const pulled = `{"v":1,"id":7,"ok":true,"data":{}}`

func pullMsg(args string) string {
	return frame(`{"v":1,"id":7,"lang":"ja","cmd":"pull_task","args":` + args + `}`)
}

// The task is asked for once, whatever comes after it is not taken, and the host ends.
func TestPullTask(t *testing.T) {
	var asked []string
	opt := (&fakeStore{}).options()
	opt.PullTask = func(_ context.Context, g string) error { asked = append(asked, g); return nil }
	msg := pullMsg(`{"gid":"12345678901234567890123456789012"}`)
	if got := serveOpen(t, opt, msg+msg+frame(pollMsg)); fmt.Sprint(got) != "["+pulled+"]" {
		t.Errorf("%s", got)
	}
	if fmt.Sprint(asked) != "[12345678901234567890123456789012]" {
		t.Errorf("asked for %v", asked)
	}
}

// What never reaches Asana.
func TestPullTaskRefuses(t *testing.T) {
	f := &fakeStore{reads: map[string]app.TaskRead{"11": {Task: &readmodel.TaskDetail{}}, "12": {Task: &readmodel.TaskDetail{}}}, deleting: "12"}
	bad := []string{fails(7, "bad_request")}
	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"there already":  {pullMsg(`{"gid":"11"}`), []string{pulled}},
		"being deleted":  {pullMsg(`{"gid":"12"}`), []string{fails(7, "pending_delete")}},
		"none":           {pullMsg(`{}`), bad},
		"empty":          {pullMsg(`{"gid":""}`), bad},
		"letters":        {pullMsg(`{"gid":"12ab"}`), bad},
		"local":          {pullMsg(`{"gid":"desk:0000000000000001"}`), bad},
		"GitHub":         {pullMsg(`{"gid":"gh:PR_1"}`), bad},
		"a path":         {pullMsg(`{"gid":"1/../2"}`), bad},
		"signed":         {pullMsg(`{"gid":"-1"}`), bad},
		"other digits":   {pullMsg(`{"gid":"１２"}`), bad},
		"long":           {pullMsg(`{"gid":"` + strings.Repeat("1", 33) + `"}`), bad},
		"a number":       {pullMsg(`{"gid":1}`), bad},
		"many":           {pullMsg(`{"gid":["1","2"]}`), bad},
		"a URL":          {pullMsg(`{"url":"https://app.asana.com/0/0/1"}`), bad},
		"an item more":   {pullMsg(`{"gid":"1","force":true}`), bad},
		"after another":  {frame(pollMsg) + pullMsg(`{"gid":"1"}`) + frame(pollMsg), []string{"", fails(7, "bad_request"), ""}},
		"after a broken": {frame(`{`) + pullMsg(`{"gid":"1"}`), []string{unread(0, "bad_request"), fails(7, "bad_request")}},
	} {
		opt := f.options()
		opt.PullTask = func(_ context.Context, g string) error { t.Errorf("%s: asked for %s", name, g); return nil }
		ask := serveOpen
		if strings.HasPrefix(name, "after") {
			ask = serve // (these do not end it)
		}
		got := ask(t, opt, tc.in)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %s", name, got)
			continue
		}
		for i, want := range tc.want {
			if want != "" && got[i] != want {
				t.Errorf("%s: %s", name, got[i])
			}
		}
	}
}

// Its failures tell only the code, and end the host.
func TestPullTaskFails(t *testing.T) {
	busy := errors.New("locked")
	for want, err := range map[Code]error{
		CodeOffline:  CodeOffline,
		CodeNewStore: fmt.Errorf("/Users/someone: %w", readmodel.ErrNewerSchema),
		CodeBusy:     fmt.Errorf("/Users/someone: %w", busy),
		CodeInternal: errors.New("/Users/someone"),
	} {
		var log bytes.Buffer
		opt := (&fakeStore{}).options()
		opt.Log, opt.Busy = &log, func(e error) bool { return errors.Is(e, busy) }
		opt.PullTask = func(context.Context, string) error { return err }
		if got := serveOpen(t, opt, pullMsg(`{"gid":"1"}`)); len(got) != 1 || got[0] != fails(7, string(want)) {
			t.Errorf("%s: %s", want, got)
		}
		if log.String() != fmt.Sprintf("asagao chrome host: pull_task: %s\n", want) {
			t.Errorf("log: %q", log.String())
		}
	}
}

// The input ends while the task is got: that is stopped, and nothing is answered.
func TestPullTaskStopsWithTheInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		opt := (&fakeStore{}).options()
		started, stopped := false, false
		opt.PullTask = func(ctx context.Context, _ string) error {
			started = true
			<-ctx.Done()
			stopped = true
			return nil
		}
		r, w := io.Pipe()
		var out bytes.Buffer
		done := make(chan error, 1)
		go func() { done <- Serve(context.Background(), r, &out, opt) }()
		if _, err := io.WriteString(w, pullMsg(`{"gid":"1"}`)+frame(pollMsg)); err != nil { // (more is no end)
			t.Fatal(err)
		}
		synctest.Wait()
		if !started || stopped || len(done) > 0 {
			t.Fatalf("before the end of its input: started %v, stopped %v, ended %v", started, stopped, len(done) > 0)
		}
		w.Close()
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil || out.Len() > 0 {
				t.Errorf("%v, %q", err, out.String())
			}
		default:
			t.Fatal("it goes on")
		}
	})
}

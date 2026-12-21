package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/readmodel"
)

// Enter on a reference not found says it is not in Asana only when Asana says so (404);
// any other failure is said as what it is.
func TestLocalLinkRefetchSaysWhyItFailed(t *testing.T) {
	h, _, _, _ := linkHarness(t)
	task := readmodel.TaskSummary{GID: "t2", Name: "転居届を出す", Missing: true}
	for _, tc := range []struct {
		err       error
		want, not string
	}{
		{fmt.Errorf("x: %w", &asana.Error{Status: 404}), "Asana に見つかりません", "取り直せませんでした"},
		{&asana.Error{Status: 429}, "取り直せませんでした: asana: 429", "見つかりません"},
		{&asana.Error{Status: 503}, "取り直せませんでした: asana: 503", "見つかりません"},
		{errors.New("dial tcp: no route\x1b[31m"), "取り直せませんでした: dial tcp: no route", "見つかりません"},
		{&readmodel.AttachmentsError{Err: &asana.Error{Status: 403}}, "Asana から取り直しました", "見つかりません"},
		{&readmodel.AttachmentsError{Err: &asana.Error{Status: 404}}, "Asana から取り直しました", "見つかりません"},
	} {
		goOnline(h.m, &rejectedPort{err: tc.err})
		cmd := h.m.refetchLink(task)
		if cmd == nil {
			t.Fatal("offline")
		}
		var got string
		switch msg := cmd().(type) {
		case statusMsg:
			got = string(msg)
		case writeDoneMsg:
			got = msg.status
		}
		if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) || strings.Contains(got, "\x1b") {
			t.Errorf("%v: %q", tc.err, got)
		}
	}
}

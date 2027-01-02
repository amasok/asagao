package tui

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// The subtask a person added under what an approval makes is called ローカル on the screen,
// as everywhere else, not 手元 (Issue #442).
func TestApprovalOutsideTaskIsCalledLocal(t *testing.T) {
	outside := []readmodel.ApprovalOutside{{Kind: readmodel.OutsideLocalTask, GID: "local:1", Name: "買い出し"}}
	for lang, want := range map[i18n.Lang]string{i18n.Ja: "ローカルのサブタスク「買い出し」(local:1)", i18n.En: `local subtask "買い出し" (local:1)`} {
		m := &Model{lang: lang}
		got := m.outsideLines(outside)
		if len(got) != 2 || !strings.HasPrefix(got[1], "  "+want) || strings.Contains(strings.Join(got, ""), "手元") { // (under its heading)
			t.Errorf("%v: %q, want a heading and one that starts with %q", lang, got, want)
		}
	}
}

package mcpserver

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/wire"
)

// MCP's notes and errors follow the server's language (#184 stage 13: they were English
// written straight before): a local-only task's note and a refusal, in Japanese and English.
func TestNotesAndErrorsFollowTheLanguage(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		cs := connect(t, &Server{app: wire.AgentUseCases(seed(t)), Lang: l})
		var w WriteOutput
		mustCall(t, cs, "create_task", map[string]any{"name": "x", "local_only": true}, &w)
		msg := toolError(call(t, cs, "update_project", map[string]any{"project": "新居"}, nil))
		note := w.Note // the words, not the project's name quoted in it (data)
		if i := strings.IndexAny(note, `"「`); i >= 0 {
			note = note[:i]
		}
		for what, s := range map[string]string{"note": note, "error": msg} {
			if s == "" || i18n.HasJapanese(s) != (l == i18n.Ja) {
				t.Errorf("%v: %s %q", l, what, s)
			}
		}
	}
}

// send_to_github's error made safe (control characters out, cut) is still worded in the
// server's language.
func TestSafeErrorFollowsTheLanguage(t *testing.T) {
	err := safeError{i18n.Errorf(tErrSendGitHubNotLocal, "x\x1b[31m")}
	en := i18n.Message(i18n.En, err)
	if i18n.HasJapanese(en) || strings.ContainsRune(en, 0x1b) || !strings.Contains(en, "x") {
		t.Errorf("en %q", en)
	}
	if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) || strings.ContainsRune(ja, 0x1b) {
		t.Errorf("ja %q", ja)
	}
}

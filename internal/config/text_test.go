package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// In English, the errors of [agent] and of moving the old folders have no Japanese
// (Issue #184).
func TestErrorsInEnglish(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	errs := []error{
		validateAgent(settings.AgentConfig{Command: []string{"x"}, ExchangeDir: "/x"}),
		validateAgent(settings.AgentConfig{ExchangeDir: "rel"}),
		validateAgent(settings.AgentConfig{Command: []string{"x"}, Timeout: "soon"}),
		validateAgent(settings.AgentConfig{Command: []string{"x"}, Timeout: "1s"}),
		validateAgentCommand(nil), validateAgentCommand([]string{" "}), validateAgentCommand([]string{"a/b"}),
		validateAgentCommand([]string{"sbx", "exec", "-it", "box", "claude"}),
		validateAgentCommand([]string{"sbx", "exec", "box", "claude"}),
		migrateDir(file, filepath.Join(dir, "new")),
	}
	for i, err := range errs {
		if err == nil {
			t.Fatalf("#%d: no error", i)
		}
		if en := i18n.Message(i18n.En, err); i18n.HasJapanese(en) {
			t.Errorf("#%d en: %q", i, en)
		}
		if ja := i18n.Message(i18n.Ja, err); !i18n.HasJapanese(ja) {
			t.Errorf("#%d ja: %q", i, ja)
		}
	}
}

// What config writes into a file (the saved searches' header) is in the language of the
// moment.
func TestSearchesHeaderInTheLanguageOfTheMoment(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	if h := tSearchesHeader.In(i18n.Default()); i18n.HasJapanese(h) {
		t.Errorf("header %q", h)
	}
}

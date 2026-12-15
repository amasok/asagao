package wire

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// In English, the errors of [agent] have no Japanese: the refusal config sets is said
// again in the language shown, and the shared folder is called by its English name
// (Issue #184).
func TestAgentErrorsInEnglish(t *testing.T) {
	_, refused := Asker(settings.Config{AgentRefused: "設定ファイルをほかの人が書けるので [agent] command を使いません"}, false)
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: filepath.Join(t.TempDir(), "missing")}}, false)
	if err != nil {
		t.Fatal(err)
	}
	_, missing := a.Ask(context.Background(), "q")
	for i, err := range []error{ErrNoAgent, refused, missing} {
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
	if en := i18n.Message(i18n.En, missing); !strings.HasPrefix(en, "the [agent] exchange_dir folder ") {
		t.Errorf("en = %q", en)
	}
}

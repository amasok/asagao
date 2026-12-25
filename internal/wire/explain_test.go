package wire

import (
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/settings"
)

// wire.Explainer (Issue #445): none without [explain], the reason when the settings were
// refused, and the command with its ~/ expanded otherwise.
func TestExplainer(t *testing.T) {
	if r, err := Explainer(settings.Config{}); r != nil || err != nil {
		t.Errorf("no [explain]: %v %v", r, err)
	}
	if r, err := Explainer(settings.Config{Explain: settings.ExplainConfig{Command: []string{}}}); r != nil || err != nil {
		t.Errorf("empty command: %v %v", r, err)
	}
	// Written by someone else: refused, even if something is left in the command.
	refused := settings.Config{ExplainRefused: "x", Explain: settings.ExplainConfig{Command: []string{"my-explain", "{gid}"}}}
	r, err := Explainer(refused)
	if r != nil || err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") || !strings.Contains(i18n.Message(i18n.En, err), "[explain] command is not used") {
		t.Errorf("refused: %v %v", r, err)
	}
	// [agent]'s refusal is not [explain]'s
	if _, err := Explainer(settings.Config{AgentRefused: "x"}); err != nil {
		t.Errorf("agent refused: %v", err)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	r, err = Explainer(settings.Config{Explain: settings.ExplainConfig{Command: []string{"~/bin/my-explain", "~/pages/{gid}"}}})
	if err != nil || r == nil || r.Name() != "my-explain" {
		t.Fatalf("%v %v", r, err)
	}
	// the first word is under the home folder now: the command is not found there, by that name
	if _, err := r.Start("1"); err == nil || !strings.Contains(err.Error(), "my-explain") {
		t.Errorf("Start: %v", err)
	}
}

func TestExplainerNoHome(t *testing.T) {
	t.Setenv("HOME", "")
	_, err := Explainer(settings.Config{Explain: settings.ExplainConfig{Command: []string{"~/bin/my-explain", "{gid}"}}})
	if err == nil || !strings.Contains(err.Error(), "[explain] command の ~/") {
		t.Errorf("no home: %v", err)
	}
}

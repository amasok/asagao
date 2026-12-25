package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/explain"
	"github.com/amasok/asagao/internal/settings"
)

// Refused settings win over a command that is there, and the runner is not asked for.
func TestTUIExplainAttackRefused(t *testing.T) {
	a := &app{wiring: testWiring()}
	a.wiring.Explainer = func(settings.Config) (*explain.Runner, error) {
		t.Error("the runner was made of refused settings")
		return nil, nil
	}
	a.cfg = settings.Config{ExplainRefused: "why", Explain: settings.ExplainConfig{Command: []string{"/bin/true", "{gid}"}}}
	d := a.tuiExplain()
	if !d.Refused || d.Start != nil || d.Name != "" {
		t.Errorf("refused: %+v", d)
	}
}

// Another error of the settings keeps the row, named after the command without terminal
// controls, and says why when the command is asked for. Nothing is run.
func TestTUIExplainAttackRunnerError(t *testing.T) {
	why := errors.New("no home")
	a := &app{wiring: testWiring()}
	a.wiring.Explainer = func(settings.Config) (*explain.Runner, error) { return nil, why }
	a.cfg = settings.Config{Explain: settings.ExplainConfig{Command: []string{"~/bin/my\x1b[2J\x07-explain", "{gid}"}}}
	d := a.tuiExplain()
	if d.Refused || d.Start == nil {
		t.Fatalf("%+v", d)
	}
	if strings.ContainsAny(d.Name, "\x1b\x07/") || !strings.HasPrefix(d.Name, "my") {
		t.Errorf("name %q", d.Name)
	}
	run, err := d.Start("1210512345678901")
	if run != nil || !errors.Is(err, why) {
		t.Errorf("run %v, err %v", run, err)
	}

	// without a command to name
	a.cfg = settings.Config{}
	if d := a.tuiExplain(); d.Start == nil || d.Name != "" {
		t.Errorf("%+v", d)
	}
}

// An entry point wired without the runner has no [explain].
func TestTUIExplainAttackNotWired(t *testing.T) {
	a := &app{wiring: testWiring()}
	a.wiring.Explainer = nil
	a.cfg = settings.Config{Explain: settings.ExplainConfig{Command: []string{"/bin/true", "{gid}"}}}
	if d := a.tuiExplain(); d.Start != nil || d.Refused || d.Name != "" {
		t.Errorf("%+v", d)
	}
}

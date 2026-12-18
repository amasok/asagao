package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/app"
	"github.com/amasok/asagao/internal/audit"
)

// An approval a person changed in the TUI, on the web (Issue #294 段 3, design-edit.md 6
// 章): ✎ on the entry, the agent's value made visible, what was taken out, who changed it;
// the page draws them as text.
func TestWebScreenShowsEdits(t *testing.T) {
	e := newWebEnv(t)
	e.start()
	e.queueBatch(apvA, "", "")
	tui := audit.WithWho(context.Background(), audit.Who{By: "tui"})
	sc, err := e.apv.Prepare(tui, apvA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.apv.Edit(tui, app.ShownOf(sc), 1, app.EditDoc{"due_on": "2026-12-24"}, app.EditDoc{"due_on": "2026-12-26"}); err != nil {
		t.Fatal(err)
	}
	sc, _ = e.apv.Prepare(tui, apvA)
	rng, err := e.apv.ExcludeClosure(tui, apvA, []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := e.apv.Exclude(tui, app.ShownOf(sc), rng); err != nil || changed {
		t.Fatalf("exclude = %v %v", changed, err)
	}
	b := e.browser()
	c := e.screen(b, apvA).Content
	if len(c.Entries) != 1 || !c.Entries[0].Edited || len(c.Entries[0].Agent) != 1 || c.Entries[0].Agent[0].Value != "2026-12-24" {
		t.Fatalf("entries = %+v", c.Entries)
	}
	if !strings.Contains(c.Edited, "tui") || len(c.Excluded) != 1 || !strings.Contains(c.Excluded[0], "[2]") {
		t.Errorf("edited = %q excluded = %q", c.Edited, c.Excluded)
	}
	_, js, _ := b.do("GET", "/app.js", nil)
	for _, want := range []string{"sc.edited", "sc.excluded", "e.agent", "e.edited"} {
		if !bytes.Contains(js, []byte(want)) {
			t.Errorf("app.js does not draw %s", want)
		}
	}
	raw, _ := json.Marshal(c)
	if bytes.Contains(raw, []byte("\x1b")) {
		t.Errorf("escape: %s", raw)
	}
}

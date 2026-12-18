package webui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// The agent's values of what a person changed reach the page with no control character,
// bidi override or markup-breaking raw escape: made visible, or the JSON's own escapes.
func TestAttackWebAgentValuesVisible(t *testing.T) {
	evil := "\x1b]52;c;ZXZpbA==\x07a‮b c\x9b2J⁦x"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		p := painter{lang: l}
		items := p.agent(map[string]any{
			"name": evil, "due_on": evil, "notes": evil, "html_notes": "<body>" + evil + "</body>",
			"text" + evil: evil, "n": 5.0, "b": true, "obj": map[string]any{"k" + evil: evil}, "list": []any{evil},
			"html_text": 12, "nil": nil,
		})
		if len(items) == 0 {
			t.Fatal("no items")
		}
		for _, it := range items {
			for _, s := range []string{it.Key, it.Value} {
				for _, r := range s {
					if r == 0x1b || r == 0x7 || r >= 0x80 && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x2028 {
						t.Errorf("%v: %U in %q", l, r, s)
					}
				}
			}
		}
		raw, _ := json.Marshal(items)
		if strings.Contains(string(raw), "\\u202e") { // (bidi must be made visible, not left to the JSON's escape)
			t.Errorf("%v: %s", l, raw)
		}
	}
}

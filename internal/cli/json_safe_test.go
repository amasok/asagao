package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/amasok/asagao/internal/termsafe"
)

// --json output escapes what JSON leaves raw (DEL, the C1 controls, bidi), so an error or a
// commit's subject from outside cannot drive the terminal; the values do not change
// (Issue #201).
func TestPrintJSONEscapesControlCharacters(t *testing.T) {
	const evil = "sync failed: \u009b2J\u009d52;c;x\u0007‮name\x7f"
	var b bytes.Buffer
	a := &app{jsonOut: &b}
	in := map[string]any{"error": evil, "n": 1}
	if err := a.printJSON(in); err != nil {
		t.Fatal(err)
	}
	if !termsafe.Safe(b.String()) {
		t.Errorf("printJSON wrote control characters: %q", b.String())
	}
	var back map[string]any
	if err := json.Unmarshal(b.Bytes(), &back); err != nil || back["error"] != evil {
		t.Errorf("the value changed: %v %q", err, back["error"])
	}

	b.Reset()
	raw, _ := json.MarshalIndent(in, "", "  ")
	if err := writeSafeJSON(&b, raw); err != nil {
		t.Fatal(err)
	}
	if !termsafe.Safe(b.String()) || !bytes.HasSuffix(b.Bytes(), []byte("}\n")) {
		t.Errorf("writeSafeJSON = %q", b.String())
	}
}

package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/asana"
	"github.com/amasok/asagao/internal/config"
)

// The tag colors (Issue #268) are not in the CLI's --json output.
func TestTagColorsNotInCLIJSON(t *testing.T) {
	viewsCLIEnv(t)
	ctx := context.Background()
	st, err := openStore(t, ctx, filepath.Join(config.DataDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTags(ctx, []asana.Tag{{GID: "501", Name: "急ぎ", Color: "dark-red", Workspace: &asana.Ref{GID: "9"}}}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, args := range [][]string{
		{"--json", "task", "list", "--assignee", "any"},
		{"--json", "task", "get", "101"},
		{"--json", "task", "show", "101"},
	} {
		out, err := runCLI(t, args...)
		if err != nil {
			if strings.Contains(err.Error(), "unknown command") {
				continue
			}
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !strings.Contains(out, "急ぎ") {
			t.Fatalf("%v: no tag in %s", args, out)
		}
		low := strings.ToLower(out)
		if strings.Contains(low, "tag_colors") || strings.Contains(low, "tagcolors") || strings.Contains(low, "dark-red") {
			t.Errorf("%v: tag colors in %s", args, out)
		}
	}
}

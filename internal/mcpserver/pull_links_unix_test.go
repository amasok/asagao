//go:build unix

package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amasok/asagao/internal/privfile"
	"github.com/amasok/asagao/internal/readmodel"
	"github.com/amasok/asagao/internal/wire"
)

// list_pull_request_links with out writes every pair to the file and returns only total
// and path (Issue #266, design 3 章); without --out-dir, out is refused before reading.
func TestListPullRequestLinksOut(t *testing.T) {
	ctx := context.Background()
	st := reviewsSeed(t)
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d, err := privfile.OpenDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := wire.UseCases(st)
	cs := connect(t, &Server{app: u.ForAgents(), OutDir: d})
	var out PullLinksOutput
	res := call(t, cs, "list_pull_request_links", map[string]any{"out": "links.json"}, &out)
	if res.IsError {
		t.Fatal(toolError(res))
	}
	if out.Links != nil || out.Total != 1 || out.Path != filepath.Join(d.Path(), "links.json") {
		t.Fatalf("out: %+v", out)
	}
	b, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	var got []readmodel.PullLinkPair
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want, _ := u.Query().PullLinkIndex(ctx, nil)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("file %+v, want %+v", got, want)
	}
	for _, bad := range []string{"../x.json", "x.txt"} {
		if res := call(t, cs, "list_pull_request_links", map[string]any{"out": bad}, nil); !res.IsError {
			t.Errorf("out %q was taken", bad)
		}
	}
	cs = connect(t, &Server{app: u.ForAgents()})
	if res := call(t, cs, "list_pull_request_links", map[string]any{"out": "links.json"}, nil); !res.IsError {
		t.Error("out without --out-dir was taken")
	}
}

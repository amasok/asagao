package mcpserver

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/asagao/internal/config"
	"github.com/amasok/asagao/internal/wire"
)

// get_attachment shows an image that is not recorded under any task (copied from a task
// that is not in the cache) from the downloaded file. (#42)
func TestGetAttachmentOfImageCopiedFromAnotherTask(t *testing.T) {
	for _, k := range []string{"XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	st := seed(t)
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	path := filepath.Join(config.CacheDir(), "attachments", "77-copy.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(nil, localSyncer(st))})
	var out AttachmentOutput
	res := call(t, cs, "get_attachment", map[string]any{"gid": "77", "task_gid": "t1"}, &out)
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("result = %s", toolError(res))
	}
	if ic, ok := res.Content[0].(*mcp.ImageContent); !ok || !bytes.Equal(ic.Data, buf.Bytes()) {
		t.Fatalf("first content should be the image: %T", res.Content[0])
	}
	if out.Name != "copy.png" || !out.IsImage || out.LocalPath != path {
		t.Fatalf("output = %+v", out)
	}
	if _, err := st.GetAttachment(context.Background(), "77"); err == nil {
		t.Fatal("should not be recorded under the task")
	}
}

// An image over the limit is not read into memory to say so: what it is and its size are
// said, and nothing of it is returned. One of just the limit is.
func TestGetAttachmentTooLargeIsNotRead(t *testing.T) {
	for _, k := range []string{"XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	st := seed(t)
	dir := filepath.Join(config.CacheDir(), "attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var head bytes.Buffer
	_ = png.Encode(&head, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	const huge = 256 << 20
	for name, size := range map[string]int64{"77-huge.png": huge, "78-over.png": maxImageBytes + 1, "79-edge.png": maxImageBytes} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, head.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, size); err != nil { // (sparse: it takes no room)
			t.Fatal(err)
		}
	}
	cs := connectAsEn(t, &Server{app: wire.AgentUseCases(st), Remote: remoteFor(nil, localSyncer(st))}, "test")
	get := func(gid string) (*mcp.CallToolResult, AttachmentOutput) {
		var out AttachmentOutput
		res := call(t, cs, "get_attachment", map[string]any{"gid": gid, "task_gid": "t1"}, &out)
		if res.IsError {
			t.Fatalf("%s: %s", gid, toolError(res))
		}
		return res, out
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, out := get("77")
	runtime.ReadMemStats(&after)
	if want := fmt.Sprintf("not returned inline (image/png, %d bytes); open local_path instead", huge); out.Note != want {
		t.Errorf("note = %q, want %q", out.Note, want)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > huge/4 {
		t.Errorf("%d bytes allocated for a file of %d", got, huge)
	}
	if _, out := get("78"); !strings.Contains(out.Note, fmt.Sprintf("image/png, %d bytes", maxImageBytes+1)) {
		t.Errorf("one byte over: %q", out.Note)
	}
	res, out := get("79")
	if ic, ok := res.Content[0].(*mcp.ImageContent); !ok || len(ic.Data) != maxImageBytes || out.Note != "" {
		t.Errorf("the limit: %T, note %q", res.Content[0], out.Note)
	}
}

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #271: a view's columns are written in order and read back; ["none"] stays; a view
// without columns writes no key, and a file without the key (an older one) is read.
func TestViewFileColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	want := []readmodel.SavedView{
		{Project: "1209", Name: "今日", Status: "due_week", Columns: []string{"tags", "field:1209876543210"}},
		{Project: "1209", Name: "素", Columns: []string{"none"}},
		{Project: "1209", Name: "決めない"},
	}
	if err := f.SaveViews(want); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(b), "[[view]]")
	if len(parts) != 4 || !strings.Contains(parts[1], "columns = ['tags', 'field:1209876543210']") ||
		!strings.Contains(parts[2], "columns = ['none']") || strings.Contains(parts[3], "columns") {
		t.Fatalf("written:\n%s", b)
	}
	got, err := f.LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}

	old := filepath.Join(t.TempDir(), "views.toml")
	if err := os.WriteFile(old, []byte("[[view]]\nproject = \"1209\"\nname = \"古い\"\nmode = \"board\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = ViewFile{Path: old}.LoadViews()
	if err != nil || len(got) != 1 || got[0].Columns != nil || got[0].Mode != "board" {
		t.Fatalf("old file: %+v %v", got, err)
	}
}

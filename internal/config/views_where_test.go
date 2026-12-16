package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/readmodel"
)

// Issue #270: a view's where is written and read back; its default ("all", Compact makes
// it empty) is not written, so that the file is read by the asagao before where.
func TestViewFileWhere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "views.toml")
	f := ViewFile{Path: path}
	want := []readmodel.SavedView{
		{Project: "1209", Name: "手元のメモ", Mode: "board", Where: "local"},
		readmodel.SavedView{Project: "1209", Name: "両方", Where: "all"}.Compact(),
	}
	if err := f.SaveViews(want); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(b), "[[view]]")
	if len(parts) != 3 || !strings.Contains(parts[1], `where = 'local'`) || strings.Contains(parts[2], "where") {
		t.Fatalf("written:\n%s", b)
	}
	got, err := f.LoadViews()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, want)
	}
}

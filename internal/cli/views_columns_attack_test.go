package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// Bad columns from the command line write nothing and the error carries no control
// characters, however big the value is.
func TestViewsSaveColumnsAttack(t *testing.T) {
	viewsCLIEnv(t)
	if out, err := runCLI(t, "views", "save", "ok", "--project", "新居", "--column", "FIELD:x"); err == nil {
		t.Fatalf("field x is not in the project: %s", out)
	}
	if _, err := os.Stat(config.ViewsFilePath()); err == nil {
		t.Fatal("a refused view created the file")
	}
	many := []string{"views", "save", "many", "--project", "新居"}
	for range 200 {
		many = append(many, "--column", "due")
	}
	for name, args := range map[string][]string{
		"200 columns": many,
		"escape":      {"views", "save", "e", "--project", "新居", "--column", "field:\x1b]0;pwn\x07"},
		"big":         {"views", "save", "b", "--project", "新居", "--column", "field:" + strings.Repeat("x", 1<<20)},
		"utf8":        {"views", "save", "u", "--project", "新居", "--column", "\xff\xfe"},
		"empty":       {"views", "save", "m", "--project", "新居", "--column", ""},
		"spaced":      {"views", "save", "s", "--project", "新居", "--column", "field: x"},
	} {
		out, err := runCLI(t, args...)
		if err == nil {
			t.Errorf("%s: accepted\n%s", name, out)
			continue
		}
		if msg := err.Error(); strings.ContainsAny(msg, "\x1b\x07\xff") || len(msg) > 1000 {
			t.Errorf("%s: unsafe or long error (%d bytes) %q", name, len(msg), msg)
		}
	}
	if _, err := os.Stat(config.ViewsFilePath()); err == nil {
		t.Error("a refused view created the file")
	}
}

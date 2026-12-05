package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

func loadPRField(t *testing.T, body string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("ASANA_CLIENT_ID", "")
	if err := os.MkdirAll(filepath.Join(dir, appName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FilePath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	return cfg.GitHub.PRField, err
}

// [github] pr_field: up to 100 characters (not bytes), no line break or control character,
// valid UTF-8.
func TestValidateGitHubPRFieldAttack(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		ok    bool
	}{
		{"empty", "", true},
		{"name", "PR", true},
		{"gid", "1204567890123456", true},
		{"100 characters", strings.Repeat("a", settings.MaxPRFieldLen), true},
		{"101 characters", strings.Repeat("a", settings.MaxPRFieldLen+1), false},
		{"100 multi-byte characters", strings.Repeat("あ", settings.MaxPRFieldLen), true},
		{"101 multi-byte characters", strings.Repeat("あ", settings.MaxPRFieldLen+1), false},
		{"emoji 100", strings.Repeat("😀", settings.MaxPRFieldLen), true},
		{"line feed", "PR\nx", false},
		{"carriage return", "PR\rx", false},
		{"tab", "PR\tx", false},
		{"escape", "PR\x1b[31m", false},
		{"nul", "PR\x00", false},
		{"delete", "PR\x7f", false},
		{"c1 control", "PR\u0085", false},
		{"invalid utf-8", "PR\xff", false},
		{"spaces inside", "Pull Requests", true},
		{"only spaces", "   ", true},
	} {
		err := validateGitHub(settings.GitHubConfig{Token: "store", PRField: tc.field})
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err != nil && strings.ContainsAny(err.Error(), "\x1b\x00\n") {
			t.Errorf("%s: the error echoes the value: %q", tc.name, err)
		}
	}
}

// Through the config file: quoted and escaped forms.
func TestLoadPRFieldAttack(t *testing.T) {
	if got, err := loadPRField(t, "[github]\npr_field = \"Links\"\n"); err != nil || got != "Links" {
		t.Errorf("name: %q %v", got, err)
	}
	if got, err := loadPRField(t, "[github]\npr_field = \"1204567890123456\"\n"); err != nil || got != "1204567890123456" {
		t.Errorf("gid: %q %v", got, err)
	}
	for name, body := range map[string]string{
		"escaped line break": "[github]\npr_field = \"a\\nb\"\n",
		"escaped escape":     "[github]\npr_field = \"a\\u001bb\"\n",
		"escaped nul":        "[github]\npr_field = \"a\\u0000b\"\n",
		"101":                "[github]\npr_field = \"" + strings.Repeat("x", 101) + "\"\n",
		"multi-line string":  "[github]\npr_field = \"\"\"a\nb\"\"\"\n",
	} {
		if _, err := loadPRField(t, body); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The setting's name: the default when empty.
	if n := (settings.GitHubConfig{}).PRFieldName(); n != settings.DefaultPRField {
		t.Errorf("default %q", n)
	}
}

// The README of the setting says "numbers only: a gid"; written without quotes (a TOML
// integer, as client_id may be) it should load too.
func TestLoadPRFieldUnquotedGID(t *testing.T) {
	got, err := loadPRField(t, "[github]\npr_field = 1204567890123456\n")
	if err != nil || got != "1204567890123456" {
		t.Errorf("unquoted gid: %q %v", got, err)
	}
}

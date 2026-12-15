//go:build unix

package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/settings"
)

func exchangeAsker(t *testing.T, dir string) error {
	t.Helper()
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: dir}}, false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Ask(context.Background(), "q")
	return err
}

func TestAskerExchangeDirRefusedFolders(t *testing.T) {
	base := t.TempDir()
	mk := func(rel string, mode os.FileMode) string {
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	repo := mk("repo", 0o700)
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"git":         repo,
		"hidden":      mk(".hidden", 0o700),
		"inHidden":    mk(".cfg/x", 0o700),
		"group-write": mk("gw", 0o770),
		"other-write": mk("ow", 0o707),
		"missing":     filepath.Join(base, "none"),
	}
	for name, dir := range cases {
		err := exchangeAsker(t, dir)
		if err == nil || !strings.Contains(err.Error(), "[agent] exchange_dir のフォルダ") {
			t.Errorf("%s: %v", name, err)
		}
		if ents, _ := os.ReadDir(dir); name != "missing" {
			for _, e := range ents {
				if strings.HasPrefix(e.Name(), "ask-") {
					t.Errorf("%s: question written: %s", name, e.Name())
				}
			}
		}
	}
}

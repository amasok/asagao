package wire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/asagao/internal/config"
)

// Issue #246 段 1: reloadApproval, read at each call of the agents' entry points: required when
// the settings say so, when they cannot be read or are wrong (with the error), or when others can
// write them; off with no file or a safe "off".
func TestApprovalAttackReloadApproval(t *testing.T) {
	cases := []struct {
		name     string
		body     *string
		perm     os.FileMode
		required bool
		wantErr  bool
	}{
		{"no file", nil, 0, false, false},
		{"off", ptrTo("[write]\napproval = \"off\"\n"), 0o600, false, false},
		{"required", ptrTo("[write]\napproval = \"required\"\n"), 0o600, true, false},
		{"off, group-writable", ptrTo("[write]\napproval = \"off\"\n"), 0o660, true, false},
		{"broken", ptrTo("[write\n"), 0o600, true, true},
		{"wrong value", ptrTo("[write]\napproval = \"no\"\n"), 0o600, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			if c.body != nil {
				if err := os.MkdirAll(filepath.Dir(config.FilePath()), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(config.FilePath(), []byte(*c.body), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(config.FilePath(), c.perm); err != nil {
					t.Fatal(err)
				}
			}
			got, err := reloadApproval()
			if got != c.required || (err != nil) != c.wantErr {
				t.Fatalf("required = %v, err = %v", got, err)
			}
		})
	}
}

func ptrTo[T any](v T) *T { return &v }

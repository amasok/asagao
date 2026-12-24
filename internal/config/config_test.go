package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantID, wantStore string
	}{
		{"quoted client_id", "[auth]\nclient_id = \"1220505655375676\"\n", "1220505655375676", TokenStoreKeychain},
		{"unquoted client_id", "[auth]\nclient_id = 1220505655375676\ntoken_store = \"1password\"\n", "1220505655375676", TokenStore1Password},
		{"no auth section", "[sync]\ncompleted_days = 3\n", "", TokenStoreKeychain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", dir)
			t.Setenv("ASANA_CLIENT_ID", "")
			if err := os.MkdirAll(filepath.Join(dir, appName), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(FilePath(), []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Auth.ClientID != tc.wantID || cfg.Auth.TokenStore != tc.wantStore {
				t.Fatalf("got client_id=%q token_store=%q", cfg.Auth.ClientID, cfg.Auth.TokenStore)
			}
			// Defaults survive a partial file.
			if cfg.Auth.RedirectPort != 8976 || cfg.Auth.OnePassword.Vault != "Private" {
				t.Fatalf("defaults lost: %+v", cfg.Auth)
			}
		})
	}
}

func TestKeysAndTheme(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.MkdirAll(filepath.Join(dir, appName), 0o700)
	write := func(body string) {
		if err := os.WriteFile(FilePath(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("[ui]\ntheme = \"dark\"\naccent = \"#7aa2f7\"\n[keys]\ncomplete = \"d\"\ndue = [\"D\", \"ctrl+t\"]\n")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := cfg.KeyBindings()
	if cfg.UI.Theme != "dark" || cfg.UI.Accent != "#7aa2f7" || keys["complete"][0] != "d" || len(keys["due"]) != 2 {
		t.Fatalf("cfg = %+v keys = %v", cfg.UI, keys)
	}
	write("[ui]\ntheme = \"blue\"\n")
	if _, err := Load(); err == nil {
		t.Fatal("unknown theme should fail")
	}
	write("[keys]\ncomplete = 1\n")
	if _, err := Load(); err == nil {
		t.Fatal("non-string key should fail")
	}
}

// loadWith writes body as the config file (nil: no file) and loads it.
func loadWith(t *testing.T, body *string) (Config, error) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if body != nil {
		if err := os.MkdirAll(filepath.Join(dir, appName), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(FilePath(), []byte(*body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Load()
}

func TestValidate(t *testing.T) {
	t.Setenv("ASANA_CLIENT_ID", "")
	for _, tc := range []struct {
		body    string
		errPart string // "" = valid
	}{
		{"[auth]\nredirect_port = 1\n", ""},
		{"[auth]\nredirect_port = 65535\n", ""},
		{"[auth]\nredirect_port = 0\n", "auth.redirect_port"},
		{"[auth]\nredirect_port = -1\n", "auth.redirect_port"},
		{"[auth]\nredirect_port = 65536\n", "auth.redirect_port"},
		{"[auth]\ntoken_store = \"keychain\"\n", ""},
		{"[auth]\ntoken_store = \"1password\"\n", ""},
		{"[auth]\ntoken_store = \"file\"\n", ""},
		{"[auth]\ntoken_store = \"vault\"\n", "auth.token_store"},
		{"[auth]\ntoken_store = \"\"\n", "auth.token_store"},
		{"[auth]\ntoken_store = \"Keychain\"\n", "auth.token_store"},
		{"[ui]\nimage_protocol = \"auto\"\n", ""},
		{"[ui]\nimage_protocol = \"iterm\"\n", ""},
		{"[ui]\nimage_protocol = \"kitty\"\n", ""},
		{"[ui]\nimage_protocol = \"open\"\n", ""},
		{"[ui]\nimage_protocol = \"sixel\"\n", "ui.image_protocol"},
		{"[ui]\nimage_protocol = \"\"\n", "ui.image_protocol"},
		{"[ui]\ninline_images = \"on\"\n", ""},
		{"[ui]\ninline_images = \"off\"\n", ""},
		{"[ui]\ninline_images = \"yes\"\n", "ui.inline_images"},
		{"[ui]\ntheme = \"\"\n", ""},
		{"[ui]\ntheme = \"auto\"\n", ""},
		{"[ui]\ntheme = \"light\"\n", ""},
		{"[ui]\ntheme = \"blue\"\n", "ui.theme"},
		// [ui] keymap (#326)
		{"[ui]\nkeymap = \"\"\n", ""},
		{"[ui]\nkeymap = \"verbs\"\n", ""},
		{"[ui]\nkeymap = \"classic\"\n", ""}, // (gone, but who has it written still starts)
		{"[ui]\nkeymap = \"vim\"\n", `ui.keymap: unknown value "vim" (want verbs)`},
		// [ui] language (#184)
		{"[ui]\nlanguage = \"\"\n", ""},
		{"[ui]\nlanguage = \"auto\"\n", ""},
		{"[ui]\nlanguage = \"ja\"\n", ""},
		{"[ui]\nlanguage = \"en\"\n", ""},
		{"[ui]\nlanguage = \"fr\"\n", `ui.language: unknown value "fr" (want auto, ja or en)`},
		{"[ui]\nlanguage = \"JA\"\n", "ui.language"},
		{"[keys]\ndue = [\"D\", 2]\n", "keys.due"},
		{"[keys]\ndue = {a = \"b\"}\n", "keys.due"},
		// A control character in a key reaches the terminal through the header and the help
		// (#308): C0, DEL and C1, in a string or a list; the error quotes the key.
		{"[keys]\nlist_zoom = \"\\u001b]0;x\\u0007\"\n", `keys.list_zoom: key "\x1b]0;x\a" has a control character`},
		{"[keys]\ndue = [\"D\", \"a\\u007f\"]\n", `keys.due: key "a\x7f"`},
		{"[keys]\ncomplete = \"\\u009b\"\n", `keys.complete: key "\u009b"`},
		{"[keys]\ncomplete = \"\\t\"\n", "keys.complete"},
		{"[keys]\n\"a\\u001bb\" = \"\\u001b\"\n", `keys."a\x1bb": key "\x1b"`},
		// and what termsafe takes out besides: bidi controls, the line separators, tags
		{"[keys]\ncomplete = \"a\\u202eb\"\n", `keys.complete: key "a\u202eb" has a control character`},
		{"[keys]\ncomplete = [\"x\", \"\\u2028\"]\n", `keys.complete: key "\u2028"`},
		{"[keys]\ncomplete = \"\\U000E0041\"\n", `keys.complete: key "\U000e0041"`},
		{"[keys]\n\"a\\u202eb\" = \"x\\u2066\"\n", `keys."a\u202eb": key "x\u2066"`},
		{"[keys]\nlist_zoom = [\"\", \"ctrl+w\", \"あ\"]\n", ""},
		{"[auth\n", "parse "},
		// [github] (#104)
		{"[github]\ntoken = \"gh\"\nrepos = [\"amasok/asagao\", \"a-b/c.d_e-f\"]\ninvolves = false\n", ""},
		{"[github]\ntoken = \"store\"\n", ""},
		{"[github]\ntoken = \"pat\"\n", "github.token"},
		{"[github]\ntoken = \"\"\n", "github.token"},
		{"[github]\nrepos = [\"asagao\"]\n", "github.repos"},
		{"[github]\nrepos = [\"a/b/c\"]\n", "github.repos"},
		{"[github]\nrepos = [\"a/..\"]\n", "github.repos"},
		{"[github]\nrepos = [\"a/b c\"]\n", "github.repos"},
		{"[github]\nrepos = [\"a/b\\u001b[2J\"]\n", "github.repos"},
		{"[github]\nrepos = [\"" + strings.Repeat("o", 40) + "/r\"]\n", "github.repos"},
		{"[github]\nrepos = [" + strings.Repeat("\"o/r\",", 30) + "]\n", ""},
		{"[github]\nrepos = [" + strings.Repeat("\"o/r\",", 31) + "]\n", "github.repos"},
		// [github] projects (#105)
		{"[github]\nprojects = [\"amasok/1\", \"my-org/123456789\", \"o/007\"]\n", ""},
		{"[github]\nprojects = [\"amasok\"]\n", "github.projects"},
		{"[github]\nprojects = [\"amasok/0\"]\n", "github.projects"},
		{"[github]\nprojects = [\"amasok/000\"]\n", "github.projects"},
		{"[github]\nprojects = [\"amasok/-1\"]\n", "github.projects"},
		{"[github]\nprojects = [\"amasok/1234567890\"]\n", "github.projects"},
		{"[github]\nprojects = [\"a.b/1\"]\n", "github.projects"},
		{"[github]\nprojects = [\"a/1\\u001b[2J\"]\n", "github.projects"},
		{"[github]\nprojects = [\"" + strings.Repeat("o", 40) + "/1\"]\n", "github.projects"},
		{"[github]\nprojects = [\"Amasok/1\", \"amasok/1\"]\n", "twice"},
		{"[github]\nprojects = [" + strings.Repeat("\"o/1\",", 10) + "]\n", "github.projects"}, // twice, too
		{"[github]\nprojects = [\"o/1\",\"o/2\",\"o/3\",\"o/4\",\"o/5\",\"o/6\",\"o/7\",\"o/8\",\"o/9\",\"o/10\"]\n", ""},
		{"[github]\nprojects = [\"o/1\",\"o/2\",\"o/3\",\"o/4\",\"o/5\",\"o/6\",\"o/7\",\"o/8\",\"o/9\",\"o/10\",\"o/11\"]\n", "github.projects"},
	} {
		body := tc.body
		_, err := loadWith(t, &body)
		switch {
		case tc.errPart == "" && err != nil:
			t.Errorf("%q: unexpected error %v", tc.body, err)
		case tc.errPart != "" && (err == nil || !strings.Contains(err.Error(), tc.errPart)):
			t.Errorf("%q: err = %v, want one mentioning %q", tc.body, err, tc.errPart)
		}
	}
}

func TestLoadWithoutFile(t *testing.T) {
	t.Setenv("ASANA_CLIENT_ID", "")
	cfg, err := loadWith(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	if cfg.Auth.RedirectPort != want.Auth.RedirectPort || cfg.Auth.TokenStore != want.Auth.TokenStore ||
		cfg.Sync.CompletedDays != 14 || cfg.UI.ImageProtocol != "auto" || cfg.UI.InlineImages != "auto" || cfg.Auth.ClientID != "" {
		t.Fatalf("cfg = %+v, want defaults", cfg)
	}
}

func TestClientIDFromEnv(t *testing.T) {
	t.Setenv("ASANA_CLIENT_ID", "999")
	body := "[auth]\nclient_id = \"111\"\n"
	if cfg, err := loadWith(t, &body); err != nil || cfg.Auth.ClientID != "999" {
		t.Fatalf("env should override the file: %q, %v", cfg.Auth.ClientID, err)
	}
	if cfg, err := loadWith(t, nil); err != nil || cfg.Auth.ClientID != "999" {
		t.Fatalf("env without a file: %q, %v", cfg.Auth.ClientID, err)
	}
	// The override does not skip validation.
	bad := "[auth]\nredirect_port = 0\n"
	if _, err := loadWith(t, &bad); err == nil {
		t.Fatal("invalid config with ASANA_CLIENT_ID should still fail")
	}
	t.Setenv("ASANA_CLIENT_ID", "")
	if cfg, err := loadWith(t, &body); err != nil || cfg.Auth.ClientID != "111" {
		t.Fatalf("empty env should keep the file value: %q, %v", cfg.Auth.ClientID, err)
	}
}

func TestDirs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/conf")
	t.Setenv("XDG_DATA_HOME", "/x/data")
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	if got := ConfigDir(); got != filepath.Join("/x/conf", appName) {
		t.Errorf("ConfigDir = %q", got)
	}
	if got := DataDir(); got != filepath.Join("/x/data", appName) {
		t.Errorf("DataDir = %q", got)
	}
	if got := CacheDir(); got != filepath.Join("/x/cache", appName) {
		t.Errorf("CacheDir = %q", got)
	}
	if got := FilePath(); got != filepath.Join("/x/conf", appName, "config.toml") {
		t.Errorf("FilePath = %q", got)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	if got := ConfigDir(); got != filepath.Join(home, ".config", appName) {
		t.Errorf("ConfigDir fallback = %q", got)
	}
	if got := DataDir(); got != filepath.Join(home, ".local", "share", appName) {
		t.Errorf("DataDir fallback = %q", got)
	}
}

func TestMCPUploadDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := Default()
	if err := parse([]byte("[mcp]\nupload_dirs = [\"~/Documents/receipts\", \"/srv/share/\", \"~\"]\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := validate(cfg); err != nil {
		t.Fatal(err)
	}
	got := cfg.MCP.ExpandedUploadDirs()
	want := []string{filepath.Join(home, "Documents", "receipts"), "/srv/share", home}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("upload_dirs = %v, want %v", got, want)
	}
	cfg.MCP.UploadDirs = []string{"Downloads"}
	if err := validate(cfg); err == nil || !strings.Contains(err.Error(), "mcp.upload_dirs") {
		t.Fatalf("a relative folder should be refused: %v", err)
	}
}

// [mcp] tools (Issue #314): not written is nil (core then), written empty is an empty list
// (refused when the server starts), and the values are kept as written.
func TestMCPTools(t *testing.T) {
	for _, tc := range []struct {
		toml string
		want []string // nil: not set
	}{
		{"[mcp]\nupload_dirs = []\n", nil},
		{"", nil},
		{"[mcp]\ntools = []\n", []string{}},
		{"[mcp]\ntools = [\"core\", \"time,view\"]\n", []string{"core", "time,view"}},
	} {
		cfg := Default()
		if err := parse([]byte(tc.toml), &cfg); err != nil {
			t.Fatal(err)
		}
		got := cfg.MCP.Tools
		if (got == nil) != (tc.want == nil) || got != nil && strings.Join(*got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%q: tools = %v, want %v", tc.toml, got, tc.want)
		}
	}
}

// The default 1Password item falls back to the one of the former name; an item set in
// config.toml (whatever its name) does not.
func TestOnePasswordLegacyItem(t *testing.T) {
	for _, tc := range []struct{ name, body, wantItem, wantLegacy string }{
		{"no config", "", "asagao", LegacyAppName},
		{"other settings", "[auth.onepassword]\nvault = \"Work\"\n", "asagao", LegacyAppName},
		{"item set", "[auth.onepassword]\nitem = \"my-asana\"\n", "my-asana", ""},
		{"item set to the new name", "[auth.onepassword]\nitem = \"asagao\"\n", "asagao", ""},
		{"item set to the old name", "[auth.onepassword]\nitem = \"asana-tui\"\n", "asana-tui", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", dir)
			if tc.body != "" {
				if err := os.MkdirAll(filepath.Join(dir, appName), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(FilePath(), []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if op := cfg.Auth.OnePassword; op.Item != tc.wantItem || op.LegacyItem != tc.wantLegacy {
				t.Errorf("item %q legacy %q, want %q %q", op.Item, op.LegacyItem, tc.wantItem, tc.wantLegacy)
			}
		})
	}
}

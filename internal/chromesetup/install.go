package chromesetup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/privfile"
)

// What is in the folder given to Install, <data>/chrome.
const (
	scriptName   = "host"
	extensionDir = "extension"
)

// ExtensionPath is the folder of the extension's files in dir, which the user gives Chrome.
func ExtensionPath(dir string) string { return filepath.Join(dir, extensionDir) }

// maxFile is the most that is read of a script or a setting: more is not asagao's.
const maxFile = 64 << 10

// scriptEnv are the variables the script sets, when they were set for the install: a
// browser started from the desktop does not have the shell's, and would read another store.
var scriptEnv = []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"}

// setting is the file that names the script to Chrome (a native messaging host's manifest).
type setting struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	AllowedOrigins []string `json:"allowed_origins"`
}

func newSetting(dir, origin string) setting {
	return setting{Name: HostName, Description: "asagao, for its Chrome extension", Path: filepath.Join(dir, scriptName),
		Type: "stdio", AllowedOrigins: []string{origin}}
}

// Install lets b call asagao: it writes the extension's files and the script in dir, then
// b's setting, last, so that a first install that fails half way lets nothing be called. The
// script starts the asagao at target for origin, the only extension allowed. dir must be a
// folder only the user may use (webctl.PrivateSubdir): who can write there can have Chrome
// start anything. Again, it writes the same again.
func Install(b Browser, dir, target, origin string) error {
	file, err := HostFile(b)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(dir) {
		return i18n.Errorf(tNotAbs, dir)
	}
	env := map[string]string{}
	for _, k := range scriptEnv {
		if v := os.Getenv(k); filepath.IsAbs(v) {
			env[k] = v
		}
	}
	sh, err := script(target, env)
	if err != nil {
		return err
	}
	if !plainPath(dir) {
		return i18n.Errorf(tBadPath, dir)
	}
	if err := writeExtension(ExtensionPath(dir)); err != nil {
		return err
	}
	if err := privfile.WriteExecutable(filepath.Join(dir, scriptName), sh); err != nil {
		return err
	}
	return writeSetting(file, newSetting(dir, origin))
}

// writeExtension writes the extension's files in dir, the one that says which they are last.
func writeExtension(dir string) error {
	b := theBundle()
	if err := mkdir(dir); err != nil {
		return err
	}
	for _, d := range b.dirs {
		if err := mkdir(filepath.Join(dir, filepath.FromSlash(d))); err != nil {
			return err
		}
	}
	for _, name := range b.names {
		if err := privfile.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), b.files[name]); err != nil {
			return err
		}
	}
	_, dirs := written()
	for i, d := range dirs {
		dirs[i] = filepath.Join(dir, filepath.FromSlash(d))
	}
	if err := noLinks(dirs); err != nil {
		return err
	}
	for _, name := range formerFiles {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(name))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return privfile.WriteFile(filepath.Join(dir, buildFile), buildJS(b.hash))
}

// mkdir makes the folder path (0700), or checks that what is there is one and no link.
func mkdir(path string) error {
	err := os.Mkdir(path, 0o700)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	if fi, err := os.Lstat(path); err != nil {
		return err
	} else if !fi.IsDir() {
		return i18n.Errorf(tNotDir, path)
	}
	return nil
}

func writeSetting(file string, s setting) error {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Stat(dir); err != nil {
		return err
	} else if fi.Mode().Perm()&0o022 != 0 {
		return i18n.Errorf(tOpenDir, dir)
	}
	return privfile.WriteFile(file, out.Bytes())
}

const (
	scriptHead = "#!/bin/sh\n# Written by \"asagao chrome install\". Do not edit: it is written again.\n"
	scriptTail = " chrome host \"$@\"\n"
)

// script is the script that starts the asagao at target, with env (names of scriptEnv).
func script(target string, env map[string]string) ([]byte, error) {
	if !filepath.IsAbs(target) {
		return nil, i18n.Errorf(tNotAbs, target)
	}
	var out strings.Builder
	out.WriteString(scriptHead)
	for _, k := range scriptEnv {
		v, ok := env[k]
		if !ok {
			continue
		}
		if !plainPath(v) {
			return nil, i18n.Errorf(tBadPath, v)
		}
		out.WriteString("export " + k + "=" + quote(v) + "\n")
	}
	if !plainPath(target) {
		return nil, i18n.Errorf(tBadPath, target)
	}
	out.WriteString("exec " + quote(target) + scriptTail)
	return []byte(out.String()), nil
}

// plainPath reports whether path can be written in the script and in the setting's JSON.
func plainPath(path string) bool {
	return utf8.ValidString(path) && !strings.ContainsAny(path, "\n\r\x00")
}

// quote is s as one word of the shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// scriptTarget is the asagao the script b starts; false when script did not write b.
func scriptTarget(b []byte) (string, bool) {
	rest, ok := strings.CutPrefix(string(b), scriptHead)
	if !ok {
		return "", false
	}
	env := map[string]string{}
	for {
		line, after, _ := strings.Cut(rest, "\n")
		def, ok := strings.CutPrefix(line, "export ")
		if !ok {
			break
		}
		k, v, _ := strings.Cut(def, "=")
		env[k], rest = unquote(v), after
	}
	word, _ := strings.CutPrefix(strings.TrimSuffix(rest, scriptTail), "exec ")
	target := unquote(word)
	again, err := script(target, env)
	return target, err == nil && bytes.Equal(again, b)
}

// unquote undoes quote; what quote did not make gives something else than its like.
func unquote(s string) string {
	return strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(s, "'"), "'"), `'\''`, "'")
}

// readSmall reads the regular file at path, of at most maxFile bytes.
func readSmall(path string) ([]byte, fs.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxFile {
		return nil, fi, errNotOurs
	}
	b, err := os.ReadFile(path)
	return b, fi, err
}

// errNotOurs is a file asagao did not write.
var errNotOurs = errors.New("not written by asagao")

func readSetting(file string) (setting, error) {
	var s setting
	b, _, err := readSmall(file)
	if err != nil {
		return s, err
	}
	if json.Unmarshal(b, &s) != nil {
		return s, errNotOurs
	}
	return s, nil
}

// Removed is what Uninstall did.
type Removed struct {
	// Setting: the browser could call asagao, and cannot any more.
	Setting bool
	// Others are the browsers that still call asagao by the script in the folder: it and the
	// extension's files were left for them.
	Others []Browser
	// Left is the folder left as it has files asagao did not write ("": none).
	Left string
	// Elsewhere is another folder than the one given, which b's setting named and no
	// browser's does now ("": none): it was left as it is. It is what the setting said, and
	// may have any character but a newline.
	Elsewhere string
}

// Uninstall undoes Install: it removes b's setting and, when no other browser's names the
// script in dir, what Install wrote in dir. What is not there is no error, and what asagao
// did not write stays. Another folder the setting names (one of another XDG_DATA_HOME) is
// told, and not touched.
func Uninstall(b Browser, dir string) (Removed, error) {
	var r Removed
	file, err := HostFile(b)
	if err != nil {
		return r, err
	}
	switch fi, err := os.Lstat(file); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return r, err
	case !fi.Mode().IsRegular():
		return r, i18n.Errorf(tNotFile, file)
	default:
		s, _ := readSetting(file)
		if err := os.Remove(file); err != nil {
			return r, err
		}
		r.Setting = true
		r.Elsewhere = elsewhere(s.Path, dir)
	}
	for _, other := range Browsers {
		if other != b && uses(other, dir) {
			r.Others = append(r.Others, other)
		}
	}
	if len(r.Others) > 0 {
		return r, nil
	}
	r.Left, err = removeFiles(dir)
	return r, err
}

// elsewhere is the folder of script, the path of a setting that was removed, when it is
// there, is a data folder's (asagao/chrome) but not dir, and no browser's setting names it.
func elsewhere(script, dir string) string {
	d := filepath.Dir(script)
	if !filepath.IsAbs(script) || !plainPath(script) || filepath.Base(script) != scriptName || d == filepath.Clean(dir) {
		return ""
	}
	if filepath.Base(d) != "chrome" || filepath.Base(filepath.Dir(d)) != "asagao" {
		return ""
	}
	if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
		return ""
	}
	for _, b := range Browsers {
		if uses(b, d) {
			return ""
		}
	}
	return d
}

// uses reports whether b's setting names the script in dir, or cannot be read.
func uses(b Browser, dir string) bool {
	file, err := HostFile(b)
	if err != nil {
		return false
	}
	s, err := readSetting(file)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return s.Path == filepath.Join(dir, scriptName)
}

// noLinks refuses folders, the inner ones first, when one that is there is a link or a file.
func noLinks(folders []string) error {
	for i := len(folders) - 1; i >= 0; i-- { // through no link: the outer ones first
		fi, err := os.Lstat(folders[i])
		if err == nil && !fi.IsDir() {
			return i18n.Errorf(tNotDir, folders[i])
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// removeFiles removes what Install wrote in dir, and the folders this leaves empty; left is
// the first folder it does not. It goes through no link.
func removeFiles(dir string) (left string, err error) {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", i18n.Errorf(tNotDir, dir)
	}
	ext := ExtensionPath(dir)
	files, dirs := written()
	folders := []string{} // the inner ones first
	for _, d := range dirs {
		folders = append(folders, filepath.Join(ext, filepath.FromSlash(d)))
	}
	folders = append(folders, ext)
	if err := noLinks(folders); err != nil {
		return "", err
	}
	paths := []string{filepath.Join(dir, scriptName)}
	for _, f := range files {
		paths = append(paths, filepath.Join(ext, filepath.FromSlash(f)))
	}
	folders = append(folders, dir)
	for _, d := range folders { // what a write that was cut short left
		es, err := os.ReadDir(d)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		for _, e := range es {
			if strings.HasPrefix(e.Name(), privfile.TempPrefix) {
				paths = append(paths, filepath.Join(d, e.Name()))
			}
		}
	}
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	for _, d := range folders {
		es, err := os.ReadDir(d)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if len(es) > 0 {
			if left == "" {
				left = d
			}
			continue
		}
		if err := os.Remove(d); err != nil {
			return "", err
		}
	}
	return left, nil
}

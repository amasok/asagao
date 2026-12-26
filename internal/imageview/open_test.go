package imageview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/asagao/internal/i18n"
)

// fakeOpen records the commands OpenFiles would start.
func fakeOpen(t *testing.T, os string) *[]string {
	t.Helper()
	var cmds []string
	oldGOOS, oldStart, oldQ := goos, startCmd, quarantine
	t.Cleanup(func() { goos, startCmd, quarantine = oldGOOS, oldStart, oldQ })
	goos = os
	startCmd = func(name string, args ...string) error {
		cmds = append(cmds, name+" "+strings.Join(args, " "))
		return nil
	}
	quarantine = func(string) error { return nil }
	return &cmds
}

func file(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRisky(t *testing.T) {
	dir := t.TempDir()
	for name, want := range map[string]bool{
		"見積.pdf": false, "photo.PNG": false, "notes.txt": false, "README": false,
		"evil.terminal": true, "evil.TERMINAL": true, "evil.command": true, "x.webloc": true,
		"x.jar": true, "x.app": true, "x.sh": true, "x.pkg": true, "x.fileloc": true,
		"x.terminal.": true, "x.terminal ": true, "x.inetloc": true, "x.scpt": true,
		"x.webarchive": true, "x.afploc": true, "x.ftploc": true, "x.alfredworkflow": true,
		// connect to another computer
		"x.vncloc": true, "x.rdp": true, "x.RDP": true, "x.smbloc": true, "x.atloc": true, "x.vnc": true, "x.ica": true,
		"x.img": true, "x.sparseimage": true, "x.xip": true,
	} {
		if got := Risky(file(t, dir, name, 0o600)); got != want {
			t.Errorf("Risky(%q) = %v, want %v", name, got, want)
		}
	}
	for _, ext := range strings.Fields(`term cdr dvdr toast udif wflow provisionprofile internetconnect networkconnect
		webbookmark webhistory html htm xhtml svg mht mhtml HTML Svg caction dmgpart asif backupbundle nslloc sysprefex
		shtml xht xml ovpn flatpak vsix crx cer p12
		vmx utm pvm phtml rbw pm php php3 php4 js qtz dext dll so qlgenerator`) {
		if !Risky(file(t, dir, "x."+ext, 0o600)) {
			t.Errorf("Risky(x.%s) = false", ext)
		}
	}
	for _, ext := range strings.Fields("png jpg jpeg gif webp heic bmp tiff pdf txt md csv json docx xlsx pptx zip mp4 mov") {
		if Risky(file(t, dir, "x."+ext, 0o600)) {
			t.Errorf("Risky(x.%s) = true", ext)
		}
	}
	// macOS opens an executable file without extension in Terminal.
	if !Risky(file(t, dir, "run-me", 0o755)) {
		t.Error("an executable file must be risky")
	}
}

func TestOpenFilesRevealsRiskyFiles(t *testing.T) {
	dir := t.TempDir()
	pdf, term := file(t, dir, "a.pdf", 0o600), file(t, dir, "b.terminal", 0o600)

	cmds := fakeOpen(t, "darwin")
	revealed, err := OpenFiles(pdf, term)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"open " + pdf, "open -R " + term}
	if strings.Join(*cmds, "|") != strings.Join(want, "|") || len(revealed) != 1 || revealed[0] != term {
		t.Errorf("darwin: cmds %q revealed %v, want %q", *cmds, revealed, want)
	}

	cmds = fakeOpen(t, "linux")
	if _, err := OpenFiles(term, pdf); err != nil {
		t.Fatal(err)
	}
	want = []string{"xdg-open " + pdf, "xdg-open " + dir}
	if strings.Join(*cmds, "|") != strings.Join(want, "|") {
		t.Errorf("linux: cmds %q, want %q", *cmds, want)
	}
}

// A text can name any attachment as its image. One without an image's name is not opened in
// another application by itself: it is told, and opened when the user asks.
func TestNotAnImageIsNotOpenedByItself(t *testing.T) {
	dir := t.TempDir()
	pdf, heic := file(t, dir, "123-report.pdf", 0o600), file(t, dir, "124-IMG.HEIC", 0o600)
	external := func(i int) error { t.Errorf("image %d was opened", i); return nil }
	for _, protocol := range []string{ProtocolITerm, ProtocolKitty} {
		var out strings.Builder
		draw(i18n.Ja, &out, []string{pdf}, 0, protocol, Box{Cols: 80, Rows: 24}, external)
		if !strings.Contains(out.String(), "report.pdf: ") || !strings.Contains(out.String(), "o 外部ビューアで開く") {
			t.Errorf("%s: %q", protocol, out.String())
		}
	}

	cmds := fakeOpen(t, "darwin") // the terminals that show no image
	tiff := file(t, dir, "125-scan.TIFF", 0o600)
	if err := Run(i18n.Ja, []string{pdf, heic, tiff}, ProtocolOpen); err != nil {
		t.Fatal(err)
	}
	if want := []string{"open " + heic + " " + tiff, "open -R " + pdf}; !slices.Equal(*cmds, want) {
		t.Errorf("commands %q, want %q", *cmds, want)
	}
}

// Every file is quarantined before anything is opened; a failure opens nothing.
func TestOpenFilesQuarantinesFirst(t *testing.T) {
	dir := t.TempDir()
	cmds := fakeOpen(t, "darwin")
	var marked []string
	quarantine = func(p string) error { marked = append(marked, p); return nil }
	pdf := file(t, dir, "a.pdf", 0o600)
	if _, err := OpenFiles(pdf); err != nil || len(marked) != 1 || len(*cmds) != 1 {
		t.Fatalf("marked %v cmds %v err %v", marked, *cmds, err)
	}
	*cmds = nil
	quarantine = func(string) error { return os.ErrPermission }
	if _, err := OpenFiles(pdf); err == nil || len(*cmds) != 0 {
		t.Fatalf("quarantine failure must not open: cmds %v err %v", *cmds, err)
	}
}

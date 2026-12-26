package imageview

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func content(t *testing.T, dir, name, data string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func utf16le(s string) string {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

// On Linux the content can choose the application (Issue #458): what a browser would open,
// or what would run, is risky whatever the name says. macOS goes by the name.
func TestRiskyContentOnLinux(t *testing.T) {
	dir := t.TempDir()
	iso := make([]byte, isoOffset+5)
	copy(iso[isoOffset:], "CD001")
	risky := map[string]string{
		"page":             "<!DOCTYPE html><script>x</script>",
		"space":            "\n\n  <HTML><body>",
		"bom":              "\xef\xbb\xbf<html>",
		"late":             "hello\n" + strings.Repeat("a ", 1500) + "<ScRiPt\nsrc=x>",
		"link":             "see <a\n  href=\"x\">",
		"utf16":            utf16le("text <html><script>"),
		"nul":              "\x00\x01 <script>alert(1)</script>",
		"svg":              `<svg xmlns="http://www.w3.org/2000/svg" onload="x()"/>`,
		"xml":              `<?xml version="1.0"?><x/>`,
		"entry":            "# a comment\n[Desktop Entry]\nExec=sh\n",
		"elf":              "\x7fELF\x02\x01",
		"script":           "#!/bin/sh\n",
		"exe":              "MZ\x90\x00",
		"jar":              "PK\x03\x04" + strings.Repeat("\x00", 26) + "META-INF/MANIFEST.MF",
		"jar-extra":        "PK\x03\x04" + strings.Repeat("\x00", 22) + "\x05\x00\x04\x00a.txt\xfe\xca\x00\x00",
		"jar-no-extra":     "PK\x03\x04" + strings.Repeat("\x00", 22) + "\x05\x00\x00\x00a.txt\xfe\xca\x00\x00",
		"jar-far":          "PK\x03\x04" + strings.Repeat("\x00", 22) + "\xff\xff\x04\x00" + strings.Repeat("a", 9000),
		"bm":               "BM <html><script>alert(1)</script>",
		"lp":               strings.Repeat("a", 34) + "LP <html><script>x</script>",
		"lp-svg":           `<svg id="` + strings.Repeat("a", 25) + `LP" onload="x()">`,
		"lp-entry":         strings.Repeat("#", 34) + "LP\n[Desktop Entry]\nExec=sh\n",
		"chm":              "ITSF\x03\x00",
		"snap":             "hsqs\x07\x00",
		"flatpak":          "flatpak\x00\x01",
		"cert":             "-----BEGIN CERTIFICATE-----\n",
		"iso":              string(iso),
		"unknown.zzz":      "<html>",
		"123-notes.txt":    "a <html> page",
		"124-not-real.png": "<html>",
	}
	harmless := map[string]string{
		"README":     "plain text, 1 < 2 and a > b\n",
		"code.txt":   "#include <header.h>\nstd::vector<bodyPart> b;\n",
		"empty":      "",
		"photo":      "\x89PNG\r\n\x1a\n" + "tEXt<html>", // (an image viewer opens it)
		"report":     "%PDF-1.7\n<html>",
		"book.xlsx":  "PK\x03\x04" + strings.Repeat("\x00", 26) + "[Content_Types].xml<html>",
		"scan.tif":   "II*\x00<?xml version=\"1.0\"?>",
		"extra.zip":  "PK\x03\x04" + strings.Repeat("\x00", 22) + "\x05\x00\x04\x00a.txtUT\x00\x00",
		"日本語.csv":    "名前,値\nあ,1\n",
		"utf16.csv":  utf16le("名前,値\r\n"),
		"truncated":  "PK\x03\x04",
		"binary.dat": "\x00\x01\x02\x03",
	}
	for os, linux := range map[string]bool{"linux": true, "darwin": false} {
		fakeOpen(t, os)
		for name, data := range risky {
			if got := Risky(content(t, dir, name, data)); got != linux {
				t.Errorf("%s: Risky(%s) = %v, want %v", os, name, got, linux)
			}
		}
		for name, data := range harmless {
			if Risky(content(t, dir, name, data)) {
				t.Errorf("%s: Risky(%s) = true", os, name)
			}
		}
	}
}

// A page without an extension is shown in its folder on Linux, not opened in the browser.
func TestOpenFilesRevealsPagesOnLinux(t *testing.T) {
	dir := t.TempDir()
	page, text := content(t, dir, "1-page", "<html><script>"), content(t, dir, "2-text", "hello")
	cmds := fakeOpen(t, "linux")
	revealed, err := OpenFiles(page, text)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"xdg-open " + text, "xdg-open " + dir}; !slices.Equal(*cmds, want) || !slices.Equal(revealed, []string{page}) {
		t.Errorf("commands %q revealed %q, want %q", *cmds, revealed, want)
	}
}

func TestRiskyContentUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	fakeOpen(t, "linux")
	p := content(t, t.TempDir(), "a.txt", "x")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if !Risky(p) {
		t.Error("a file that cannot be read is opened")
	}
}
